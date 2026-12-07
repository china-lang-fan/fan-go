//go:build !windows

package evaluator

import "github.com/ebitengine/purego"

// dlOpen 在 POSIX 平台经 dlopen 加载动态库，返回不透明句柄（uintptr）。
// RTLD_NOW|RTLD_GLOBAL 与原内建实现保持一致。
func dlOpen(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

// dlSym 在已加载的动态库中按名查找符号地址。
func dlSym(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}
