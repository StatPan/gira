//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestRunStartVerifyLocalRejectsNonRegularInstructionFile(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	agentsPath := filepath.Join(workDir, "AGENTS.md")
	if err := os.Remove(agentsPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(agentsPath, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("FIFO instruction file apply succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "not a regular file") || !strings.Contains(stderr, "nothing was written or executed") {
		t.Fatalf("stderr missing non-regular instruction refusal: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}
