//go:build !linux && !darwin && !windows

package gira

import (
	"errors"
	"syscall"
)

func captureProcessIdentity(int) string {
	return ""
}

func probeProcess(pid int, _ string) processProbeState {
	if pid <= 0 {
		return processProbeExited
	}
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil || err == syscall.EPERM:
		return processProbeRunning
	case errors.Is(err, syscall.ESRCH):
		return processProbeExited
	default:
		return processProbeIndeterminate
	}
}
