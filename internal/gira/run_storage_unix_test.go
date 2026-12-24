//go:build unix

package gira

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBindRunExecutorCommandWritesThroughVerifiedHandle(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	base := t.TempDir()
	stateRoot := filepath.Join(base, "state")
	runsDir := filepath.Join(stateRoot, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		t.Fatalf("openVerifiedStorageDirs: %v", err)
	}
	defer handle.close()
	now := time.Date(2026, 12, 25, 2, 3, 4, 0, time.UTC)
	runID, runDir, err := allocateRunIDAnchored(handle, "exec-anchor-run", RepoRef{Owner: "StatPan", Name: "gira"}, 46, now, true)
	if err != nil {
		t.Fatalf("allocateRunIDAnchored: %v", err)
	}
	defer runDir.close()
	anchorPath := filepath.Join(runsDir, runID)
	movedRuns := filepath.Join(base, "moved-runs")
	if err := os.Rename(runsDir, movedRuns); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	if err := os.Symlink(foreignDir, runsDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}

	defaultCommand := DefaultCodexRunCommand(filepath.Dir(anchorPath), resultPath)
	boundDefault, defaultExtras, err := BindRunExecutorCommand(manifest, defaultCommand)
	if err != nil {
		t.Fatalf("BindRunExecutorCommand default: %v", err)
	}
	if len(defaultExtras) != 1 {
		t.Fatalf("default executor extras = %d, want 1", len(defaultExtras))
	}
	anchoredArg := ""
	for i := 0; i+1 < len(boundDefault); i++ {
		if boundDefault[i] == "-o" {
			anchoredArg = boundDefault[i+1]
			break
		}
	}
	if !strings.HasPrefix(anchoredArg, "/proc/self/fd/3/") && !strings.HasPrefix(anchoredArg, "/dev/fd/3/") {
		t.Fatalf("bound default -o argument = %q, want fd-relative anchored result path", anchoredArg)
	}

	command := []string{"sh", "-c", `printf 'result-data\n' > "$1"`, "sh", resultPath}
	bound, extras, err := BindRunExecutorCommand(manifest, command)
	if err != nil {
		t.Fatalf("BindRunExecutorCommand: %v", err)
	}
	if len(extras) != 1 {
		t.Fatalf("executor extras = %d, want 1", len(extras))
	}
	cmd := exec.Command(bound[0], bound[1:]...)
	cmd.ExtraFiles = extras
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run anchored executor command: %v\n%s", err, output)
	}
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatalf("executor result not written through verified handle: %v", err)
	}
	if string(written) != "result-data\n" {
		t.Fatalf("executor result = %q", written)
	}
	entries, err := os.ReadDir(foreignDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("executor result was redirected into foreign symlink target: %+v", entries)
	}
}
