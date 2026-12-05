package object

// 稳定错误码契约（单一事实源）。
//
// 错误码是宿主契约而非面向人的文案：用于凡语程序化分支、测试断言与跨引擎对齐，
// 因此一律采用英文大写、下划线分隔，并集中登记在此处。中文只保留在错误对象的
// Message 里。本文件常量 MUST 与 Rust 端 fan_object::error_code 逐字一致。
//
// 约定：
//   - 错误码一经发布只追加、不重排、不改写既有取值（与字节码操作码同策略）。
//   - 错误码挂在一等错误值 Error.Code 上，凡语经 .错误码/.码 读取；空串表示无码。
//   - 能否被 稍后/恢复 接管由宿主错误上的可恢复标记单独决定，与是否带码正交。
const (
	// ChannelClosed 向已关闭的管道发送数据。可恢复。
	ChannelClosed = "CHANNEL_CLOSED"
	// ChannelDoubleClose 对同一管道重复关闭。可恢复。
	ChannelDoubleClose = "CHANNEL_DOUBLE_CLOSE"
	// Deadlock 无就绪协程但仍有协程等待，调度器判定的死锁。可恢复。
	Deadlock = "DEADLOCK"
	// EngineUnsupported 当前执行引擎不支持该特性（如 Go 宿主遇到协程）。可恢复，测试运行器据此跳过。
	EngineUnsupported = "ENGINE_UNSUPPORTED"
	// InvalidArgument 内建参数个数或取值非法。本期仅登记常量，默认仍按致命错误处理。
	InvalidArgument = "INVALID_ARGUMENT"
	// TypeMismatch 内建参数类型不符。本期仅登记常量，默认仍按致命错误处理。
	TypeMismatch = "TYPE_MISMATCH"
)
