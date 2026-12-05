package evaluator

import (
	"fmt"
	"strings"

	"fan/internal/ast"
	"fan/internal/object"
)

// formatDeclType 将内部联合类型表示（| 连接）转为可读形式（或 连接）。
func formatDeclType(dt ast.DeclType) string {
	if !strings.Contains(string(dt), "|") {
		return string(dt)
	}
	return strings.Join(strings.Split(string(dt), "|"), " 或 ")
}

func checkDeclType(dt ast.DeclType, val object.Object, env *Environment) error {
	if dt == ast.TypeAny {
		return nil
	}
	if strings.Contains(string(dt), "|") {
		for _, member := range strings.Split(string(dt), "|") {
			if member == "空" {
				if val.Kind() == object.KindNil {
					return nil
				}
				continue
			}
			if err := checkSingleDeclType(ast.DeclType(member), val, env); err == nil {
				return nil
			}
		}
		return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s", formatDeclType(dt), val.Kind())
	}
	return checkSingleDeclType(dt, val, env)
}

type binding struct {
	value      object.Object
	isConst    bool
	visibility ast.Visibility
	declType   ast.DeclType
}

// importedEntry 是导入模块成员在当前模块的裸名回退绑定。
// 多模块导出同名成员时 sources 累积到 ≥2 即歧义：裸用报错并提示限定访问。
type importedEntry struct {
	value   object.Object
	sources []string
}

func (e *importedEntry) ambiguous() bool {
	return len(e.sources) >= 2
}

type Environment struct {
	store             map[string]*binding
	outer             *Environment
	rt                *Runtime
	BaseDir           string
	SourceFile        string
	Loader            *Loader
	moduleExport      bool
	primitiveRegistry *primitiveMethodRegistry
	mixfixRegistry    *mixfixFunctionRegistry
	currentFn         *Function
	moduleName        string
	throughModule     *object.Module
	pendingVisibility ast.Visibility
	pendingVisSet     bool
	// 导入模块成员的裸名回退表，模块内所有内嵌作用域共享同一份。
	imported map[string]*importedEntry
}

// NewEnvironment 创建一个绑定到新运行实例的根环境。
func NewEnvironment() *Environment {
	rt := NewRuntime()
	return newEnvironment(rt)
}

func newEnvironment(rt *Runtime) *Environment {
	return &Environment{
		store:             map[string]*binding{},
		rt:                rt,
		primitiveRegistry: newPrimitiveMethodRegistry(),
		mixfixRegistry:    newMixfixFunctionRegistry(),
		imported:          map[string]*importedEntry{},
	}
}

// NewEnvironmentForRuntime 创建绑定到指定运行实例的根环境。
func NewEnvironmentForRuntime(rt *Runtime) *Environment {
	return newEnvironment(rt)
}

// Runtime 返回环境所属的运行实例（沿外层链查找）。
func (e *Environment) Runtime() *Runtime {
	if e.rt != nil {
		return e.rt
	}
	if e.outer != nil {
		return e.outer.Runtime()
	}
	return nil
}

func (e *Environment) SetBaseDir(dir string) {
	e.BaseDir = dir
}

func (e *Environment) SetLoader(l *Loader) {
	e.Loader = l
	if l != nil {
		if l.rt == nil {
			l.rt = e.Runtime()
		} else if e.rt == nil {
			e.rt = l.rt
		}
		if l.primitiveRegistry == nil {
			l.primitiveRegistry = e.primitiveMethods()
		} else {
			e.primitiveRegistry = l.primitiveRegistry
		}
		if l.mixfixRegistry == nil {
			l.mixfixRegistry = e.mixfixFunctions()
		} else {
			e.mixfixRegistry = l.mixfixRegistry
		}
	}
}

func NewEnclosedEnvironment(outer *Environment) *Environment {
	imported := outer.imported
	if imported == nil {
		imported = map[string]*importedEntry{}
	}
	return &Environment{
		store:        map[string]*binding{},
		outer:        outer,
		rt:           outer.Runtime(),
		BaseDir:      outer.BaseDir,
		SourceFile:   outer.SourceFile,
		Loader:       outer.Loader,
		moduleExport: outer.moduleExport,
		imported:     imported,
		mixfixRegistry: func() *mixfixFunctionRegistry {
			if outer.mixfixRegistry != nil {
				return outer.mixfixRegistry
			}
			if outer.outer != nil {
				return outer.outer.mixfixFunctions()
			}
			return newMixfixFunctionRegistry()
		}(),
	}
}

