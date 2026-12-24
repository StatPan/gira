package gira

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRunCompleteRecordsExternalResult(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "review-run-external"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    42,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.Manifest.Status != "prepared" {
		t.Fatalf("fixture status = %q, want prepared", start.Manifest.Status)
	}
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    42,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		DryRun:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(start.Manifest.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("dry run must not write the result file: %v", err)
	}

	const resultText = "recommended_action: approve\n\nObserved output:\n- ok\n"
	report, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    42,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte(resultText),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Applied || report.StatusBefore != "prepared" || report.StatusAfter != "completed" || report.ResultSHA256 == "" {
		t.Fatalf("unexpected completion report: %+v", report)
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != resultText {
		t.Fatalf("stored result = %q", stored)
	}
	manifestBytes, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest RunManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Status != "completed" || manifest.FinishedAt == "" {
		t.Fatalf("manifest was not completed: %+v", manifest)
	}
	if !strings.Contains(report.NextStep, "gira run receipt") {
		t.Fatalf("reviewer completion must point at the receipt bridge: %q", report.NextStep)
	}

	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    42,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "already completed") {
		t.Fatalf("re-completing must not overwrite a recorded result, got %v", err)
	}
}

func TestRunCompleteRejectsEmptyResult(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	if _, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    43,
		Role:      "reviewer",
		RunID:     "review-run-empty",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    43,
		RunID:     "review-run-empty",
		StateRoot: stateRoot,
		Result:    []byte("  \n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty result must be rejected, got %v", err)
	}
}

