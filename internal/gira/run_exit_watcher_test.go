package gira

import (
	"encoding/json"
	"os"
	"os/exec"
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
		t.Fatal("helper process has no process identity")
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
		StateRoot:    stateRoot,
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
		StateRoot:    stateRoot,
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
	if persisted.Status != "completed" || persisted.FinishedAt != "2027-01-02T01:00:00Z" {
		t.Fatalf("watcher changed an already completed run: %+v", persisted)
	}
}

func TestRunExitWatcherCommandRejectsMissingInputs(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--id", "only-id"},
		{"--id", "only-id", "--pid", "0"},
		{"unexpected"},
	} {
		if code := RunExitWatcher(args); code != 2 {
			t.Fatalf("RunExitWatcher(%v) = %d, want 2", args, code)
		}
	}
	if code := RunExitWatcher([]string{
		"--state-root", t.TempDir(),
		"--id", "missing-run",
		"--pid", "999999",
		"--poll-interval", "1ms",
	}); code != 1 {
		t.Fatalf("RunExitWatcher missing run = %d, want 1", code)
	}
}
