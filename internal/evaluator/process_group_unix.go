//go:build unix

package evaluator

import (
	"os/exec"
	"syscall"
)

// configureProcessGroup 让子进程成为新进程组组长，配合 context 超时时
// Go 运行时发送的整组 SIGKILL，连带清理子孙进程，避免只杀外壳留下孤儿进程。
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
