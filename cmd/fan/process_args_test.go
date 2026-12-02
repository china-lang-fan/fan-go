package main

import (
	"os"
	"path/filepath"
	"testing"

	"fan/internal/sdkpath"
)

func TestRunPassesScriptArgs(t *testing.T) {
	dir := t.TempDir()
	modules := []string{
		"基础/系统.凡",
		"编解码/编解码.凡",
		"输入输出/进程.凡",
	}
	for _, rel := range modules {
		srcPath, err := sdkpath.ModuleFile(rel)
		if err != nil {
			t.Fatalf("定位 %s 失败：%v", rel, err)
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("读取 %s 失败：%v", rel, err)
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			t.Fatalf("创建模块目录失败：%v", err)
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatalf("写入 %s 失败：%v", rel, err)
		}
	}
	path := filepath.Join(dir, "参数.凡")
	source := `导入 "输入输出/进程" 作为 进程模块

变量 参数列表 = 进程模块.参数()
变量 首参 = 参数列表[0]
变量 脚本路径 = 进程模块.脚本()
首参
`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatalf("写入脚本失败：%v", err)
	}
	if err := run([]string{"run", path, "参数值"}); err != nil {
		t.Fatalf("运行脚本失败：%v", err)
	}
}
