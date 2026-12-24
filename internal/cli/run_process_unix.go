//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

func configureRunProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func trackRunProcessTree(*exec.Cmd) {}

func releaseRunProcessTree(*exec.Cmd) {}

func killRunProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
