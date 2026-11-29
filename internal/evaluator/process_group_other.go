//go:build !unix

package evaluator

import "os/exec"

// 非 Unix 平台暂无独立进程组配置：超时由 exec.CommandContext 杀死进程本身。
func configureProcessGroup(_ *exec.Cmd) {}
