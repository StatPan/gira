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

func TestRunStartVerifyLocalWritesVerifiedPhysicalRunsAfterCapture(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir := t.TempDir()
	stateRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# reviewed policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	verifyLocalGit(t, workDir, "init", "-b", "main")
	verifyLocalGit(t, workDir, "add", "tracked.txt")
	verifyLocalGit(t, workDir, "commit", "-m", "initial")
	// Keep AGENTS.md untracked so replacing it with a FIFO does not change the
	// tracked diff and only pauses the instruction-file read.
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

	// Replace the workdir AGENTS.md with a FIFO so capture pauses after it has
	// already resolved the physical runs directory but before it returns.
	agentsPath := filepath.Join(workDir, "AGENTS.md")
	if err := os.Remove(agentsPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(agentsPath, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	type result struct {
		code   int
		stdout string
		stderr string
	}
	done := make(chan result, 1)
	go func() {
		code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
		done <- result{code: code, stdout: stdout, stderr: stderr}
	}()

	// Opening the writer blocks until capture opens the FIFO for reading. At
	// that point the runs directory has already been captured.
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
	if err := os.Remove(filepath.Join(stateRoot, "runs")); err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	if err := os.Symlink(targetB, filepath.Join(stateRoot, "runs")); err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	if _, err := writer.WriteString("# reviewed policy\n"); err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-done:
		if got.code != 0 {
			t.Fatalf("verified apply after capture-time runs retarget failed: code=%d stderr=%s", got.code, got.stderr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("verified apply did not complete")
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}
	if _, err := os.Stat(filepath.Join(physicalA, preview.Manifest.RunID, "manifest.json")); err != nil {
		t.Fatalf("manifest was not written to the verified physical runs directory: %v", err)
	}
	entries, err := os.ReadDir(targetB)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("retargeted runs directory received writes: %+v", entries)
	}
	linkTarget, err := os.Readlink(filepath.Join(stateRoot, "runs"))
	if err != nil || linkTarget != targetB {
		t.Fatalf("runs symlink = %q, err=%v; fixture retarget not preserved", linkTarget, err)
	}
	applied := (*execCalls)[0]
	if !strings.HasPrefix(applied.ManifestPath, physicalA+string(os.PathSeparator)) {
		t.Fatalf("exec manifest path = %q, want under verified %q", applied.ManifestPath, physicalA)
	}
}
