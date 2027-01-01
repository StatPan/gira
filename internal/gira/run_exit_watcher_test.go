package gira

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func exitWatchInput(t *testing.T, manifest RunManifest, pid int, identity string, interval time.Duration) runExitWatchInput {
	t.Helper()
	manifestPath, dirIdentity, err := PrepareRunExitWatcher(manifest)
	if err != nil {
		t.Fatalf("PrepareRunExitWatcher: %v", err)
	}
	return runExitWatchInput{
		ManifestPath: manifestPath,
		DirectoryID:  dirIdentity,
		RunID:        manifest.RunID,
		PID:          pid,
		PIDIdentity:  identity,
		PollInterval: interval,
	}
}

func TestRunExitWatcherRefreshesZeroToolReviewerRunAfterExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses sh sleep helper")
	}
	stateRoot := t.TempDir()
	child := exec.Command("sh", "-c", "sleep 0.3")
	if err := child.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	pid := child.Process.Pid
	identity := RunProcessIdentity(pid)
	if identity == "" {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Skip("process identity capture is not available on this platform")
	}
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "reviewer",
		RunID:     "watch-zero-tool",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       pid,
	})
	if err != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatal(err)
	}
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, testZeroToolEventLog)
	manifest := start.Manifest
	manifest.PIDIdentity = identity
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	err = waitForRunExit(exitWatchInput(t, manifest, pid, identity, 10*time.Millisecond))
	waitErr := child.Wait()
	if err != nil {
		t.Fatalf("waitForRunExit returned error: %v", err)
	}
	if waitErr != nil {
		t.Fatalf("helper process wait: %v", waitErr)
	}

	data, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != RunStatusNotReviewed {
		t.Fatalf("watched zero-tool reviewer status = %q, want %q", persisted.Status, RunStatusNotReviewed)
	}
	if persisted.FinishedAt == "" || persisted.ResultSHA256 == "" {
		t.Fatalf("watched run missing completion metadata: %+v", persisted)
	}
	result, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil || string(result) != "판정: GO\n" {
		t.Fatalf("watched run result changed: %q err=%v", result, err)
	}
}

func TestRunExitWatcherUsesRecordedManifestPathForSymlinkedRunsDirectory(t *testing.T) {
	stateRoot := t.TempDir()
	physicalRuns := filepath.Join(t.TempDir(), "reviews")
	if err := os.MkdirAll(physicalRuns, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(physicalRuns, filepath.Join(stateRoot, "runs")); err != nil {
		t.Fatal(err)
	}
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-symlinked-runs",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if !strings.Contains(manifest.ManifestPath, string(os.PathSeparator)+"runs"+string(os.PathSeparator)) {
		t.Fatalf("ordinary manifest path did not retain the lexical runs directory: %q", manifest.ManifestPath)
	}
	manifest.PID = 999999
	manifest.PIDIdentity = "test-identity"
	writeRunTestFile(t, manifest.ResultPath, "done\n")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForRunExit(exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)); err != nil {
		t.Fatalf("waitForRunExit returned error: %v", err)
	}
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.FinishedAt == "" || persisted.ResultSHA256 == "" {
		t.Fatalf("symlinked run was not refreshed through its recorded manifest path: %+v", persisted)
	}
}

