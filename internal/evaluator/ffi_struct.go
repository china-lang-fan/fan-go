package evaluator

// FFI 结构体（二期能力）：让凡程序按 C ABI 布局在原生内存上构造、读写结构体，
// 并以指针形式传给外部 C 函数。本文件对应 Rust 端 ffi.rs 中的布局与结构体原语，
// 两端必须保持同一套布局算法与错误语义。
//
// 设计与 Rust 端一致：结构体 = 带布局描述的一块原生内存，只走指针交互，
// 不支持按值传参。Go 用 make([]byte) 过度分配 + 手工对齐取得满足对齐要求的地址，
// 后备切片由 GC 保活，释放只摘表、绝不跨分配器 free。

import (
	"fmt"
	"unsafe"

	"fan/internal/object"
)

// alignUp 把 offset 向上对齐到 align（align 为 2 的幂）。
func alignUp(offset, align int) int {
	return (offset + align - 1) &^ (align - 1)
}

// scalarAlign 返回标量类型的自然对齐（字节）。
func scalarAlign(ty cType) int {
	switch ty {
	case ctInt:
		return int(unsafe.Alignof(int64(0)))
	case ctFloat:
		return int(unsafe.Alignof(float64(0)))
	case ctByte:
		return int(unsafe.Alignof(byte(0)))
	case ctPtr:
		return int(unsafe.Alignof(unsafe.Pointer(nil)))
	default:
		return 1
	}
}

// fieldWidth 返回字段宽度；嵌套取子布局大小。
func (t fieldType) fieldWidth(layouts map[uint64]*structLayout) int {
	if t.nested != 0 {
		if l, ok := layouts[t.nested]; ok {
			return l.size
		}
		return int(unsafe.Sizeof(unsafe.Pointer(nil)))
	}
	return int(t.scalar.width())
}

// fieldAlign 返回字段对齐；嵌套取子布局的整体对齐。
func (t fieldType) fieldAlign(layouts map[uint64]*structLayout) int {
	if t.nested != 0 {
		if l, ok := layouts[t.nested]; ok {
			return l.align
		}
		return int(unsafe.Alignof(unsafe.Pointer(nil)))
	}
	return scalarAlign(t.scalar)
}

// buildLayout 按字段声明顺序，用通用 C ABI 规则计算偏移、整体对齐与总大小。
// 算法与 Rust 端 StructLayout::build 完全一致，双端结果须逐字节相同。
func buildLayout(fields []field, layouts map[uint64]*structLayout) *structLayout {
	offset := 0
	maxAlign := 1
	built := make([]field, 0, len(fields))
	for _, f := range fields {
		fAlign := f.ty.fieldAlign(layouts)
		offset = alignUp(offset, fAlign)
		f.offset = offset
		built = append(built, f)
		offset += f.ty.fieldWidth(layouts)
		if fAlign > maxAlign {
			maxAlign = fAlign
		}
	}
	return &structLayout{
		fields: built,
		size:   alignUp(offset, maxAlign),
		align:  maxAlign,
	}
}

// parseFieldType 把字段类型值解析为 fieldType：英文标量类型串，或嵌套布局句柄。
func parseFieldType(o object.Object) (fieldType, error) {
	if h, ok := o.(*object.Handle); ok {
		if h.KindTag != object.HandleKindLayout {
			return fieldType{}, fmt.Errorf("字段类型句柄必须是布局句柄")
		}
		return fieldType{nested: h.ID}, nil
	}
	s, ok := o.(*object.String)
	if !ok {
		return fieldType{}, fmt.Errorf("字段类型必须是字符串或布局句柄，实际为 %s", o.Kind())
	}
	ty, err := parseCType(s.Value)
	if err != nil {
		return fieldType{}, err
	}
	if ty == ctVoid {
		return fieldType{}, fmt.Errorf("void 不能作为结构体字段类型")
	}
	return fieldType{scalar: ty}, nil
}

