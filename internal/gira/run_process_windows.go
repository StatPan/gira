//go:build windows

package gira

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func captureProcessIdentity(pid int) string {
	if pid <= 0 {
		return ""
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)
	return windowsProcessIdentity(handle)
}

func processRunning(pid int, identity string) bool {
	if pid <= 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	event, err := windows.WaitForSingleObject(handle, 0)
	if err != nil || event != uint32(windows.WAIT_TIMEOUT) {
		return false
	}
	if identity != "" {
		current := windowsProcessIdentity(handle)
		return current != "" && current == identity
	}
	return true
}

func windowsProcessIdentity(handle windows.Handle) string {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return ""
	}
	return fmt.Sprintf("windows:%d", uint64(creation.HighDateTime)<<32|uint64(creation.LowDateTime))
}
