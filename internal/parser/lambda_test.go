package parser

import (
	"testing"

	"fan/internal/ast"
)

// 档位1：带类型参数 `(整数 x) => 表达式`。
func TestLambdaTypedParams(t *testing.T) {
	prog := mustParse(t, "变量 f = (整数 x) => x * 2")
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if len(fn.Params) != 1 {
		t.Fatalf("应有 1 个参数，实际 %d", len(fn.Params))
	}
	if fn.Params[0].Name != "x" || fn.Params[0].Type != ast.TypeInt {
		t.Fatalf("参数解析错误：%+v", fn.Params[0])
	}
	ret, ok := fn.Body.Statements[0].(*ast.ReturnStmt)
	if !ok || len(ret.Values) != 1 {
		t.Fatalf("函数体应为单条 返回，实际 %T", fn.Body.Statements[0])
	}
}

// 档位2：裸标识符参数按任意（动态类型）处理。
func TestLambdaBareParams(t *testing.T) {
	prog := mustParse(t, "变量 f = (x, y) => x + y")
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if len(fn.Params) != 2 {
		t.Fatalf("应有 2 个参数，实际 %d", len(fn.Params))
	}
	for i, p := range fn.Params {
		if p.Type != ast.TypeAny {
			t.Fatalf("第 %d 个裸参数应为 TypeAny，实际 %q", i, p.Type)
		}
	}
	if fn.Params[0].Name != "x" || fn.Params[1].Name != "y" {
		t.Fatalf("参数名解析错误：%+v", fn.Params)
	}
}

// 档位3：单参数省略括号 `x => 表达式`。
func TestLambdaSingleParamNoParen(t *testing.T) {
	prog := mustParse(t, "变量 f = x => x + 1")
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if len(fn.Params) != 1 || fn.Params[0].Name != "x" || fn.Params[0].Type != ast.TypeAny {
		t.Fatalf("单参数解析错误：%+v", fn.Params)
	}
}

// 无参 lambda。
func TestLambdaNoParams(t *testing.T) {
	prog := mustParse(t, "变量 f = () => 42")
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if len(fn.Params) != 0 {
		t.Fatalf("应无参数，实际 %d", len(fn.Params))
	}
}

// 同一参数表内混用带类型与裸参。
func TestLambdaMixedParams(t *testing.T) {
	prog := mustParse(t, "变量 f = (整数 a, b) => a + b")
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if fn.Params[0].Type != ast.TypeInt || fn.Params[1].Type != ast.TypeAny {
		t.Fatalf("混合参数解析错误：%+v", fn.Params)
	}
}

// 普通括号表达式不得被误判为 lambda。
func TestParenExpressionNotLambda(t *testing.T) {
	prog := mustParse(t, "变量 x = (1 + 2) * 4")
	decl := prog.Statements[0].(*ast.VarDecl)
	if _, ok := decl.Value.(*ast.BinaryExpr); !ok {
		t.Fatalf("应为二元表达式，实际 %T", decl.Value)
	}
}

// lambda 可立即调用。
func TestLambdaImmediateCall(t *testing.T) {
	prog := mustParse(t, "变量 y = ((整数 x) => x * x)(9)")
	decl := prog.Statements[0].(*ast.VarDecl)
	if _, ok := decl.Value.(*ast.CallExpr); !ok {
		t.Fatalf("应为调用表达式，实际 %T", decl.Value)
	}
}

// 畸形参数表应报错。
func TestLambdaMalformedParams(t *testing.T) {
	expectError(t, "变量 f = (整数 | 小数 x) => x")
}

// 胖箭头后缺少表达式应报错。
func TestLambdaMissingBody(t *testing.T) {
	expectError(t, "变量 f = (整数 x) =>")
}