// addImportedMembers 把一个已导入模块的全部公开成员登记到裸名回退表。
// 同一模块重复导入按来源去重，不同模块同名则进入歧义状态。
func (e *Environment) addImportedMembers(moduleName string, mod *object.Module) {
	if e.imported == nil {
		e.imported = map[string]*importedEntry{}
	}
	for name, val := range mod.Exports {
		entry, ok := e.imported[name]
		if !ok {
			entry = &importedEntry{value: val}
			e.imported[name] = entry
		}
		duplicate := false
		for _, s := range entry.sources {
			if s == moduleName {
				duplicate = true
				break
			}
		}
		if !duplicate {
			entry.sources = append(entry.sources, moduleName)
		}
		if len(entry.sources) == 1 {
			entry.value = val
		}
	}
}

// getImported 查询导入回退层：返回 (值, 来源列表, 是否存在)。
// 来源列表长度 ≥2 表示歧义，调用方应据 sources 报错而非使用值。
func (e *Environment) getImported(name string) (object.Object, []string, bool) {
	entry, ok := e.imported[name]
	if !ok {
		return nil, nil, false
	}
	return entry.value, entry.sources, true
}

func (e *Environment) mixfixFunctions() *mixfixFunctionRegistry {
	if e.mixfixRegistry != nil {
		return e.mixfixRegistry
	}
	if e.outer != nil {
		return e.outer.mixfixFunctions()
	}
	e.mixfixRegistry = newMixfixFunctionRegistry()
	return e.mixfixRegistry
}

func (e *Environment) find(name string) (*binding, bool) {
	if b, ok := e.store[name]; ok {
		return b, true
	}
	if e.outer != nil {
		return e.outer.find(name)
	}
	return nil, false
}

// isModuleName 判断当前环境是否绑定了该模块。
func (e *Environment) isModuleName(name string) bool {
	b, ok := e.find(name)
	if !ok {
		return false
	}
	_, ok = b.value.(*object.Module)
	return ok
}

// getModule 取出已导入的模块对象。
func (e *Environment) getModule(name string) (*object.Module, error) {
	b, ok := e.find(name)
	if !ok {
		return nil, fmt.Errorf("模块 %s 未导入", name)
	}
	if mod, ok := b.value.(*object.Module); ok {
		return mod, nil
	}
	return nil, fmt.Errorf("%s 不是模块", name)
}

// throughModuleValue 沿外层链查找“通过”作用域绑定的模块。
func (e *Environment) throughModuleValue() *object.Module {
	if e.throughModule != nil {
		return e.throughModule
	}
	if e.outer != nil {
		return e.outer.throughModuleValue()
	}
	return nil
}

func (e *Environment) declare(name string, val object.Object, isConst bool, dt ast.DeclType) error {
	if _, ok := e.store[name]; ok {
		return fmt.Errorf("变量 %s 已声明", name)
	}
	val, err := coerceDeclType(dt, val, e)
	if err != nil {
		return err
	}
	e.store[name] = &binding{value: val, isConst: isConst, declType: dt}
	return nil
}

// declareZero 声明无初值变量：初始值为 空，跳过初始类型校验；后续赋值仍受 dt 约束。
func (e *Environment) declareZero(name string, dt ast.DeclType) error {
	if _, ok := e.store[name]; ok {
		return fmt.Errorf("变量 %s 已声明", name)
	}
	e.store[name] = &binding{value: object.Null, isConst: false, declType: dt}
	return nil
}

func (e *Environment) assign(name string, val object.Object) error {
	b, ok := e.find(name)
	if !ok {
		return fmt.Errorf("变量 %s 未声明", name)
	}
	if b.isConst {
		return fmt.Errorf("常量 %s 不可再赋值", name)
	}
	val, err := coerceDeclType(b.declType, val, e)
	if err != nil {
		return err
	}
	b.value = val
	return nil
}

func (e *Environment) Get(name string) (object.Object, bool) {
	return e.get(name)
}

func (e *Environment) get(name string) (object.Object, bool) {
	b, ok := e.find(name)
	if !ok {
		return nil, false
	}
	return b.value, true
}

func coerceDeclType(dt ast.DeclType, val object.Object, env *Environment) (object.Object, error) {
	if dt == ast.TypeByte {
		if b, ok := val.(*object.Byte); ok {
			return b, nil
		}
		if n, ok := val.(*object.Integer); ok {
			if n.Value < 0 || n.Value > 255 {
				return nil, fmt.Errorf("字节超出范围：%d（允许 0–255）", n.Value)
			}
			return &object.Byte{Value: byte(n.Value)}, nil
		}
		return nil, fmt.Errorf("类型不匹配：声明为 字节，实际为 %s", val.Kind())
	}
	// 联合命名类型：满足任一成员即自动包装为该命名类型值。
	if env != nil {
		if namedType, ok := env.Runtime().namedTypes[string(dt)]; ok && namedType.IsUnion {
			inner := unwrapNamed(val)
			if member, ok := unionMatchMember(namedType.BaseType, inner, env); ok {
				if member == ast.TypeByte {
					if n, isInt := inner.(*object.Integer); isInt {
						return &object.Named{TypeName: namedType.Name, Value: &object.Byte{Value: byte(n.Value)}}, nil
					}
				}
				return &object.Named{TypeName: namedType.Name, Value: inner}, nil
			}
			return nil, fmt.Errorf("类型不匹配：声明为 %s（%s），实际为 %s", dt, formatDeclType(namedType.BaseType), val.Kind())
		}
	}
	if err := checkDeclType(dt, val, env); err != nil {
		return nil, err
	}
	return val, nil
}

