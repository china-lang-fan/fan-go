package evaluator

// FFI 结构体原语的 Go 端单测，与 Rust 端 ffi.rs 的结构体测试同构，锁定两端
// 布局算法、字段读写与释放防护语义一致。不依赖任何外部动态库。

import (
	"strings"
	"testing"
	"unsafe"

	"fan/internal/object"
)

// fieldDict 构造字段字典 {"name": ..., "type": ...}。
func fieldDict(name string, ty object.Object) *object.Dict {
	d := object.NewDict()
	d.Set(&object.String{Value: "name"}, &object.String{Value: name})
	d.Set(&object.String{Value: "type"}, ty)
	return d
}

// defineLayoutOK 调用 defineLayout 原语并断言成功，返回布局句柄。
func defineLayoutOK(t *testing.T, fields []object.Object) *object.Handle {
	t.Helper()
	out, err := nativeFFIDefineLayout(nil, []object.Object{&object.Array{Elements: fields}})
	if err != nil {
		t.Fatalf("定义布局不应返回 Go 错误：%v", err)
	}
	if msg := failMsg(out); msg != "" {
		t.Fatalf("定义布局失败：%s", msg)
	}
	return out[0].(*object.Handle)
}

// failMsg 取双返回值中的错误位消息；成功返回空串。
func failMsg(out []object.Object) string {
	if e, ok := out[1].(*object.Error); ok {
		return e.Message
	}
	return ""
}

// layoutOf 取回布局句柄对应的登记布局。
func layoutOf(t *testing.T, h *object.Handle) *structLayout {
	t.Helper()
	ffiReg.mu.Lock()
	defer ffiReg.mu.Unlock()
	l, ok := ffiReg.layouts[h.ID]
	if !ok {
		t.Fatalf("布局句柄无效：%d", h.ID)
	}
	return l
}

func TestLayoutCAlignment(t *testing.T) {
	// [byte, int]：byte 在 0，int 对齐到 8，总大小 16。
	padded := defineLayoutOK(t, []object.Object{
		fieldDict("标记", &object.String{Value: "byte"}),
		fieldDict("数值", &object.String{Value: "int"}),
	})
	l := layoutOf(t, padded)
	if l.size != 16 || l.align != 8 {
		t.Fatalf("对齐填充布局错误：size=%d align=%d", l.size, l.align)
	}
	if l.field("标记").offset != 0 || l.field("数值").offset != 8 {
		t.Fatalf("字段偏移错误：%+v", l.fields)
	}

	// [int, byte]：int 在 0，byte 在 8，尾部填充到 16。
	other := defineLayoutOK(t, []object.Object{
		fieldDict("数值", &object.String{Value: "int"}),
		fieldDict("标记", &object.String{Value: "byte"}),
	})
	l2 := layoutOf(t, other)
	if l2.size != 16 {
		t.Fatalf("尾部填充布局大小错误：%d", l2.size)
	}
	if l2.field("数值").offset != 0 || l2.field("标记").offset != 8 {
		t.Fatalf("字段偏移错误：%+v", l2.fields)
	}
}

func TestNestedLayoutSizeAndAlign(t *testing.T) {
	inner := defineLayoutOK(t, []object.Object{
		fieldDict("x", &object.String{Value: "double"}),
		fieldDict("y", &object.String{Value: "double"}),
	})
	outer := defineLayoutOK(t, []object.Object{
		fieldDict("标记", &object.String{Value: "byte"}),
		fieldDict("中心点", inner),
	})
	l := layoutOf(t, outer)
	if l.align != 8 {
		t.Fatalf("外层对齐错误：%d", l.align)
	}
	if l.field("中心点").offset != 8 {
		t.Fatalf("嵌套字段偏移错误：%d", l.field("中心点").offset)
	}
	if l.size != 24 {
		t.Fatalf("外层大小错误：%d", l.size)
	}
}

func TestDefineLayoutRejectsBadTable(t *testing.T) {
	// 空字段表。
	out, _ := nativeFFIDefineLayout(nil, []object.Object{&object.Array{}})
	if failMsg(out) == "" {
		t.Fatal("空字段表应被拒绝")
	}
	// 元素不是字典。
	out, _ = nativeFFIDefineLayout(nil, []object.Object{
		&object.Array{Elements: []object.Object{&object.Integer{Value: 1}}},
	})
	if failMsg(out) == "" {
		t.Fatal("非字典元素应被拒绝")
	}
	// 字段名重复。
	out, _ = nativeFFIDefineLayout(nil, []object.Object{
		&object.Array{Elements: []object.Object{
			fieldDict("x", &object.String{Value: "int"}),
			fieldDict("x", &object.String{Value: "byte"}),
		}},
	})
	if msg := failMsg(out); msg == "" || !strings.Contains(msg, "重复") {
		t.Fatalf("重复字段名应报错，实际：%q", msg)
	}
	// void 被拒绝。
	out, _ = nativeFFIDefineLayout(nil, []object.Object{
		&object.Array{Elements: []object.Object{
			fieldDict("v", &object.String{Value: "void"}),
		}},
	})
	if failMsg(out) == "" {
		t.Fatal("void 字段应被拒绝")
	}
	// 非法类型串。
	out, _ = nativeFFIDefineLayout(nil, []object.Object{
		&object.Array{Elements: []object.Object{
			fieldDict("v", &object.String{Value: "nope"}),
		}},
	})
	if failMsg(out) == "" {
		t.Fatal("非法类型串应被拒绝")
	}
}

