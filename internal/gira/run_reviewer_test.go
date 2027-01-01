package gira

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testZeroToolEventLog = `{"type":"thread.started","thread_id":"thread-1"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"판정: GO"}}
{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":10}}
`
	testToolActivityEventLog = `{"type":"thread.started","thread_id":"thread-1"}
{"type":"turn.started"}
{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"git status"}}
{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"git status","status":"completed"}}
{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"판정: GO"}}
{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":10}}
`
)

func startRunForReviewerTest(t *testing.T, stateRoot, runID, role string, exec bool) RunStartReport {
	t.Helper()
	report, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1080,
		Role:      role,
		RunID:     runID,
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
		Exec:      exec,
		PID:       999999,
		Now:       time.Date(2027, 1, 2, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildRunStartReport returned error: %v", err)
	}
	return report
}

func writeRunTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setRunManifestStatus(t *testing.T, manifest RunManifest, status string) {
	t.Helper()
	data, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	persisted.Status = status
	if strings.EqualFold(strings.TrimSpace(status), "completed") || strings.EqualFold(strings.TrimSpace(status), RunStatusNotReviewed) {
		persisted.FinishedAt = "2027-01-02T01:03:00Z"
	}
	encoded, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(encoded, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func markRunManifestCompleted(t *testing.T, manifest RunManifest) {
	t.Helper()
	setRunManifestStatus(t, manifest, "completed")
}

func TestBuildRunStatusReportMarksZeroToolReviewerRunNotReviewed(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-zero-tool", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, testZeroToolEventLog)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil {
		t.Fatal("run status returned no manifest")
	}
	if report.Manifest.Status != RunStatusNotReviewed {
		t.Fatalf("status = %q, want %q", report.Manifest.Status, RunStatusNotReviewed)
	}
	if report.Manifest.FinishedAt == "" || report.Manifest.ResultSHA256 == "" {
		t.Fatalf("not_reviewed run lost result completion metadata: %+v", report.Manifest)
	}
	if !strings.Contains(report.NextStep, "no tool execution") || !strings.Contains(report.NextStep, "new reviewer run") {
		t.Fatalf("not_reviewed next step = %q, want new reviewer run guidance", report.NextStep)
	}
	text := FormatRunStatus(report)
	if !strings.Contains(text, "status=not_reviewed") || !strings.Contains(text, "new reviewer run") {
		t.Fatalf("formatted status missing not_reviewed guidance:\n%s", text)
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
		t.Fatalf("persisted status = %q, want %q", persisted.Status, RunStatusNotReviewed)
	}
}

func TestBuildRunStatusReportKeepsToolActiveReviewerRunCompleted(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-tool-active", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, testToolActivityEventLog)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != "completed" {
		t.Fatalf("tool-active reviewer run status = %+v, want completed", report.Manifest)
	}
}

func TestBuildRunStatusReportKeepsNonReviewerZeroToolRunCompleted(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "implementer-zero-tool", "implementer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "done\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, testZeroToolEventLog)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != "completed" {
		t.Fatalf("non-reviewer zero-tool run status = %+v, want completed", report.Manifest)
	}
}

func TestBuildRunStatusReportDowngradesLegacyCompletedZeroToolReviewerRun(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-legacy-completed", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, testZeroToolEventLog)
	markRunManifestCompleted(t, start.Manifest)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != RunStatusNotReviewed {
		t.Fatalf("legacy completed zero-tool run status = %+v, want %q", report.Manifest, RunStatusNotReviewed)
	}
}

func TestBuildRunStatusReportNormalizesNoncanonicalCompletedStatuses(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		eventLog   string
		wantStatus string
	}{
		{name: "mixed case zero tool", status: "Completed", eventLog: testZeroToolEventLog, wantStatus: RunStatusNotReviewed},
		{name: "whitespace zero tool", status: " \tCOMPLETED \n", eventLog: testZeroToolEventLog, wantStatus: RunStatusNotReviewed},
		{name: "mixed case tool active", status: " Completed ", eventLog: testToolActivityEventLog, wantStatus: "completed"},
		{name: "whitespace not reviewed", status: " NOT_REVIEWED ", eventLog: testZeroToolEventLog, wantStatus: RunStatusNotReviewed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stateRoot := t.TempDir()
			start := startRunForReviewerTest(t, stateRoot, "review-noncanonical-status", "reviewer", true)
			writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
			writeRunTestFile(t, start.Manifest.EventLogPath, tt.eventLog)
			setRunManifestStatus(t, start.Manifest, tt.status)

			report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
			if err != nil {
				t.Fatalf("BuildRunStatusReport returned error: %v", err)
			}
			if report.Manifest == nil || report.Manifest.Status != tt.wantStatus {
				t.Fatalf("status = %+v, want %q", report.Manifest, tt.wantStatus)
			}
			data, err := os.ReadFile(start.Manifest.ManifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted RunManifest
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted.Status != tt.wantStatus {
				t.Fatalf("persisted status = %q, want %q", persisted.Status, tt.wantStatus)
			}
		})
	}
}

