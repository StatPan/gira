package gira

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

func directoryEntryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func exitWatchInput(t *testing.T, manifest RunManifest, pid int, identity string, interval time.Duration) runExitWatchInput {
	t.Helper()
	binding, err := BindRunExitWatcher(manifest)
	if err != nil {
		t.Fatalf("BindRunExitWatcher: %v", err)
	}
	defer func() { _ = binding.Close() }()
	return runExitWatchInput{
		ManifestPath:       binding.ManifestPath,
		DirectoryID:        binding.DirectoryID,
		RunID:              binding.RunID,
		Repo:               binding.Repo,
		Ticket:             binding.Ticket,
		PID:                pid,
		PIDIdentity:        identity,
		ResultIdentity:     manifest.ResultIdentity,
		ResultSealRequired: manifest.ResultSealRequired,
		PollInterval:       interval,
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
		t.Skipf("symlink unavailable: %v", err)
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
	binding, err := BindRunExitWatcher(manifest)
	if err != nil {
		t.Fatal(err)
	}
	bound := binding.BindManifest(manifest)
	_ = binding.Close()
	expectedPhysicalRuns, err := runbinding.ResolveTargetPath(physicalRuns)
	if err != nil {
		t.Fatal(err)
	}
	prefix := expectedPhysicalRuns + string(os.PathSeparator)
	if !strings.HasPrefix(bound.ManifestPath, prefix) || !strings.HasPrefix(bound.ResultPath, prefix) {
		t.Fatalf("bound manifest did not move to the physical run directory: manifest=%q result=%q", bound.ManifestPath, bound.ResultPath)
	}
	foundBoundResultArg := false
	for _, arg := range bound.Command {
		if arg == bound.ResultPath {
			foundBoundResultArg = true
		}
	}
	if !foundBoundResultArg {
		t.Fatalf("bound command did not target the physical result path: %+v", bound.Command)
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
	entriesBefore := strings.Join(directoryEntryNames(t, physicalRunDir), "\x00")
	if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run directory identity changed after launch") {
		t.Fatalf("waitForRunExit replaced directory error = %v, want identity change refusal", err)
	}
	entriesAfter := strings.Join(directoryEntryNames(t, physicalRunDir), "\x00")
	if entriesAfter != entriesBefore {
		t.Fatalf("watcher created or removed files in the replaced directory: before=%q after=%q", entriesBefore, entriesAfter)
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

func TestRunExitWatcherRejectsConcurrentManifestChangeDuringResultInspection(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-concurrent-manifest-change",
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
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	newer := manifest
	newer.Status = "completed"
	newer.FinishedAt = "2099-01-01T00:00:00Z"
	newer.ResultSHA256 = "newer-writer-digest"
	newerEncoded, err := json.MarshalIndent(newer, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	previous := afterRunResultInspect
	t.Cleanup(func() { afterRunResultInspect = previous })
	afterRunResultInspect = func() {
		afterRunResultInspect = func() {}
		if err := os.WriteFile(input.ManifestPath, append(newerEncoded, '\n'), 0o600); err != nil {
			t.Errorf("write concurrent manifest: %v", err)
		}
	}
	if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest changed during watcher refresh") {
		t.Fatalf("waitForRunExit concurrent manifest error = %v, want manifest change refusal", err)
	}
	data, err := os.ReadFile(input.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.FinishedAt != newer.FinishedAt || persisted.ResultSHA256 != newer.ResultSHA256 {
		t.Fatalf("watcher overwrote a newer manifest: %+v", persisted)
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
	previous := runProcessProbe
	t.Cleanup(func() { runProcessProbe = previous })
	calls := 0
	results := []processProbeState{
		processProbeIndeterminate,
		processProbeIndeterminate,
		processProbeExited,
		processProbeIndeterminate,
		processProbeExited,
		processProbeExited,
	}
	runProcessProbe = func(pid int, identity string) processProbeState {
		index := calls
		calls++
		if index < len(results) {
			return results[index]
		}
		return processProbeExited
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

func TestRunManifestProcessAliveKeepsSupervisorLiveWithoutIdentity(t *testing.T) {
	previous := runProcessProbe
	t.Cleanup(func() { runProcessProbe = previous })
	runProcessProbe = func(pid int, identity string) processProbeState {
		if pid == 777 {
			return processProbeRunning
		}
		return processProbeExited
	}
	manifest := RunManifest{PID: 555, PIDIdentity: "executor-identity", SupervisorPID: 777, SupervisorPIDIdentity: ""}
	if !runManifestProcessAlive(manifest) {
		t.Fatal("supervisor without captured identity was treated as dead while its process is live")
	}
}

func TestRunExitWatcherReconcilesInterruptedResultTransfer(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-interrupted-transfer",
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
	writeRunTestFile(t, manifest.ResultPath, "partial result\n")
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), runResultTransferMarkerName), "")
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
	if persisted.Status != "exited" || persisted.ResultSHA256 != "" {
		t.Fatalf("interrupted transfer refresh = %+v, want exited without completed evidence", persisted)
	}
	if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("partial result reservation was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(manifest.ManifestPath), runResultTransferMarkerName)); !os.IsNotExist(err) {
		t.Fatalf("transfer marker was not removed: %v", err)
	}
}

func TestRunExitWatcherDiscardsTransferWithCompleteAndPendingMarkers(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-complete-and-pending-transfer",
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
	writeRunTestFile(t, manifest.ResultPath, "uncommitted complete marker\n")
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferredMarkerName), manifest.ResultIdentity+"\n")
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
	if persisted.Status != "exited" || persisted.ResultSHA256 != "" {
		t.Fatalf("uncommitted transfer refresh = %+v, want exited without completed evidence", persisted)
	}
	if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("uncommitted transfer result was not removed: %v", err)
	}
	for _, name := range []string{runResultTransferMarkerName, runResultTransferredMarkerName} {
		if _, err := os.Stat(filepath.Join(runDirPath, name)); !os.IsNotExist(err) {
			t.Fatalf("transfer marker %s was not removed: %v", name, err)
		}
	}
}

func TestRunExitWatcherDoesNotReconcileAfterManifestRebinding(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-rebind-before-reconcile",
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
	partial := []byte("partial result\n")
	writeRunTestFile(t, manifest.ResultPath, string(partial))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	rebound := manifest
	rebound.PID = 555555
	rebound.PIDIdentity = "rebound-live-process"
	reboundEncoded, err := json.MarshalIndent(rebound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	reboundEncoded = append(reboundEncoded, '\n')
	previous := afterRunResultInspect
	afterRunResultInspect = func() {
		_ = os.WriteFile(manifest.ManifestPath, reboundEncoded, 0o600)
	}
	t.Cleanup(func() { afterRunResultInspect = previous })
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	err = waitForRunExit(input)
	if err == nil || !strings.Contains(err.Error(), "verify run manifest before reconciliation") {
		t.Fatalf("waitForRunExit rebinding error = %v, want pre-reconciliation verification refusal", err)
	}
	data, err := os.ReadFile(manifest.ResultPath)
	if err != nil {
		t.Fatalf("rebound watcher removed partial reservation: %v", err)
	}
	if !bytes.Equal(data, partial) {
		t.Fatalf("rebound watcher changed partial reservation to %q", data)
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); err != nil {
		t.Fatalf("rebound watcher removed pending transfer marker: %v", err)
	}
	if manifestData, err := os.ReadFile(manifest.ManifestPath); err != nil {
		t.Fatal(err)
	} else if !bytes.Equal(manifestData, reboundEncoded) {
		t.Fatalf("rebound watcher changed the replacement manifest: got %s want %s", manifestData, reboundEncoded)
	}
}

func TestRunCompleteRecoversInterruptedTransferAfterLivenessTransition(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-transfer-liveness-transition",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PID = 424242
	manifest.PIDIdentity = "executor-identity"
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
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
	runProcessRunning = func(pid int, identity string) bool {
		calls++
		return calls == 1
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result after liveness transition\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("external completion across liveness transition failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("external completion status = %q, want completed", completed.StatusAfter)
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); !os.IsNotExist(err) {
		t.Fatalf("external completion left pending transfer marker: %v", err)
	}
	status, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if err != nil {
		t.Fatalf("refresh after external completion failed: %v", err)
	}
	if status.Manifest == nil || status.Manifest.Status != "completed" {
		t.Fatalf("refreshed manifest = %+v, want completed", status.Manifest)
	}
}

func TestRunExitWatcherRejectsChangedTaskBinding(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*RunManifest)
	}{
		{name: "repo", mutate: func(manifest *RunManifest) { manifest.Repo = "Other/repo" }},
		{name: "ticket", mutate: func(manifest *RunManifest) { manifest.Ticket = 9999 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-binding-" + tc.name,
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
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			changed := manifest
			tc.mutate(&changed)
			encoded, err := json.MarshalIndent(changed, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(changed.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest binding changed after launch") {
				t.Fatalf("waitForRunExit changed binding error = %v, want binding change refusal", err)
			}
			data, err := os.ReadFile(changed.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher changed a manifest with a different task binding: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsChangedManifestDestinations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*RunManifest, string)
	}{
		{
			name: "manifest path",
			mutate: func(manifest *RunManifest, otherDir string) {
				manifest.ManifestPath = filepath.Join(otherDir, "manifest.json")
			},
		},
		{
			name: "result path",
			mutate: func(manifest *RunManifest, otherDir string) {
				manifest.ResultPath = filepath.Join(otherDir, "result.md")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-destination-" + strings.ReplaceAll(tc.name, " ", "-"),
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
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			otherDir := filepath.Join(t.TempDir(), "other")
			if err := os.MkdirAll(otherDir, 0o700); err != nil {
				t.Fatal(err)
			}
			changed := manifest
			tc.mutate(&changed, otherDir)
			encoded, err := json.MarshalIndent(changed, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest binding changed after launch") {
				t.Fatalf("waitForRunExit changed destination error = %v, want binding change refusal", err)
			}
			data, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.ManifestPath != changed.ManifestPath || persisted.ResultPath != changed.ResultPath ||
				persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher changed a manifest with a rebound destination: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsSymlinkParentDestinationEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses Unix symlink traversal semantics")
	}
	for _, field := range []string{"manifest_path", "result_path"} {
		t.Run(field, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-escape-" + field,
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
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			runDir := filepath.Dir(manifest.ManifestPath)
			outside := t.TempDir()
			nested := filepath.Join(outside, "nested")
			if err := os.MkdirAll(nested, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(nested, filepath.Join(runDir, "escape-link")); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			sep := string(os.PathSeparator)
			escapedPrefix := runDir + sep + "escape-link" + sep + ".." + sep
			changed := manifest
			if field == "manifest_path" {
				changed.ManifestPath = escapedPrefix + "manifest.json"
			} else {
				changed.ResultPath = escapedPrefix + "result.md"
			}
			encoded, err := json.MarshalIndent(changed, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest binding changed after launch") {
				t.Fatalf("waitForRunExit escape error = %v, want binding change refusal", err)
			}
			data, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.ManifestPath != changed.ManifestPath || persisted.ResultPath != changed.ResultPath ||
				persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher changed a manifest with an escaped destination: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsReplacedReservedOrdinaryResult(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("ordinary result reservation requires /proc fd path support")
	}
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-replaced-result",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := BindRunExitWatcher(start.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	bound := binding.BindManifest(start.Manifest)
	prepared, err := PrepareRunExecutor(bound, []string{"sh", "-c", "exit 0", "sh", bound.ResultPath})
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	defer func() { _ = prepared.Abort() }()
	bound.FillStoredResultIdentity()
	reservedIdentity := bound.ResultIdentity
	if reservedIdentity == "" {
		t.Fatal("ordinary executor preparation did not record result identity")
	}
	if err := os.Remove(bound.ResultPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bound.ResultPath, []byte("replacement\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bound.PID = 999999
	bound.PIDIdentity = "test-identity"
	encoded, err := json.MarshalIndent(bound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bound.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	input := exitWatchInput(t, bound, bound.PID, bound.PIDIdentity, 10*time.Millisecond)
	if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "identity changed after launcher reservation") {
		debugData, _ := os.ReadFile(bound.ManifestPath)
		t.Fatalf("waitForRunExit replaced result error = %v, want identity refusal; manifest=%s", err, debugData)
	}
	data, err := os.ReadFile(bound.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" || persisted.ResultIdentity != reservedIdentity {
		t.Fatalf("watcher finalized a replaced ordinary result: %+v", persisted)
	}
	result, err := os.ReadFile(bound.ResultPath)
	if err != nil || string(result) != "replacement\n" {
		t.Fatalf("replacement result changed: %q err=%v", result, err)
	}
}

func TestRunExitWatcherRejectsResultChangeBeforeTerminalManifestWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, resultPath string) error
	}{
		{
			name: "replace",
			mutate: func(t *testing.T, resultPath string) error {
				if err := os.Remove(resultPath); err != nil {
					return err
				}
				return os.WriteFile(resultPath, []byte("replacement\n"), 0o600)
			},
		},
		{
			name: "delete",
			mutate: func(t *testing.T, resultPath string) error {
				return os.Remove(resultPath)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-result-race-" + tc.name,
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
			guard, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			info, err := guard.Stat()
			if err != nil {
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(guard, info)
			if manifest.ResultIdentity == "" {
				t.Fatal("result identity is unavailable")
			}
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			originalHook := afterRunResultInspect
			defer func() { afterRunResultInspect = originalHook }()
			var hookErr error
			afterRunResultInspect = func() {
				afterRunResultInspect = originalHook
				if runtime.GOOS == "windows" {
					_ = guard.Close()
				}
				hookErr = tc.mutate(t, manifest.ResultPath)
			}
			err = waitForRunExit(input)
			afterRunResultInspect = originalHook
			if hookErr != nil {
				t.Fatalf("mutate result after inspection: %v", hookErr)
			}
			if err == nil || !strings.Contains(err.Error(), "before manifest write") {
				t.Fatalf("waitForRunExit result race error = %v, want pre-write validation refusal", err)
			}
			data, readErr := os.ReadFile(manifest.ManifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var persisted RunManifest
			if unmarshalErr := json.Unmarshal(data, &persisted); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher published terminal state after result changed: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsChangedResultIdentityBinding(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*string)
	}{
		{name: "dropped", mutate: func(identity *string) { *identity = "" }},
		{name: "changed", mutate: func(identity *string) { *identity = "replacement-identity" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-result-binding-" + tc.name,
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
			file, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			info, err := file.Stat()
			if err != nil {
				_ = file.Close()
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(file, info)
			_ = file.Close()
			if manifest.ResultIdentity == "" {
				t.Fatal("result identity is unavailable")
			}
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			changed := manifest
			tc.mutate(&changed.ResultIdentity)
			encoded, err := json.MarshalIndent(changed, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest result binding changed after launch") {
				t.Fatalf("waitForRunExit changed result identity error = %v, want result binding refusal", err)
			}
			data, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.Status != "running" || persisted.ResultIdentity != changed.ResultIdentity || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher accepted changed result identity binding: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsChangedResultSealBinding(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-seal-binding",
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
	file, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(file, info)
	_ = file.Close()
	if manifest.ResultIdentity == "" {
		t.Fatal("result identity is unavailable")
	}
	manifest.ResultSealRequired = true
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	if !input.ResultSealRequired {
		t.Fatal("watcher input did not preserve the launch-time seal requirement")
	}
	changed := manifest
	changed.ResultSealRequired = false
	encoded, err := json.MarshalIndent(changed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForRunExit(input); err == nil || !strings.Contains(err.Error(), "run manifest result seal binding changed after launch") {
		t.Fatalf("waitForRunExit changed seal binding error = %v, want seal binding refusal", err)
	}
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "running" || persisted.ResultSealRequired || persisted.ResultSHA256 != "" {
		t.Fatalf("watcher accepted changed result seal binding: %+v", persisted)
	}
}

func TestRunExitWatcherRejectsResultChangeDuringTerminalRevalidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, resultPath string) error
	}{
		{
			name: "replace",
			mutate: func(t *testing.T, resultPath string) error {
				if err := os.Remove(resultPath); err != nil {
					return err
				}
				return os.WriteFile(resultPath, []byte("replacement\n"), 0o600)
			},
		},
		{
			name: "delete",
			mutate: func(t *testing.T, resultPath string) error {
				return os.Remove(resultPath)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-revalidation-race-" + tc.name,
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
			guard, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			info, err := guard.Stat()
			if err != nil {
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(guard, info)
			if manifest.ResultIdentity == "" {
				t.Fatal("result identity is unavailable")
			}
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			originalHook := afterRunResultFileStat
			defer func() { afterRunResultFileStat = originalHook }()
			statCalls := 0
			var hookErr error
			afterRunResultFileStat = func() {
				statCalls++
				if statCalls == 2 {
					afterRunResultFileStat = originalHook
					if runtime.GOOS == "windows" {
						_ = guard.Close()
					}
					hookErr = tc.mutate(t, manifest.ResultPath)
				}
			}
			err = waitForRunExit(input)
			afterRunResultFileStat = originalHook
			if hookErr != nil {
				t.Fatalf("mutate result during revalidation: %v", hookErr)
			}
			if err == nil || !strings.Contains(err.Error(), "before manifest write") {
				t.Fatalf("waitForRunExit revalidation race error = %v, want pre-write validation refusal", err)
			}
			data, readErr := os.ReadFile(manifest.ManifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var persisted RunManifest
			if unmarshalErr := json.Unmarshal(data, &persisted); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher published terminal state after revalidation race: %+v", persisted)
			}
		})
	}
}

func TestManualRefreshReconcilesEmptyOrdinaryReservation(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "manual-empty-reconcile",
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
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(file, info)
	_ = file.Close()
	if manifest.ResultIdentity == "" {
		t.Fatal("result identity is unavailable")
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if err != nil {
		t.Fatalf("manual status refresh failed: %v", err)
	}
	if status.Manifest == nil || status.Manifest.Status != "exited" {
		t.Fatalf("manual status refresh = %+v, want exited", status.Manifest)
	}
	if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("manual refresh left empty reservation behind: stat err=%v", err)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external after manual refresh\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("external completion after manual refresh failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("external completion status = %q, want completed", completed.StatusAfter)
	}
}

func TestRunExitWatcherWaitsForSupervisorExitBeforeRefresh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses sh helper processes")
	}
	executor := exec.Command("sh", "-c", "sleep 0.1")
	if err := executor.Start(); err != nil {
		t.Fatal(err)
	}
	supervisor := exec.Command("sh", "-c", "sleep 0.7")
	if err := supervisor.Start(); err != nil {
		_ = executor.Process.Kill()
		_ = executor.Wait()
		t.Fatal(err)
	}
	executorPID := executor.Process.Pid
	supervisorPID := supervisor.Process.Pid
	executorIdentity := RunProcessIdentity(executorPID)
	supervisorIdentity := RunProcessIdentity(supervisorPID)
	if executorIdentity == "" || supervisorIdentity == "" {
		_ = executor.Process.Kill()
		_ = supervisor.Process.Kill()
		_ = executor.Wait()
		_ = supervisor.Wait()
		t.Skip("process identity capture is not available on this platform")
	}
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-waits-supervisor",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		_ = executor.Process.Kill()
		_ = supervisor.Process.Kill()
		_ = executor.Wait()
		_ = supervisor.Wait()
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PID = executorPID
	manifest.PIDIdentity = executorIdentity
	manifest.SupervisorPID = supervisorPID
	manifest.SupervisorPIDIdentity = supervisorIdentity
	writeRunTestFile(t, manifest.ResultPath, "done\n")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	input := exitWatchInput(t, manifest, executorPID, executorIdentity, 10*time.Millisecond)
	input.SupervisorPID = supervisorPID
	input.SupervisorPIDIdentity = supervisorIdentity
	waitDone := make(chan error, 1)
	go func() { waitDone <- waitForRunExit(input) }()
	time.Sleep(300 * time.Millisecond)
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var whileSupervisorRunning RunManifest
	if err := json.Unmarshal(data, &whileSupervisorRunning); err != nil {
		t.Fatal(err)
	}
	if whileSupervisorRunning.Status != "running" {
		_ = executor.Process.Kill()
		_ = supervisor.Process.Kill()
		_ = executor.Wait()
		_ = supervisor.Wait()
		t.Fatalf("watcher refreshed before supervisor finalized: %+v", whileSupervisorRunning)
	}
	if err := <-waitDone; err != nil {
		_ = executor.Process.Kill()
		_ = supervisor.Process.Kill()
		_ = executor.Wait()
		_ = supervisor.Wait()
		t.Fatalf("waitForRunExit returned error: %v", err)
	}
	_ = executor.Wait()
	_ = supervisor.Wait()
	data, err = os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.ResultSHA256 == "" {
		t.Fatalf("watcher did not complete after supervisor exit: %+v", persisted)
	}
}

func TestRunExitWatcherRejectsConcurrentManifestUpdateDuringTerminalRevalidation(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-manifest-race-revalidation",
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
	guard, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	info, err := guard.Stat()
	if err != nil {
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(guard, info)
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	originalHook := afterRunResultFileStat
	defer func() { afterRunResultFileStat = originalHook }()
	statCalls := 0
	var hookErr error
	newer := manifest
	newer.Status = "completed"
	newer.FinishedAt = "2027-01-02T00:00:00Z"
	newer.ResultSHA256 = sha256HexBytes([]byte("done\n"))
	newerData, err := json.MarshalIndent(newer, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	newerData = append(newerData, '\n')
	afterRunResultFileStat = func() {
		statCalls++
		if statCalls == 2 {
			afterRunResultFileStat = originalHook
			hookErr = os.WriteFile(manifest.ManifestPath, newerData, 0o600)
		}
	}
	err = waitForRunExit(input)
	afterRunResultFileStat = originalHook
	if hookErr != nil {
		t.Fatalf("write newer manifest during revalidation: %v", hookErr)
	}
	if err == nil || !strings.Contains(err.Error(), "run manifest changed during watcher refresh") {
		t.Fatalf("waitForRunExit manifest race error = %v, want manifest change refusal", err)
	}
	data, readErr := os.ReadFile(manifest.ManifestPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(data, newerData) {
		t.Fatalf("watcher overwrote newer manifest: got %s want %s", data, newerData)
	}
}

func TestRunExitWatcherRejectsSealChangeDuringTerminalRevalidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(sealPath string) error
	}{
		{
			name: "remove",
			mutate: func(sealPath string) error {
				return os.Remove(sealPath)
			},
		},
		{
			name: "change exit code",
			mutate: func(sealPath string) error {
				data, err := json.MarshalIndent(runResultSeal{
					SchemaVersion: runResultSealSchemaVersion,
					Identity:      "seal-identity",
					Size:          5,
					SHA256:        sha256HexBytes([]byte("done\n")),
					ExitCode:      7,
				}, "", "  ")
				if err != nil {
					return err
				}
				return os.WriteFile(sealPath, append(data, '\n'), 0o600)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-seal-race-" + strings.ReplaceAll(tc.name, " ", "-"),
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
			guard, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			info, err := guard.Stat()
			if err != nil {
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(guard, info)
			manifest.ResultSealRequired = true
			sealPath := filepath.Join(filepath.Dir(manifest.ManifestPath), runResultSealName)
			sealData, err := json.MarshalIndent(runResultSeal{
				SchemaVersion: runResultSealSchemaVersion,
				Identity:      manifest.ResultIdentity,
				Size:          info.Size(),
				SHA256:        sha256HexBytes([]byte("done\n")),
				ExitCode:      0,
			}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sealPath, append(sealData, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			originalHook := afterRunResultFileStat
			defer func() { afterRunResultFileStat = originalHook }()
			statCalls := 0
			var hookErr error
			afterRunResultFileStat = func() {
				statCalls++
				if statCalls == 2 {
					afterRunResultFileStat = originalHook
					hookErr = tc.mutate(sealPath)
				}
			}
			err = waitForRunExit(input)
			afterRunResultFileStat = originalHook
			if hookErr != nil {
				t.Fatalf("mutate seal during revalidation: %v", hookErr)
			}
			if err == nil || !strings.Contains(err.Error(), "run result seal changed during inspection") {
				t.Fatalf("waitForRunExit seal race error = %v, want seal change refusal", err)
			}
			data, readErr := os.ReadFile(manifest.ManifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var persisted RunManifest
			if unmarshalErr := json.Unmarshal(data, &persisted); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher published terminal state after seal change: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherRejectsWhitespaceResultChangeBeforeTerminalWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(resultPath string) error
	}{
		{
			name: "delete",
			mutate: func(resultPath string) error {
				return os.Remove(resultPath)
			},
		},
		{
			name: "change content",
			mutate: func(resultPath string) error {
				return os.WriteFile(resultPath, []byte("done\n"), 0o600)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "watch-whitespace-race-" + strings.ReplaceAll(tc.name, " ", "-"),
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
			writeRunTestFile(t, manifest.ResultPath, "\n")
			guard, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			info, err := guard.Stat()
			if err != nil {
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(guard, info)
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
			originalHook := afterRunResultInspect
			defer func() { afterRunResultInspect = originalHook }()
			var hookErr error
			afterRunResultInspect = func() {
				afterRunResultInspect = originalHook
				if runtime.GOOS == "windows" {
					_ = guard.Close()
				}
				hookErr = tc.mutate(manifest.ResultPath)
			}
			err = waitForRunExit(input)
			afterRunResultInspect = originalHook
			if hookErr != nil {
				t.Fatalf("mutate whitespace result: %v", hookErr)
			}
			if err == nil || !strings.Contains(err.Error(), "before manifest write") {
				t.Fatalf("waitForRunExit whitespace race error = %v, want pre-write refusal", err)
			}
			data, readErr := os.ReadFile(manifest.ManifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var persisted RunManifest
			if unmarshalErr := json.Unmarshal(data, &persisted); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if persisted.Status != "running" || persisted.FinishedAt != "" || persisted.ResultSHA256 != "" {
				t.Fatalf("watcher published terminal state after whitespace result change: %+v", persisted)
			}
		})
	}
}

func TestRunExitWatcherSkipsExternallyCompletedManifestBeforeResultBindingCheck(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-external-complete-before-wake",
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
	manifest.ResultIdentity = "original-reservation-identity"
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	writeRunTestFile(t, manifest.ResultPath, "external\n")
	completed := manifest
	completed.Status = "completed"
	completed.FinishedAt = "2027-01-02T01:00:00Z"
	completed.ResultIdentity = "external-result-identity"
	completed.ResultSHA256 = sha256HexBytes([]byte("external\n"))
	encoded, err := json.MarshalIndent(completed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForRunExit(input); err != nil {
		t.Fatalf("waitForRunExit returned error for externally completed manifest: %v", err)
	}
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, encoded) {
		t.Fatalf("watcher changed externally completed manifest: got %s want %s", data, encoded)
	}
}

func TestRunCompleteDryRunPreservesEmptyOrdinaryReservation(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-dry-run-reservation",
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
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(file, info)
	_ = file.Close()
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("dry-run completion failed: %v", err)
	}
	if !preview.DryRun || preview.Applied {
		t.Fatalf("dry-run completion report = %+v", preview)
	}
	wantDigest := sha256HexBytes([]byte("external result\n"))
	if preview.Manifest.ResultIdentity != "" || preview.Manifest.ResultSHA256 != wantDigest || preview.ResultSHA256 != wantDigest {
		t.Fatalf("dry-run projected manifest = %+v digest=%q, want cleared identity and proposed digest %s", preview.Manifest, preview.ResultSHA256, wantDigest)
	}
	reservationInfo, err := os.Stat(manifest.ResultPath)
	if err != nil {
		t.Fatalf("dry-run removed empty reservation: %v", err)
	}
	if reservationInfo.Size() != 0 {
		t.Fatalf("dry-run changed reservation size to %d", reservationInfo.Size())
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, encoded) {
		t.Fatalf("dry-run changed manifest: got %s want %s", manifestData, encoded)
	}
	applied, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("apply completion after dry-run failed: %v", err)
	}
	if applied.StatusAfter != "completed" {
		t.Fatalf("apply completion status = %q, want completed", applied.StatusAfter)
	}
	result, err := os.ReadFile(manifest.ResultPath)
	if err != nil || string(result) != "external result\n" {
		t.Fatalf("applied result = %q err=%v", result, err)
	}
}

func TestRunCompleteDryRunPreservesInterruptedResultTransfer(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-dry-run-interrupted-transfer",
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
	partial := []byte("partial result\n")
	writeRunTestFile(t, manifest.ResultPath, string(partial))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferredMarkerName), manifest.ResultIdentity+"\n")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("dry-run completion preview failed: %v", err)
	}
	if !preview.DryRun || preview.Applied {
		t.Fatalf("dry-run completion report = %+v", preview)
	}
	wantDigest := sha256HexBytes([]byte("external result\n"))
	if preview.Manifest.ResultIdentity != "" || preview.Manifest.ResultSHA256 != wantDigest || preview.ResultSHA256 != wantDigest {
		t.Fatalf("dry-run projected manifest = %+v digest=%q, want cleared identity and proposed digest %s", preview.Manifest, preview.ResultSHA256, wantDigest)
	}
	result, err := os.ReadFile(manifest.ResultPath)
	if err != nil {
		t.Fatalf("dry-run removed partial reservation: %v", err)
	}
	if !bytes.Equal(result, partial) {
		t.Fatalf("dry-run changed partial reservation to %q", result)
	}
	for _, name := range []string{runResultTransferMarkerName, runResultTransferredMarkerName} {
		if _, err := os.Stat(filepath.Join(runDirPath, name)); err != nil {
			t.Fatalf("dry-run removed transfer marker %s: %v", name, err)
		}
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, encoded) {
		t.Fatalf("dry-run changed manifest: got %s want %s", manifestData, encoded)
	}
	applied, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("apply completion after interrupted transfer failed: %v", err)
	}
	if applied.StatusAfter != "completed" {
		t.Fatalf("apply completion status = %q, want completed", applied.StatusAfter)
	}
	appliedResult, err := os.ReadFile(manifest.ResultPath)
	if err != nil || string(appliedResult) != "external result\n" {
		t.Fatalf("applied result = %q err=%v", appliedResult, err)
	}
	for _, name := range []string{runResultTransferMarkerName, runResultTransferredMarkerName} {
		if _, err := os.Stat(filepath.Join(runDirPath, name)); !os.IsNotExist(err) {
			t.Fatalf("apply completion left transfer marker %s: %v", name, err)
		}
	}
}

func TestRunCompleteRejectsVerifiedInterruptedTransferWithoutCleanup(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dryRun bool
		apply  bool
	}{
		{name: "dry-run", dryRun: true},
		{name: "apply", apply: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "complete-verified-interrupted-" + tc.name,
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
			manifest.ResultSealRequired = true
			partial := []byte("partial verified result\n")
			writeRunTestFile(t, manifest.ResultPath, string(partial))
			resultFile, err := os.Open(manifest.ResultPath)
			if err != nil {
				t.Fatal(err)
			}
			resultInfo, err := resultFile.Stat()
			if err != nil {
				_ = resultFile.Close()
				t.Fatal(err)
			}
			manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
			_ = resultFile.Close()
			runDirPath := filepath.Dir(manifest.ManifestPath)
			writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
			sealData, err := json.Marshal(runResultSeal{
				SchemaVersion: runResultSealSchemaVersion,
				Identity:      manifest.ResultIdentity,
				Size:          int64(len(partial)),
				SHA256:        sha256HexBytes(partial),
				ExitCode:      0,
			})
			if err != nil {
				t.Fatal(err)
			}
			writeRunTestFile(t, filepath.Join(runDirPath, runResultSealName), string(sealData))
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			encoded = append(encoded, '\n')
			if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = BuildRunCompleteReport(RunCompleteInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     manifest.RunID,
				StateRoot: stateRoot,
				Result:    []byte("external result\n"),
				DryRun:    tc.dryRun,
				Apply:     tc.apply,
			})
			if err == nil || !strings.Contains(err.Error(), "verified result storage") {
				t.Fatalf("verified interrupted completion error = %v, want verified storage refusal", err)
			}
			result, err := os.ReadFile(manifest.ResultPath)
			if err != nil || !bytes.Equal(result, partial) {
				t.Fatalf("rejected completion changed partial result to %q err=%v", result, err)
			}
			if _, err := os.Stat(filepath.Join(runDirPath, runResultSealName)); err != nil {
				t.Fatalf("rejected completion removed seal: %v", err)
			}
			if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); err != nil {
				t.Fatalf("rejected completion removed pending marker: %v", err)
			}
			manifestData, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(manifestData, encoded) {
				t.Fatalf("rejected completion changed manifest: got %s want %s", manifestData, encoded)
			}
		})
	}
}

func TestRefreshRunManifestWaitsForLiveSupervisor(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "refresh-live-supervisor",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PID = 424242
	manifest.PIDIdentity = "executor-identity"
	manifest.SupervisorPID = 525252
	manifest.SupervisorPIDIdentity = "supervisor-identity"
	manifest.ResultSealRequired = true
	writeRunTestFile(t, manifest.ResultPath, "done\n")
	oldRunning := runProcessRunning
	defer func() { runProcessRunning = oldRunning }()
	runProcessRunning = func(pid int, identity string) bool {
		return pid == 525252 && identity == "supervisor-identity"
	}
	refreshed, _, _, err := refreshRunManifestObserved(manifest, time.Now().UTC(), inspectRunResult)
	if err != nil {
		t.Fatalf("refresh while supervisor alive failed: %v", err)
	}
	if refreshed.Status != "running" {
		t.Fatalf("refresh while supervisor alive status = %q, want running", refreshed.Status)
	}
	runProcessRunning = func(int, string) bool { return false }
	if _, _, _, err := refreshRunManifestObserved(manifest, time.Now().UTC(), inspectRunResult); err == nil || !strings.Contains(err.Error(), "missing supervisor seal") {
		t.Fatalf("refresh after supervisor exit error = %v, want missing seal refusal", err)
	}
}

func TestBindManifestDoesNotMutateSourceCommand(t *testing.T) {
	stateRoot := t.TempDir()
	physicalRuns := filepath.Join(t.TempDir(), "reviews")
	if err := os.MkdirAll(physicalRuns, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(physicalRuns, filepath.Join(stateRoot, "runs")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-command-copy",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	original := start.Manifest
	originalResultArg := ""
	for _, arg := range original.Command {
		if arg == original.ResultPath {
			originalResultArg = arg
		}
	}
	if originalResultArg == "" {
		t.Fatalf("prepared command did not reference result path: %+v", original.Command)
	}
	binding, err := BindRunExitWatcher(original)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	bound := binding.BindManifest(original)
	if bound.ResultPath == original.ResultPath {
		t.Fatalf("bound result path did not change: %q", bound.ResultPath)
	}
	for _, arg := range original.Command {
		if arg == bound.ResultPath {
			t.Fatalf("source manifest command was mutated to bound result path: %+v", original.Command)
		}
	}
	foundOriginalArg := false
	for _, arg := range original.Command {
		if arg == originalResultArg {
			foundOriginalArg = true
		}
	}
	if !foundOriginalArg || original.ResultPath != start.Manifest.ResultPath {
		t.Fatalf("source manifest changed during BindManifest: %+v", original)
	}
	foundBoundArg := false
	for _, arg := range bound.Command {
		if arg == bound.ResultPath {
			foundBoundArg = true
		}
	}
	if !foundBoundArg {
		t.Fatalf("bound command did not reference bound result path: %+v", bound.Command)
	}
}

func TestReloadLockedRunManifestPreservesLaunchAnchor(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-reload-anchor",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := BindRunExitWatcher(start.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	bound := binding.BindManifest(start.Manifest)
	if err := WriteRunManifest(bound); err != nil {
		t.Fatal(err)
	}
	unlock, err := LockRunManifest(bound)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	reloaded, err := ReloadLockedRunManifest(bound)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.launchAnchor != bound.launchAnchor {
		t.Fatalf("reloaded manifest dropped the launch anchor")
	}
	if err := reloaded.VerifyRunLaunchBinding(); err != nil {
		t.Fatalf("reloaded launch binding is invalid: %v", err)
	}
}

func TestRunExitWatcherBindingRejectsDirectoryReplacedBeforePublication(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-binding-replaced",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	binding, err := BindRunExitWatcher(manifest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	bound := binding.BindManifest(manifest)
	physicalRunDir := filepath.Dir(binding.ManifestPath)
	originalDir := physicalRunDir + "-original"
	if err := os.Rename(physicalRunDir, originalDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(physicalRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	published := bound
	published.Status = "running"
	published.PID = 999999
	published.PIDIdentity = "test-identity"
	if err := WriteRunManifest(published); err == nil {
		t.Fatal("WriteRunManifest published into a replaced run directory")
	}
	if _, err := os.Stat(filepath.Join(physicalRunDir, "manifest.json")); !os.IsNotExist(err) {
		t.Fatalf("replacement directory received a manifest: err=%v", err)
	}
	originalData, err := os.ReadFile(filepath.Join(originalDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var originalPersisted RunManifest
	if err := json.Unmarshal(originalData, &originalPersisted); err != nil {
		t.Fatal(err)
	}
	if originalPersisted.Status != "prepared" {
		t.Fatalf("blocked publication changed the bound original manifest: %+v", originalPersisted)
	}
	writeRunTestFile(t, published.ResultPath, "replacement\n")
	encoded, err := json.MarshalIndent(published, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(published.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := binding.VerifyPublished(published, published.PID); err == nil {
		t.Fatal("VerifyPublished accepted a replaced run directory")
	}
}

func TestRunExitWatcherCommandRejectsMissingInputs(t *testing.T) {
	valid := []string{
		"--manifest-path", filepath.Join(t.TempDir(), "manifest.json"),
		"--dir-identity", "test-dir-identity",
		"--id", "run-id",
		"--repo", "StatPan/gira",
		"--ticket", "1082",
		"--pid", "999999",
		"--pid-identity", "test-process-identity",
		"--result-identity", "test-result-identity",
		"--poll-interval", "1ms",
	}
	without := func(flagName string) []string {
		out := make([]string, 0, len(valid))
		for i := 0; i < len(valid); i++ {
			if valid[i] == flagName {
				i++
				continue
			}
			out = append(out, valid[i])
		}
		return out
	}
	cases := [][]string{
		{},
		{"--id", "only-id"},
		{"unexpected"},
		without("--manifest-path"),
		without("--dir-identity"),
		without("--id"),
		without("--repo"),
		without("--ticket"),
		without("--pid-identity"),
	}
	if VerifiedExecutorSupported() {
		cases = append(cases, without("--result-identity"))
	}
	for _, args := range cases {
		if code := RunExitWatcher(args); code != 2 {
			t.Fatalf("RunExitWatcher(%v) = %d, want 2", args, code)
		}
	}
	missing := filepath.Join(t.TempDir(), "runs", "missing-run", "manifest.json")
	if code := RunExitWatcher([]string{
		"--manifest-path", missing,
		"--dir-identity", "test-dir-identity",
		"--id", "missing-run",
		"--repo", "StatPan/gira",
		"--ticket", "1082",
		"--pid", "999999",
		"--pid-identity", "test-process-identity",
		"--result-identity", "test-result-identity",
		"--poll-interval", "1ms",
	}); code != 1 {
		t.Fatalf("RunExitWatcher missing run = %d, want 1", code)
	}
}

func TestRunCompleteAllowsOrdinaryRunningManifestWithoutRecordedProcess(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-running-without-process",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if manifest.Status != "running" || manifest.PID != 0 || manifest.SupervisorPID != 0 {
		t.Fatalf("fixture manifest = %+v, want running without process bindings", manifest)
	}
	result := []byte("external result for processless manifest\n")
	preview, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    result,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("dry-run completion of running manifest without PID failed: %v", err)
	}
	if !preview.DryRun || preview.StatusBefore != "running" || preview.StatusAfter != "completed" {
		t.Fatalf("dry-run completion preview = %+v", preview)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    result,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("completion of running manifest without PID failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("completion status = %q, want completed", completed.StatusAfter)
	}
	stored, err := os.ReadFile(manifest.ResultPath)
	if err != nil || !bytes.Equal(stored, result) {
		t.Fatalf("stored result = %q err=%v", stored, err)
	}
	status, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if err != nil {
		t.Fatalf("refresh after processless completion failed: %v", err)
	}
	if status.Manifest == nil || status.Manifest.Status != "completed" {
		t.Fatalf("refreshed manifest = %+v, want completed", status.Manifest)
	}
}

func TestRunExitWatcherRejectsManifestRebindDuringTransferLivenessProbe(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-rebind-during-liveness-probe",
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
	partial := []byte("partial result\n")
	writeRunTestFile(t, manifest.ResultPath, string(partial))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	rebound := manifest
	rebound.PID = 555555
	rebound.PIDIdentity = "rebound-live-process"
	reboundEncoded, err := json.MarshalIndent(rebound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	reboundEncoded = append(reboundEncoded, '\n')
	previous := runProcessRunning
	t.Cleanup(func() { runProcessRunning = previous })
	calls := 0
	var rebindErr error
	runProcessRunning = func(pid int, identity string) bool {
		calls++
		if calls == 2 {
			rebindErr = os.WriteFile(manifest.ManifestPath, reboundEncoded, 0o600)
		}
		return false
	}
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	err = waitForRunExit(input)
	if rebindErr != nil {
		t.Fatalf("rebind manifest during liveness probe: %v", rebindErr)
	}
	if calls < 2 {
		t.Fatalf("liveness probe calls = %d, want at least 2", calls)
	}
	if err == nil || !strings.Contains(err.Error(), "before interrupted transfer cleanup") {
		t.Fatalf("waitForRunExit liveness rebinding error = %v, want transfer cleanup verification refusal", err)
	}
	data, err := os.ReadFile(manifest.ResultPath)
	if err != nil {
		t.Fatalf("rebound watcher removed partial reservation: %v", err)
	}
	if !bytes.Equal(data, partial) {
		t.Fatalf("rebound watcher changed partial reservation to %q", data)
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); err != nil {
		t.Fatalf("rebound watcher removed pending transfer marker: %v", err)
	}
	if manifestData, err := os.ReadFile(manifest.ManifestPath); err != nil {
		t.Fatal(err)
	} else if !bytes.Equal(manifestData, reboundEncoded) {
		t.Fatalf("rebound watcher changed the replacement manifest: got %s want %s", manifestData, reboundEncoded)
	}
}

func TestManualRefreshRejectsResultCreatedAfterInspection(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "manual-refresh-result-race",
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
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	lateResult := []byte("late external result\n")
	oldRunning := runProcessRunning
	oldInspect := afterRunResultInspect
	t.Cleanup(func() {
		runProcessRunning = oldRunning
		afterRunResultInspect = oldInspect
	})
	runProcessRunning = func(int, string) bool { return false }
	var writeErr error
	afterRunResultInspect = func() {
		afterRunResultInspect = func() {}
		writeErr = os.WriteFile(manifest.ResultPath, lateResult, 0o600)
	}
	status, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if writeErr != nil {
		t.Fatalf("create late result after inspection: %v", writeErr)
	}
	if err == nil || !strings.Contains(err.Error(), "before manifest write") {
		t.Fatalf("manual refresh result race error = %v status=%+v, want pre-write validation refusal", err, status)
	}
	persistedData, readErr := os.ReadFile(manifest.ManifestPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(persistedData, encoded) {
		t.Fatalf("manual refresh published a stale terminal manifest: got %s want %s", persistedData, encoded)
	}
	stored, readErr := os.ReadFile(manifest.ResultPath)
	if readErr != nil || !bytes.Equal(stored, lateResult) {
		t.Fatalf("late result = %q err=%v", stored, readErr)
	}
}

func TestRunExitWatcherPreservesReplacementSealAfterValidation(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-replace-seal-after-validation",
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
	manifest.ResultIdentity = "test-result-identity"
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	sealData, err := json.MarshalIndent(runResultSeal{
		SchemaVersion: runResultSealSchemaVersion,
		Identity:      manifest.ResultIdentity,
		Size:          0,
		SHA256:        strings.Repeat("0", 64),
		ExitCode:      0,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	sealData = append(sealData, '\n')
	sealPath := filepath.Join(runDirPath, runResultSealName)
	if err := os.WriteFile(sealPath, sealData, 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := afterRunResultSealRead
	t.Cleanup(func() { afterRunResultSealRead = previous })
	replaced := false
	var replaceErr error
	afterRunResultSealRead = func() {
		if replaced {
			return
		}
		replaced = true
		if err := os.Remove(sealPath); err != nil {
			replaceErr = err
			return
		}
		replaceErr = os.WriteFile(sealPath, sealData, 0o600)
	}
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	err = waitForRunExit(input)
	if replaceErr != nil {
		t.Fatalf("replace seal after validation: %v", replaceErr)
	}
	if !replaced {
		t.Fatal("seal replacement hook did not run")
	}
	if err == nil || !strings.Contains(err.Error(), "interrupted result seal remained after cleanup") {
		t.Fatalf("waitForRunExit seal replacement error = %v, want preserved seal refusal", err)
	}
	current, err := os.ReadFile(sealPath)
	if err != nil {
		t.Fatalf("replacement seal was removed: %v", err)
	}
	if !bytes.Equal(current, sealData) {
		t.Fatalf("replacement seal content = %s, want %s", current, sealData)
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); err != nil {
		t.Fatalf("seal replacement refusal removed pending marker: %v", err)
	}
}

func TestRunExitWatcherPreservesReplacementMarkerDuringCleanup(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "watch-replace-marker-during-cleanup",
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
	manifest.ResultIdentity = "test-result-identity"
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	completePath := filepath.Join(runDirPath, runResultTransferredMarkerName)
	if err := os.WriteFile(completePath, []byte("original-marker-identity\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	rebound := manifest
	rebound.PID = 555555
	rebound.PIDIdentity = "rebound-live-process"
	reboundEncoded, err := json.MarshalIndent(rebound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	reboundEncoded = append(reboundEncoded, '\n')
	pendingPath := filepath.Join(runDirPath, runResultTransferMarkerName)
	replacementMarker := []byte("replacement-pending-marker\n")
	previous := afterRunResultTransferMarkerRemoval
	t.Cleanup(func() { afterRunResultTransferMarkerRemoval = previous })
	mutated := false
	var mutateErr error
	afterRunResultTransferMarkerRemoval = func(name string) {
		if mutated || name != runResultTransferredMarkerName {
			return
		}
		mutated = true
		if err := os.WriteFile(manifest.ManifestPath, reboundEncoded, 0o600); err != nil {
			mutateErr = err
			return
		}
		if err := os.Remove(pendingPath); err != nil {
			mutateErr = err
			return
		}
		mutateErr = os.WriteFile(pendingPath, replacementMarker, 0o600)
	}
	input := exitWatchInput(t, manifest, manifest.PID, manifest.PIDIdentity, 10*time.Millisecond)
	err = waitForRunExit(input)
	if mutateErr != nil {
		t.Fatalf("replace manifest and pending marker during cleanup: %v", mutateErr)
	}
	if !mutated {
		t.Fatal("marker replacement hook did not run")
	}
	if err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("waitForRunExit marker replacement error = %v, want marker identity refusal", err)
	}
	current, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatalf("replacement pending marker was removed: %v", err)
	}
	if !bytes.Equal(current, replacementMarker) {
		t.Fatalf("replacement pending marker content = %s, want %s", current, replacementMarker)
	}
	if _, err := os.Stat(completePath); !os.IsNotExist(err) {
		t.Fatalf("completion marker was not removed before pending marker cleanup: %v", err)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, reboundEncoded) {
		t.Fatalf("marker cleanup refusal changed replacement manifest")
	}
}

func TestRunCompleteRecoversInterruptedEmptyOutputCommit(t *testing.T) {
	for _, tc := range []struct {
		name          string
		resultPresent bool
	}{
		{name: "empty reservation remains", resultPresent: true},
		{name: "empty reservation removed", resultPresent: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "complete-empty-output-commit-" + strings.ReplaceAll(tc.name, " ", "-"),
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
			if tc.resultPresent {
				if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				file, err := os.Open(manifest.ResultPath)
				if err != nil {
					t.Fatal(err)
				}
				info, err := file.Stat()
				if err != nil {
					_ = file.Close()
					t.Fatal(err)
				}
				manifest.ResultIdentity = fileSystemIdentity(file, info)
				_ = file.Close()
			} else {
				manifest.ResultIdentity = "test-reserved-result-identity"
			}
			if manifest.ResultIdentity == "" {
				t.Fatal("result identity is unavailable")
			}
			runDirPath := filepath.Dir(manifest.ManifestPath)
			markerContent := manifest.ResultIdentity + "\n" + sha256HexBytes(nil) + "\n"
			if err := os.WriteFile(filepath.Join(runDirPath, runResultTransferredMarkerName), []byte(markerContent), 0o600); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			preview, err := BuildRunCompleteReport(RunCompleteInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     manifest.RunID,
				StateRoot: stateRoot,
				Result:    []byte("external result after interrupted empty commit\n"),
				DryRun:    true,
			})
			if err != nil {
				t.Fatalf("dry-run preview after interrupted empty-output commit failed: %v", err)
			}
			if !preview.DryRun || preview.Applied || preview.StatusAfter != "completed" {
				t.Fatalf("dry-run preview status = %+v, want completed projection", preview)
			}
			if tc.resultPresent {
				if info, statErr := os.Stat(manifest.ResultPath); statErr != nil || info.Size() != 0 {
					t.Fatalf("dry-run changed empty reservation: info=%v err=%v", info, statErr)
				}
			} else if _, statErr := os.Stat(manifest.ResultPath); !os.IsNotExist(statErr) {
				t.Fatalf("dry-run created result reservation: %v", statErr)
			}
			if _, statErr := os.Stat(filepath.Join(runDirPath, runResultTransferredMarkerName)); statErr != nil {
				t.Fatalf("dry-run removed empty-output completion marker: %v", statErr)
			}
			completed, err := BuildRunCompleteReport(RunCompleteInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     manifest.RunID,
				StateRoot: stateRoot,
				Result:    []byte("external result after interrupted empty commit\n"),
				Apply:     true,
			})
			if err != nil {
				t.Fatalf("external completion after interrupted empty-output commit failed: %v", err)
			}
			if completed.StatusAfter != "completed" {
				t.Fatalf("completion status = %q, want completed", completed.StatusAfter)
			}
			if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferredMarkerName)); !os.IsNotExist(err) {
				t.Fatalf("external completion left empty-output completion marker: %v", err)
			}
			status, err := BuildRunStatusReport(RunSelectInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     manifest.RunID,
				StateRoot: stateRoot,
			})
			if err != nil {
				t.Fatalf("status refresh after external completion failed: %v", err)
			}
			if status.Manifest == nil || status.Manifest.Status != "completed" {
				t.Fatalf("refreshed manifest = %+v, want completed", status.Manifest)
			}
			stored, err := os.ReadFile(manifest.ResultPath)
			if err != nil || string(stored) != "external result after interrupted empty commit\n" {
				t.Fatalf("stored result = %q err=%v", stored, err)
			}
		})
	}
}

func TestRunCompleteRejectsManifestRebindDuringTransferLivenessProbe(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-rebind-during-liveness-probe",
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
	partial := []byte("partial result\n")
	writeRunTestFile(t, manifest.ResultPath, string(partial))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	writeRunTestFile(t, filepath.Join(runDirPath, runResultTransferMarkerName), "")
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	rebound := manifest
	rebound.PID = 555555
	rebound.PIDIdentity = "rebound-live-process"
	reboundEncoded, err := json.MarshalIndent(rebound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	reboundEncoded = append(reboundEncoded, '\n')
	previous := runProcessRunning
	t.Cleanup(func() { runProcessRunning = previous })
	calls := 0
	var rebindErr error
	runProcessRunning = func(pid int, identity string) bool {
		calls++
		if calls == 3 {
			rebindErr = os.WriteFile(manifest.ManifestPath, reboundEncoded, 0o600)
		}
		return false
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		Apply:     true,
	})
	if rebindErr != nil {
		t.Fatalf("rebind manifest during liveness probe: %v", rebindErr)
	}
	if calls < 3 {
		t.Fatalf("liveness probe calls = %d, want at least 3", calls)
	}
	if err == nil || !strings.Contains(err.Error(), "run manifest changed during completion cleanup") {
		t.Fatalf("external completion rebind error = %v, want manifest validation refusal", err)
	}
	data, err := os.ReadFile(manifest.ResultPath)
	if err != nil {
		t.Fatalf("rebound completion removed partial reservation: %v", err)
	}
	if !bytes.Equal(data, partial) {
		t.Fatalf("rebound completion changed partial reservation to %q", data)
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultTransferMarkerName)); err != nil {
		t.Fatalf("rebound completion removed pending marker: %v", err)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, reboundEncoded) {
		t.Fatalf("rebound completion changed replacement manifest")
	}
}

func TestRunCompleteRejectsManifestChangeBeforeCompletionPublish(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-manifest-change-before-publish",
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
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	rebound := manifest
	rebound.SafeSummary = "replacement manifest"
	reboundEncoded, err := json.MarshalIndent(rebound, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	reboundEncoded = append(reboundEncoded, '\n')
	previous := afterRunCompleteGuardCheck
	t.Cleanup(func() { afterRunCompleteGuardCheck = previous })
	guardChecks := 0
	var changeErr error
	afterRunCompleteGuardCheck = func() {
		guardChecks++
		if guardChecks == 2 {
			afterRunCompleteGuardCheck = func() {}
			changeErr = os.WriteFile(manifest.ManifestPath, reboundEncoded, 0o600)
		}
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result before manifest change\n"),
		Apply:     true,
	})
	if changeErr != nil {
		t.Fatalf("replace manifest before publication: %v", changeErr)
	}
	if guardChecks < 2 {
		t.Fatalf("completion guard checks = %d, want at least 2 before publication", guardChecks)
	}
	if err == nil || !strings.Contains(err.Error(), "run manifest changed during completion cleanup") {
		t.Fatalf("external completion manifest change error = %v, want publication validation refusal", err)
	}
	if _, statErr := os.Stat(manifest.ResultPath); !os.IsNotExist(statErr) {
		t.Fatalf("refused completion left result behind: %v", statErr)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, reboundEncoded) {
		t.Fatalf("refused completion changed replacement manifest")
	}
}

func TestRunCompleteRejectsTransferMarkerInstalledBeforeCompletionPublish(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-marker-installed-before-publish",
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
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	runDirPath := filepath.Dir(manifest.ManifestPath)
	markerPath := filepath.Join(runDirPath, runResultTransferredMarkerName)
	markerContent := []byte("marker-installed-during-publication\n")
	previous := afterRunCompleteGuardCheck
	t.Cleanup(func() { afterRunCompleteGuardCheck = previous })
	guardChecks := 0
	var installErr error
	afterRunCompleteGuardCheck = func() {
		guardChecks++
		if guardChecks == 2 {
			afterRunCompleteGuardCheck = func() {}
			installErr = os.WriteFile(markerPath, markerContent, 0o600)
		}
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result before marker installation\n"),
		Apply:     true,
	})
	if installErr != nil {
		t.Fatalf("install transfer marker before publication: %v", installErr)
	}
	if guardChecks < 2 {
		t.Fatalf("completion guard checks = %d, want at least 2 before publication", guardChecks)
	}
	if err == nil || !strings.Contains(err.Error(), "result transfer marker") || !strings.Contains(err.Error(), "remains") {
		t.Fatalf("completion marker installation error = %v, want publication validation refusal", err)
	}
	if _, statErr := os.Stat(manifest.ResultPath); !os.IsNotExist(statErr) {
		t.Fatalf("refused completion left result behind: %v", statErr)
	}
	current, readErr := os.ReadFile(markerPath)
	if readErr != nil {
		t.Fatalf("refused completion removed installed marker: %v", readErr)
	}
	if !bytes.Equal(current, markerContent) {
		t.Fatalf("installed marker changed to %q", current)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, encoded) {
		t.Fatalf("refused completion changed manifest")
	}
}

func TestRunCompleteRecoversTransferMarkerCleanupInterruptedBetweenRemovals(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "complete-interrupted-marker-cleanup",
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
	partial := []byte("partial result\n")
	writeRunTestFile(t, manifest.ResultPath, string(partial))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	runDirPath := filepath.Dir(manifest.ManifestPath)
	pendingPath := filepath.Join(runDirPath, runResultTransferMarkerName)
	completePath := filepath.Join(runDirPath, runResultTransferredMarkerName)
	writeRunTestFile(t, pendingPath, "")
	completeContent := manifest.ResultIdentity + "\n" + sha256HexBytes(partial) + "\n"
	if err := os.WriteFile(completePath, []byte(completeContent), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	replacementPending := []byte("interrupted-pending-marker\n")
	previous := afterRunResultTransferMarkerRemoval
	t.Cleanup(func() { afterRunResultTransferMarkerRemoval = previous })
	mutated := false
	var mutateErr error
	afterRunResultTransferMarkerRemoval = func(name string) {
		if mutated || name != runResultTransferredMarkerName {
			return
		}
		mutated = true
		if err := os.Remove(pendingPath); err != nil {
			mutateErr = err
			return
		}
		mutateErr = os.WriteFile(pendingPath, replacementPending, 0o600)
	}
	_, err = BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if mutateErr != nil {
		t.Fatalf("replace pending marker after completion marker removal: %v", mutateErr)
	}
	if !mutated {
		t.Fatal("interrupted cleanup hook did not run")
	}
	if err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("interrupted cleanup error = %v, want marker identity refusal", err)
	}
	if _, err := os.Stat(completePath); !os.IsNotExist(err) {
		t.Fatalf("completion marker was not removed first: %v", err)
	}
	currentPending, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatalf("interrupted cleanup removed pending recovery marker: %v", err)
	}
	if !bytes.Equal(currentPending, replacementPending) {
		t.Fatalf("pending marker after interrupted cleanup = %s, want %s", currentPending, replacementPending)
	}
	if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("interrupted cleanup left partial result: %v", err)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, encoded) {
		t.Fatalf("interrupted cleanup changed manifest on disk")
	}
	afterRunResultTransferMarkerRemoval = func(string) {}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result after interrupted marker cleanup\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("retry external completion after interrupted marker cleanup failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("retry completion status = %q, want completed", completed.StatusAfter)
	}
	for _, name := range []string{runResultTransferMarkerName, runResultTransferredMarkerName} {
		if _, err := os.Stat(filepath.Join(runDirPath, name)); !os.IsNotExist(err) {
			t.Fatalf("retry completion left marker %s: %v", name, err)
		}
	}
	status, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if err != nil {
		t.Fatalf("status refresh after retry completion failed: %v", err)
	}
	if status.Manifest == nil || status.Manifest.Status != "completed" {
		t.Fatalf("retry refreshed manifest = %+v, want completed", status.Manifest)
	}
}

func TestRunStatusRefreshHandlesMissingResultWithTransferCompletionMarker(t *testing.T) {
	t.Run("nonempty committed marker rejects missing result", func(t *testing.T) {
		stateRoot := t.TempDir()
		start, err := BuildRunStartReport(RunStartInput{
			Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1082,
			RunID:     "status-missing-committed-transfer-result",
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
		resultData := []byte("committed output\n")
		writeRunTestFile(t, manifest.ResultPath, string(resultData))
		resultFile, err := os.Open(manifest.ResultPath)
		if err != nil {
			t.Fatal(err)
		}
		resultInfo, err := resultFile.Stat()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
		_ = resultFile.Close()
		runDirPath := filepath.Dir(manifest.ManifestPath)
		markerPath := filepath.Join(runDirPath, runResultTransferredMarkerName)
		markerContent := manifest.ResultIdentity + "\n" + sha256HexBytes(resultData) + "\n"
		if err := os.WriteFile(markerPath, []byte(markerContent), 0o600); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		encoded = append(encoded, '\n')
		if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(manifest.ResultPath); err != nil {
			t.Fatal(err)
		}
		_, err = BuildRunStatusReport(RunSelectInput{
			Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1082,
			RunID:     manifest.RunID,
			StateRoot: stateRoot,
		})
		if err == nil || !strings.Contains(err.Error(), "missing for committed transfer completion marker") {
			t.Fatalf("missing committed result refresh error = %v, want committed marker refusal", err)
		}
		current, readErr := os.ReadFile(markerPath)
		if readErr != nil || string(current) != markerContent {
			t.Fatalf("missing committed result refresh changed marker to %q err=%v", current, readErr)
		}
	})

	t.Run("empty digest marker allows exited recovery", func(t *testing.T) {
		stateRoot := t.TempDir()
		start, err := BuildRunStartReport(RunStartInput{
			Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1082,
			RunID:     "status-missing-empty-transfer-result",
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
		manifest.ResultIdentity = "test-reserved-empty-identity"
		runDirPath := filepath.Dir(manifest.ManifestPath)
		markerPath := filepath.Join(runDirPath, runResultTransferredMarkerName)
		markerContent := manifest.ResultIdentity + "\n" + sha256HexBytes(nil) + "\n"
		if err := os.WriteFile(markerPath, []byte(markerContent), 0o600); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		status, err := BuildRunStatusReport(RunSelectInput{
			Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1082,
			RunID:     manifest.RunID,
			StateRoot: stateRoot,
		})
		if err != nil {
			t.Fatalf("missing empty result refresh failed: %v", err)
		}
		if status.Manifest == nil || status.Manifest.Status != "exited" {
			t.Fatalf("missing empty result manifest = %+v, want exited", status.Manifest)
		}
		if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
			t.Fatalf("empty completion marker recovery left marker: %v", statErr)
		}
	})
}

func TestRunStatusRefreshRejectsTruncatedExitedWhitespaceResultWithMarker(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "status-exited-truncated-whitespace-result",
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
	whitespace := []byte("   \n")
	writeRunTestFile(t, manifest.ResultPath, string(whitespace))
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, resultInfo)
	_ = resultFile.Close()
	manifest.Status = "exited"
	manifest.ResultSHA256 = ""
	runDirPath := filepath.Dir(manifest.ManifestPath)
	markerPath := filepath.Join(runDirPath, runResultTransferredMarkerName)
	markerContent := manifest.ResultIdentity + "\n" + sha256HexBytes(whitespace) + "\n"
	if err := os.WriteFile(markerPath, []byte(markerContent), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
	})
	if err == nil || !strings.Contains(err.Error(), "refusing cleanup") {
		t.Fatalf("truncated exited whitespace result refresh error = %v, want marker incompatibility refusal", err)
	}
	if info, statErr := os.Stat(manifest.ResultPath); statErr != nil {
		t.Fatalf("incompatible marker cleanup removed truncated reservation: %v", statErr)
	} else if info.Size() != 0 {
		t.Fatalf("truncated reservation size changed to %d", info.Size())
	}
	current, readErr := os.ReadFile(markerPath)
	if readErr != nil || string(current) != markerContent {
		t.Fatalf("incompatible marker cleanup changed marker to %q err=%v", current, readErr)
	}
	manifestData, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifestData, encoded) {
		t.Fatalf("incompatible marker cleanup changed exited manifest")
	}
}

func TestRunCompleteRefusesStaleTransferCompletionMarker(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dryRun bool
		apply  bool
	}{
		{name: "dry-run", dryRun: true},
		{name: "apply", apply: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     "complete-stale-transfer-marker-" + tc.name,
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
			manifest.ResultIdentity = "test-result-identity"
			runDirPath := filepath.Dir(manifest.ManifestPath)
			completePath := filepath.Join(runDirPath, runResultTransferredMarkerName)
			completeContent := manifest.ResultIdentity + "\n" + sha256HexBytes([]byte("old nonempty result\n")) + "\n"
			if err := os.WriteFile(completePath, []byte(completeContent), 0o600); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			encoded = append(encoded, '\n')
			if err := os.WriteFile(manifest.ManifestPath, encoded, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = BuildRunCompleteReport(RunCompleteInput{
				Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				RunID:     manifest.RunID,
				StateRoot: stateRoot,
				Result:    []byte("external result must not publish over stale marker\n"),
				DryRun:    tc.dryRun,
				Apply:     tc.apply,
			})
			if err == nil ||
				(!strings.Contains(err.Error(), "missing for committed transfer completion marker") &&
					(!strings.Contains(err.Error(), "result transfer marker") || !strings.Contains(err.Error(), "remains"))) {
				t.Fatalf("external completion stale marker error = %v, want marker refusal", err)
			}
			if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
				t.Fatalf("refused completion left result behind: %v", err)
			}
			current, err := os.ReadFile(completePath)
			if err != nil {
				t.Fatalf("refused completion removed stale completion marker: %v", err)
			}
			if string(current) != completeContent {
				t.Fatalf("stale completion marker changed to %q", current)
			}
			manifestData, err := os.ReadFile(manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(manifestData, encoded) {
				t.Fatalf("refused completion changed manifest")
			}
		})
	}
}
