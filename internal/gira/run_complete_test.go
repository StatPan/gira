package gira

import (
	"encoding/json"
	"os"
	"strings"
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
