//go:build linux

package gira

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const linuxBootIDPath = "/proc/sys/kernel/random/boot_id"

func captureProcessIdentity(pid int) string {
	if pid <= 0 {
		return ""
	}
	_, start, err := readLinuxProcessStat(pid)
	if err != nil {
		return ""
	}
	boot, err := os.ReadFile(linuxBootIDPath)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("linux:%s:%s", strings.TrimSpace(string(boot)), start)
}

func probeProcess(pid int, identity string) processProbeState {
	if pid <= 0 {
		return processProbeExited
	}
	state, start, err := readLinuxProcessStat(pid)
	if err == nil {
		if linuxProcessExited(state) {
			return processProbeExited
		}
		if identity != "" {
			boot, bootErr := os.ReadFile(linuxBootIDPath)
			if bootErr != nil {
				return linuxKillProbe(pid)
			}
			current := fmt.Sprintf("linux:%s:%s", strings.TrimSpace(string(boot)), start)
			if current == identity {
				return processProbeRunning
			}
			return processProbeMismatch
		}
		return linuxKillProbe(pid)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, selfErr := os.Stat("/proc/self/stat"); selfErr == nil {
			return processProbeExited
		}
	}
	return linuxKillProbe(pid)
}

func linuxKillProbe(pid int) processProbeState {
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

func linuxProcessExited(state string) bool {
	return state == "Z" || state == "X" || state == "x"
}

func readLinuxProcessStat(pid int) (string, string, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", "", err
	}
	text := string(data)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+1 >= len(text) {
		return "", "", fmt.Errorf("malformed proc stat for pid %d", pid)
	}
	fields := strings.Fields(text[end+1:])
	if len(fields) < 20 {
		return "", "", fmt.Errorf("short proc stat for pid %d", pid)
	}
	state := fields[0]
	start := fields[19]
	if _, err := strconv.ParseUint(start, 10, 64); err != nil {
		return "", "", fmt.Errorf("invalid proc start time for pid %d: %w", pid, err)
	}
	return state, start, nil
}
