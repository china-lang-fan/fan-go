//go:build windows

package evaluator

import "syscall"

// dlOpen 在 Windows 经 LoadLibrary 加载动态库（DLL），返回不透明句柄。
// Windows 没有 dlopen 的 mode 参数，加载策略由系统默认处理。
func dlOpen(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)
	return uintptr(handle), err
}

// dlSym 在已加载的 DLL 中按名查找导出函数地址，等价于 POSIX 的 dlsym。
func dlSym(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}