func checkSingleDeclType(dt ast.DeclType, val object.Object, env *Environment) error {
	if dt == "空" {
		if val.Kind() == object.KindNil {
			return nil
		}
		return fmt.Errorf("类型不匹配：声明为 空，实际为 %s", val.Kind())
	}
	want := object.Kind("")
	switch dt {
	case ast.TypeInt:
		want = object.KindInt
	case ast.TypeFloat:
		want = object.KindFloat
	case ast.TypeString:
		want = object.KindString
	case ast.TypeBool:
		want = object.KindBool
	case ast.TypeArray:
		want = object.KindArray
	case ast.TypeDict:
		want = object.KindDict
	case ast.TypeError:
		if val.Kind() == object.KindNil {
			return nil
		}
		want = object.KindError
	case ast.TypeByte:
		switch v := val.(type) {
		case *object.Byte:
			return nil
		case *object.Integer:
			if v.Value < 0 || v.Value > 255 {
				return fmt.Errorf("字节超出范围：%d（允许 0–255）", v.Value)
			}
			return nil
		}
		return fmt.Errorf("类型不匹配：声明为 字节，实际为 %s", val.Kind())
	case ast.TypeChar:
		if val.Kind() == object.KindChar {
			return nil
		}
		return fmt.Errorf("类型不匹配：声明为 字符，实际为 %s", val.Kind())
	case ast.TypeHandle:
		if val.Kind() == object.KindHandle {
			return nil
		}
		return fmt.Errorf("类型不匹配：声明为 指针，实际为 %s", val.Kind())
	default:
		if val.Kind() == object.KindNil {
			return nil
		}
		// 自定义命名类型：身份必须严格一致（参考 Go）。
		if named, ok := val.(*object.Named); ok && named.TypeName == string(dt) {
			return nil
		}
		if inst, ok := val.(*Instance); ok && inst.Class.Name == string(dt) {
			return nil
		}
		if env != nil {
			rt := env.Runtime()
			if namedType, isNamed := rt.namedTypes[string(dt)]; isNamed {
				// 联合命名类型：包装身份一致，或内部值满足联合成员。
				if namedType.IsUnion {
					if _, ok := unionMatchMember(namedType.BaseType, unwrapNamed(val), env); ok {
						return nil
					}
					return fmt.Errorf("类型不匹配：声明为 %s（%s），实际为 %s", dt, formatDeclType(namedType.BaseType), val.Kind())
				}
				// 普通命名类型：Go 式可赋值性。唯一底层为基本类型时，裸底层值（非异名
				// 命名类型）可直接用于此命名类型位置；异名命名类型之间仍要求显式转换。
				inner := unwrapNamed(val)
				isForeignNamed := false
				if n, ok := val.(*object.Named); ok && n.TypeName != string(dt) {
					isForeignNamed = true
				}
				if baseKind, ok := primitiveKindFromName(string(namedType.BaseType)); ok &&
					!isForeignNamed && runtimeTypeName(inner) == baseKind {
					return nil
				}
				return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s（需显式转换）", dt, val.Kind())
			}
			// 声明的类型名可能是接口：按方法集做结构化满足检查（含签名）。
			if iface, ok := rt.lookupInterface(string(dt), env); ok {
				if mismatch := checkInterfaceSatisfied(iface, val, env); mismatch != nil {
					if mismatch.ambiguous {
						return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s（方法 %s 在嵌入链中有歧义）", dt, val.Kind(), mismatch.method)
					}
					if mismatch.reason == "缺少" {
						return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s（缺少方法 %s）", dt, val.Kind(), mismatch.method)
					}
					return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s（方法 %s %s）", dt, val.Kind(), mismatch.method, mismatch.reason)
				}
				return nil
			}
		}
		return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s", dt, val.Kind())
	}
	if val.Kind() != want {
		return fmt.Errorf("类型不匹配：声明为 %s，实际为 %s", dt, val.Kind())
	}
	return nil
}
