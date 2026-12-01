package parser

import (
	"testing"

	"fan/internal/ast"
)

func firstClass(t *testing.T, prog *ast.Program) *ast.ClassStmt {
	t.Helper()
	cls, ok := prog.Statements[0].(*ast.ClassStmt)
	if !ok {
		t.Fatalf("应为模型语句，实际 %T", prog.Statements[0])
	}
	return cls
}

func TestNativeClassLevelBinding(t *testing.T) {
	src := "定义 原生(\"user\") 模型 用户\n    属性 整数 年龄\n结束"
	prog := mustParse(t, src)
	cls := firstClass(t, prog)
	if cls.Native == nil {
		t.Fatalf("应有模型级原生声明")
	}
	if cls.Native.Spec != "user" {
		t.Fatalf("模型契约名错误：%s", cls.Native.Spec)
	}
	if len(cls.Fields) != 1 || cls.Fields[0].NativeAlias != nil {
		t.Fatalf("普通字段不应有别名：%+v", cls.Fields)
	}
}

func TestNativeFieldAliasAndDefaultName(t *testing.T) {
	src := "定义 原生(\"user\") 模型 用户\n" +
		"    原生(\"name\") 属性 字符串 姓名\n" +
		"    属性 整数 年龄\n结束"
	prog := mustParse(t, src)
	cls := firstClass(t, prog)
	if cls.Fields[0].Name != "姓名" || cls.Fields[0].NativeAlias == nil ||
		*cls.Fields[0].NativeAlias != "name" {
		t.Fatalf("字段别名解析错误：%+v", cls.Fields[0])
	}
	if cls.Fields[1].Name != "年龄" || cls.Fields[1].NativeAlias != nil {
		t.Fatalf("无别名字段应保持 nil：%+v", cls.Fields[1])
	}
}

func TestNativeClassWithVisibility(t *testing.T) {
	src := "定义 公开 原生(\"user\") 模型 用户\n    属性 整数 年龄\n结束"
	prog := mustParse(t, src)
	v, ok := prog.Statements[0].(*ast.VisibilityStmt)
	if !ok {
		t.Fatalf("应为可见性语句，实际 %T", prog.Statements[0])
	}
	if v.Visibility != ast.VisPublic {
		t.Fatalf("可见性错误：%v", v.Visibility)
	}
	cls, ok := v.Inner.(*ast.ClassStmt)
	if !ok {
		t.Fatalf("可见性内应为模型，实际 %T", v.Inner)
	}
	if cls.Native == nil || cls.Native.Spec != "user" {
		t.Fatalf("可见性模型的原生绑定丢失：%+v", cls.Native)
	}
}

func TestPlainClassHasNoNative(t *testing.T) {
	src := "定义 模型 坐标\n    属性 整数 横向\n结束"
	prog := mustParse(t, src)
	cls := firstClass(t, prog)
	if cls.Native != nil {
		t.Fatalf("普通模型不应有原生绑定")
	}
	if cls.Fields[0].NativeAlias != nil {
		t.Fatalf("普通字段不应有别名")
	}
}

func TestFieldNativeMustBeFollowedByProperty(t *testing.T) {
	src := "定义 原生(\"user\") 模型 用户\n    原生(\"name\") 整数 姓名\n结束"
	expectError(t, src)
}

func TestNativeClassStillRequiresStringLiteral(t *testing.T) {
	expectError(t, "定义 原生() 模型 用户\n    属性 整数 年龄\n结束")
}

func TestNativeDeclRejectsNonFunctionNonClass(t *testing.T) {
	expectError(t, "定义 原生(\"打印\") 变量 甲 = 1")
}

func TestNativeFunctionBindingUnchanged(t *testing.T) {
	src := "定义 原生(\"打印\") 函数 输出(任意... 内容)\n    返回 空\n结束"
	prog := mustParse(t, src)
	fn := prog.Statements[0].(*ast.VarDecl).Value.(*ast.FunctionLiteral)
	if fn.Native == nil || fn.Native.Spec != "打印" {
		t.Fatalf("函数原生绑定回归失败：%+v", fn.Native)
	}
}

func TestNativeStillRejectedOnMethod(t *testing.T) {
	expectError(t, "定义 矩形 的 方法 原生(\"绘制\") 画()\n    返回 空\n结束")
}
