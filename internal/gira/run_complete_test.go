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
