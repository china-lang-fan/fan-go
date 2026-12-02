package evaluator

import (
	"os"
	"path/filepath"
	"testing"

	"fan/internal/sdkpath"
)

// sdkRootDir 定位共享标准库 fan-sdk 的根目录（其下按主题目录组织模块与 测试/）。
// 解析逻辑统一收敛到 internal/sdkpath：先认 FAN_SDK，再逐级向上找。
func sdkRootDir(t *testing.T) string {
	t.Helper()
	root, err := sdkpath.Root()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// setupSDKModuleEnv 把指定标准库模块（相对 SDK 根的主题目录路径，
// 如 "基础/系统.凡"、"数学/数学.凡"）连同其目录结构复制到临时目录，
// 并以该临时目录为脚本基目录构造环境。模块以根相对路径互导，
// Loader 的搜索目录兜底解析。
func setupSDKModuleEnv(t *testing.T, moduleFiles ...string) *Environment {
	t.Helper()
	sdkRoot := sdkRootDir(t)
	dir := t.TempDir()
	for _, rel := range moduleFiles {
		src := filepath.Join(sdkRoot, filepath.FromSlash(rel))
		data, err := os.ReadFile(src)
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
	env := NewEnvironment()
	env.BaseDir = dir
	// 用 SetLoader 而非直接赋值，使 Loader 与主环境共享 primitive/mixfix 注册表，
	// 否则模块内注册的分段函数会落到 Loader 私有表，主环境查不到。
	env.SetLoader(NewLoader(dir))
	return env
}