// nativeFFIDefineLayout 解析保序字段表（元素为含 name/type 的字典），校验并计算布局。
func nativeFFIDefineLayout(_ *Runtime, args []object.Object) ([]object.Object, error) {
	table, ok := args[0].(*object.Array)
	if !ok {
		return ffiFail("ffi.defineLayout 需要字段表数组参数"), nil
	}
	if len(table.Elements) == 0 {
		return ffiFail("字段表不能为空"), nil
	}

	parsed := make([]field, 0, len(table.Elements))
	seen := map[string]bool{}
	for _, item := range table.Elements {
		dict, ok := item.(*object.Dict)
		if !ok {
			return ffiFail("字段表的每个元素必须是含 name/type 的字典"), nil
		}
		nameObj, ok := dict.Get(&object.String{Value: "name"})
		if !ok {
			return ffiFail("字段 name 必须是非空字符串"), nil
		}
		nameStr, ok := nameObj.(*object.String)
		if !ok || len(nameStr.Value) == 0 {
			return ffiFail("字段 name 必须是非空字符串"), nil
		}
		name := nameStr.Value
		if seen[name] {
			return ffiFail(fmt.Sprintf("字段名重复：%s", name)), nil
		}
		typeObj, ok := dict.Get(&object.String{Value: "type"})
		if !ok {
			return ffiFail(fmt.Sprintf("字段 %s 缺少 type", name)), nil
		}
		ty, err := parseFieldType(typeObj)
		if err != nil {
			return ffiFail(err.Error()), nil
		}
		seen[name] = true
		parsed = append(parsed, field{name: name, ty: ty})
	}

	ffiReg.mu.Lock()
	layout := buildLayout(parsed, ffiReg.layouts)
	h := object.NewHandle(object.HandleKindLayout)
	ffiReg.layouts[h.ID] = layout
	ffiReg.mu.Unlock()
	return ffiOk(h), nil
}

// nativeFFIAllocStruct 按布局总大小分配一块零初始化、满足对齐的原生内存。
func nativeFFIAllocStruct(_ *Runtime, args []object.Object) ([]object.Object, error) {
	h, err := asHandle(args[0])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	if h.KindTag != object.HandleKindLayout {
		return ffiFail("ffi.allocStruct 参数必须是布局句柄"), nil
	}
	ffiReg.mu.Lock()
	layout, ok := ffiReg.layouts[h.ID]
	ffiReg.mu.Unlock()
	if !ok {
		return ffiFail("布局句柄无效"), nil
	}

	ptrSize := int(unsafe.Sizeof(unsafe.Pointer(nil)))
	// 过度分配 ptrSize-1 字节，再把首地址向上对齐到指针宽度，保证不弱于
	// 本白名单类型所需的最大对齐（标量与指针最大对齐即 ptrSize）。
	backing := make([]byte, layout.size+ptrSize-1)
	base := unsafe.Pointer(&backing[0])
	// 对齐计算用 uintptr，但最终通过 unsafe.Add 从原 Pointer 偏移得到，
	// 符合 unsafe.Pointer 规则、checkptr（-race）可验证落在同一后备切片内。
	off := uintptr(alignUp(int(uintptr(base)), ptrSize)) - uintptr(base)
	ptr := unsafe.Add(base, off)
	// make 已零初始化，无需额外清零。
	handle := ffiReg.registerOwnedMem(ptr, backing, layout.size, false, h.ID)
	return ffiOk(handle), nil
}

// memoryAndLayout 解析结构体原语的前两个参数：内存句柄 id 与布局指针。
func memoryAndLayout(memObj, layoutObj object.Object) (uint64, *structLayout, error) {
	memHandle, err := asHandle(memObj)
	if err != nil {
		return 0, nil, err
	}
	if memHandle.KindTag != object.HandleKindMemory {
		return 0, nil, fmt.Errorf("第一个参数必须是内存句柄")
	}
	layoutHandle, err := asHandle(layoutObj)
	if err != nil {
		return 0, nil, err
	}
	if layoutHandle.KindTag != object.HandleKindLayout {
		return 0, nil, fmt.Errorf("第二个参数必须是布局句柄")
	}
	ffiReg.mu.Lock()
	layout, ok := ffiReg.layouts[layoutHandle.ID]
	ffiReg.mu.Unlock()
	if !ok {
		return 0, nil, fmt.Errorf("布局句柄无效")
	}
	return memHandle.ID, layout, nil
}

