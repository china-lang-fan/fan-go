package evaluator

// 宿主 Go 值与凡模型实例（*Instance）之间的反射编解码。
//
// 凡侧只用 `原生("契约名")` 声明模型与字段的契约键，实例直接穿越原生边界；
// Go 宿主侧用 reflect 按同一契约键读写实例字段，不引入任何注册表——实例自带
// 的 *Class 即蓝图。结构体字段用 struct tag `fan:"契约键"` 对齐，`fan:"-"` 跳过；
// 实现 FanEncoder/FanDecoder 的类型优先走自定义实现，覆盖默认反射。

import (
	"fmt"
	"reflect"

	"fan/internal/ast"
	"fan/internal/object"
)

const fanTagKey = "fan"

// FanEncoder 由宿主类型自定义实现，覆盖默认反射编码：把自身写入给定蓝图的实例。
type FanEncoder interface {
	EncodeToFan(class *Class) (*Instance, error)
}

// FanDecoder 由宿主类型自定义实现，覆盖默认反射解码：从实例填充自身。
// 实现通常是指针接收者，以便写回调用方传入的结构体。
type FanDecoder interface {
	DecodeFromFan(inst *Instance) error
}

// contractKey 返回字段的宿主契约键：有别名用别名，否则用凡字段名。
func contractKey(field ast.FieldDecl) string {
	if field.NativeAlias != nil {
		return *field.NativeAlias
	}
	return field.Name
}

// resolveFieldByContract 按契约键在类字段声明中定位凡字段：别名命中或字段名命中。
func resolveFieldByContract(class *Class, key string) (ast.FieldDecl, bool) {
	for _, f := range class.Fields {
		if contractKey(f) == key {
			return f, true
		}
	}
	return ast.FieldDecl{}, false
}

// readByContract 从实例按契约键读取值；字段不存在返回 false。
func readByContract(inst *Instance, key string) (object.Object, bool) {
	field, ok := resolveFieldByContract(inst.Class, key)
	if !ok {
		return nil, false
	}
	v, ok := inst.Fields[field.Name]
	return v, ok
}

// checkNativeName 校验实例的模型原生契约名与目标类型一致；无原生声明的模型直接拒绝。
func checkNativeName(inst *Instance, expected, context string) error {
	if inst.Class == nil {
		return fmt.Errorf("%s 实例缺少类蓝图", context)
	}
	if inst.Class.NativeName == "" {
		return fmt.Errorf("%s 模型 %s 未声明原生类型绑定", context, inst.Class.Name)
	}
	if inst.Class.NativeName != expected {
		return fmt.Errorf("%s 模型契约名不匹配：期望 %s，实际 %s",
			context, expected, inst.Class.NativeName)
	}
	return nil
}

// fanTypeName 读取结构体类型上的 fan:"type_name=..." 类契约声明。
// Go 没有属性，约定以一个带 `fan:"type=契约名"` tag 的匿名嵌入或专用常量都不自然，
// 因此类型名由调用方（探针）经 FanTypeName 接口/显式参数提供；这里仅解析字段 tag。

// fieldContract 解析结构体字段的契约键与是否跳过。
// tag 形态：`fan:"name"`（重命名）、`fan:"-"`（跳过）；无 tag 用 Go 字段名。
func fieldContract(field reflect.StructField) (key string, skip bool) {
	tag := field.Tag.Get(fanTagKey)
	if tag == "-" {
		return "", true
	}
	if tag != "" {
		return tag, false
	}
	return field.Name, false
}

// EncodeToInstance 把 Go 值编码为给定蓝图的凡模型实例。
//
// v 必须是结构体或指向结构体的指针；class 为目标模型蓝图。若 v 实现 FanEncoder
// 则优先委托自定义实现。
func EncodeToInstance(v any, class *Class) (*Instance, error) {
	if enc, ok := v.(FanEncoder); ok {
		return enc.EncodeToFan(class)
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, fmt.Errorf("编码失败：收到空指针")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("编码失败：期望结构体，实际 %s", rv.Kind())
	}
	rt := rv.Type()
	inst := newZeroInstance(class)
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if sf.PkgPath != "" && !sf.Anonymous {
			// 非导出字段无法反射取值，按跳过处理。
			continue
		}
		key, skip := fieldContract(sf)
		if skip {
			continue
		}
		decl, ok := resolveFieldByContract(class, key)
		if !ok {
			return nil, fmt.Errorf("模型 %s 缺少契约键 %s 对应的字段", class.Name, key)
		}
		obj, err := goValueToObject(rv.Field(i))
		if err != nil {
			return nil, fmt.Errorf("字段 %s 编码失败：%w", key, err)
		}
		if err := inst.setFieldValue(decl.Name, obj); err != nil {
			return nil, err
		}
	}
	return inst, nil
}

// DecodeFromInstance 把凡实例解码到调用方提供的结构体指针 out。
//
// out 必须是非空指针；若 out 指向的类型实现 FanDecoder 则优先委托自定义实现。
// expectedNative 为目标结构体声明的模型契约名（由调用方显式传入），用于校验蓝图。
func DecodeFromInstance(obj object.Object, expectedNative string, out any) error {
	inst, err := asInstance(obj)
	if err != nil {
		return err
	}
	context := fmt.Sprintf("%s 解码", expectedNative)
	if err := checkNativeName(inst, expectedNative, context); err != nil {
		return err
	}
	if dec, ok := out.(FanDecoder); ok {
		return dec.DecodeFromFan(inst)
	}
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return fmt.Errorf("解码失败：out 必须是非空指针，实际 %T", out)
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return fmt.Errorf("解码失败：期望指向结构体的指针，实际 %s", rv.Kind())
	}
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		key, skip := fieldContract(sf)
		if skip {
			continue
		}
		target := rv.Field(i)
		if !target.CanSet() {
			continue
		}
		val, ok := readByContract(inst, key)
		if !ok {
			return fmt.Errorf("%s 缺少契约键 %s（模型 %s）", context, key, inst.Class.Name)
		}
		if err := objectToGoValue(val, target, context, key); err != nil {
			return err
		}
	}
	return nil
}