func TestRunExitWatcherRejectsReplacedRunDirectoryAfterLaunchBinding(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-replaced-dir",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PID = 999999
	manifest.PIDIdentity = "test-identity"
	writeRunTestFile(t, manifest.ResultPath, "original\n")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	physicalRunDir := filepath.Dir(input.ManifestPath)
	originalDir := physicalRunDir + "-original"
	if err := os.Rename(physicalRunDir, originalDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(physicalRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	replacement := manifest
	replacement.ManifestPath = filepath.Join(physicalRunDir, "manifest.json")
	replacement.ResultPath = filepath.Join(physicalRunDir, "result.md")
	writeRunTestFile(t, replacement.ResultPath, "replacement\n")
	replacementData, err := json.MarshalIndent(replacement, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacement.ManifestPath, append(replacementData, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run directory identity changed after launch") {
		t.Fatalf("waitForRunExit replaced directory error = %v, want identity change refusal", err)
	}
	data, err := os.ReadFile(replacement.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
		t.Fatalf("watcher changed a replacement run directory: %+v", persisted)
	}
	originalData, err := os.ReadFile(filepath.Join(originalDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var originalPersisted RunManifest
	if err := json.Unmarshal(originalData, &originalPersisted); err != nil {
		t.Fatal(err)
	}
	if originalPersisted.Status != "running" || originalPersisted.FinishedAt != "" {
		t.Fatalf("watcher changed the original renamed directory: %+v", originalPersisted)
	}
}

func TestRunExitWatcherLeavesCompletedRunUnchanged(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "reviewer",
		RunID:     "watch-already-completed",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeRunTestFile(t, start.Manifest.ResultPath, "recommended_action: approve\n")
	manifest := start.Manifest
	manifest.Status = "completed"
	manifest.FinishedAt = "2027-01-02T01:00:00Z"
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForRunExit(exitWatchInput(t, manifest, 999999, "not-running", 10*time.Millisecond)); err != nil {
		t.Fatalf("waitForRunExit on completed run returned error: %v", err)
	}
	data, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.FinishedAt != "2027-01-02T01:00:00Z" || persisted.ResultSHA256 != "" {
		t.Fatalf("watcher changed an already completed run: %+v", persisted)
	}
}

func TestRunExitWatcherLeavesDifferentProcessBindingUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name       string
		suffix     string
		watchPID   int
		watchIdent string
	}{
		{name: "different pid", suffix: "pid", watchPID: 999998, watchIdent: "test-identity"},
		{name: "different identity", suffix: "identity", watchPID: 999999, watchIdent: "other-identity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-other-process-" + tc.suffix,
				StateRoot: stateRoot,
				WorkDir:   t.TempDir(),
				Apply:     true,
				Exec:      true,
			})
			if err != nil {
				t.Fatal(err)
			}
			manifest := start.Manifest
			manifest.PID = 999999
			manifest.PIDIdentity = "test-identity"
			writeRunTestFile(t, manifest.ResultPath, "done\n")
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := waitForRunExit(exitWatchInput(t, manifest, tc.watchPID, tc.watchIdent, 10*time.Millisecond)); err != nil {
				t.Fatalf("waitForRunExit returned error: %v", err)
			}
			data, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher changed a run bound to another process: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRetriesAfterTransientLivenessFailure(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-transient-liveness",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PID = 999999
	manifest.PIDIdentity = "test-identity"
	writeRunTestFile(t, manifest.ResultPath, "done\n")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := runProcessRunning
	t.Cleanup(func() { runProcessRunning = previous })
	calls := 0
	results := []bool{false, true, false, false}
	runProcessRunning = func(pid int, identity string) bool {
		index := calls
		calls++
		if index < len(results) {
			return results[index]
		}
		return false
	}
	if err := waitForRunExit(exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, time.Millisecond)); err != nil {
		t.Fatalf("waitForRunExit returned error: %v", err)
	}
	if calls < len(results) {
		t.Fatalf("watcher made %d liveness probes, want at least %d", calls, len(results))
	}
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.FinishedAt == "" || persisted.ResultSHA256 == "" {
		t.Fatalf("watcher did not finish after transient liveness failure: %+v", persisted)
	}
}

func TestRunExitWatcherCommandRejectsMissingInputs(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--id", "only-id"},
		{"--manifest-path", filepath.Join(t.TempDir(), "manifest.json"), "--id", "only-id", "--pid", "0"},
		{"--manifest-path", filepath.Join(t.TempDir(), "manifest.json"), "--id", "only-id", "--pid", "1"},
		{"unexpected"},
	} {
		if code := RunExitWatcher(args); code != 2 {
			t.Fatalf("RunExitWatcher(%v) = %d, want 2", args, code)
		}
	}
	missing := filepath.Join(t.TempDir(), "runs", "missing-run", "manifest.json")
	if code := RunExitWatcher([]string{
		"--manifest-path", missing,
		"--dir-identity", "test-identity",
		"--id", "missing-run",
		"--pid", "999999",
		"--poll-interval", "1ms",
	}); code != 1 {
		t.Fatalf("RunExitWatcher missing run = %d, want 1", code)
	}
}