func TestBuildRunStatusReportKeepsReviewerRunWithoutEventLogCompleted(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-external-no-log", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != "completed" {
		t.Fatalf("reviewer run without event log status = %+v, want completed", report.Manifest)
	}
}

func TestIsReviewerToolExecutionItemOnlyAcceptsExecutionTypes(t *testing.T) {
	for _, itemType := range []string{
		"command_execution",
		"file_change",
		"mcp_tool_call",
		"web_search",
		"computer_use",
		" Command_Execution ",
	} {
		if !isReviewerToolExecutionItem(itemType) {
			t.Errorf("isReviewerToolExecutionItem(%q) = false, want true", itemType)
		}
	}
	for _, itemType := range []string{
		"",
		"agent_message",
		"reasoning",
		"todo_list",
		"tool_metadata",
		"not_a_tool",
		"local_shell_call",
		"custom_tool_call",
	} {
		if isReviewerToolExecutionItem(itemType) {
			t.Errorf("isReviewerToolExecutionItem(%q) = true, want false", itemType)
		}
	}
}

func TestReviewerUnknownToolLikeItemDoesNotCountAsToolActivity(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-tool-metadata-only", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, `{"type":"thread.started"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"tool_metadata","text":"metadata"}}
{"type":"item.completed","item":{"id":"item_1","type":"custom_tool_call","name":"metadata"}}
{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"판정: GO"}}
{"type":"turn.completed"}
`)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != RunStatusNotReviewed {
		t.Fatalf("unknown tool-like item reviewer run status = %+v, want %q", report.Manifest, RunStatusNotReviewed)
	}
}

func TestReviewerZeroToolEventLogIgnoresTodoOnlyActivity(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-todo-only", "reviewer", true)
	writeRunTestFile(t, start.Manifest.ResultPath, "판정: GO\n")
	writeRunTestFile(t, start.Manifest.EventLogPath, `{"type":"thread.started"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"todo_list","items":[{"text":"review","completed":true}]}}
{"type":"item.completed","item":{"id":"item_1","type":"reasoning","text":"checking"}}
{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"판정: GO"}}
{"type":"turn.completed"}
`)

	report, err := BuildRunStatusReport(RunSelectInput{RunID: start.Manifest.RunID, StateRoot: stateRoot})
	if err != nil {
		t.Fatalf("BuildRunStatusReport returned error: %v", err)
	}
	if report.Manifest == nil || report.Manifest.Status != RunStatusNotReviewed {
		t.Fatalf("todo-only reviewer run status = %+v, want %q", report.Manifest, RunStatusNotReviewed)
	}
}

func TestRunCompleteMarksZeroToolReviewerRunNotReviewed(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-complete-zero-tool", "reviewer", false)
	writeRunTestFile(t, start.Manifest.EventLogPath, testZeroToolEventLog)

	report, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1080,
		RunID:     start.Manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("BuildRunCompleteReport returned error: %v", err)
	}
	if report.StatusAfter != RunStatusNotReviewed {
		t.Fatalf("status after = %q, want %q", report.StatusAfter, RunStatusNotReviewed)
	}
	if report.Manifest.Status != RunStatusNotReviewed {
		t.Fatalf("manifest status = %q, want %q", report.Manifest.Status, RunStatusNotReviewed)
	}
	if strings.Contains(report.NextStep, "gira run receipt") || !strings.Contains(report.NextStep, "new reviewer run") {
		t.Fatalf("not_reviewed next step = %q, want new reviewer run guidance", report.NextStep)
	}
	stored, err := os.ReadFile(start.Manifest.ResultPath)
	if err != nil || string(stored) != "recommended_action: approve\n" {
		t.Fatalf("zero-tool reviewer result was not preserved: %q err=%v", stored, err)
	}
	if _, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1080,
		RunID:     start.Manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	}); err == nil || !strings.Contains(err.Error(), "not reviewed") {
		t.Fatalf("re-completing not_reviewed run error = %v, want not reviewed refusal", err)
	}
}

func TestRunCompleteKeepsReviewerRunWithoutEventLogCompleted(t *testing.T) {
	stateRoot := t.TempDir()
	start := startRunForReviewerTest(t, stateRoot, "review-complete-no-log", "reviewer", false)

	report, err := BuildRunCompleteReport(RunCompleteInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1080,
		RunID:     start.Manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("recommended_action: approve\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("BuildRunCompleteReport returned error: %v", err)
	}
	if report.StatusAfter != "completed" || report.Manifest.Status != "completed" {
		t.Fatalf("external reviewer run without event log = %+v, want completed", report)
	}
	if !strings.Contains(report.NextStep, "gira run receipt") {
		t.Fatalf("completed reviewer next step = %q, want receipt bridge", report.NextStep)
	}
}

func TestBuildReviewReceiptRejectsZeroToolReviewerRun(t *testing.T) {
	stateRoot := t.TempDir()
	manifest := writeReviewerRunFixture(t, stateRoot, "review-receipt-zero-tool", "reviewer", "recommended_action: approve\n")
	writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), "events.jsonl"), testZeroToolEventLog)
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             manifest.RunID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "no tool execution") || !strings.Contains(err.Error(), "new reviewer run") {
		t.Fatalf("zero-tool reviewer receipt error = %v, want not reviewed refusal", err)
	}
	if len(runner.posts) != 0 {
		t.Fatalf("zero-tool reviewer receipt posted reviews: %v", runner.posts)
	}
	data, readErr := os.ReadFile(manifest.ManifestPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	var persisted RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != RunStatusNotReviewed {
		t.Fatalf("persisted receipt run status = %q, want %q", persisted.Status, RunStatusNotReviewed)
	}
}

type failingReceiptRunner struct {
	calls int
}

func (r *failingReceiptRunner) Run(string, ...string) ([]byte, error) {
	r.calls++
	return nil, os.ErrPermission
}

func TestBuildReviewReceiptRejectsZeroToolReviewerRunWithoutProviderCalls(t *testing.T) {
	stateRoot := t.TempDir()
	manifest := writeReviewerRunFixture(t, stateRoot, "review-receipt-zero-tool-nil-status", "reviewer", "recommended_action: approve\n")
	writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), "events.jsonl"), testZeroToolEventLog)
	runner := &failingReceiptRunner{}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             manifest.RunID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, nil, runner)
	if err == nil || !strings.Contains(err.Error(), "no tool execution") || !strings.Contains(err.Error(), "new reviewer run") {
		t.Fatalf("zero-tool reviewer receipt error = %v, want not reviewed refusal", err)
	}
	if runner.calls != 0 {
		t.Fatalf("zero-tool reviewer receipt made %d provider/policy calls before rejection", runner.calls)
	}
}

func TestBuildReviewReceiptRejectsNoncanonicalCompletedZeroToolStatusWithoutProviderCalls(t *testing.T) {
	for _, statusValue := range []string{"Completed", " COMPLETED ", "completed\t"} {
		t.Run(strings.TrimSpace(statusValue), func(t *testing.T) {
			stateRoot := t.TempDir()
			manifest := writeReviewerRunFixture(t, stateRoot, "review-receipt-zero-tool-noncanonical", "reviewer", "recommended_action: approve\n")
			setRunManifestStatus(t, manifest, statusValue)
			writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), "events.jsonl"), testZeroToolEventLog)
			runner := &failingReceiptRunner{}
			_, err := BuildReviewReceiptReport(ReviewReceiptInput{
				Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:            7,
				RunID:             manifest.RunID,
				StateRoot:         stateRoot,
				ImplementerID:     "implementer-run",
				ImplementerRunRef: "worker://implementer-run",
				DryRun:            true,
			}, nil, runner)
			if err == nil || !strings.Contains(err.Error(), "no tool execution") || !strings.Contains(err.Error(), "new reviewer run") {
				t.Fatalf("noncanonical zero-tool receipt error = %v, want not reviewed refusal", err)
			}
			if runner.calls != 0 {
				t.Fatalf("noncanonical zero-tool receipt made %d provider/policy calls before rejection", runner.calls)
			}
		})
	}
}

func TestBuildReviewReceiptAcceptsNoncanonicalCompletedToolActiveRun(t *testing.T) {
	stateRoot := t.TempDir()
	manifest := writeReviewerRunFixture(t, stateRoot, "review-receipt-tool-active-noncanonical", "reviewer", "recommended_action: approve\n")
	setRunManifestStatus(t, manifest, " Completed ")
	writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), "events.jsonl"), testToolActivityEventLog)
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             manifest.RunID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatalf("tool-active noncanonical reviewer receipt returned error: %v", err)
	}
	if report.Verdict != "GO" {
		t.Fatalf("receipt verdict = %q, want GO", report.Verdict)
	}
}

func TestBuildReviewReceiptAcceptsToolActiveReviewerRun(t *testing.T) {
	stateRoot := t.TempDir()
	manifest := writeReviewerRunFixture(t, stateRoot, "review-receipt-tool-active", "reviewer", "recommended_action: approve\n")
	writeRunTestFile(t, filepath.Join(filepath.Dir(manifest.ManifestPath), "events.jsonl"), testToolActivityEventLog)
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             manifest.RunID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatalf("tool-active reviewer receipt returned error: %v", err)
	}
	if report.Verdict != "GO" {
		t.Fatalf("receipt verdict = %q, want GO", report.Verdict)
	}
}
