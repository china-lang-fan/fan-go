package evaluator

// 原生模型编解码探针内建：供三端（Rust tree/VM、Go）共享 SDK 测试对拍。
//
// 凡侧声明带 `原生` 契约的模型，直接把实例传入本内建；Go 宿主侧用 reflect 把
// 实例解码为结构体、再编码回实例返回，验证「实例直传边界 + 名称契约编解码」整条链路。
// 结构体 tag 必须与 fan-rust/crates/fan-native/src/core/model_codec.rs 的契约键一致。

import (
	"fan/internal/object"
)

// echoUser 对应凡侧 `原生("codec.user") 模型 用户`。
type echoUser struct {
	Name string `fan:"name"`
	// 凡侧字段 `年龄` 无别名，契约键即「年龄」。
	Age int64 `fan:"年龄"`
}

// echoTeam 对应凡侧 `原生("codec.team") 模型 团队`，含集合字段。
type echoTeam struct {
	Name    string  `fan:"name"`
	Members []int64 `fan:"成员"`
}

func nativeCodecEchoUser(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) < 1 {
		return nil, object.NewError("codec.echoUser 需要 1 个参数")
	}
	inst, err := asInstance(args[0])
	if err != nil {
		return nil, object.NewError("codec.echoUser：" + err.Error())
	}
	var user echoUser
	if err := DecodeFromInstance(args[0], "codec.user", &user); err != nil {
		return nil, object.NewError(err.Error())
	}
	out, err := EncodeToInstance(user, inst.Class)
	if err != nil {
		return nil, object.NewError(err.Error())
	}
	return []object.Object{out}, nil
}

func nativeCodecEchoList(_ *Runtime, args []object.Object) ([]object.Object, error) {
	if len(args) < 1 {
		return nil, object.NewError("codec.echoList 需要 1 个参数")
	}
	inst, err := asInstance(args[0])
	if err != nil {
		return nil, object.NewError("codec.echoList：" + err.Error())
	}
	var team echoTeam
	if err := DecodeFromInstance(args[0], "codec.team", &team); err != nil {
		return nil, object.NewError(err.Error())
	}
	out, err := EncodeToInstance(team, inst.Class)
	if err != nil {
		return nil, object.NewError(err.Error())
	}
	return []object.Object{out}, nil
}

func init() {
	RegisterNativeFunction("codec.echoUser", nativeCodecEchoUser)
	RegisterNativeFunction("codec.echoList", nativeCodecEchoList)
}
