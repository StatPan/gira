//go:build windows

package gira

import (
	"errors"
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

func probeProcess(pid int, identity string) processProbeState {
	if pid <= 0 {
		return processProbeExited
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return processProbeExited
		}
		return processProbeIndeterminate
	}
	defer windows.CloseHandle(handle)
	event, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		return processProbeIndeterminate
	}
	switch event {
	case uint32(windows.WAIT_OBJECT_0):
		return processProbeExited
	case uint32(windows.WAIT_TIMEOUT):
	default:
		return processProbeIndeterminate
	}
	if identity != "" {
		current := windowsProcessIdentity(handle)
		if current == "" {
			return processProbeIndeterminate
		}
		if current == identity {
			return processProbeRunning
		}
		return processProbeMismatch
	}
	return processProbeRunning
}

func windowsProcessIdentity(handle windows.Handle) string {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return ""
	}
	return fmt.Sprintf("windows:%d", uint64(creation.HighDateTime)<<32|uint64(creation.LowDateTime))
}