func TestAllocStructRejectsNonLayout(t *testing.T) {
	mem, _ := nativeFFIAlloc(nil, []object.Object{&object.Integer{Value: 8}})
	out, _ := nativeFFIAllocStruct(nil, []object.Object{mem[0]})
	if msg := failMsg(out); msg == "" || !strings.Contains(msg, "布局句柄") {
		t.Fatalf("非布局句柄应报错，实际：%q", msg)
	}
}

// allocInstance 分配一个布局实例并断言成功。
func allocInstance(t *testing.T, layout *object.Handle) *object.Handle {
	t.Helper()
	out, err := nativeFFIAllocStruct(nil, []object.Object{layout})
	if err != nil || failMsg(out) != "" {
		t.Fatalf("分配实例失败：%v %s", err, failMsg(out))
	}
	return out[0].(*object.Handle)
}

func TestStructFieldRoundTrip(t *testing.T) {
	layout := defineLayoutOK(t, []object.Object{
		fieldDict("a", &object.String{Value: "int"}),
		fieldDict("b", &object.String{Value: "double"}),
		fieldDict("c", &object.String{Value: "byte"}),
	})
	instance := allocInstance(t, layout)

	// 零初始化：写入前读回 0。
	read, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "a"},
	})
	if read[0].(*object.Integer).Value != 0 {
		t.Fatal("实例应零初始化")
	}

	write := func(name string, v object.Object) {
		t.Helper()
		out, err := nativeFFIWriteField(nil, []object.Object{
			instance, layout, &object.String{Value: name}, v,
		})
		if err != nil || failMsg(out) != "" {
			t.Fatalf("写字段 %s 失败：%v %s", name, err, failMsg(out))
		}
	}
	write("a", &object.Integer{Value: -123})
	write("b", &object.Float{Value: 2.5})
	write("c", &object.Integer{Value: 250})

	readA, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "a"},
	})
	if readA[0].(*object.Integer).Value != -123 {
		t.Fatalf("整数字段读回错误：%v", readA[0])
	}
	readB, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "b"},
	})
	if readB[0].(*object.Float).Value != 2.5 {
		t.Fatalf("小数字段读回错误：%v", readB[0])
	}
	readC, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "c"},
	})
	if readC[0].(*object.Byte).Value != 250 {
		t.Fatalf("字节字段读回错误：%v", readC[0])
	}

	// 不存在的字段报错。
	missing, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "无"},
	})
	if !strings.Contains(failMsg(missing), "不存在") {
		t.Fatalf("不存在字段应报错，实际：%q", failMsg(missing))
	}
	// 类型不符报错。
	badType, _ := nativeFFIWriteField(nil, []object.Object{
		instance, layout, &object.String{Value: "a"}, &object.String{Value: "x"},
	})
	if failMsg(badType) == "" {
		t.Fatal("整数字段写字符串应报错")
	}
	badByte, _ := nativeFFIWriteField(nil, []object.Object{
		instance, layout, &object.String{Value: "c"}, &object.Integer{Value: 256},
	})
	if failMsg(badByte) == "" {
		t.Fatal("字节字段写 256 应报错")
	}

	// freeStruct 配对释放，释放后句柄失效。
	if out, _ := nativeFFIFreeStruct(nil, []object.Object{instance}); failMsg(out) != "" {
		t.Fatalf("freeStruct 失败：%s", failMsg(out))
	}
	after, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "a"},
	})
	if !strings.Contains(failMsg(after), "无效或已释放") {
		t.Fatalf("释放后读应报无效，实际：%q", failMsg(after))
	}
}

