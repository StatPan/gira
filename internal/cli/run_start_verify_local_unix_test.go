//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

type verifyLocalApplyResult struct {
	code   int
	stdout string
	stderr string
}

func newVerifyLocalFIFORepo(t *testing.T) (workDir, stateRoot string) {
	t.Helper()
	workDir = t.TempDir()
	stateRoot = t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# reviewed policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	verifyLocalGit(t, workDir, "init", "-b", "main")
	// Keep AGENTS.md untracked so replacing it with a FIFO does not change
	// the tracked diff and only pauses the instruction-file read.
	verifyLocalGit(t, workDir, "add", "tracked.txt")
	verifyLocalGit(t, workDir, "commit", "-m", "initial")
	return workDir, stateRoot
}

// applyWithBlockedInstructionCapture replaces the workdir AGENTS.md with a
// FIFO, starts the verified apply in the background, runs mutate while capture
// is blocked reading the instruction file, and then releases capture with the
// same contents that the preview recorded.
func applyWithBlockedInstructionCapture(t *testing.T, workDir, stateRoot, previewPath string, mutate func()) verifyLocalApplyResult {
	t.Helper()
	agentsPath := filepath.Join(workDir, "AGENTS.md")
	if err := os.Remove(agentsPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(agentsPath, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan verifyLocalApplyResult, 1)
	go func() {
		code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
		done <- verifyLocalApplyResult{code: code, stdout: stdout, stderr: stderr}
	}()

	writerReady := make(chan *os.File, 1)
	writerErrs := make(chan error, 1)
	go func() {
		writer, err := os.OpenFile(agentsPath, os.O_WRONLY, 0)
		if err != nil {
			writerErrs <- err
			return
		}
		writerReady <- writer
	}()
	var writer *os.File
	select {
	case writer = <-writerReady:
	case err := <-writerErrs:
		t.Fatalf("open AGENTS FIFO writer: %v", err)
	case got := <-done:
		t.Fatalf("apply finished before capture opened the FIFO: code=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	case <-time.After(5 * time.Second):
		t.Fatal("capture did not open the AGENTS FIFO")
	}
	mutate()
	if _, err := writer.WriteString("# reviewed policy\n"); err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("verified apply did not complete")
		return verifyLocalApplyResult{}
	}
}

func TestRunStartVerifyLocalRunsRetargetDuringInstructionCaptureRefuses(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalFIFORepo(t)
	targetA := t.TempDir()
	targetB := t.TempDir()
	if err := os.Symlink(targetA, filepath.Join(stateRoot, "runs")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	physicalA, err := runbinding.ResolveExistingDir(targetA)
	if err != nil {
		t.Fatal(err)
	}
	if preview.LocalBinding.RunsDir != physicalA {
		t.Fatalf("preview runs_dir = %q, want %q", preview.LocalBinding.RunsDir, physicalA)
	}

	got := applyWithBlockedInstructionCapture(t, workDir, stateRoot, previewPath, func() {
		if err := os.Remove(filepath.Join(stateRoot, "runs")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(targetB, filepath.Join(stateRoot, "runs")); err != nil {
			t.Fatal(err)
		}
	})
	if got.code == 0 {
		t.Fatalf("runs symlink retarget during instruction capture succeeded: stdout=%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "run start local binding mismatch") || !strings.Contains(got.stderr, "runs_dir preview=") {
		t.Fatalf("stderr missing runs_dir mismatch: %s", got.stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	for _, target := range []string{targetA, targetB} {
		entries, err := os.ReadDir(target)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("runs target %s received writes: %+v", target, entries)
		}
	}
}

func TestRunStartVerifyLocalMissingRunsSymlinkCreatedDuringCaptureRefuses(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalFIFORepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	callerDir := t.TempDir()

	got := applyWithBlockedInstructionCapture(t, workDir, stateRoot, previewPath, func() {
		if err := os.Symlink(callerDir, filepath.Join(stateRoot, "runs")); err != nil {
			t.Fatal(err)
		}
	})
	if got.code == 0 {
		t.Fatalf("missing runs symlink created during instruction capture succeeded: stdout=%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "run start local binding mismatch") || !strings.Contains(got.stderr, "runs_dir preview=") {
		t.Fatalf("stderr missing runs_dir mismatch: %s", got.stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	entries, err := os.ReadDir(callerDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("caller runs target received writes: %+v", entries)
	}
}

func TestRunStartVerifyLocalMissingStateRootSymlinkCreatedDuringCaptureRefuses(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, _ := newVerifyLocalFIFORepo(t)
	base := t.TempDir()
	stateRoot := filepath.Join(base, "state")
	callerDir := t.TempDir()

	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	got := applyWithBlockedInstructionCapture(t, workDir, stateRoot, previewPath, func() {
		if err := os.Symlink(callerDir, stateRoot); err != nil {
			t.Fatal(err)
		}
	})
	if got.code == 0 {
		t.Fatalf("missing state-root symlink created during instruction capture succeeded: stdout=%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "run start local binding mismatch") || !strings.Contains(got.stderr, "state_root preview=") {
		t.Fatalf("stderr missing state_root mismatch: %s", got.stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	entries, err := os.ReadDir(callerDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("caller state root received writes: %+v", entries)
	}
}

func TestRunStartVerifyLocalHeadAndTrackedEditsDuringInstructionCaptureRefuse(t *testing.T) {
	cases := []struct {
		name         string
		wantMismatch string
		mutate       func(t *testing.T, workDir string)
	}{
		{
			name:         "new head",
			wantMismatch: "workdir_head_sha preview=",
			mutate: func(t *testing.T, workDir string) {
				verifyLocalGit(t, workDir, "commit", "--allow-empty", "-m", "head moved during capture")
			},
		},
		{
			name:         "tracked edit",
			wantMismatch: "workdir_diff_sha256 preview=",
			mutate: func(t *testing.T, workDir string) {
				if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("edited during capture\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			execCalls := installRunStartPreviewStubs(t, previewBinding())
			workDir, stateRoot := newVerifyLocalFIFORepo(t)
			previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
			got := applyWithBlockedInstructionCapture(t, workDir, stateRoot, previewPath, func() {
				tc.mutate(t, workDir)
			})
			if got.code == 0 {
				t.Fatalf("%s during instruction capture succeeded: stdout=%s", tc.name, got.stdout)
			}
			if !strings.Contains(got.stderr, "run start local binding mismatch") || !strings.Contains(got.stderr, tc.wantMismatch) {
				t.Fatalf("stderr missing %q: %s", tc.wantMismatch, got.stderr)
			}
			assertNoRunState(t, stateRoot, *execCalls)
		})
	}
}
