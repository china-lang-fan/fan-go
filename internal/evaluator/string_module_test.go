package evaluator

import (
	"testing"

	"fan/internal/ast"
	"fan/internal/object"
	"fan/internal/parser"
)

func setupStringModule(t *testing.T) *Environment {
	t.Helper()
	return setupSDKModuleEnv(t, "基础/系统.凡", "文本/字符串.凡")
}

func evalStringModule(t *testing.T, src string) object.Object {
	t.Helper()
	env := setupStringModule(t)
	progAST, errs := parser.ParseProgram(`导入 "文本/字符串" 作为 文本模块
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

func TestStringModuleSplitAndJoin(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`文本模块.拆分文本("a,b,c")按(",")成数组()`, "[a, b, c]"},
		{`文本模块.拆分文本("abc")按("")成数组()`, "[a, b, c]"},
		{`文本模块.连接列表(["a", "b", "c"])用("-")成文本()`, "a-b-c"},
	}
	for _, tc := range cases {
		if got := evalStringModule(t, tc.src).Inspect(); got != tc.want {
			t.Fatalf("%s => %s，期望 %s", tc.src, got, tc.want)
		}
	}
}

func TestStringModuleSearch(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`文本模块.是否包含("abc", "b")`, "真"},
		{`文本模块.是否包含("abc", "d")`, "假"},
		{`文本模块.是否开头是("abc", "a")`, "真"},
		{`文本模块.是否结尾是("abc", "c")`, "真"},
		{`文本模块.在("abc")中查找("b")`, "1"},
		{`文本模块.在("abc")中查找("d")`, "-1"},
		{`文本模块.截取("abc", 1, 2)`, "b"},
		{`文本模块.截取("abc", 1)`, "bc"},
	}
	for _, tc := range cases {
		if got := evalStringModule(t, tc.src).Inspect(); got != tc.want {
			t.Fatalf("%s => %s，期望 %s", tc.src, got, tc.want)
		}
	}
}

func TestStringModuleTransform(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`文本模块.替换文本("abc")里的("b")替换成("x")`, "axc"},
		{`"  abc  ".修剪()`, "abc"},
		{`"AbC".转小写()`, "abc"},
		{`"AbC".转大写()`, "ABC"},
	}
	for _, tc := range cases {
		if got := evalStringModule(t, tc.src).Inspect(); got != tc.want {
			t.Fatalf("%s => %s，期望 %s", tc.src, got, tc.want)
		}
	}
}
