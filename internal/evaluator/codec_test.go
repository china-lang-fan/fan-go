package evaluator

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
)

func userClass() *Class {
	aliasName := "name"
	return &Class{
		Name:       "用户",
		NativeName: "codec.user",
		Fields: []ast.FieldDecl{
			{Name: "姓名", Type: ast.TypeString, NativeAlias: &aliasName},
			{Name: "年龄", Type: ast.TypeInt},
		},
		Methods:   map[string]*Function{},
		MethodVis: map[string]ast.Visibility{},
	}
}

func userInstance() *Instance {
	inst := newZeroInstance(userClass())
	inst.Fields["姓名"] = &object.String{Value: "凡"}
	inst.Fields["年龄"] = &object.Integer{Value: 3}
	return inst
}

// 反射默认往返：tag 重命名 + 无别名契约键（年龄）。
func TestCodecReflectRoundTrip(t *testing.T) {
	inst := userInstance()
	var user echoUser
	if err := DecodeFromInstance(inst, "codec.user", &user); err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if user.Name != "凡" || user.Age != 3 {
		t.Fatalf("解码字段错误：%+v", user)
	}
	out, err := EncodeToInstance(user, inst.Class)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if got := out.Fields["姓名"].(*object.String).Value; got != "凡" {
		t.Fatalf("编码回写 姓名 错误：%s", got)
	}
	if got := out.Fields["年龄"].(*object.Integer).Value; got != 3 {
		t.Fatalf("编码回写 年龄 错误：%d", got)
	}
}

// fan:"-" 跳过的字段不参与编解码，解码取 Go 零值。
func TestCodecSkipField(t *testing.T) {
	type probe struct {
		Name    string `fan:"name"`
		Ignored bool   `fan:"-"`
	}
	aliasName := "name"
	cls := &Class{
		Name:       "简",
		NativeName: "codec.skip",
		Fields:     []ast.FieldDecl{{Name: "姓名", NativeAlias: &aliasName}},
		Methods:    map[string]*Function{},
		MethodVis:  map[string]ast.Visibility{},
	}
	inst := newZeroInstance(cls)
	inst.Fields["姓名"] = &object.String{Value: "甲"}

	var p probe
	if err := DecodeFromInstance(inst, "codec.skip", &p); err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if p.Name != "甲" || p.Ignored {
		t.Fatalf("skip 字段应为零值：%+v", p)
	}
	out, err := EncodeToInstance(probe{Name: "乙", Ignored: true}, cls)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if _, ok := out.Fields["Ignored"]; ok {
		t.Fatalf("skip 字段不应写入实例")
	}
}

// 契约名不匹配、非实例、缺键、错类型四类错误分支。
func TestCodecErrors(t *testing.T) {
	inst := userInstance()

	// 契约名不匹配。
	var u echoUser
	if err := DecodeFromInstance(inst, "other.type", &u); err == nil {
		t.Fatalf("契约名不匹配应报错")
	}

	// 非实例。
	if err := DecodeFromInstance(&object.Integer{Value: 1}, "codec.user", &u); err == nil {
		t.Fatalf("非实例应报错")
	}

	// 缺键：结构体声明了类里不存在的契约键。
	type missing struct {
		NoSuchField string `fan:"不存在的键"`
	}
	clsNoField := userClass()
	instNoField := newZeroInstance(clsNoField)
	instNoField.Fields["姓名"] = &object.String{Value: "凡"}
	instNoField.Fields["年龄"] = &object.Integer{Value: 1}
	var m missing
	if err := DecodeFromInstance(instNoField, "codec.user", &m); err == nil {
		t.Fatalf("缺契约键应报错")
	}

	// 错类型：整数字段给字符串。
	bad := newZeroInstance(userClass())
	bad.Fields["姓名"] = &object.String{Value: "凡"}
	bad.Fields["年龄"] = &object.String{Value: "三"}
	var badUser echoUser
	if err := DecodeFromInstance(bad, "codec.user", &badUser); err == nil {
		t.Fatalf("类型不符应报错")
	}
}

// 自定义 FanEncoder/FanDecoder 覆盖默认反射。
type customCodec struct {
	Seen string
}

func (c *customCodec) EncodeToFan(class *Class) (*Instance, error) {
	inst := newZeroInstance(class)
	inst.Fields["姓名"] = &object.String{Value: "自定义:" + c.Seen}
	return inst, nil
}

func (c *customCodec) DecodeFromFan(inst *Instance) error {
	if s, ok := inst.Fields["姓名"].(*object.String); ok {
		c.Seen = s.Value
	}
	return nil
}

func TestCodecCustomInterface(t *testing.T) {
	cls := &Class{
		Name:       "定制",
		NativeName: "codec.custom",
		Fields:     []ast.FieldDecl{{Name: "姓名", Type: ast.TypeString}},
		Methods:    map[string]*Function{},
		MethodVis:  map[string]ast.Visibility{},
	}
	enc := &customCodec{Seen: "x"}
	inst, err := EncodeToInstance(enc, cls)
	if err != nil {
		t.Fatalf("自定义编码失败：%v", err)
	}
	if got := inst.Fields["姓名"].(*object.String).Value; got != "自定义:x" {
		t.Fatalf("自定义编码未生效：%s", got)
	}
	dec := &customCodec{}
	if err := DecodeFromInstance(inst, "codec.custom", dec); err != nil {
		t.Fatalf("自定义解码失败：%v", err)
	}
	if dec.Seen != "自定义:x" {
		t.Fatalf("自定义解码未生效：%s", dec.Seen)
	}
}

// 集合字段（切片）往返。
func TestCodecSliceField(t *testing.T) {
	aliasName, aliasMembers := "name", "成员"
	cls := &Class{
		Name:       "团队",
		NativeName: "codec.team",
		Fields: []ast.FieldDecl{
			{Name: "名称", NativeAlias: &aliasName},
			{Name: "成员", NativeAlias: &aliasMembers},
		},
		Methods:   map[string]*Function{},
		MethodVis: map[string]ast.Visibility{},
	}
	inst := newZeroInstance(cls)
	inst.Fields["名称"] = &object.String{Value: "甲"}
	inst.Fields["成员"] = &object.Array{Elements: []object.Object{
		&object.Integer{Value: 1}, &object.Integer{Value: 2}, &object.Integer{Value: 3},
	}}
	var team echoTeam
	if err := DecodeFromInstance(inst, "codec.team", &team); err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if team.Name != "甲" || len(team.Members) != 3 || team.Members[2] != 3 {
		t.Fatalf("集合字段解码错误：%+v", team)
	}
}
