package evaluator

import (
	"strings"
	"testing"
	"time"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/parser"
)

func setupProcessModule(t *testing.T) *Environment {
	t.Helper()
	return setupSDKModuleEnv(t, "基础/系统.凡", "编解码/编解码.凡", "输入输出/进程.凡")
}

func evalProcessModule(t *testing.T, src string) object.Object {
	t.Helper()
	env := setupProcessModule(t)
	progAST, errs := parser.ParseProgram(`导入 "输入输出/进程" 作为 进程模块
` + src)
	if len(errs) > 0 {
		t.Fatalf("解析失败：%v", errs)
	}
	var prog *ast.Program = progAST
	res, err := Eval(prog, env)
	if err != nil {
		t.Fatalf("运行错误：%v", err)
	}
	return res
}

func TestProcessModulePID(t *testing.T) {
	if got := evalProcessModule(t, `进程模块.进程号()`).Inspect(); got == "0" {
		t.Fatalf("进程号不应为 0")
	}
}

func TestProcessModuleExecute(t *testing.T) {
	src := `变量 结果, 错误值 = 进程模块.运行("go", ["version"])
如果 错误值 != 空 那么
    错误值
否则
    结果["success"]
结束`
	if got := evalProcessModule(t, src).Inspect(); got != "真" {
		t.Fatalf("结果为 %s，期望 真", got)
	}
}

func TestProcessModuleTimeout(t *testing.T) {
	// 睡 30 秒的命令配 200ms 超时：应快速返回超时错误，而非无限挂起。
	src := `变量 结果, 错误值 = 进程模块.运行("sleep", ["30"], {"timeout": 200})
如果 错误值 != 空 那么
    错误值
否则
    结果["success"]
结束`
	start := time.Now()
	got := evalProcessModule(t, src).Inspect()
	elapsed := time.Since(start)
	if !strings.Contains(got, "超时") {
		t.Fatalf("期望超时错误，实际 %s", got)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("超时未及时生效，耗时 %v", elapsed)
	}
}

func TestProcessModuleNoTimeoutFastCommand(t *testing.T) {
	// 快速命令配较大超时应正常成功、不触发错误。
	src := `变量 结果, 错误值 = 进程模块.运行("echo", ["好"], {"timeout": 5000})
如果 错误值 != 空 那么
    错误值
否则
    结果["success"]
结束`
	if got := evalProcessModule(t, src).Inspect(); got != "真" {
		t.Fatalf("结果为 %s，期望 真", got)
	}
}
