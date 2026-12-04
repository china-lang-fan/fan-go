package evaluator

// 句柄（Handle）相等判等的 Go 端单测。句柄承载 FFI 内存/库/符号以及并发管道/任务等
// 宿主资源，对象层只存唯一 id；相等比较 MUST 按 id 判等（复制体共享同一 id 即相等），
// 与 fan-rust 的 Object::Handle 按 id 判等语义对齐。句柄不参与大小比较。

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
)

// evalTrue 求值一次相等比较并断言无错、结果为给定布尔。
func evalEqIs(t *testing.T, left, right object.Object, want bool) {
	t.Helper()
	obj, err := evalEq(ast.Position{}, left, right)
	if err != nil {
		t.Fatalf("相等比较不应报错：%v", err)
	}
	b, ok := obj.(*object.Bool)
	if !ok {
		t.Fatalf("期望布尔结果，实际 %T：%s", obj, obj.Inspect())
	}
	if b.Value != want {
		t.Fatalf("%s 等于 %s 期望 %v，实际 %v", left.Inspect(), right.Inspect(), want, b.Value)
	}
}

func TestHandleEqualityByID(t *testing.T) {
	// 两个独立句柄 id 不同，判等为假；相等比较与参数顺序无关。
	a := object.NewHandle(object.HandleKindMemory)
	b := object.NewHandle(object.HandleKindMemory)
	evalEqIs(t, a, b, false)
	evalEqIs(t, b, a, false)

	// 复制体保留同一 id（浅拷贝共享登记项），判等为真。
	clone := *a
	evalEqIs(t, a, &clone, true)
}

func TestHandleEqualityAcrossKind(t *testing.T) {
	// 不同句柄 id 必不同，即便种类不同也判为不等。
	mem := object.NewHandle(object.HandleKindMemory)
	lib := object.NewHandle(object.HandleKindLibrary)
	evalEqIs(t, mem, lib, false)
}

func TestHandleNotComparableWithOtherType(t *testing.T) {
	h := object.NewHandle(object.HandleKindMemory)
	if _, err := evalEq(ast.Position{}, h, &object.Integer{Value: 1}); err == nil {
		t.Fatal("句柄与整数比较应报「不同类型不可比较」")
	}
}

func TestHandleOrderingUnsupported(t *testing.T) {
	a := object.NewHandle(object.HandleKindMemory)
	b := object.NewHandle(object.HandleKindMemory)
	// 大小比较（小于）对句柄仍不支持，保持显式报错而非静默给出数值序。
	if _, err := evalCompare(ast.Position{}, a, b, -1); err == nil {
		t.Fatal("句柄不应支持大小比较")
	}
}
