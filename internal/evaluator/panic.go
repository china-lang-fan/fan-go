package evaluator

import (
	"fmt"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/tagsys"
)

type panicSignal struct {
	value object.Object
}

func (p *panicSignal) Error() string {
	return object.Format(p.value)
}

type deferredCall struct {
	callable object.Object
	builtin  builtinFn
	args     []object.Object
	pos      ast.Position
}

type callFrame struct {
	defers []deferredCall
	panic  *panicSignal
}

func evalDeferStmt(rt *Runtime, stmt *ast.DeferStmt, env *Environment) (object.Object, error) {
	frame := rt.currentFrame()
	if frame == nil {
		return nil, &EvalError{Pos: stmt.Position, Reason: "稍后 只能在函数或脚本作用域中使用"}
	}
	call, err := prepareDeferredCall(rt, stmt.Call, env, stmt.Position)
	if err != nil {
		return nil, err
	}
	frame.defers = append(frame.defers, call)
	return object.Null, nil
}

func prepareDeferredCall(rt *Runtime, expr ast.Expression, env *Environment, pos ast.Position) (deferredCall, error) {
	switch node := expr.(type) {
	case *ast.FunctionLiteral:
		fn, err := Eval(node, env)
		if err != nil {
			return deferredCall{}, err
		}
		return deferredCall{callable: fn, args: nil, pos: pos}, nil
	case *ast.CallExpr:
		return prepareDeferredValueCall(rt, node, env)
	default:
		return deferredCall{}, &EvalError{Pos: pos, Reason: "稍后 后必须是函数调用或无参函数"}
	}
}

func prepareDeferredValueCall(rt *Runtime, node *ast.CallExpr, env *Environment) (deferredCall, error) {
	var callable object.Object
	switch callee := node.Callee.(type) {
	case *ast.Identifier:
		if fn, ok := builtins[callee.Name]; ok {
			args := make([]object.Object, 0, len(node.Args))
			for _, arg := range node.Args {
				value, err := Eval(arg, env)
				if err != nil {
					return deferredCall{}, err
				}
				if value == nil {
					value = object.Null
				}
				args = append(args, value)
			}
			return deferredCall{builtin: fn, args: flattenSpreadMarkers(spreadTuples(args)), pos: node.Position}, nil
		}
		value, ok := env.get(callee.Name)
		if !ok {
			return deferredCall{}, &EvalError{Pos: node.Position, Reason: fmt.Sprintf("未知函数：%s", callee.Name)}
		}
		callable = value
	case *ast.MemberExpr:
		value, err := Eval(callee, env)
		if err != nil {
			return deferredCall{}, err
		}
		callable = value
	default:
		value, err := Eval(node.Callee, env)
		if err != nil {
			return deferredCall{}, err
		}
		callable = value
	}
	args := make([]object.Object, 0, len(node.Args))
	for _, arg := range node.Args {
		value, err := Eval(arg, env)
		if err != nil {
			return deferredCall{}, err
		}
		if value == nil {
			value = object.Null
		}
		args = append(args, value)
	}
	return deferredCall{callable: callable, args: flattenSpreadMarkers(spreadTuples(args)), pos: node.Position}, nil
}

// evalCrash 实现内建函数 `崩溃了(错误描述)`：构造一个携带当前调用栈的规范
// 错误对象，并以 panic 轨（panicSignal）抛出，可被上层 `稍后` 中的 `恢复()` 接管。
// 仅接受单个参数，非字符串按文本化处理。
//
// 实参若已是一等错误值（*object.Error）则原样透传，保留其 Code/Details/Cause，
// 仅在缺调用栈时补当前栈，避免把带码错误重新文本化而丢码；其它类型按文本新建错误值。
func evalCrash(node *ast.CallExpr, env *Environment) (object.Object, error) {
	if len(node.Args) != 1 {
		return nil, &EvalError{
			Pos:    node.Position,
			Reason: fmt.Sprintf("崩溃了 需要 1 个参数（错误描述），实际 %d 个", len(node.Args)),
		}
	}
	value, err := Eval(node.Args[0], env)
	if err != nil {
		return nil, err
	}
	if value == nil {
		value = object.Null
	}
	var e *object.Error
	if typed, ok := value.(*object.Error); ok {
		// 透传既有错误对象：保留 Code/Details/Cause，仅在缺栈时补当前调用栈。
		e = typed
		if len(e.Stack) == 0 {
			e.Stack = env.Runtime().Stack()
		}
	} else {
		e = object.NewError(object.Format(value))
		e.Stack = env.Runtime().Stack()
	}
	return nil, &panicSignal{value: e}
}

func runDefers(rt *Runtime, frame *callFrame) error {
	var regularErr error
	for i := len(frame.defers) - 1; i >= 0; i-- {
		err := invokeDeferredCall(rt, frame, frame.defers[i])
		if panicErr, ok := err.(*panicSignal); ok {
			frame.panic = panicErr
			regularErr = nil
			continue
		}
		if err != nil && frame.panic == nil && regularErr == nil {
			regularErr = err
		}
	}
	if frame.panic != nil {
		return frame.panic
	}
	return regularErr
}

func invokeDeferredCall(rt *Runtime, parent *callFrame, call deferredCall) error {
	if call.builtin != nil {
		_, err := call.builtin(call.pos, call.args)
		return err
	}
	if fn, ok := call.callable.(*Function); ok {
		frame := rt.pushFrame()
		frame.panic = parent.panic
		defer rt.popFrame()
		values, err := bindArguments(fn, call.args, call.pos)
		if err != nil {
			return err
		}
		_, err = applyFunctionBodyWithFrame(rt, fn, values, call.pos, frame)
		parent.panic = frame.panic
		return err
	}
	_, err := applyCallableWithPanic(rt, call.callable, call.args, call.pos, parent.panic)
	return err
}

func applyCallableWithPanic(rt *Runtime, callable object.Object, args []object.Object, pos ast.Position, inherited *panicSignal) (object.Object, error) {
	switch fn := callable.(type) {
	case *Class:
		return fn.instantiate(rt, pos, args)
	case tagsys.Callable:
		return callTagsysCallable(fn, args, pos)
	default:
		return nil, &EvalError{Pos: pos, Reason: fmt.Sprintf("%s 不是可调用对象", callable.Kind())}
	}
}

func evalRecover(rt *Runtime) object.Object {
	frame := rt.currentFrame()
	if frame == nil || frame.panic == nil {
		return object.Null
	}
	value := frame.panic.value
	frame.panic = nil
	return value
}

// ErrorCodeOf 从求值错误中提取稳定英文错误码，无码返回空串。
//
// 供测试运行器等宿主侧按码判别（如 ENGINE_UNSUPPORTED 跳过），避免依赖中文消息子串。
// 覆盖两条通道：未恢复崩溃透出的 *panicSignal（其 value 为带码 *object.Error），
// 以及直接冒泡的 *EvalError（其 Code 字段）。
func ErrorCodeOf(err error) string {
	switch e := err.(type) {
	case *panicSignal:
		if objErr, ok := e.value.(*object.Error); ok {
			return objErr.Code
		}
	case *EvalError:
		return e.Code
	}
	return ""
}
