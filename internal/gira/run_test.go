package gira

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildRunStartReportDryRunAutoID(t *testing.T) {
	stateRoot := t.TempDir()
	report, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		DryRun:    true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	if !strings.HasPrefix(report.Manifest.RunID, "20260605-010203-statpan-gira-688-") {
		t.Fatalf("run id = %q", report.Manifest.RunID)
	}
	if report.Manifest.Status != "dry-run" {
		t.Fatalf("status = %q, want dry-run", report.Manifest.Status)
	}
	if report.Manifest.PublicSafe || !report.Manifest.PrivateStorage {
		t.Fatalf("public/private flags not conservative: %+v", report.Manifest)
	}
	if strings.Contains(strings.Join(report.Manifest.Command, " "), "dangerously-bypass") {
		t.Fatalf("default command should not bypass approvals or sandbox: %+v", report.Manifest.Command)
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not create run directory, stat err=%v", err)
	}
}

func TestBuildRunStartReportApplyWritesManifestAndPrompt(t *testing.T) {
	stateRoot := t.TempDir()
	report, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "manual-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Prompt:    []byte(`{"schema_version":"worker-handoff/v1"}` + "\n"),
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	if report.Manifest.Status != "prepared" {
		t.Fatalf("status = %q, want prepared", report.Manifest.Status)
	}
	data, err := os.ReadFile(report.Manifest.ManifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest RunManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.RunID != "manual-run" || manifest.Repo != "StatPan/gira" || manifest.Ticket != 688 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	prompt, err := os.ReadFile(report.Manifest.PromptPath)
	if err != nil {
		t.Fatalf("read prompt: %v", err)
	}
	if !strings.Contains(string(prompt), "worker-handoff/v1") {
		t.Fatalf("prompt missing handoff JSON: %s", string(prompt))
	}
}

func TestBuildRunStartReportRejectsDuplicateCustomRunID(t *testing.T) {
	stateRoot := t.TempDir()
	input := RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "duplicate-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
	}
	if _, err := BuildRunStartReport(input); err != nil {
		t.Fatalf("first BuildRunStartReport returned error: %v", err)
	}
	_, err := BuildRunStartReport(input)
	if err == nil {
		t.Fatal("second BuildRunStartReport returned nil error, want duplicate run id error")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate error = %q", err.Error())
	}
}

func TestBuildRunStatusReportSelectsLatest(t *testing.T) {
	stateRoot := t.TempDir()
	oldRun, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "old-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("create old run: %v", err)
	}
	newRun, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "new-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 2, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("create new run: %v", err)
	}
	report, err := BuildRunStatusReport(RunSelectInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		Latest:    true,
		StateRoot: stateRoot,
	})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.RunID != newRun.Manifest.RunID {
		t.Fatalf("latest manifest = %+v, want %s", report.Manifest, newRun.Manifest.RunID)
	}
	if len(report.Matches) != 2 || report.Matches[1].RunID != oldRun.Manifest.RunID {
		t.Fatalf("matches not sorted newest first: %+v", report.Matches)
	}
}

func TestBuildRunStatusReportSelectsLatestWithinSameSecond(t *testing.T) {
	stateRoot := t.TempDir()
	first, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "first-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 0, 0, 100, time.UTC),
	})
	if err != nil {
		t.Fatalf("create first run: %v", err)
	}
	second, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "second-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 0, 0, 200, time.UTC),
	})
	if err != nil {
		t.Fatalf("create second run: %v", err)
	}
	if first.Manifest.StartedAt == second.Manifest.StartedAt {
		t.Fatalf("started_at should preserve sub-second precision: first=%q second=%q", first.Manifest.StartedAt, second.Manifest.StartedAt)
	}
	report, err := BuildRunStatusReport(RunSelectInput{Ticket: 688, Latest: true, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.RunID != second.Manifest.RunID {
		t.Fatalf("latest manifest = %+v, want %s", report.Manifest, second.Manifest.RunID)
	}
}

func TestBuildRunStatusReportRefreshesCompletedRun(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "completed-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Exec:      true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
		PID:       999999,
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("done\n"), 0o600); err != nil {
		t.Fatalf("write result: %v", err)
	}
	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != "completed" || report.Manifest.FinishedAt == "" {
		t.Fatalf("manifest not refreshed to completed: %+v", report.Manifest)
	}
	data, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatalf("read refreshed manifest: %v", err)
	}
	var manifest RunManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("decode refreshed manifest: %v", err)
	}
	if manifest.Status != "completed" {
		t.Fatalf("persisted status = %q, want completed", manifest.Status)
	}
}

