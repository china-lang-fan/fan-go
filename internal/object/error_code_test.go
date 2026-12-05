package object

import "testing"

// 锁定错误码取值，防止无意改名破坏公开契约；须与 Rust 端 fan_object::error_code 逐字一致。
func TestErrorCodeConstants(t *testing.T) {
	cases := map[string]string{
		ChannelClosed:      "CHANNEL_CLOSED",
		ChannelDoubleClose: "CHANNEL_DOUBLE_CLOSE",
		Deadlock:           "DEADLOCK",
		EngineUnsupported:  "ENGINE_UNSUPPORTED",
		InvalidArgument:    "INVALID_ARGUMENT",
		TypeMismatch:       "TYPE_MISMATCH",
	}
	seen := map[string]bool{}
	for got, want := range cases {
		if got != want {
			t.Errorf("错误码取值不符：got %q want %q", got, want)
		}
		if seen[got] {
			t.Errorf("错误码重复：%q", got)
		}
		seen[got] = true
	}
}
