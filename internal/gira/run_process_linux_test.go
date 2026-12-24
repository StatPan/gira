//go:build linux

package gira

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestLinuxProcessIdentityDetectsReuse(t *testing.T) {
	pid := os.Getpid()
	identity := captureProcessIdentity(pid)
	if identity == "" {
		t.Fatal("captureProcessIdentity returned empty for current process")
	}
	if !processRunning(pid, identity) {
		t.Fatalf("current process %d with identity %q reported not running", pid, identity)
	}
	if processRunning(pid, identity+":reused") {
		t.Fatalf("current process %d accepted mismatched process identity", pid)
	}
}

func TestLinuxProcessLivenessRejectsExitedZombie(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start short process: %v", err)
	}
	pid := cmd.Process.Pid
	identity := captureProcessIdentity(pid)
	if identity == "" {
		_ = cmd.Wait()
		t.Fatal("captureProcessIdentity returned empty for started process")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, _, err := readLinuxProcessStat(pid)
		if err == nil && linuxProcessExited(state) {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Wait()
			t.Fatalf("short process %d did not become a zombie (state=%q err=%v)", pid, state, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if processRunning(pid, identity) {
		_ = cmd.Wait()
		t.Fatalf("zombie process %d reported running", pid)
	}
	_ = cmd.Wait()
}
