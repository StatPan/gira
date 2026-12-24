//go:build !linux && !darwin && !windows

package gira

import "syscall"

func captureProcessIdentity(int) string {
	return ""
}

func processRunning(pid int, _ string) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
