//go:build darwin

package gira

import (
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

func processRunning(pid int, identity string) bool {
	if pid <= 0 {
		return false
	}
	kinfo, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kinfo == nil || int(kinfo.Proc.P_pid) != pid {
		return false
	}
	if darwinProcessExited(kinfo.Proc.P_stat) {
		return false
	}
	if identity != "" {
		return darwinProcessIdentity(kinfo) == identity
	}
	return true
}

func darwinProcessExited(state int8) bool {
	return state <= 0 || state == 5
}

func darwinProcessIdentity(kinfo *unix.KinfoProc) string {
	return fmt.Sprintf("darwin:%d:%d", kinfo.Proc.P_starttime.Sec, kinfo.Proc.P_starttime.Usec)
}