// fieldPointer 在内存登记项上定位布局字段并做字段级边界检查，返回字段地址与类型。
func fieldPointer(entry *memEntry, layout *structLayout, name string, layouts map[uint64]*structLayout) (unsafe.Pointer, fieldType, error) {
	f := layout.field(name)
	if f == nil {
		return nil, fieldType{}, fmt.Errorf("布局中不存在字段：%s", name)
	}
	width := f.ty.fieldWidth(layouts)
	if f.offset+width > entry.len {
		return nil, fieldType{}, fmt.Errorf(
			"字段 %s 访问越界：偏移 %d + 宽度 %d 超过缓冲容量 %d",
			name, f.offset, width, entry.len)
	}
	return unsafe.Add(entry.ptr, f.offset), f.ty, nil
}

// nativeFFIReadField 按布局偏移读字段，标量直接成值，指针/嵌套字段读回内存句柄。
func nativeFFIReadField(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) < 3 {
		return ffiFail("ffi.readField 需要 内存、布局、字段名 三个参数"), nil
	}
	memID, layout, err := memoryAndLayout(args[0], args[1])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	name, ok := args[2].(*object.String)
	if !ok {
		return ffiFail("字段名必须是字符串"), nil
	}

	ffiReg.mu.Lock()
	entry, exists := ffiReg.mems[memID]
	if !exists {
		ffiReg.mu.Unlock()
		return ffiFail("内存句柄无效或已释放"), nil
	}
	ptr, ty, err := fieldPointer(entry, layout, name.Value, ffiReg.layouts)
	if err != nil {
		ffiReg.mu.Unlock()
		return ffiFail(err.Error()), nil
	}
	// 先在锁内读出原始值；指针/嵌套字段需要登记新句柄（会再次加锁），
	// 故只带出地址，解锁后再登记，避免不可重入的 Mutex 自锁。
	var scalar object.Object
	var newPtr unsafe.Pointer
	switch {
	case ty.nested != 0:
		// 嵌套字段按值内联：登记字段起始地址为外部内存句柄（不拥有）。
		newPtr = ptr
	case ty.scalar == ctPtr:
		newPtr = *(*unsafe.Pointer)(ptr)
	case ty.scalar == ctInt:
		scalar = &object.Integer{Value: *(*int64)(ptr)}
	case ty.scalar == ctFloat:
		scalar = &object.Float{Value: *(*float64)(ptr)}
	case ty.scalar == ctByte:
		scalar = &object.Byte{Value: *(*byte)(ptr)}
	default:
		scalar = object.Null
	}
	ffiReg.mu.Unlock()

	if ty.nested != 0 || ty.scalar == ctPtr {
		if newPtr == nil {
			return ffiOk(object.Null), nil
		}
		return ffiOk(ffiReg.registerExternalMem(newPtr)), nil
	}
	return ffiOk(scalar), nil
}

