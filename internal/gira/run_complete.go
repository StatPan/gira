package gira

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const RunCompleteReportSchemaVersion = "gira-run-complete-report/v1"

const maxRunResultBytes = 1 << 20

type RunCompleteInput struct {
	Repo       RepoRef
	Ticket     int
	RunID      string
	StateRoot  string
	Result     []byte
	DryRun     bool
	Apply      bool
	Now        time.Time
}

type RunCompleteReport struct {
	SchemaVersion string      `json:"schema_version"`
	DryRun        bool        `json:"dry_run"`
	Applied       bool        `json:"applied"`
	RunID         string      `json:"run_id"`
	StatusBefore  string      `json:"status_before"`
	StatusAfter   string      `json:"status_after"`
	ResultPath    string      `json:"result_path"`
	ResultBytes   int         `json:"result_bytes"`
	ResultSHA256  string      `json:"result_sha256"`
	Manifest      RunManifest `json:"manifest"`
	NextStep      string      `json:"next_step"`
}

// BuildRunCompleteReport records the output of a run that was executed outside
// Gira's codex launcher. It stores the result file and marks the manifest
// completed, which is the state the independent-review receipt builder
// requires. It never invents a verdict; the stored result is what the reviewer
// produced.
func BuildRunCompleteReport(input RunCompleteInput) (RunCompleteReport, error) {
	if !input.DryRun && !input.Apply {
		return RunCompleteReport{}, fmt.Errorf("run complete requires --dry-run or --apply")
	}
	if input.DryRun && input.Apply {
		return RunCompleteReport{}, fmt.Errorf("use only one of --dry-run or --apply")
	}
	if !repoRefIsSet(input.Repo) {
		return RunCompleteReport{}, fmt.Errorf("repo is required")
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		return RunCompleteReport{}, fmt.Errorf("run id is required")
	}
	selected, _, err := selectRunManifest(RunSelectInput{Repo: input.Repo, Ticket: input.Ticket, RunID: runID, StateRoot: input.StateRoot})
	if err != nil {
		return RunCompleteReport{}, err
	}
	if selected == nil {
		return RunCompleteReport{}, fmt.Errorf("run %q was not found", runID)
	}
	manifest := *selected
	if input.Ticket > 0 && manifest.Ticket != input.Ticket {
		return RunCompleteReport{}, fmt.Errorf("run %q belongs to ticket #%d, not #%d", runID, manifest.Ticket, input.Ticket)
	}
	if strings.TrimSpace(manifest.ResultPath) == "" {
		return RunCompleteReport{}, fmt.Errorf("run %q has no result path", runID)
	}
	resultPath, err := filepath.Abs(manifest.ResultPath)
	if err != nil {
		return RunCompleteReport{}, fmt.Errorf("resolve run result path: %w", err)
	}
	if len(input.Result) == 0 || strings.TrimSpace(string(input.Result)) == "" {
		return RunCompleteReport{}, fmt.Errorf("run result is empty; record the reviewer output before completing the run")
	}
	if len(input.Result) > maxRunResultBytes {
		return RunCompleteReport{}, fmt.Errorf("run result is larger than %d bytes", maxRunResultBytes)
	}
	statusBefore := strings.ToLower(strings.TrimSpace(manifest.Status))
	switch statusBefore {
	case "completed":
		return RunCompleteReport{}, fmt.Errorf("run %q is already completed; start a new run instead of overwriting its result", runID)
	case "running":
		if manifest.PID > 0 && processRunning(manifest.PID) {
			return RunCompleteReport{}, fmt.Errorf("run %q is still running (pid %d); wait for it to exit before completing it", runID, manifest.PID)
		}
	case "dry-run":
		return RunCompleteReport{}, fmt.Errorf("run %q was never applied; start it with --apply", runID)
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	digest := sha256.Sum256(input.Result)
	manifest.ResultPath = resultPath
	manifest.Status = "completed"
	manifest.LastObservedAt = now.Format(time.RFC3339)
	manifest.FinishedAt = manifest.LastObservedAt
	report := RunCompleteReport{
		SchemaVersion: RunCompleteReportSchemaVersion,
		DryRun:        input.DryRun,
		RunID:         runID,
		StatusBefore:  statusBefore,
		StatusAfter:   manifest.Status,
		ResultPath:    resultPath,
		ResultBytes:   len(input.Result),
		ResultSHA256:  hex.EncodeToString(digest[:]),
		Manifest:      manifest,
		NextStep:      fmt.Sprintf("gira run status --id %s", runID),
	}
	if strings.EqualFold(strings.TrimSpace(manifest.Role), "reviewer") && manifest.Ticket > 0 {
		report.NextStep = fmt.Sprintf("gira run receipt --id %s --ticket %d --implementer-id IMPLEMENTER --implementer-run-ref gira-run:IMPLEMENTER_RUN --dry-run", runID, manifest.Ticket)
	}
	if input.DryRun {
		return report, nil
	}
	if err := os.MkdirAll(filepath.Dir(resultPath), 0o700); err != nil {
		return RunCompleteReport{}, fmt.Errorf("create run result directory: %w", err)
	}
	if err := os.WriteFile(resultPath, input.Result, 0o600); err != nil {
		return RunCompleteReport{}, fmt.Errorf("write run result: %w", err)
	}
	if err := WriteRunManifest(manifest); err != nil {
		return RunCompleteReport{}, err
	}
	report.Applied = true
	return report, nil
}

func FormatRunCompleteReport(report RunCompleteReport) string {
	mode := "dry-run"
	if report.Applied {
		mode = "applied"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "run complete: %s mode=%s status=%s->%s\n", report.RunID, mode, valueOrUnknown(report.StatusBefore), valueOrUnknown(report.StatusAfter))
	fmt.Fprintf(&b, "result: %s (%d bytes, sha256=%s)\n", report.ResultPath, report.ResultBytes, report.ResultSHA256)
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}
