package evaluator

// FFI 回调原语的 Go 端单测，与 Rust 端 ffi.rs 的回调测试同构，锁定两端
// 入参校验、字典按序绑定、封送、错误隔离与释放语义一致。除经 purego 直接
// 触发跳板外，不依赖任何外部动态库。

import (
	"testing"
	"unsafe"

	"fan/internal/object"
	"fan/internal/parser"

	"github.com/ebitengine/purego"
)

// evalFunction 解析一段凡源码并从环境取回指定名字的函数对象。
func evalFunction(t *testing.T, src, name string) *Function {
	t.Helper()
	prog, errs := parser.ParseProgram(src)
	if len(errs) > 0 {
		t.Fatalf("解析失败：%v", errs)
	}
	env := NewEnvironment()
	if _, err := Eval(prog, env); err != nil {
		t.Fatalf("顶层求值失败：%v", err)
	}
	v, ok := env.Get(name)
	if !ok {
		t.Fatalf("环境中找不到函数 %s", name)
	}
	fn, ok := v.(*Function)
	if !ok {
		t.Fatalf("%s 不是函数，实际 %T", name, v)
	}
	return fn
}

// paramDict 按给定 (形参名, 类型串) 顺序构造保序参数字典。
func paramDict(pairs ...[2]string) *object.Dict {
	d := object.NewDict()
	for _, p := range pairs {
		d.Set(&object.String{Value: p[0]}, &object.String{Value: p[1]})
	}
	return d
}

// newCallback 调原语创建回调，返回句柄与错误消息（成功消息为空）。
func newCallback(args ...object.Object) (*object.Handle, string) {
	out, err := nativeFFINewCallback(nil, args)
	if err != nil {
		return nil, err.Error()
	}
	if msg := failMsg(out); msg != "" {
		return nil, msg
	}
	return out[0].(*object.Handle), ""
}

// freeCallback 调原语释放回调，返回错误消息（成功为空）。
func freeCallback(h *object.Handle) string {
	out, err := nativeFFIFreeCallback(nil, []object.Object{h})
	if err != nil {
		return err.Error()
	}
	return failMsg(out)
}

func TestFFINewCallbackRejectsBadArgs(t *testing.T) {
	fn := evalFunction(t, "函数 占位(任意 值)\n    返回 值\n结束", "占位")

	// 首参不是函数。
	if _, msg := newCallback(&object.Integer{Value: 1}, &object.String{Value: "int"}, paramDict()); msg == "" {
		t.Fatal("非函数首参应当被拒绝")
	}
	// 非法返回类型串。
	if _, msg := newCallback(fn, &object.String{Value: "string"}, paramDict()); msg == "" {
		t.Fatal("非法返回类型应当被拒绝")
	}
	// 第三参不是字典。
	if _, msg := newCallback(fn, &object.String{Value: "int"}, &object.Integer{Value: 3}); msg == "" {
		t.Fatal("非字典参数表应当被拒绝")
	}
	// void 不能作形参。
	if _, msg := newCallback(fn, &object.String{Value: "int"}, paramDict([2]string{"x", "void"})); msg == "" {
		t.Fatal("void 形参应当被拒绝")
	}
	// double 形参本期不支持（返回值支持）。
	if _, msg := newCallback(fn, &object.String{Value: "int"}, paramDict([2]string{"x", "double"})); msg == "" {
		t.Fatal("double 形参应当被拒绝")
	}
	// 合法的 double 返回、零参回调可创建并释放。
	h, msg := newCallback(fn, &object.String{Value: "double"}, paramDict())
	if msg != "" {
		t.Fatalf("零参 double 回调创建失败：%s", msg)
	}
	if h.KindTag != object.HandleKindCallback {
		t.Fatalf("句柄种类应为回调，实际 %s", h.KindTag)
	}
	if msg := freeCallback(h); msg != "" {
		t.Fatalf("释放回调失败：%s", msg)
	}
}

func TestFFICallbackHandleMarshalsToTrampoline(t *testing.T) {
	fn := evalFunction(t, "函数 加法(任意 左, 任意 右)\n    返回 左 加 右\n结束", "加法")
	h, msg := newCallback(
		fn, &object.String{Value: "int"},
		paramDict([2]string{"左", "int"}, [2]string{"右", "int"}),
	)
	if msg != "" {
		t.Fatalf("创建回调失败：%s", msg)
	}

	// 回调句柄经 handleToPtr 自动封送出非空跳板地址。
	addr, err := handleToPtr(h)
	if err != nil {
		t.Fatalf("回调句柄封送失败：%v", err)
	}
	if addr == 0 {
		t.Fatal("跳板地址不应为 0")
	}

	// 释放后句柄失效、封送报错，重复释放报错。
	if msg := freeCallback(h); msg != "" {
		t.Fatalf("释放回调失败：%s", msg)
	}
	if _, err := handleToPtr(h); err == nil {
		t.Fatal("释放后封送应当报错")
	}
	if msg := freeCallback(h); msg == "" {
		t.Fatal("重复释放应当报错")
	}
}

func TestFFINonCallbackHandleCannotBeFreed(t *testing.T) {
	buf := make([]byte, 8)
	mem := ffiReg.registerMemGo(buf, unsafe.Pointer(&buf[0]), 8)
	if msg := freeCallback(mem); msg == "" {
		t.Fatal("非回调句柄不能当回调释放")
	}
}

func TestFFICallbackTrampolineInvokesFanFunction(t *testing.T) {
	// 凡函数把两个整数相加；按跳板真实 C 签名经 purego 调用，验证
	// C → 跳板 → 重入凡函数 → marshal 回 C 整条链路。
	fn := evalFunction(t, "函数 加法(任意 左, 任意 右)\n    返回 左 加 右\n结束", "加法")
	h, msg := newCallback(
		fn, &object.String{Value: "int"},
		paramDict([2]string{"左", "int"}, [2]string{"右", "int"}),
	)
	if msg != "" {
		t.Fatalf("创建回调失败：%s", msg)
	}
	ffiReg.mu.Lock()
	entry := ffiReg.callbacks[h.ID]
	ffiReg.mu.Unlock()

	got, _, _ := purego.SyscallN(entry.addr, 20, 22)
	if int64(got) != 42 {
		t.Fatalf("跳板回调结果应为 42，实际 %d", got)
	}
	freeCallback(h)
}

func TestFFICallbackErrorIsIsolatedToZero(t *testing.T) {
	// 凡函数整数除零报错；跳板应隔离错误并返回整数零值，而不是 panic 穿透。
	fn := evalFunction(t, "函数 会错(任意 值)\n    变量 分母 = 0\n    返回 值 除 分母\n结束", "会错")
	h, msg := newCallback(
		fn, &object.String{Value: "int"},
		paramDict([2]string{"x", "int"}),
	)
	if msg != "" {
		t.Fatalf("创建回调失败：%s", msg)
	}
	ffiReg.mu.Lock()
	entry := ffiReg.callbacks[h.ID]
	ffiReg.mu.Unlock()

	got, _, _ := purego.SyscallN(entry.addr, 7)
	if got != 0 {
		t.Fatalf("错误应被隔离为零值，实际 %d", got)
	}
	callbackErrorMu.Lock()
	recorded := lastCallbackErr
	callbackErrorMu.Unlock()
	if recorded == "" {
		t.Fatal("最近回调错误应当被记录")
	}
	freeCallback(h)
}
