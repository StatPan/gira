//go:build unix

package gira

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newAnchoredTestRun(t *testing.T) (base, stateRoot, runsDir, runsRoot, movedRuns, runID, anchorPath string, runDir *anchoredDir) {
	t.Helper()
	base = t.TempDir()
	stateRoot = filepath.Join(base, "state")
	runsDir = filepath.Join(stateRoot, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		t.Fatalf("openVerifiedStorageDirs: %v", err)
	}
	now := time.Date(2026, 12, 25, 2, 3, 4, 0, time.UTC)
	runID, runDir, err = allocateRunIDAnchored(handle, "exec-anchor-run", RepoRef{Owner: "StatPan", Name: "gira"}, 46, now, true)
	_ = handle.close()
	if err != nil {
		t.Fatalf("allocateRunIDAnchored: %v", err)
	}
	anchorPath = filepath.Join(runsDir, runID)
	movedRuns = filepath.Join(base, "moved-runs")
	if err := os.Rename(runsDir, movedRuns); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	if err := os.Symlink(foreignDir, runsDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	runsRoot = movedRuns
	return base, stateRoot, runsDir, runsRoot, movedRuns, runID, anchorPath, runDir
}

func TestPrepareRunExecutorCommandSurvivesLauncherAndSymlinkSwap(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	// The inner shell closes fd 3 (simulating a launcher that does not forward
	// extra descriptors) before writing through the outer shell's fd path.
	command := []string{"sh", "-c", `exec 3>&-; printf 'result-data\n' > "$1"`, "sh", resultPath}
	executable, args, extras, abort, err := PrepareRunExecutorCommand(manifest, command)
	if err != nil {
		t.Fatalf("PrepareRunExecutorCommand: %v", err)
	}
	if abort == nil || len(extras) != 1 {
		t.Fatalf("prepare returned extras=%d abort=%v", len(extras), abort != nil)
	}
	cmd := exec.Command(executable, args...)
	cmd.ExtraFiles = extras
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("anchored executor command: %v\n%s", err, output)
	}
	_ = extras[0].Close()
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatalf("executor result not written through verified inode: %v", err)
	}
	if string(written) != "result-data\n" {
		t.Fatalf("executor result = %q", written)
	}
}

func TestPrepareRunExecutorCommandBindsResultInodeAgainstSymlink(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `printf 'inode-data\n' > "$1"`, "sh", resultPath}
	executable, args, extras, abort, err := PrepareRunExecutorCommand(manifest, command)
	if err != nil {
		t.Fatalf("PrepareRunExecutorCommand: %v", err)
	}
	defer abort()
	foreignFile := filepath.Join(t.TempDir(), "foreign.md")
	if err := os.WriteFile(foreignFile, []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	movedResult := filepath.Join(movedRuns, runID, "result.md")
	if err := os.Remove(movedResult); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignFile, movedResult); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, args...)
	cmd.ExtraFiles = extras
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("anchored executor command: %v\n%s", err, output)
	}
	foreignAfter, err := os.ReadFile(foreignFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(foreignAfter) != "foreign\n" {
		t.Fatalf("foreign result modified through symlink: %q", foreignAfter)
	}
	info, err := extras[0].Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != int64(len("inode-data\n")) {
		t.Fatalf("anchored result inode size = %d, want %d", info.Size(), len("inode-data\n"))
	}
	_ = extras[0].Close()
}

func TestPrepareRunExecutorCommandAbortRemovesEmptyResult(t *testing.T) {
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	_, _, _, abort, err := PrepareRunExecutorCommand(manifest, []string{"codex", "-o", resultPath})
	if err != nil {
		t.Fatal(err)
	}
	abort()
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("abort left result file: %v", err)
	}
}

