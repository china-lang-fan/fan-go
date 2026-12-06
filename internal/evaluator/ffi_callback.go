package evaluator

// FFI 回调：把凡函数包装成 C 可反向调用的函数指针。
//
// 对应 Rust 端 fan-native/src/ext/ffi.rs 的回调部分。Go 端借助 purego.NewCallback
// 在运行时生成符合 C ABI 的跳板（无需像 Rust 那样静态枚举跳板），跳板闭包捕获
// 回调 id，被 C 反向调用时按 id 取登记项，把 uintptr 实参还原为凡值，在同一线程
// 同步重入执行凡函数，再按声明返回类型 marshal 回 C。凡侧错误/panic 一律在跳板
// 内隔离为「记录 + 类型零值返回」，绝不穿过 C 调用栈。
//
// 命名分层与 Rust 对齐：原生契约名（ffi.newCallback 等）、字典键用英文，凡表层
// 才用中文。句柄不透明、不做指针算术、不与整数互转。

import (
	"fmt"
	"math"
	"sync"
	"unsafe"

	"fan/internal/ast"
	"fan/internal/object"

	"github.com/ebitengine/purego"
)

// 回调形参上限：与 Rust 静态跳板支持面一致。
const callbackMaxParams = 6

// callbackEntry 登记一个回调：目标凡函数、返回/参数签名与生成的跳板地址。
type callbackEntry struct {
	fn   *Function
	ret  cType
	par  []cType
	addr uintptr
}

// lastCallbackError 记录最近一次回调内凡函数错误（只记录，不扩展查询 API）。
var (
	callbackErrorMu sync.Mutex
	lastCallbackErr string
)

func recordCallbackError(msg string) {
	callbackErrorMu.Lock()
	lastCallbackErr = msg
	callbackErrorMu.Unlock()
}

// unmarshalCallbackArg 把一个 C 标量实参还原为凡值。
// int/byte 为整数，ptr 登记为外部内存句柄（宿主不拥有、长度未知，读写前需声明大小）。
func unmarshalCallbackArg(ty cType, raw uintptr) object.Object {
	switch ty {
	case ctByte:
		return &object.Byte{Value: byte(raw)}
	case ctPtr:
		if raw == 0 {
			return object.Null
		}
		return ffiReg.registerExternalMem(unsafe.Pointer(raw)) //nolint:govet // 回调实参地址，立即登记保活
	default: // ctInt
		return &object.Integer{Value: int64(raw)}
	}
}

// marshalCallbackResult 把凡函数返回值按声明 C 返回类型转为跳板返回载体。
func marshalCallbackResult(ret cType, v object.Object) uintptr {
	switch ret {
	case ctVoid:
		return 0
	case ctFloat:
		f, ok := v.(*object.Float)
		if !ok {
			if i, ok := v.(*object.Integer); ok {
				return uintptr(math.Float64bits(float64(i.Value)))
			}
			return 0
		}
		return uintptr(math.Float64bits(f.Value))
	case ctByte:
		if i, ok := v.(*object.Integer); ok {
			return uintptr(i.Value & 0xff)
		}
		if b, ok := v.(*object.Byte); ok {
			return uintptr(b.Value)
		}
		return 0
	case ctPtr:
		p, err := handleToPtr(v)
		if err != nil {
			return 0
		}
		return p
	default: // ctInt
		if i, ok := v.(*object.Integer); ok {
			return uintptr(i.Value)
		}
		return 0
	}
}

// dispatchCallbackInt 是所有跳板的统一分发：重入凡函数并收敛错误。
//
// 返回载体统一是 uintptr：整数/指针/void 直接放数值；double 返回时放入 IEEE-754
// 位模式（math.Float64bits），C ABI 在浮点返回寄存器里还原出同一个 double——
// purego.NewCallback 在 Unix 只接受整数类返回值（float64 返回会 panic），故用
// 位模式承载，这与 SyscallN 浮点实参走 Float64bits 是同一套约定。
func dispatchCallbackInt(id uint64, raws []uintptr) (result uintptr) {
	entry, err := lookupCallback(id)
	if err != nil {
		recordCallbackError(err.Error())
		return 0
	}
	defer func() {
		if r := recover(); r != nil {
			recordCallbackError(fmt.Sprintf("回调内发生 panic：%v", r))
			result = 0
		}
	}()
	args := make([]object.Object, len(entry.par))
	for i, ty := range entry.par {
		args[i] = unmarshalCallbackArg(ty, raws[i])
	}
	rt := entry.fn.Env.Runtime()
	v, err := applyFunctionWithPanic(rt, entry.fn, args, ast.Position{}, nil)
	if err != nil {
		recordCallbackError(err.Error())
		return 0
	}
	return marshalCallbackResult(entry.ret, v)
}

func lookupCallback(id uint64) (*callbackEntry, error) {
	ffiReg.mu.Lock()
	defer ffiReg.mu.Unlock()
	e, ok := ffiReg.callbacks[id]
	if !ok {
		return nil, fmt.Errorf("回调句柄无效或已释放：%d", id)
	}
	return e, nil
}

