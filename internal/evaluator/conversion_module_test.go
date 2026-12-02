package evaluator

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/parser"
)

func setupConversionModule(t *testing.T) *Environment {
	t.Helper()
	return setupSDKModuleEnv(t, "基础/系统.凡", "编解码/编解码.凡")
}

func evalConversionModule(t *testing.T, src string) object.Object {
	t.Helper()
	env := setupConversionModule(t)
	progAST, errs := parser.ParseProgram(`导入 "编解码/编解码" 作为 转换模块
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

func TestConversionModuleBasic(t *testing.T) {
	src := `转换模块.转字符串(转换模块.转小数("3.5"))`
	if got := evalConversionModule(t, src).Inspect(); got != "3.5" {
		t.Fatalf("结果为 %s，期望 3.5", got)
	}
}

func TestConversionModuleParseError(t *testing.T) {
	src := `变量 值, 错误值 = 转换模块.解析整数("bad")
错误值 != 空`
	if got := evalConversionModule(t, src).Inspect(); got != "真" {
		t.Fatalf("结果为 %s，期望 真", got)
	}
}
