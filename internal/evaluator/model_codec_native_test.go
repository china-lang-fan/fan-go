package evaluator

import (
	"testing"

	"fan/internal/object"
)

// 凡侧模型实例直接传入探针原生，宿主 reflect 解码再编码回实例；
// 与 fan-rust 端 codec.echoUser 探针跑同一份凡侧声明。
func TestProbeEchoUserEndToEnd(t *testing.T) {
	src := `定义 原生("codec.echoUser") 函数 回声用户(任意 入参)
    返回 空
结束
定义 原生("codec.user") 模型 用户
    原生("name") 属性 字符串 姓名
    属性 整数 年龄
结束
变量 某人 = 用户{姓名: "凡", 年龄: 3}
变量 回来的 = 回声用户(某人)
[回来的.姓名, 回来的.年龄]`
	res, err := runSource(t, src)
	if err != nil {
		t.Fatalf("运行错误：%v", err)
	}
	arr, ok := res.(*object.Array)
	if !ok {
		t.Fatalf("应返回数组，实际 %T", res)
	}
	if arr.Elements[0].(*object.String).Value != "凡" {
		t.Fatalf("姓名往返错误：%v", arr.Elements[0].Inspect())
	}
	if arr.Elements[1].(*object.Integer).Value != 3 {
		t.Fatalf("年龄往返错误：%v", arr.Elements[1].Inspect())
	}
}

func TestProbeEchoListEndToEnd(t *testing.T) {
	src := `定义 原生("codec.echoList") 函数 回声组(任意 入参)
    返回 空
结束
定义 原生("codec.team") 模型 团队
    原生("name") 属性 字符串 名称
    原生("成员") 属性 成员
结束
变量 组 = 团队{名称: "甲", 成员: [1, 2, 3]}
回声组(组).成员`
	res, err := runSource(t, src)
	if err != nil {
		t.Fatalf("运行错误：%v", err)
	}
	arr, ok := res.(*object.Array)
	if !ok {
		t.Fatalf("应返回数组，实际 %T", res)
	}
	if len(arr.Elements) != 3 || arr.Elements[2].(*object.Integer).Value != 3 {
		t.Fatalf("集合往返错误：%s", res.Inspect())
	}
}