// asInstance 把 Object 归一为 *Instance（解开命名类型包装）。
func asInstance(obj object.Object) (*Instance, error) {
	obj = unwrapNamed(obj)
	inst, ok := obj.(*Instance)
	if !ok {
		return nil, fmt.Errorf("期望模型实例，实际是 %s", obj.Kind())
	}
	return inst, nil
}

// goValueToObject 把反射值转为凡 Object（基础类型、指针、切片、map、嵌套结构体）。
func goValueToObject(rv reflect.Value) (object.Object, error) {
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return object.Null, nil
		}
		return goValueToObject(rv.Elem())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &object.Integer{Value: rv.Int()}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return &object.Integer{Value: int64(rv.Uint())}, nil
	case reflect.Float32, reflect.Float64:
		return &object.Float{Value: rv.Float()}, nil
	case reflect.Bool:
		return object.BoolOf(rv.Bool()), nil
	case reflect.String:
		return &object.String{Value: rv.String()}, nil
	case reflect.Slice, reflect.Array:
		elements := make([]object.Object, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			elem, err := goValueToObject(rv.Index(i))
			if err != nil {
				return nil, err
			}
			elements[i] = elem
		}
		return &object.Array{Elements: elements}, nil
	case reflect.Map:
		dict := object.NewDict()
		iter := rv.MapRange()
		for iter.Next() {
			if iter.Key().Kind() != reflect.String {
				return nil, fmt.Errorf("字典键只支持字符串，实际 %s", iter.Key().Kind())
			}
			val, err := goValueToObject(iter.Value())
			if err != nil {
				return nil, err
			}
			dict.Set(&object.String{Value: iter.Key().String()}, val)
		}
		return dict, nil
	case reflect.Struct:
		// 嵌套结构体：值本身须已是某模型实例才能携带蓝图；无蓝图时无法凭空构造，
		// 交给自定义 FanEncoder 处理。
		if rv.CanAddr() {
			if enc, ok := rv.Addr().Interface().(FanEncoder); ok {
				return enc.EncodeToFan(nil)
			}
		}
		return nil, fmt.Errorf("嵌套结构体 %s 需要 *Class 蓝图，请实现 FanEncoder", rv.Type())
	default:
		return nil, fmt.Errorf("不支持编码的 Go 类型 %s", rv.Kind())
	}
}

// objectToGoValue 把凡 Object 写入可设置的反射目标，类型不符返回中文错误。
func objectToGoValue(obj object.Object, target reflect.Value, context, key string) error {
	obj = unwrapNamed(obj)
	switch target.Kind() {
	case reflect.Ptr:
		if obj == object.Null {
			target.Set(reflect.Zero(target.Type()))
			return nil
		}
		ptr := reflect.New(target.Type().Elem())
		if err := objectToGoValue(obj, ptr.Elem(), context, key); err != nil {
			return err
		}
		target.Set(ptr)
		return nil
	case reflect.Interface:
		// 接口字段：直接存 Object 的 Go 原生值由调用方约束，这里存凡 Object 自身。
		target.Set(reflect.ValueOf(obj))
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, ok := obj.(*object.Integer)
		if !ok {
			return typeMismatchErr(context, key, "整数", obj)
		}
		target.SetInt(i.Value)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		i, ok := obj.(*object.Integer)
		if !ok {
			return typeMismatchErr(context, key, "整数", obj)
		}
		target.SetUint(uint64(i.Value))
		return nil
	case reflect.Float32, reflect.Float64:
		switch n := obj.(type) {
		case *object.Float:
			target.SetFloat(n.Value)
		case *object.Integer:
			target.SetFloat(float64(n.Value))
		default:
			return typeMismatchErr(context, key, "小数", obj)
		}
		return nil
	case reflect.Bool:
		b, ok := obj.(*object.Bool)
		if !ok {
			return typeMismatchErr(context, key, "布尔", obj)
		}
		target.SetBool(b.Value)
		return nil
	case reflect.String:
		s, ok := obj.(*object.String)
		if !ok {
			return typeMismatchErr(context, key, "字符串", obj)
		}
		target.SetString(s.Value)
		return nil
	case reflect.Slice, reflect.Array:
		arr, ok := obj.(*object.Array)
		if !ok {
			return typeMismatchErr(context, key, "数组", obj)
		}
		slice := reflect.MakeSlice(target.Type(), len(arr.Elements), len(arr.Elements))
		for i, elem := range arr.Elements {
			if err := objectToGoValue(elem, slice.Index(i), context, key); err != nil {
				return err
			}
		}
		target.Set(slice)
		return nil
	default:
		return fmt.Errorf("%s 字段 %s 不支持解码到 Go 类型 %s", context, key, target.Kind())
	}
}

func typeMismatchErr(context, key, expected string, actual object.Object) error {
	return fmt.Errorf("%s 字段 %s 期望 %s，实际是 %s", context, key, expected, actual.Kind())
}
