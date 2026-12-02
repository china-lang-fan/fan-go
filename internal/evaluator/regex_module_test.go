package evaluator

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/parser"
)

func setupRegexModule(t *testing.T) *Environment {
	t.Helper()
	return setupSDKModuleEnv(t, "基础/系统.凡", "文本/正则.凡")
}

func evalRegexModule(t *testing.T, src string) object.Object {
	t.Helper()
	env := setupRegexModule(t)
	progAST, errs := parser.ParseProgram(`导入 "文本/正则" 作为 正则模块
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

func TestRegexModuleMatch(t *testing.T) {
	src := `变量 值, 错误值 = 正则模块.匹配("\\d+", "a12")
值`
	if got := evalRegexModule(t, src).Inspect(); got != "真" {
		t.Fatalf("结果为 %s，期望 真", got)
	}
}

func TestRegexModuleReplace(t *testing.T) {
	src := `变量 值, 错误值 = 正则模块.全部替换("(\\w+)", "a b", "[$1]")
值`
	if got := evalRegexModule(t, src).Inspect(); got != "[a] [b]" {
		t.Fatalf("结果为 %s，期望 [a] [b]", got)
	}
}