func TestPointerFieldMarshalsHandle(t *testing.T) {
	layout := defineLayoutOK(t, []object.Object{
		fieldDict("next", &object.String{Value: "ptr"}),
	})
	instance := allocInstance(t, layout)
	target := allocInstance(t, defineLayoutOK(t, []object.Object{
		fieldDict("x", &object.String{Value: "int"}),
	}))

	out, _ := nativeFFIWriteField(nil, []object.Object{
		instance, layout, &object.String{Value: "next"}, target,
	})
	if failMsg(out) != "" {
		t.Fatalf("写指针字段失败：%s", failMsg(out))
	}
	read, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "next"},
	})
	back, ok := read[0].(*object.Handle)
	if !ok {
		t.Fatalf("指针字段应读回句柄，实际：%T", read[0])
	}
	p1, _ := ffiReg.memPtr(back.ID)
	p2, _ := ffiReg.memPtr(target.ID)
	if p1 != p2 {
		t.Fatal("指针字段读回应指向同一地址")
	}

	// 写空值读回空。
	out, _ = nativeFFIWriteField(nil, []object.Object{
		instance, layout, &object.String{Value: "next"}, object.Null,
	})
	if failMsg(out) != "" {
		t.Fatalf("写空指针失败：%s", failMsg(out))
	}
	readNil, _ := nativeFFIReadField(nil, []object.Object{
		instance, layout, &object.String{Value: "next"},
	})
	if readNil[0] != object.Null {
		t.Fatalf("空指针应读回空，实际：%v", readNil[0])
	}
}

func TestLayoutHandleCannotBePointer(t *testing.T) {
	layout := defineLayoutOK(t, []object.Object{
		fieldDict("x", &object.String{Value: "int"}),
	})
	if _, err := handleToPointer(layout); err == nil {
		t.Fatal("布局句柄不应能当指针传")
	}
}

func TestBindLayoutOnceAndFieldAccess(t *testing.T) {
	layout := defineLayoutOK(t, []object.Object{
		fieldDict("值", &object.String{Value: "int"}),
	})
	// 模拟外部指针：用 Go 切片取一块有效内存，登记为外部所有（len=0）。
	buf := make([]byte, 16)
	external := ffiReg.registerExternalMem(pointerOf(buf))

	// 套布局前字段读写被边界拦截。
	before, _ := nativeFFIReadField(nil, []object.Object{
		external, layout, &object.String{Value: "值"},
	})
	if failMsg(before) == "" {
		t.Fatal("套布局前不应能读字段")
	}
	// 套用成功后可写字段。
	if out, _ := nativeFFIBindLayout(nil, []object.Object{external, layout}); failMsg(out) != "" {
		t.Fatalf("套用布局失败：%s", failMsg(out))
	}
	out, _ := nativeFFIWriteField(nil, []object.Object{
		external, layout, &object.String{Value: "值"}, &object.Integer{Value: 99},
	})
	if failMsg(out) != "" {
		t.Fatalf("套布局后写字段失败：%s", failMsg(out))
	}
	read, _ := nativeFFIReadField(nil, []object.Object{
		external, layout, &object.String{Value: "值"},
	})
	if read[0].(*object.Integer).Value != 99 {
		t.Fatalf("字段读回错误：%v", read[0])
	}
	// 第二次套用被拒绝。
	again, _ := nativeFFIBindLayout(nil, []object.Object{external, layout})
	if !strings.Contains(failMsg(again), "不能重复声明") {
		t.Fatalf("重复套用应报错，实际：%q", failMsg(again))
	}
}

func TestOwnedBufferCannotRebindLayout(t *testing.T) {
	layout := defineLayoutOK(t, []object.Object{
		fieldDict("x", &object.String{Value: "int"}),
	})
	instance := allocInstance(t, layout)
	out, _ := nativeFFIBindLayout(nil, []object.Object{instance, layout})
	if !strings.Contains(failMsg(out), "不能重复声明") {
		t.Fatalf("自管实例改绑应报错，实际：%q", failMsg(out))
	}
}

func TestExternalPointerRejectsHostFree(t *testing.T) {
	buf := make([]byte, 16)
	external := ffiReg.registerExternalMem(pointerOf(buf))

	outFree, _ := nativeFFIFree(nil, []object.Object{external})
	if !strings.Contains(failMsg(outFree), "外部内存不由宿主分配") {
		t.Fatalf("ffi.free 应拒绝外部指针，实际：%q", failMsg(outFree))
	}
	outStruct, _ := nativeFFIFreeStruct(nil, []object.Object{external})
	if failMsg(outStruct) == "" {
		t.Fatal("ffi.freeStruct 应拒绝外部指针")
	}
	// 登记项仍保留。
	if _, err := ffiReg.memEntry(external.ID); err != nil {
		t.Fatal("拒绝释放后登记项应保留")
	}
}

// pointerOf 返回切片首元素的 unsafe.Pointer。
func pointerOf(buf []byte) unsafe.Pointer {
	return unsafe.Pointer(&buf[0])
}