func TestRunCompleteRefusesToOverwriteAnExistingResult(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, status := range []string{"prepared", "running"} {
		t.Run(status, func(t *testing.T) {
			stateRoot := t.TempDir()
			runID := "review-existing-" + status
			start, err := BuildRunStartReport(RunStartInput{
				Repo:      repo,
				Ticket:    44,
				Role:      "reviewer",
				RunID:     runID,
				StateRoot: stateRoot,
				WorkDir:   t.TempDir(),
				Apply:     true,
			})
			if err != nil {
				t.Fatal(err)
			}
			const prior = "recommended_action: request_changes\n\nA real reviewer blocked this change.\n"
			if err := os.WriteFile(start.Manifest.ResultPath, []byte(prior), 0o600); err != nil {
				t.Fatal(err)
			}
			if status == "running" {
				manifest := start.Manifest
				manifest.Status = "running"
				manifest.PID = 999999
				if err := WriteRunManifest(manifest); err != nil {
					t.Fatal(err)
				}
			}
			_, err = BuildRunCompleteReport(RunCompleteInput{
				Repo:      repo,
				Ticket:    44,
				RunID:     runID,
				StateRoot: stateRoot,
				Result:    []byte("recommended_action: approve\n"),
				Apply:     true,
			})
			if err == nil || (!strings.Contains(err.Error(), "already completed") && !strings.Contains(err.Error(), "already has a recorded result")) {
				t.Fatalf("an existing result must never be overwritten, got %v", err)
			}
			stored, readErr := os.ReadFile(start.Manifest.ResultPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(stored) != prior {
				t.Fatalf("existing reviewer result was replaced: %q", stored)
			}
		})
	}
}

func TestRunCompleteRejectsVerifiedExecutorResult(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "verified-external-refused"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    45,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	manifest.Status = "running"
	manifest.PID = 999999
	manifest.ResultSealRequired = true
	if err := WriteRunManifest(manifest); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		_, err := BuildRunCompleteReport(RunCompleteInput{
			Repo:      repo,
			Ticket:    45,
			RunID:     runID,
			StateRoot: stateRoot,
			Result:    []byte("external reviewer result\n"),
			DryRun:    dryRun,
			Apply:     !dryRun,
		})
		if err == nil || !strings.Contains(err.Error(), "verified result storage") {
			t.Fatalf("dry-run=%v verified manual completion = %v, want refusal", dryRun, err)
		}
		if _, statErr := os.Stat(manifest.ResultPath); !os.IsNotExist(statErr) {
			t.Fatalf("dry-run=%v refusal wrote result: %v", dryRun, statErr)
		}
		manifestBytes, readErr := os.ReadFile(manifest.ManifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		var persisted RunManifest
		if err := json.Unmarshal(manifestBytes, &persisted); err != nil {
			t.Fatal(err)
		}
		if persisted.Status != "running" || persisted.ResultSealRequired != true || persisted.PID != 999999 {
			t.Fatalf("dry-run=%v refusal changed persisted manifest: %+v", dryRun, persisted)
		}
	}
}

func writeRunResultSealForTest(t *testing.T, runDirPath string, exitCode int, valid bool) {
	t.Helper()
	var data []byte
	var err error
	if valid {
		seal := runResultSeal{
			SchemaVersion: runResultSealSchemaVersion,
			Identity:      "stale-identity",
			Size:          1,
			SHA256:        strings.Repeat("a", 64),
			ExitCode:      exitCode,
		}
		data, err = json.MarshalIndent(seal, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
	} else {
		data = []byte("{}\n")
	}
	if err := os.WriteFile(filepath.Join(runDirPath, runResultSealName), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunCompleteRejectsExistingSupervisorSeal(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{name: "valid stale seal", valid: true},
		{name: "malformed seal", valid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			runID := "complete-stale-seal-" + strings.ReplaceAll(tc.name, " ", "-")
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
			runDirPath := filepath.Dir(start.Manifest.ManifestPath)
			writeRunResultSealForTest(t, runDirPath, 0, tc.valid)
			manifestBefore, err := os.ReadFile(start.Manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, dryRun := range []bool{true, false} {
				_, err := BuildRunCompleteReport(RunCompleteInput{
					Repo:      repo,
					Ticket:    1071,
					RunID:     runID,
					StateRoot: stateRoot,
					Result:    []byte("external result\n"),
					DryRun:    dryRun,
					Apply:     !dryRun,
				})
				wantFragment := "existing supervisor result seal"
				if !tc.valid {
					wantFragment = "supervisor result seal"
				}
				if err == nil || !strings.Contains(err.Error(), wantFragment) {
					t.Fatalf("dry-run=%v completion error = %v, want %q refusal", dryRun, err, wantFragment)
				}
				if _, statErr := os.Stat(start.Manifest.ResultPath); !os.IsNotExist(statErr) {
					t.Fatalf("dry-run=%v completion wrote result despite stale seal: %v", dryRun, statErr)
				}
				manifestAfter, readErr := os.ReadFile(start.Manifest.ManifestPath)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if string(manifestAfter) != string(manifestBefore) {
					t.Fatalf("dry-run=%v completion changed manifest despite stale seal", dryRun)
				}
			}
		})
	}
}

func TestRunCompleteRejectsSealAppearingBeforePublication(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-seal-race"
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
	runDirPath := filepath.Dir(start.Manifest.ManifestPath)
	oldHook := afterRunCompleteResultSync
	t.Cleanup(func() { afterRunCompleteResultSync = oldHook })
	afterRunCompleteResultSync = func() {
		afterRunCompleteResultSync = func() {}
		writeRunResultSealForTest(t, runDirPath, 0, true)
	}
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "existing supervisor result seal") {
		t.Fatalf("completion with seal appearing before publication error = %v, want seal refusal", err)
	}
	if _, statErr := os.Stat(start.Manifest.ResultPath); !os.IsNotExist(statErr) {
		t.Fatalf("seal race left result behind: %v", statErr)
	}
	manifestBytes, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(manifestBytes, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "prepared" || persisted.ResultSHA256 != "" {
		t.Fatalf("seal race changed persisted manifest: %+v", persisted)
	}
}

func TestRunCompleteConcurrentCallsHaveOneWinner(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "review-concurrent"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    45,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const callers = 16
	results := make([]string, callers)
	for index := range results {
		results[index] = "recommended_action: approve\ncaller=" + string(rune('a'+index)) + "\n"
	}
	var (
		mu       sync.Mutex
		success  []string
		firstErr error
		wg       sync.WaitGroup
	)
	for index := 0; index < callers; index++ {
		wg.Add(1)
		go func(result string) {
			defer wg.Done()
			_, err := BuildRunCompleteReport(RunCompleteInput{
				Repo:      repo,
				Ticket:    45,
				RunID:     runID,
				StateRoot: stateRoot,
				Result:    []byte(result),
				Apply:     true,
			})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success = append(success, result)
			} else if firstErr == nil {
				firstErr = err
			}
		}(results[index])
	}
	wg.Wait()
	if len(success) != 1 {
		t.Fatalf("exactly one concurrent completion must win, got %d successes (first error: %v)", len(success), firstErr)
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != success[0] {
		t.Fatalf("stored result does not match the winning call: %q", stored)
	}
	var manifest RunManifest
	if err := json.Unmarshal(mustReadFile(t, start.Manifest.ManifestPath), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Status != "completed" {
		t.Fatalf("winning completion did not complete the manifest: %+v", manifest)
	}
}

func TestRunCompleteRejectsPathsOutsideTheSelectedStateRoot(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "review-foreign-path"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    46,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(t.TempDir(), "result.md")
	manifest := start.Manifest
	manifest.ResultPath = foreign
	if err := WriteRunManifest(manifest); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "do not belong to the selected state root") {
		t.Fatalf("foreign result paths must be rejected, got %v", err)
	}
	if _, statErr := os.Stat(foreign); !os.IsNotExist(statErr) {
		t.Fatalf("foreign result path must not be written: %v", statErr)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRunCompleteThroughUnchangedRunsSymlinkKeepsLexicalManifest(t *testing.T) {
	stateRoot := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(stateRoot, "runs")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-runs-symlink"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    46,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.Manifest.ManifestPath != filepath.Join(stateRoot, "runs", runID, "manifest.json") {
		t.Fatalf("unverified start manifest path = %q, want lexical runs path", start.Manifest.ManifestPath)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("complete through unchanged runs symlink: %v", err)
	}
	want := filepath.Join(stateRoot, "runs", runID, "result.md")
	if !completed.Applied || completed.ResultPath != want {
		t.Fatalf("complete report = %+v, want result path %q", completed, want)
	}
	targetResult := filepath.Join(target, runID, "result.md")
	if _, err := os.Stat(targetResult); err != nil {
		t.Fatalf("result not written through runs symlink: %v", err)
	}
}

func TestRunCompleteRejectsSymlinkDotDotManifestPathAndDoesNotWriteForeign(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "review-foreign-symlink-dotdot"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    46,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Dir(start.Manifest.ManifestPath)
	foreignSub := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(foreignSub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignSub, filepath.Join(runDir, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	manifest := start.Manifest
	manifest.ManifestPath = runDir + string(os.PathSeparator) + "link" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "manifest.json"
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "do not belong to the selected state root") {
		t.Fatalf("symlink dotdot manifest path error = %v, want ownership refusal", err)
	}
	foreignManifest := filepath.Join(filepath.Dir(foreignSub), "manifest.json")
	if _, statErr := os.Stat(foreignManifest); !os.IsNotExist(statErr) {
		t.Fatalf("foreign manifest was written through symlink dotdot path: %v", statErr)
	}
}

func TestRunCompleteAcceptsLegacyLexicalStateRootSymlinkManifest(t *testing.T) {
	stateTarget := t.TempDir()
	stateLink := filepath.Join(t.TempDir(), "state-link")
	if err := os.Symlink(stateTarget, stateLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-legacy-state-symlink"
	legacyRunDir := filepath.Join(stateLink, "runs", runID)
	if err := os.MkdirAll(legacyRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           repo.FullName(),
		Ticket:         46,
		Role:           "reviewer",
		Executor:       "codex",
		Status:         "prepared",
		StartedAt:      "2026-12-01T00:00:00Z",
		ManifestPath:   filepath.Join(legacyRunDir, "manifest.json"),
		PromptPath:     filepath.Join(legacyRunDir, "prompt.json"),
		EventLogPath:   filepath.Join(legacyRunDir, "events.jsonl"),
		StderrLogPath:  filepath.Join(legacyRunDir, "stderr.log"),
		ResultPath:     filepath.Join(legacyRunDir, "result.md"),
		PublicSafe:     false,
		PrivateStorage: true,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateLink,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("complete legacy lexical state-root symlink manifest: %v", err)
	}
	wantResult := filepath.Join(legacyRunDir, "result.md")
	if !completed.Applied || completed.ResultPath != wantResult {
		t.Fatalf("complete report = %+v, want result %q", completed, wantResult)
	}
	physicalResult := filepath.Join(stateTarget, "runs", runID, "result.md")
	if _, err := os.Stat(physicalResult); err != nil {
		t.Fatalf("legacy completion did not write physical result: %v", err)
	}
}

func TestRunCompleteRejectsLegacySymlinkPrefixPointingElsewhere(t *testing.T) {
	stateTarget := t.TempDir()
	otherTarget := t.TempDir()
	otherLink := filepath.Join(t.TempDir(), "other-link")
	if err := os.Symlink(otherTarget, otherLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	runID := "review-foreign-legacy-link"
	foreignRunDir := filepath.Join(otherLink, "runs", runID)
	if err := os.MkdirAll(foreignRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           "StatPan/gira",
		Ticket:         46,
		Role:           "reviewer",
		Executor:       "codex",
		Status:         "prepared",
		StartedAt:      "2026-12-01T00:00:00Z",
		ManifestPath:   filepath.Join(foreignRunDir, "manifest.json"),
		ResultPath:     filepath.Join(foreignRunDir, "result.md"),
		PrivateStorage: true,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// Put the manifest into the selected state root so selection succeeds, but
	// keep paths under an unrelated symlink prefix that resolves elsewhere.
	selectedDir := filepath.Join(stateTarget, "runs", runID)
	if err := os.MkdirAll(selectedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(selectedDir, "manifest.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateTarget,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "do not belong to the selected state root") {
		t.Fatalf("foreign legacy prefix error = %v, want ownership refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(otherTarget, "runs", runID, "result.md")); !os.IsNotExist(statErr) {
		t.Fatalf("foreign result was written: %v", statErr)
	}
}

func TestRunCompleteRejectsDotRunIDAndDirectoryMismatch(t *testing.T) {
	stateRoot := t.TempDir()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	_, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     "..",
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "run id must contain") {
		t.Fatalf("dot-dot run id error = %v, want run id refusal", err)
	}

	runDir := filepath.Join(stateRoot, "runs", "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          "..",
		Repo:           repo.FullName(),
		Ticket:         46,
		Role:           "reviewer",
		Executor:       "codex",
		Status:         "prepared",
		StartedAt:      "2026-12-01T00:00:00Z",
		ManifestPath:   filepath.Join(stateRoot, "manifest.json"),
		ResultPath:     filepath.Join(stateRoot, "result.md"),
		PrivateStorage: true,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     "run",
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "does not match its directory") {
		t.Fatalf("directory mismatch error = %v, want run id directory refusal", err)
	}
	for _, path := range []string{filepath.Join(stateRoot, "result.md"), filepath.Join(stateRoot, "manifest.json")} {
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Fatalf("dot-dot manifest wrote outside run directory at %s: %v", path, statErr)
		}
	}
}

func TestRunCompleteRejectsSymlinkManifestAndLeavesForeignUntouched(t *testing.T) {
	stateRoot := t.TempDir()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-manifest-symlink"
	runDir := filepath.Join(stateRoot, "runs", runID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	foreignManifest := filepath.Join(foreignDir, "manifest.json")
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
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
	data = append(data, '\n')
	if err := os.WriteFile(foreignManifest, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignManifest, filepath.Join(runDir, "manifest.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "open run manifest") {
		t.Fatalf("symlink manifest error = %v, want no-follow refusal", err)
	}
	after, err := os.ReadFile(foreignManifest)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(data) {
		t.Fatalf("foreign manifest was modified through symlink")
	}
	if _, err := os.Stat(filepath.Join(runDir, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("result written despite symlink manifest refusal: %v", err)
	}
}

func TestRunCompleteRejectsSymlinkResultAndLeavesForeignUntouched(t *testing.T) {
	stateRoot := t.TempDir()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-result-symlink"
	runDir := filepath.Join(stateRoot, "runs", runID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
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
	if err := os.WriteFile(manifest.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	foreignDir := t.TempDir()
	foreignResult := filepath.Join(foreignDir, "result.md")
	if err := os.WriteFile(foreignResult, []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignResult, filepath.Join(runDir, "result.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "inspect run result") {
		t.Fatalf("symlink result error = %v, want no-follow refusal", err)
	}
	after, err := os.ReadFile(foreignResult)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "foreign\n" {
		t.Fatalf("foreign result was modified through symlink: %q", after)
	}
}

func TestRunCompleteAtomicManifestReplacementLeavesHardlinkUntouched(t *testing.T) {
	stateRoot := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(stateRoot, "runs")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-manifest-hardlink"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    46,
		Role:      "reviewer",
		RunID:     runID,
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
	foreignHardlink := filepath.Join(t.TempDir(), "manifest-link.json")
	if err := os.Link(start.Manifest.ManifestPath, foreignHardlink); err != nil {
		t.Skipf("hard link unavailable: %v", err)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("complete with hardlinked manifest: %v", err)
	}
	if !completed.Applied {
		t.Fatalf("completion not applied: %+v", completed)
	}
	foreignAfter, err := os.ReadFile(foreignHardlink)
	if err != nil {
		t.Fatal(err)
	}
	if string(foreignAfter) != string(original) {
		t.Fatalf("foreign hardlink was modified by manifest update")
	}
	updated, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(updated) == string(original) || !strings.Contains(string(updated), `"status": "completed"`) {
		t.Fatalf("manifest path was not atomically replaced with completed manifest")
	}
}

func TestRunCompleteRejectsTrailingManifestData(t *testing.T) {
	stateRoot := t.TempDir()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "review-trailing-manifest"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    46,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(start.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ManifestPath, append(data, []byte("{\"extra\":true}\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "read run manifest") {
		t.Fatalf("trailing manifest data error = %v, want manifest parse refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(stateRoot, "runs", runID, "result.md")); !os.IsNotExist(statErr) {
		t.Fatalf("result written despite malformed manifest: %v", statErr)
	}
}

func TestRunCompleteRefusesAbandonedEmptyReservationConsistently(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		_, err := BuildRunCompleteReport(RunCompleteInput{
			Repo:      repo,
			Ticket:    1071,
			RunID:     start.Manifest.RunID,
			StateRoot: stateRoot,
			Result:    []byte("review verdict\n"),
			DryRun:    dryRun,
			Apply:     !dryRun,
		})
		if err == nil || !strings.Contains(err.Error(), "already has a recorded result") {
			t.Fatalf("dryRun=%v abandoned empty reservation error = %v, want result-exists refusal", dryRun, err)
		}
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Fatalf("refused completion changed result to %q", stored)
	}
}

func TestRunCompletePreservesResultChangedInPlaceBeforePublish(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-rollback-inplace"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const original = "original result\n"
	const changed = "tampered result\n"
	oldHook := afterRunCompleteGuardCheck
	afterRunCompleteGuardCheck = func() {
		afterRunCompleteGuardCheck = func() {}
		if err := os.WriteFile(start.Manifest.ResultPath, []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterRunCompleteGuardCheck = oldHook })
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte(original),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "contents changed before completion was published") {
		t.Fatalf("in-place result change error = %v, want publication refusal", err)
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatalf("changed result was removed despite rollback: %v", err)
	}
	if string(stored) != changed {
		t.Fatalf("changed result content = %q, want preserved %q", stored, changed)
	}
}

func TestRunCompletePreservesReplacementResultBeforePublish(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-rollback-replaced"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const replacement = "replacement result\n"
	oldHook := afterRunCompleteGuardCheck
	afterRunCompleteGuardCheck = func() {
		afterRunCompleteGuardCheck = func() {}
		temp := filepath.Join(t.TempDir(), "replacement.md")
		if err := os.WriteFile(temp, []byte(replacement), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(temp, start.Manifest.ResultPath); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterRunCompleteGuardCheck = oldHook })
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("original result\n"),
		Apply:     true,
	}); err == nil {
		t.Fatal("replaced result was published as completed")
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatalf("replacement result was removed despite rollback: %v", err)
	}
	if string(stored) != replacement {
		t.Fatalf("replacement result content = %q, want preserved %q", stored, replacement)
	}
}

func TestRunCompletePreservesResultAppendedBeforeGuard(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-append-before-guard"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const original = "original result\n"
	const appended = "appended result\n"
	oldHook := afterRunCompleteResultSync
	afterRunCompleteResultSync = func() {
		afterRunCompleteResultSync = func() {}
		file, err := os.OpenFile(start.Manifest.ResultPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString(appended); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterRunCompleteResultSync = oldHook })
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte(original),
		Apply:     true,
	}); err == nil {
		t.Fatal("appended result was published as completed")
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatalf("appended result was removed despite rollback: %v", err)
	}
	if string(stored) != original+appended {
		t.Fatalf("appended result content = %q, want preserved %q", stored, original+appended)
	}
}

func TestRunCompleteRejectsEqualSizeRewriteOnSecondGuardCheck(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-second-guard-rewrite"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const original = "original result\n"
	const changed = "tampered result\n"
	if len(original) != len(changed) {
		t.Fatalf("test fixture lengths differ: %d vs %d", len(original), len(changed))
	}
	oldHook := afterRunCompleteGuardCheck
	calls := 0
	afterRunCompleteGuardCheck = func() {
		calls++
		if calls != 2 {
			return
		}
		if err := os.WriteFile(start.Manifest.ResultPath, []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterRunCompleteGuardCheck = oldHook })
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte(original),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "contents changed before completion was published") {
		t.Fatalf("second guard rewrite error = %v, want publication refusal", err)
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil {
		t.Fatalf("rewritten result was removed despite rollback: %v", err)
	}
	if string(stored) != changed {
		t.Fatalf("rewritten result content = %q, want preserved %q", stored, changed)
	}
}

func TestRunCompleteRefreshesRunningLegacySymlinkWithPinnedDirectory(t *testing.T) {
	stateTarget := t.TempDir()
	stateLink := filepath.Join(t.TempDir(), "state-link")
	if err := os.Symlink(stateTarget, stateLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runID := "legacy-running-state-symlink"
	legacyRunDir := filepath.Join(stateLink, "runs", runID)
	if err := os.MkdirAll(legacyRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           repo.FullName(),
		Ticket:         46,
		Role:           "reviewer",
		Executor:       "codex",
		Status:         "running",
		PID:            999999,
		StartedAt:      "2026-12-01T00:00:00Z",
		ManifestPath:   filepath.Join(legacyRunDir, "manifest.json"),
		PromptPath:     filepath.Join(legacyRunDir, "prompt.json"),
		EventLogPath:   filepath.Join(legacyRunDir, "events.jsonl"),
		StderrLogPath:  filepath.Join(legacyRunDir, "stderr.log"),
		ResultPath:     filepath.Join(legacyRunDir, "result.md"),
		PublicSafe:     false,
		PrivateStorage: true,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	completed, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    46,
		RunID:     runID,
		StateRoot: stateLink,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("complete legacy running symlink manifest: %v", err)
	}
	if !completed.Applied || completed.ResultPath != filepath.Join(legacyRunDir, "result.md") {
		t.Fatalf("complete report = %+v", completed)
	}
	if _, err := os.Stat(filepath.Join(stateTarget, "runs", runID, "result.md")); err != nil {
		t.Fatalf("legacy running completion did not write physical result: %v", err)
	}
}

func TestRunCompleteRejectsRunDirectoryReplacedDuringLockWait(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	stateRoot := t.TempDir()
	runID := "complete-dir-race"
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      repo,
		Ticket:    1071,
		Role:      "reviewer",
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Prompt:    []byte("{}\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Dir(start.Manifest.ManifestPath)
	movedDir := runDir + "-moved"
	oldHook := afterRunCompleteOpenRunDir
	t.Cleanup(func() { afterRunCompleteOpenRunDir = oldHook })
	afterRunCompleteOpenRunDir = func() {
		afterRunCompleteOpenRunDir = func() {}
		if err := os.Rename(runDir, movedDir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(runDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      repo,
		Ticket:    1071,
		RunID:     runID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "changed while waiting for completion lock") {
		t.Fatalf("completion after run directory replacement error = %v, want path-change refusal", err)
	}
	for _, dir := range []string{runDir, movedDir} {
		if _, err := os.Stat(filepath.Join(dir, "result.md")); !os.IsNotExist(err) {
			t.Fatalf("completion wrote result into %q after path replacement: %v", dir, err)
		}
	}
}