func TestBuildRunStatusReportRefreshesExitedRun(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "exited-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Exec:      true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
		PID:       999999,
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != "exited" || report.Manifest.FinishedAt == "" {
		t.Fatalf("manifest not refreshed to exited: %+v", report.Manifest)
	}
}

func TestReadRunResult(t *testing.T) {
	stateRoot := t.TempDir()
	report, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    688,
		RunID:     "result-run",
		StateRoot: stateRoot,
		WorkDir:   "/tmp/work",
		Apply:     true,
		Now:       time.Date(2026, 6, 5, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	if err := os.WriteFile(report.Manifest.ResultPath, []byte("done\n"), 0o600); err != nil {
		t.Fatalf("write result: %v", err)
	}
	result, err := ReadRunResult(report.Manifest)
	if err != nil {
		t.Fatalf("ReadRunResult returned error: %v", err)
	}
	if result != "done\n" {
		t.Fatalf("result = %q", result)
	}
}

func TestEnsureVerifiedStorageDirsCreatesMissingAndRejectsSymlink(t *testing.T) {
	base := t.TempDir()
	stateRoot := filepath.Join(base, "state")
	runsDir := filepath.Join(stateRoot, "runs")
	if err := ensureVerifiedStorageDirs(stateRoot, runsDir); err != nil {
		t.Fatalf("ensureVerifiedStorageDirs create: %v", err)
	}
	for _, dir := range []string{stateRoot, runsDir} {
		info, err := os.Lstat(dir)
		if err != nil {
			t.Fatalf("lstat %s: %v", dir, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s is not a physical directory: %v", dir, info.Mode())
		}
	}
	callerDir := t.TempDir()
	linkedRoot := filepath.Join(base, "linked-state")
	if err := os.Symlink(callerDir, linkedRoot); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := ensureVerifiedStorageDirs(linkedRoot, filepath.Join(linkedRoot, "runs")); err == nil || !strings.Contains(err.Error(), "not a physical directory") {
		t.Fatalf("symlinked state root error = %v, want physical directory refusal", err)
	}
	if _, err := os.Lstat(filepath.Join(callerDir, "runs")); !os.IsNotExist(err) {
		t.Fatalf("symlink refusal created runs under caller target: %v", err)
	}
	stateRoot2 := filepath.Join(base, "state2")
	if err := os.Mkdir(stateRoot2, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(callerDir, filepath.Join(stateRoot2, "runs")); err != nil {
		t.Fatal(err)
	}
	if err := ensureVerifiedStorageDirs(stateRoot2, filepath.Join(stateRoot2, "runs")); err == nil || !strings.Contains(err.Error(), "not a physical directory") {
		t.Fatalf("symlinked runs dir error = %v, want physical directory refusal", err)
	}
}

func TestVerifiedStorageAnchorSurvivesRunsPathSymlinkSwap(t *testing.T) {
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

	movedRuns := filepath.Join(base, "moved-runs")
	if err := os.Rename(runsDir, movedRuns); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	if err := os.Symlink(foreignDir, runsDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	now := time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC)
	runID, runDir, err := allocateRunIDAnchored(handle, "anchor-run", RepoRef{Owner: "StatPan", Name: "gira"}, 46, now, true)
	if err != nil {
		t.Fatalf("allocateRunIDAnchored: %v", err)
	}
	defer runDir.close()
	if runID != "anchor-run" {
		t.Fatalf("runID = %q", runID)
	}
	anchorPath := filepath.Join(runsDir, runID)
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	if err := anchor.writeFileExclusive("prompt.json", []byte("prompt\n")); err != nil {
		t.Fatalf("write prompt through anchor: %v", err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           "StatPan/gira",
		Ticket:         46,
		Status:         "prepared",
		ManifestPath:   filepath.Join(anchorPath, "manifest.json"),
		PromptPath:     filepath.Join(anchorPath, "prompt.json"),
		ResultPath:     filepath.Join(anchorPath, "result.md"),
		PrivateStorage: true,
		storage:        anchor,
	}
	if err := WriteRunManifest(manifest); err != nil {
		t.Fatalf("write manifest through anchor: %v", err)
	}
	for _, name := range []string{"prompt.json", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(movedRuns, runID, name)); err != nil {
			t.Fatalf("anchored write %s did not land in moved verified directory: %v", name, err)
		}
	}
	entries, err := os.ReadDir(foreignDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("anchored writes were redirected into foreign symlink target: %+v", entries)
	}
}

func TestRunResultRefreshAndReadRejectSymlinkReplacement(t *testing.T) {
	stateRoot := t.TempDir()
	runID := "symlink-result-run"
	runDir := filepath.Join(stateRoot, "runs", runID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(t.TempDir(), "foreign.md")
	if err := os.WriteFile(foreign, []byte("foreign verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, filepath.Join(runDir, "result.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	manifest := RunManifest{
		RunID:        runID,
		Repo:         "StatPan/gira",
		Ticket:       1071,
		Status:       "running",
		PID:          os.Getpid(),
		ManifestPath: filepath.Join(runDir, "manifest.json"),
		ResultPath:   filepath.Join(runDir, "result.md"),
	}
	refreshed, _, refreshErr := RefreshRunManifest(manifest, time.Now().UTC())
	if refreshErr == nil || refreshed.Status == "completed" {
		t.Fatalf("symlinked result refresh = status %q err %v, want refusal", refreshed.Status, refreshErr)
	}
	if result, err := ReadRunResult(manifest); err == nil {
		t.Fatalf("symlinked result was consumed as %q", result)
	}
}

func TestRunResultReadRejectsReplacedRunDirectorySymlink(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     "selected-dir-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("own result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatal(err)
	}
	if status.Manifest == nil {
		t.Fatal("selected manifest missing")
	}
	runDir := filepath.Dir(status.Manifest.ManifestPath)
	movedDir := runDir + "-moved"
	if err := os.Rename(runDir, movedDir); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(foreignDir, "result.md"), []byte("foreign result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignDir, runDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if result, err := ReadRunResult(*status.Manifest); err == nil {
		t.Fatalf("replaced run directory symlink was read as %q", result)
	}
}

func TestRunStatusRejectsManifestSymlinkWithoutWritingForeign(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     "manifest-symlink-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := start.Manifest.ManifestPath
	movedManifest := filepath.Join(t.TempDir(), "foreign-manifest.json")
	original, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(movedManifest, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(movedManifest, manifestPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, _ = BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	after, err := os.ReadFile(movedManifest)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatalf("status refresh rewrote foreign manifest target:\n%s", after)
	}
}

func TestRunSelectionIgnoresForeignStoredManifestPaths(t *testing.T) {
	stateRoot := t.TempDir()
	foreignRoot := t.TempDir()
	foreignRunDir := filepath.Join(foreignRoot, "runs", "copied-manifest-run")
	if err := os.MkdirAll(foreignRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreignRunDir, "result.md"), []byte("foreign result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(stateRoot, "runs", "copied-manifest-run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "result.md"), []byte("own result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          "copied-manifest-run",
		Repo:           "StatPan/gira",
		Ticket:         1071,
		Role:           "reviewer",
		Status:         "running",
		StartedAt:      "2026-12-25T00:00:00Z",
		ManifestPath:   filepath.Join(foreignRunDir, "manifest.json"),
		ResultPath:     filepath.Join(foreignRunDir, "result.md"),
		PrivateStorage: true,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := BuildRunStatusReport(RunSelectInput{RunID: manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatal(err)
	}
	if status.Manifest == nil {
		t.Fatal("copied manifest was not selected")
	}
	if status.Manifest.ResultPath != filepath.Join(runDir, "result.md") {
		t.Fatalf("selected result path = %q, want selected run directory", status.Manifest.ResultPath)
	}
	result, err := ReadRunResult(*status.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if result != "own result\n" {
		t.Fatalf("collected result = %q, want own run result", result)
	}
}

func TestReadRunResultRejectsEmptyReservation(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		Role:      "reviewer",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := ReadRunResult(start.Manifest); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty result read = %q err=%v, want empty-result refusal", result, err)
	}
}

func TestSelectedRunRejectsRealDirectoryReplacement(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    123,
		Role:      "reviewer",
		RunID:     "selected-real-dir-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("own result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selected, _, err := selectRunManifest(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v %+v", err, selected)
	}
	runDir := filepath.Dir(selected.ManifestPath)
	movedDir := runDir + "-moved"
	if err := os.Rename(runDir, movedDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	foreignManifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          start.Manifest.RunID,
		Repo:           "StatPan/gira",
		Ticket:         456,
		Role:           "reviewer",
		Status:         "prepared",
		StartedAt:      "2026-12-25T01:00:00Z",
		ManifestPath:   filepath.Join(runDir, "manifest.json"),
		ResultPath:     filepath.Join(runDir, "result.md"),
		PrivateStorage: true,
	}
	foreignData, err := json.MarshalIndent(foreignManifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), append(foreignData, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "result.md"), []byte("foreign result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshed, _, refreshErr := RefreshRunManifest(*selected, time.Now().UTC())
	if refreshErr == nil || refreshed.Status == "completed" {
		t.Fatalf("replacement run directory refresh = status %q err %v, want refusal", refreshed.Status, refreshErr)
	}
	if result, err := ReadRunResult(*selected); err == nil {
		t.Fatalf("replacement run directory result was read as %q", result)
	}
	if err := writeSelectedRunManifest(refreshed); err == nil {
		t.Fatal("status refresh wrote through replaced run directory")
	}
	after, err := os.ReadFile(filepath.Join(runDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(append(foreignData, '\n')) {
		t.Fatalf("replacement run directory manifest was overwritten:\n%s", after)
	}
}

func TestSelectedRunRejectsDeletedAndRecreatedDirectory(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    123,
		Role:      "reviewer",
		RunID:     "selected-recreate-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("own result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selected, _, err := selectRunManifest(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v", err)
	}
	runDir := filepath.Dir(selected.ManifestPath)
	if err := os.RemoveAll(runDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "result.md"), []byte("replacement result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := ReadRunResult(*selected); err == nil {
		t.Fatalf("recreated run directory result was read as %q", result)
	}
	if err := writeSelectedRunManifest(*selected); err == nil {
		t.Fatal("recreated run directory accepted manifest write")
	}
}

func TestCompletedRunRejectsChangedResultDigest(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "completed-digest-run"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const original = "verdict ok\n"
	const changed = "verdict no\n"
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte(original),
		Apply:     true,
	}); err != nil {
		t.Fatal(err)
	}
	selected, _, err := selectRunManifest(RunSelectInput{RunID: runID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v %+v", err, selected)
	}
	defer selected.CloseSelectedRun()
	if selected.ResultIdentity == "" || selected.ResultSHA256 == "" {
		t.Fatalf("completed manifest missing result identity/digest: %+v", selected)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RefreshRunManifest(*selected, time.Now().UTC()); err == nil || !strings.Contains(err.Error(), "changed after completion") {
		t.Fatalf("same-inode changed completed result refresh error = %v, want digest refusal", err)
	}
	if result, err := ReadRunResult(*selected); err == nil || !strings.Contains(err.Error(), "digest changed after completion") {
		t.Fatalf("same-inode changed completed result read = %q err %v, want digest refusal", result, err)
	}
	if report, err := BuildRunStatusReport(RunSelectInput{RunID: runID, StateRoot: stateRoot}); err == nil {
		t.Fatalf("status accepted changed completed result: %+v", report)
	}
}

func TestRefreshRejectsChangedPersistedManifestBinding(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "refresh-binding-run"
	if _, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	}); err != nil {
		t.Fatal(err)
	}
	selected, _, err := selectRunManifest(RunSelectInput{RunID: runID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v %+v", err, selected)
	}
	defer selected.CloseSelectedRun()
	persisted := *selected
	persisted.Ticket = 999
	data, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(selected.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if refreshed, err := refreshAndPersistSelectedRunManifest(*selected, time.Now().UTC()); err == nil {
		t.Fatalf("refresh accepted changed manifest binding: %+v", refreshed)
	}
}

func TestRefreshRunningExecutorKeepsPartialResultUntilExit(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "partial-result-running",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("partial output\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	refreshed, _, err := RefreshRunManifest(start.Manifest, now)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Status != "running" || refreshed.ResultSHA256 != "" {
		t.Fatalf("live running partial result refresh = %+v, want running without digest", refreshed)
	}
	file, err := os.OpenFile(start.Manifest.ResultPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("final output\n"); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	finished, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := RefreshRunManifest(start.Manifest, now.Add(time.Second)); err != nil {
		t.Fatalf("live running refresh after append: %v", err)
	}
	dead := start.Manifest
	dead.PID = 999999
	completed, changed, err := RefreshRunManifest(dead, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !changed || completed.Status != "completed" || completed.ResultSHA256 != sha256HexBytes(finished) {
		t.Fatalf("finished result refresh = %+v changed=%v, want completed with final digest", completed, changed)
	}
}

func TestRefreshRunManifestChecksLivenessBeforeReadingResult(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "liveness-order-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       424242,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("partial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldInspect := afterRunResultInspect
	oldRunning := runProcessRunning
	t.Cleanup(func() {
		afterRunResultInspect = oldInspect
		runProcessRunning = oldRunning
	})
	alive := true
	runProcessRunning = func(int, string) bool { return alive }
	inspects := 0
	afterRunResultInspect = func() {
		inspects++
		if inspects == 1 {
			alive = false
			if err := os.WriteFile(start.Manifest.ResultPath, []byte("partial\nfinal\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	now := time.Now().UTC()
	refreshed, _, err := RefreshRunManifest(start.Manifest, now)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Status != "running" || refreshed.ResultSHA256 != "" {
		t.Fatalf("refresh completed from output read before liveness check: %+v", refreshed)
	}
	completed, changed, err := RefreshRunManifest(start.Manifest, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !changed || completed.Status != "completed" || completed.ResultSHA256 != sha256HexBytes([]byte("partial\nfinal\n")) || completed.ResultIdentity == "" {
		t.Fatalf("final refresh = %+v changed=%v, want completed with identity and final digest", completed, changed)
	}
}

func TestManualRefreshReconcilesInterruptedResultTransfer(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "manual-interrupted-transfer",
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
	if err := os.WriteFile(manifest.ResultPath, []byte("partial result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, info)
	_ = resultFile.Close()
	if err := os.WriteFile(filepath.Join(filepath.Dir(manifest.ManifestPath), runResultTransferMarkerName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	oldRunning := runProcessRunning
	t.Cleanup(func() { runProcessRunning = oldRunning })
	runProcessRunning = func(int, string) bool { return false }
	selected, _, err := selectRunManifest(RunSelectInput{RunID: manifest.RunID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v %+v", err, selected)
	}
	defer selected.CloseSelectedRun()
	refreshed, err := refreshAndPersistSelectedRunManifest(*selected, time.Now().UTC())
	if err != nil {
		t.Fatalf("refreshAndPersistSelectedRunManifest: %v", err)
	}
	if refreshed.Status != "exited" || refreshed.ResultSHA256 != "" {
		t.Fatalf("manual refresh = %+v, want exited without completed evidence", refreshed)
	}
	if _, err := os.Stat(manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("partial result reservation was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(manifest.ManifestPath), runResultTransferMarkerName)); !os.IsNotExist(err) {
		t.Fatalf("transfer marker was not removed: %v", err)
	}
}

func TestRefreshRunningRunToleratesVerifiedEmptyReservationCleanup(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     "running-verified-empty-cleanup",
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
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resultFile, err := os.Open(manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	manifest.ResultIdentity = fileSystemIdentity(resultFile, info)
	_ = resultFile.Close()
	oldRunning := runProcessRunning
	oldStat := afterRunResultFileStat
	t.Cleanup(func() {
		runProcessRunning = oldRunning
		afterRunResultFileStat = oldStat
	})
	runProcessRunning = func(int, string) bool { return true }
	afterRunResultFileStat = func() {
		afterRunResultFileStat = oldStat
		if err := os.Remove(manifest.ResultPath); err != nil {
			t.Errorf("remove empty verified reservation: %v", err)
		}
	}
	refreshed, _, err := RefreshRunManifest(manifest, time.Now().UTC())
	if err != nil {
		t.Fatalf("RefreshRunManifest returned error during live empty reservation cleanup: %v", err)
	}
	if refreshed.Status != "running" {
		t.Fatalf("refresh status = %q, want running", refreshed.Status)
	}
}

func TestRunSelectionUsesPinnedRunsHandleWhenPathReplaced(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "selection-root-race",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	oldHook := afterSelectOpenRunsDir
	t.Cleanup(func() { afterSelectOpenRunsDir = oldHook })
	afterSelectOpenRunsDir = func() {
		afterSelectOpenRunsDir = func() {}
		runsRoot := filepath.Join(stateRoot, "runs")
		if err := os.Rename(runsRoot, runsRoot+"-moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(runsRoot, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if selected, _, err := selectRunManifest(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot}); err == nil {
		if selected != nil {
			_ = selected.CloseSelectedRun()
		}
		t.Fatal("selection accepted runs root replaced after opening its handle")
	}
}

func TestRefreshRunManifestRequiresSupervisorSealForVerifiedExecutor(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "missing-seal-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       999999,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("unsealed verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.ResultSealRequired = true
	if refreshed, _, err := RefreshRunManifest(manifest, time.Now().UTC()); err == nil || refreshed.Status == "completed" || !strings.Contains(err.Error(), "missing supervisor seal") {
		t.Fatalf("unsealed verified result refresh = status %q err %v, want seal requirement refusal", refreshed.Status, err)
	}
	if result, err := ReadRunResult(manifest); err == nil || !strings.Contains(err.Error(), "missing supervisor seal") {
		t.Fatalf("unsealed verified result read = %q err %v, want seal requirement refusal", result, err)
	}
}

func TestInspectRunResultRejectsUnsealedWriteAfterStat(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "post-stat-unsealed-write",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runDir, err := openRunDirForManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	oldHook := afterRunResultFileStat
	t.Cleanup(func() { afterRunResultFileStat = oldHook })
	afterRunResultFileStat = func() {
		afterRunResultFileStat = func() {}
		if err := os.WriteFile(manifest.ResultPath, []byte("unsealed verdict\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, _, _, err := inspectRunResultInDir(manifest, runDir, true, true); err == nil || !strings.Contains(err.Error(), "changed during inspection") {
		t.Fatalf("post-stat write inspection error = %v, want changed during inspection", err)
	}
}

func TestRefreshLiveExecutorOutputGrowthStaysRunning(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "live-growth-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      true,
		PID:       424242,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("first line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.PIDIdentity = "live-identity"
	oldRunning := runProcessRunning
	oldFileStat := afterRunResultFileStat
	t.Cleanup(func() {
		runProcessRunning = oldRunning
		afterRunResultFileStat = oldFileStat
	})
	runProcessRunning = func(pid int, identity string) bool {
		return pid == 424242 && identity == "live-identity"
	}
	afterRunResultFileStat = func() {
		afterRunResultFileStat = func() {}
		file, err := os.OpenFile(manifest.ResultPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString("second line\n"); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	refreshed, _, err := RefreshRunManifest(manifest, time.Now().UTC())
	if err != nil {
		t.Fatalf("live executor output growth refresh failed: %v", err)
	}
	if refreshed.Status != "running" || refreshed.ResultSHA256 != "" {
		t.Fatalf("live output growth refresh = %+v, want running without digest", refreshed)
	}
}

func TestRefreshLegacyCompletedManifestEstablishesIdentityAndDigest(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "legacy-completed-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("legacy verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.Status = "completed"
	refreshed, changed, err := RefreshRunManifest(manifest, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !changed || refreshed.ResultIdentity == "" || refreshed.ResultSHA256 != sha256HexBytes([]byte("legacy verdict\n")) {
		t.Fatalf("legacy completed refresh = %+v changed=%v, want identity and digest established", refreshed, changed)
	}
}

func TestStatusRefreshRejectsReplacedSelectedDirectoryAfterLock(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "status-lock-replace",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	selected, _, err := selectRunManifest(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil || selected == nil {
		t.Fatalf("selectRunManifest: %v %+v", err, selected)
	}
	defer selected.CloseSelectedRun()
	runDir := filepath.Dir(selected.ManifestPath)
	movedDir := runDir + "-moved"
	oldHook := afterSelectedRunVerifyBeforeLock
	t.Cleanup(func() { afterSelectedRunVerifyBeforeLock = oldHook })
	afterSelectedRunVerifyBeforeLock = func() {
		afterSelectedRunVerifyBeforeLock = func() {}
		if err := os.Rename(runDir, movedDir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(runDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if refreshed, err := refreshAndPersistSelectedRunManifest(*selected, time.Now().UTC()); err == nil {
		t.Fatalf("status refresh returned detached manifest after path replacement: %+v", refreshed)
	}
}

func TestWriteRunManifestReplacesAtomicallyWithoutTruncatingHardlink(t *testing.T) {
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "atomic-manifest-run",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	hardlink := filepath.Join(t.TempDir(), "manifest-hardlink.json")
	if err := os.Link(start.Manifest.ManifestPath, hardlink); err != nil {
		t.Skipf("hardlink unavailable: %v", err)
	}
	updated := start.Manifest
	updated.Status = "running"
	updated.PID = 4242
	if err := WriteRunManifest(updated); err != nil {
		t.Fatalf("WriteRunManifest updated: %v", err)
	}
	linked, err := os.ReadFile(hardlink)
	if err != nil {
		t.Fatal(err)
	}
	if string(linked) != string(original) {
		t.Fatalf("manifest update truncated hard-linked inode: got %q want %q", linked, original)
	}
	persistedData, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(persistedData, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "running" || persisted.PID != 4242 {
		t.Fatalf("updated manifest = %+v, want running pid 4242", persisted)
	}
}
