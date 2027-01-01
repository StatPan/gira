package gira

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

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

	err = waitForRunExit(runExitWatchInput{
		ManifestPath: manifest.ManifestPath,
		RunID:        manifest.RunID,
		PID:          pid,
		PIDIdentity:  identity,
		PollInterval: 10 * time.Millisecond,
	})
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
	physicalRunDir := filepath.Join(physicalRuns, start.Manifest.RunID)
	manifest := start.Manifest
	manifest.ManifestPath = filepath.Join(physicalRunDir, "manifest.json")
	manifest.ResultPath = filepath.Join(physicalRunDir, "result.md")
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
	if err := waitForRunExit(runExitWatchInput{
		ManifestPath: manifest.ManifestPath,
		RunID:        manifest.RunID,
		PID:          manifest.PID,
		PIDIdentity:  manifest.PIDIdentity,
		PollInterval: 10 * time.Millisecond,
	}); err != nil {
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
	if err := waitForRunExit(runExitWatchInput{
		ManifestPath: manifest.ManifestPath,
		RunID:        manifest.RunID,
		PID:          999999,
		PIDIdentity:  "not-running",
		PollInterval: 10 * time.Millisecond,
	}); err != nil {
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
			if err := waitForRunExit(runExitWatchInput{
				ManifestPath: manifest.ManifestPath,
				RunID:        manifest.RunID,
				PID:          tc.watchPID,
				PIDIdentity:  tc.watchIdent,
				PollInterval: 10 * time.Millisecond,
			}); err != nil {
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
	if err := waitForRunExit(runExitWatchInput{
		ManifestPath: manifest.ManifestPath,
		RunID:        manifest.RunID,
		PID:          manifest.PID,
		PIDIdentity:  manifest.PIDIdentity,
		PollInterval: time.Millisecond,
	}); err != nil {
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
		{"unexpected"},
	} {
		if code := RunExitWatcher(args); code != 2 {
			t.Fatalf("RunExitWatcher(%v) = %d, want 2", args, code)
		}
	}
	missing := filepath.Join(t.TempDir(), "runs", "missing-run", "manifest.json")
	if code := RunExitWatcher([]string{
		"--manifest-path", missing,
		"--id", "missing-run",
		"--pid", "999999",
		"--poll-interval", "1ms",
	}); code != 1 {
		t.Fatalf("RunExitWatcher missing run = %d, want 1", code)
	}
}