// makeIntTrampoline 生成一个整数返回、固定 arity 的 C 跳板，闭包捕获回调 id。
// 每个跳板按真实 arity 声明恰好 N 个 uintptr 形参，保证 C ABI 与调用方一致。
func makeIntTrampoline(id uint64, arity int) uintptr {
	switch arity {
	case 0:
		return purego.NewCallback(func() uintptr {
			return dispatchCallbackInt(id, nil)
		})
	case 1:
		return purego.NewCallback(func(a0 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0})
		})
	case 2:
		return purego.NewCallback(func(a0, a1 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0, a1})
		})
	case 3:
		return purego.NewCallback(func(a0, a1, a2 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0, a1, a2})
		})
	case 4:
		return purego.NewCallback(func(a0, a1, a2, a3 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0, a1, a2, a3})
		})
	case 5:
		return purego.NewCallback(func(a0, a1, a2, a3, a4 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0, a1, a2, a3, a4})
		})
	default: // 6
		return purego.NewCallback(func(a0, a1, a2, a3, a4, a5 uintptr) uintptr {
			return dispatchCallbackInt(id, []uintptr{a0, a1, a2, a3, a4, a5})
		})
	}
}

// makeFloatTrampoline 已合并进 makeIntTrampoline：purego 在 Unix 不接受浮点返回，
// double 改由 marshalCallbackResult 产出 IEEE-754 位模式、经整数返回寄存器传递。

// nativeFFINewCallback 实现 ffi.newCallback(凡函数, 返回类型串, 参数表字典)。
// 第二参为返回类型字符串（无返回用 "void"）；第三参为保序字典，键是形参名、
// 值是类型串，字典插入顺序即 C 形参顺序。返回 (回调句柄, 错误)。
func nativeFFINewCallback(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) != 3 {
		return ffiFail("ffi.newCallback 需要 凡函数、返回类型、参数表 三个参数"), nil
	}
	fn, ok := args[0].(*Function)
	if !ok {
		return ffiFail("第一个参数必须是函数，实际为 " + string(args[0].Kind())), nil
	}
	retName, ok := args[1].(*object.String)
	if !ok {
		return ffiFail("返回类型必须是字符串"), nil
	}
	ret, err := parseCType(retName.Value)
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	dict, ok := args[2].(*object.Dict)
	if !ok {
		return ffiFail("参数表必须是保序字典（形参名: 类型串）"), nil
	}

	params := make([]cType, 0, dict.Len())
	for _, key := range dict.Keys {
		typeVal, ok := dict.Get(key)
		if !ok {
			return ffiFail("参数字典取值失败"), nil
		}
		typeName, ok := typeVal.(*object.String)
		if !ok {
			return ffiFail("参数字典的值必须是类型字符串"), nil
		}
		ty, err := parseCType(typeName.Value)
		if err != nil {
			return ffiFail(err.Error()), nil
		}
		switch ty {
		case ctVoid:
			return ffiFail("void 不能作为回调参数类型"), nil
		case ctFloat:
			// double 形参走独立浮点寄存器，整数标量跳板无法承载，本期拒绝。
			return ffiFail("回调参数暂不支持 double 类型（返回值支持）"), nil
		case ctInt, ctByte, ctPtr:
			params = append(params, ty)
		}
	}
	arity := len(params)
	if arity > callbackMaxParams {
		return ffiFail(fmt.Sprintf("回调参数最多 %d 个，实际 %d 个", callbackMaxParams, arity)), nil
	}

	h := object.NewHandle(object.HandleKindCallback)
	// 统一走整数返回跳板：double 返回值以 IEEE-754 位模式放进返回寄存器，
	// 由 C 侧按其声明的 double 返回类型还原（purego Unix 不支持浮点回调返回值）。
	addr := makeIntTrampoline(h.ID, arity)
	ffiReg.mu.Lock()
	ffiReg.callbacks[h.ID] = &callbackEntry{fn: fn, ret: ret, par: params, addr: addr}
	ffiReg.mu.Unlock()
	return ffiOk(h), nil
}

// nativeFFIFreeCallback 实现 ffi.freeCallback(回调句柄)：摘表、句柄失效。
// purego 跳板分配的进程内存不可回收（与 Rust 槽位复用语义不同），但登记项摘除后
// 句柄即失效、封送报错；契约规定释放后 C 侧不得再持有该函数指针。
func nativeFFIFreeCallback(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) != 1 {
		return ffiFail("ffi.freeCallback 需要一个回调句柄参数"), nil
	}
	h, err := asHandle(args[0])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	if h.KindTag != object.HandleKindCallback {
		return ffiFail("ffi.freeCallback 只能释放回调句柄"), nil
	}
	ffiReg.mu.Lock()
	if _, ok := ffiReg.callbacks[h.ID]; !ok {
		ffiReg.mu.Unlock()
		return ffiFail("回调句柄无效或已释放"), nil
	}
	delete(ffiReg.callbacks, h.ID)
	ffiReg.mu.Unlock()
	return ffiOk(object.Null), nil
}
