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
		if errors.Is(err, unix.ESRCH) || errors.Is(err, unix.ENOENT) {
			return processProbeExited
		}
		// x/sys also reports EIO for a zero-length kern.proc.pid result, but
		// that error is ambiguous. Confirm absence separately with kill(2).
		if errors.Is(err, unix.EIO) {
			if killErr := unix.Kill(pid, 0); errors.Is(killErr, unix.ESRCH) {
				return processProbeExited
			}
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
