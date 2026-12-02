package evaluator

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/parser"
)

func setupMathModule(t *testing.T) *Environment {
	t.Helper()
	// 数学模块的中位数复用 集合/数组 的排序，数组又依赖 文本/字符串，
	// 故按传递依赖把整条模块链一起装入临时 SDK。
	return setupSDKModuleEnv(t,
		"基础/系统.凡",
		"文本/字符串.凡",
		"集合/数组.凡",
		"数学/数学.凡",
	)
}

func evalMathModule(t *testing.T, src string) object.Object {
	t.Helper()
	env := setupMathModule(t)
	progAST, errs := parser.ParseProgram(`导入 "数学/数学" 作为 数学模块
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

func TestMathModuleBasics(t *testing.T) {
	src := `数学模块.限制范围(数学模块.绝对值(-5), 0, 3)`
	if got := evalMathModule(t, src).Inspect(); got != "3" {
		t.Fatalf("结果为 %s，期望 3", got)
	}
}

func TestMathModulePowers(t *testing.T) {
	src := `数学模块.幂(数学模块.平方根(4), 2)`
	if got := evalMathModule(t, src).Inspect(); got != "4" {
		t.Fatalf("结果为 %s，期望 4", got)
	}
}
