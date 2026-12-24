//go:build windows

package cli

import "os/exec"

func configureRunProcess(cmd *exec.Cmd) {}

func killRunProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