func TestOpenReadRejectsFIFOWithoutBlocking(t *testing.T) {
	base := t.TempDir()
	stateRoot := filepath.Join(base, "state")
	runsDir := filepath.Join(stateRoot, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.close()
	if err := syscall.Mkfifo(filepath.Join(runsDir, "fifo"), 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := handle.openRead("fifo")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("openRead FIFO error = %v, want regular-file refusal", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("openRead blocked on FIFO")
	}
}

func TestOpenVerifiedStorageDirsUsesSearchOnlyParentPermission(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(base, "shared")
	stateRoot := filepath.Join(shared, "state")
	if err := os.MkdirAll(stateRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shared, 0o700) })
	handle, err := openVerifiedStorageDirs(stateRoot, filepath.Join(stateRoot, "runs"))
	if err != nil {
		t.Fatalf("search-only parent rejected: %v", err)
	}
	if err := handle.close(); err != nil {
		t.Fatal(err)
	}
}

func TestVerifiedExecutorEnvironmentStripsGitOverrides(t *testing.T) {
	t.Setenv("GIT_DIR", "/tmp/other")
	t.Setenv("GIT_WORK_TREE", "/tmp/other")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'diff.ignoreSubmodules=all'")
	env := VerifiedExecutorEnvironment()
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_DIR") || strings.HasPrefix(strings.ToUpper(key), "GIT_WORK_TREE") || strings.HasPrefix(strings.ToUpper(key), "GIT_CONFIG_PARAMETERS") {
			t.Fatalf("verified executor environment retained %q", entry)
		}
	}
	foundOptional := false
	for _, entry := range env {
		if entry == "GIT_OPTIONAL_LOCKS=0" {
			foundOptional = true
		}
	}
	if !foundOptional {
		t.Fatalf("verified executor environment missing GIT_OPTIONAL_LOCKS=0")
	}
}

func TestRunCompleteRejectsFIFOWithoutBlocking(t *testing.T) {
	stateRoot := t.TempDir()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	cases := []struct {
		name  string
		setup func(t *testing.T, runDir string)
	}{
		{
			name: "manifest FIFO",
			setup: func(t *testing.T, runDir string) {
				if err := syscall.Mkfifo(filepath.Join(runDir, "manifest.json"), 0o600); err != nil {
					t.Skipf("mkfifo unavailable: %v", err)
				}
			},
		},
		{
			name: "result FIFO",
			setup: func(t *testing.T, runDir string) {
				manifest := RunManifest{
					SchemaVersion:  RunManifestSchemaVersion,
					RunID:          "fifo-result-run",
					Repo:           repo.FullName(),
					Ticket:         46,
					Role:           "reviewer",
					Executor:       "codex",
					Status:         "prepared",
					StartedAt:      "2026-12-01T00:00:00Z",
					ManifestPath:   filepath.Join(runDir, "manifest.json"),
					ResultPath:     filepath.Join(runDir, "result.md"),
					PrivateStorage: true,
				}
				data, err := json.MarshalIndent(manifest, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), append(data, '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := syscall.Mkfifo(filepath.Join(runDir, "result.md"), 0o600); err != nil {
					t.Skipf("mkfifo unavailable: %v", err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runID := "fifo-result-run"
			if tc.name == "manifest FIFO" {
				runID = "fifo-manifest-run"
			}
			runDir := filepath.Join(stateRoot, "runs", runID)
			if err := os.MkdirAll(runDir, 0o700); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, runDir)
			done := make(chan error, 1)
			go func() {
				_, err := BuildRunCompleteReport(RunCompleteInput{
					Repo:      repo,
					Ticket:    46,
					RunID:     runID,
					StateRoot: stateRoot,
					Result:    []byte("recommended_action: approve\n"),
					Apply:     true,
				})
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || (!strings.Contains(err.Error(), "not a regular file") && !strings.Contains(err.Error(), "read run manifest")) {
					t.Fatalf("FIFO completion error = %v, want nonblocking regular-file refusal", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("run complete blocked on FIFO")
			}
		})
	}
}
