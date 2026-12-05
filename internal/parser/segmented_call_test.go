package parser

import (
	"testing"

	"fan/internal/ast"
)

// 函数体内的显式分段调用此前因 parsePostfix 未续接分段尾而解析失败，
// 这里锁定修复后应构造出 ImplicitReceiverCallExpr 链（与 Rust parse_segmented_tail 对称）。
func TestSegmentedCallInsideFunctionBody(t *testing.T) {
	src := "函数 包装(字符串 文本，字符串 子串) -> 整数\n" +
		"    返回 在(文本)中查找(子串)\n" +
		"结束"
	prog := mustParse(t, src)
	decl := prog.Statements[0].(*ast.VarDecl)
	body := decl.Value.(*ast.FunctionLiteral).Body
	ret := body.Statements[0].(*ast.ReturnStmt)
	call, ok := ret.Values[0].(*ast.ImplicitReceiverCallExpr)
	if !ok {
		t.Fatalf("应解析为分段隐式接收调用，实际 %T", ret.Values[0])
	}
	if call.Name != "中查找" || len(call.Args) != 1 {
		t.Fatalf("末段解析错误：name=%s args=%d", call.Name, len(call.Args))
	}
	root, ok := call.Receiver.(*ast.CallExpr)
	if !ok {
		t.Fatalf("根段应为普通调用，实际 %T", call.Receiver)
	}
	ident, ok := root.Callee.(*ast.Identifier)
	if !ok || ident.Name != "在" {
		t.Fatalf("根段名错误：%+v", root.Callee)
	}
}

// 空末段分段调用（如 拆分文本(…)按(…)成数组()）在函数体内应能解析。
func TestSegmentedCallEmptyLastSegmentInsideBody(t *testing.T) {
	src := "函数 包装(字符串 文本，字符串 分隔符) -> 数组\n" +
		"    返回 拆分文本(文本)按(分隔符)成数组()\n" +
		"结束"
	prog := mustParse(t, src)
	decl := prog.Statements[0].(*ast.VarDecl)
	body := decl.Value.(*ast.FunctionLiteral).Body
	ret := body.Statements[0].(*ast.ReturnStmt)
	// 最外层是空参末段
	last, ok := ret.Values[0].(*ast.ImplicitReceiverCallExpr)
	if !ok {
		t.Fatalf("末段应为分段调用，实际 %T", ret.Values[0])
	}
	if last.Name != "成数组" || len(last.Args) != 0 {
		t.Fatalf("空末段解析错误：name=%s args=%d", last.Name, len(last.Args))
	}
}

// 三段式分段调用（两个连接词）在函数体内应解析为三层嵌套链。
func TestThreeSegmentCallInsideBody(t *testing.T) {
	src := "函数 包装(字符串 文本，字符串 旧串，字符串 新串) -> 字符串\n" +
		"    返回 替换文本(文本)里的(旧串)替换成(新串)\n" +
		"结束"
	prog := mustParse(t, src)
	decl := prog.Statements[0].(*ast.VarDecl)
	body := decl.Value.(*ast.FunctionLiteral).Body
	ret := body.Statements[0].(*ast.ReturnStmt)

	outer, ok := ret.Values[0].(*ast.ImplicitReceiverCallExpr)
	if !ok || outer.Name != "替换成" {
		t.Fatalf("第三段解析错误：%+v", ret.Values[0])
	}
	middle, ok := outer.Receiver.(*ast.ImplicitReceiverCallExpr)
	if !ok || middle.Name != "里的" {
		t.Fatalf("第二段解析错误：%+v", outer.Receiver)
	}
	root, ok := middle.Receiver.(*ast.CallExpr)
	if !ok {
		t.Fatalf("根段应为普通调用，实际 %T", middle.Receiver)
	}
	ident, ok := root.Callee.(*ast.Identifier)
	if !ok || ident.Name != "替换文本" {
		t.Fatalf("根段名错误：%+v", root.Callee)
	}
}

// 模块限定的分段调用（模块.根(…)连接段(…)末段()）此前在 parseMember 处断成两条语句，
// 导致求值期报「模块没有公开成员」。这里锁定修复后应解析为单一语句、根段为模块成员调用。
func TestModuleQualifiedSegmentedCall(t *testing.T) {
	src := `变量 a = 字符串模块.拆分文本("a b")按(" ")成数组()`
	prog := mustParse(t, src)
	if len(prog.Statements) != 1 {
		t.Fatalf("应只解析为一条语句，实际 %d 条", len(prog.Statements))
	}
	decl, ok := prog.Statements[0].(*ast.VarDecl)
	if !ok {
		t.Fatalf("应为变量声明，实际 %T", prog.Statements[0])
	}
	// 末段是空参分段调用
	last, ok := decl.Value.(*ast.ImplicitReceiverCallExpr)
	if !ok {
		t.Fatalf("末段应为分段调用，实际 %T", decl.Value)
	}
	if last.Name != "成数组" {
		t.Fatalf("末段名错误：%s", last.Name)
	}
	middle, ok := last.Receiver.(*ast.ImplicitReceiverCallExpr)
	if !ok || middle.Name != "按" {
		t.Fatalf("第二段解析错误：%+v", last.Receiver)
	}
	root, ok := middle.Receiver.(*ast.CallExpr)
	if !ok {
		t.Fatalf("根段应为普通调用，实际 %T", middle.Receiver)
	}
	member, ok := root.Callee.(*ast.MemberExpr)
	if !ok || member.Name != "拆分文本" {
		t.Fatalf("根段应为模块成员 拆分文本，实际 %+v", root.Callee)
	}
}

// 模块限定 + MEMBER 连接词（的）的分段调用，确认原有路径不回归。
func TestModuleQualifiedMemberConnectorSegmentedCall(t *testing.T) {
	src := `变量 a = 工具.求([3, 9, 2])的最大值()`
	prog := mustParse(t, src)
	if len(prog.Statements) != 1 {
		t.Fatalf("应只解析为一条语句，实际 %d 条", len(prog.Statements))
	}
	decl := prog.Statements[0].(*ast.VarDecl)
	last, ok := decl.Value.(*ast.ImplicitReceiverCallExpr)
	if !ok || last.Name != "最大值" || last.Connector != "的" {
		t.Fatalf("末段应为 连接词 的 + 最大值 分段调用，实际 %+v", decl.Value)
	}
	root, ok := last.Receiver.(*ast.CallExpr)
	if !ok {
		t.Fatalf("根段应为普通成员调用，实际 %T", last.Receiver)
	}
	member, ok := root.Callee.(*ast.MemberExpr)
	if !ok || member.Name != "求" {
		t.Fatalf("根段应为模块成员 求，实际 %+v", root.Callee)
	}
}