// nativeFFIWriteField 按布局偏移写标量字段；嵌套内联字段不支持整块写入。
func nativeFFIWriteField(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) < 4 {
		return ffiFail("ffi.writeField 需要 内存、布局、字段名、值 四个参数"), nil
	}
	memID, layout, err := memoryAndLayout(args[0], args[1])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	name, ok := args[2].(*object.String)
	if !ok {
		return ffiFail("字段名必须是字符串"), nil
	}
	value := unwrapNamed(args[3])

	ffiReg.mu.Lock()
	entry, exists := ffiReg.mems[memID]
	if !exists {
		ffiReg.mu.Unlock()
		return ffiFail("内存句柄无效或已释放"), nil
	}
	ptr, ty, err := fieldPointer(entry, layout, name.Value, ffiReg.layouts)
	if err != nil {
		ffiReg.mu.Unlock()
		return ffiFail(err.Error()), nil
	}
	if ty.nested != 0 {
		ffiReg.mu.Unlock()
		return ffiFail("嵌套结构体字段不能整块写入，请通过指针字段引用子实例"), nil
	}
	// 指针字段需要再查注册表（handleToPointer 会加锁），先解锁再写，避免自锁。
	if ty.scalar == ctPtr {
		ffiReg.mu.Unlock()
		p, err := handleToPointer(value)
		if err != nil {
			return ffiFail(err.Error()), nil
		}
		*(*unsafe.Pointer)(ptr) = p
		return ffiOk(object.Null), nil
	}
	if err := writeScalarField(ptr, ty.scalar, value); err != nil {
		ffiReg.mu.Unlock()
		return ffiFail(err.Error()), nil
	}
	ffiReg.mu.Unlock()
	return ffiOk(object.Null), nil
}

// writeScalarField 写入一个标量字段，复用既有类型校验规则。
func writeScalarField(ptr unsafe.Pointer, ty cType, value object.Object) error {
	switch ty {
	case ctInt:
		i, ok := value.(*object.Integer)
		if !ok {
			return fmt.Errorf("整数字段写入值实际为 %s", value.Kind())
		}
		*(*int64)(ptr) = i.Value
	case ctFloat:
		f, ok := value.(*object.Float)
		if !ok {
			if i, ok := value.(*object.Integer); ok {
				*(*float64)(ptr) = float64(i.Value)
				return nil
			}
			return fmt.Errorf("小数字段写入值实际为 %s", value.Kind())
		}
		*(*float64)(ptr) = f.Value
	case ctByte:
		switch v := value.(type) {
		case *object.Byte:
			*(*byte)(ptr) = v.Value
		case *object.Integer:
			if v.Value < 0 || v.Value > 255 {
				return fmt.Errorf("字节字段写入值超出范围：%d", v.Value)
			}
			*(*byte)(ptr) = byte(v.Value)
		default:
			return fmt.Errorf("字节字段写入值实际为 %s", value.Kind())
		}
	case ctPtr:
		p, err := handleToPointer(value)
		if err != nil {
			return err
		}
		*(*unsafe.Pointer)(ptr) = p
	default:
		return fmt.Errorf("void 不能作为字段类型")
	}
	return nil
}

// nativeFFIBindLayout 给外部裸指针套布局：声明容量并关联布局，仅对 len==0 的
// 外部指针生效一次；宿主自管的定长缓冲拒绝改绑。
func nativeFFIBindLayout(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) < 2 {
		return ffiFail("ffi.bindLayout 需要 内存、布局 两个参数"), nil
	}
	memID, layout, err := memoryAndLayout(args[0], args[1])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	layoutHandle, err := asHandle(args[1])
	if err != nil {
		return ffiFail(err.Error()), nil
	}
	ffiReg.mu.Lock()
	defer ffiReg.mu.Unlock()
	entry, ok := ffiReg.mems[memID]
	if !ok {
		return ffiFail("内存句柄无效或已释放"), nil
	}
	if entry.len != 0 {
		return ffiFail(fmt.Sprintf("该句柄已有确定大小（%d 字节），不能重复声明布局", entry.len)), nil
	}
	entry.len = layout.size
	entry.layout = layoutHandle.ID
	return ffiOk(object.Null), nil
}

func init() {
	RegisterNativeFunction("ffi.defineLayout", nativeFFIDefineLayout)
	RegisterNativeFunction("ffi.allocStruct", nativeFFIAllocStruct)
	RegisterNativeFunction("ffi.freeStruct", nativeFFIFreeStruct)
	RegisterNativeFunction("ffi.readField", nativeFFIReadField)
	RegisterNativeFunction("ffi.writeField", nativeFFIWriteField)
	RegisterNativeFunction("ffi.bindLayout", nativeFFIBindLayout)
}
