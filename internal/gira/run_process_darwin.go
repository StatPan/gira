//go:build darwin

package gira

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func captureProcessIdentity(pid int) string {
	if pid <= 0 {
		return ""
	}
	kinfo, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kinfo == nil || int(kinfo.Proc.P_pid) != pid {
		return ""
	}
	return darwinProcessIdentity(kinfo)
}

func probeProcess(pid int, identity string) processProbeState {
	if pid <= 0 {
		return processProbeExited
	}
	kinfo, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		// x/sys returns EIO when kern.proc.pid yields a zero-length result for
		// a reaped or missing process.
		if errors.Is(err, unix.ESRCH) || errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EIO) {
			return processProbeExited
		}
		return processProbeIndeterminate
	}
	if kinfo == nil {
		return processProbeIndeterminate
	}
	if int(kinfo.Proc.P_pid) != pid {
		return processProbeMismatch
	}
	if darwinProcessExited(kinfo.Proc.P_stat) {
		return processProbeExited
	}
	if identity != "" {
		if darwinProcessIdentity(kinfo) == identity {
			return processProbeRunning
		}
		return processProbeMismatch
	}
	return processProbeRunning
}

func darwinProcessExited(state int8) bool {
	return state <= 0 || state == 5
}

func darwinProcessIdentity(kinfo *unix.KinfoProc) string {
	return fmt.Sprintf("darwin:%d:%d", kinfo.Proc.P_starttime.Sec, kinfo.Proc.P_starttime.Usec)
}
