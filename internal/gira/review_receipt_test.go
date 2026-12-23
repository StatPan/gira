package gira

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type reviewReceiptTestRunner struct {
	login string
	posts []string
}

func (r *reviewReceiptTestRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	switch key {
	case "gh api user --jq .login":
		return []byte(r.login + "\n"), nil
	}
	if name == "gh" && len(args) >= 2 && args[0] == "pr" && args[1] == "review" {
		r.posts = append(r.posts, key)
		return []byte("review posted\n"), nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func writeReviewerRunFixture(t *testing.T, stateRoot string, runID string, role string, result string) RunManifest {
	t.Helper()
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runDir := filepath.Join(stateRoot, "runs", runID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(runDir, "manifest.json")
	resultPath := filepath.Join(runDir, "result.md")
	if err := os.WriteFile(resultPath, []byte(result), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := RunManifest{
		SchemaVersion: RunManifestSchemaVersion,
		RunID:         runID,
		Repo:          repo.FullName(),
		Ticket:        7,
		Role:          role,
		Executor:      "codex",
		Status:        "completed",
		ManifestPath:  manifestPath,
		ResultPath:    resultPath,
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func reviewReceiptTestStatus(headSHA, baseSHA string) DevPRStatusResult {
	return DevPRStatusResult{
		Repo:     "StatPan/gira",
		Issue:    7,
		PRNumber: 8,
		PRURL:    "https://github.com/StatPan/gira/pull/8",
		Author:   "implementer",
		HeadSHA:  headSHA,
		BaseSHA:  baseSHA,
		Binding:  DevPRBinding{Trusted: true, Source: "test", BaseRef: "dev"},
	}
}

func TestParseReviewerRunResult(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		want    string
		wantErr bool
	}{
		{name: "fenced json approve", text: "notes\n```json\n{\"recommended_action\":\"approve\",\"reviewer_notes\":\"looks good\",\"test_gaps\":[\"none\"]}\n```", want: "approve"},
		{name: "fenced json with nested object", text: "```json\n{\"recommended_action\":\"approve\",\"details\":{\"checked\":[\"tests\"]}}\n```", want: "approve"},
		{name: "line request changes", text: "Recommended action: request_changes\n", want: "request_changes"},
		{name: "verdict line", text: "Verdict = APPROVE\n", want: "approve"},
		{name: "conflicting", text: "recommended_action: approve\nverdict: request_changes\n", wantErr: true},
		{name: "unsupported action", text: "recommended_action: ask_human\n", wantErr: true},
		{name: "missing", text: "the review finished\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := reviewReceiptVerdict(tt.text, "")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Action != tt.want {
				t.Fatalf("action=%q, want %q", got.Action, tt.want)
			}
		})
	}
}

func TestBuildReviewReceiptApprovePostsAndSatisfiesVerifier(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-1", "reviewer", "```json\n{\"recommended_action\":\"approve\",\"reviewer_notes\":\"checked\"}\n```\n")
	headSHA := strings.Repeat("a", 40)
	baseSHA := strings.Repeat("b", 40)
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	runner := &reviewReceiptTestRunner{login: "review-bot"}

	dry, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-1",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-1",
		ImplementerRunRef: "worker://implementer-run-1",
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Verdict != "GO" || dry.Applied || len(runner.posts) != 0 {
		t.Fatalf("dry run must build GO without posting: %+v posts=%v", dry, runner.posts)
	}
	if dry.Receipt == nil || dry.Receipt.Reviewer.ID != "review-run-1" || dry.Receipt.Reviewer.RunRef != "gira-run:review-run-1" {
		t.Fatalf("receipt must bind the reviewer run: %+v", dry.Receipt)
	}

	applied, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-1",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-1",
		ImplementerRunRef: "worker://implementer-run-1",
		Apply:             true,
	}, &status, runner)
	if err != nil {
		t.Fatal(err)
	}
	if !applied.Applied || len(runner.posts) != 1 || !strings.Contains(runner.posts[0], "gh pr review 8") {
		t.Fatalf("apply must post exactly one review: %+v posts=%v", applied, runner.posts)
	}

	review := finishReview{ID: 11, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:00:00Z", Body: applied.Body}
	review.User.Login = "review-bot"
	policy := reviewReceiptValidationPolicy("review-bot", "dev")
	resolved, _, _, _, _ := evaluateIndependentReviewReceipts(RepoRef{Owner: "StatPan", Name: "gira"}, status, policy, []finishReview{review})
	if resolved.Status != "independent_recorded" {
		t.Fatalf("generated receipt must satisfy the verifier: %+v", resolved)
	}

	staleStatus := status
	staleStatus.HeadSHA = strings.Repeat("c", 40)
	stale, _, _, _, _ := evaluateIndependentReviewReceipts(RepoRef{Owner: "StatPan", Name: "gira"}, staleStatus, policy, []finishReview{review})
	if stale.Status == "independent_recorded" {
		t.Fatalf("stale head receipt must not satisfy the verifier: %+v", stale)
	}
}

func TestBuildReviewReceiptRequestChangesCarriesBlockingFinding(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-2", "reviewer", "recommended_action: request_changes\nReviewer notes: needs a test\n")
	status := reviewReceiptTestStatus(strings.Repeat("a", 40), strings.Repeat("b", 40))
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-2",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-2",
		ImplementerRunRef: "worker://implementer-run-2",
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatal(err)
	}
	if report.Verdict != "BLOCKED" || report.Receipt == nil || len(report.Receipt.Findings) != 1 {
		t.Fatalf("request_changes must produce one blocking finding: %+v", report.Receipt)
	}
	finding := report.Receipt.Findings[0]
	if finding.Severity != "blocking" || finding.Status != "open" {
		t.Fatalf("finding must be open and blocking: %+v", finding)
	}
}

func TestBuildReviewReceiptRejectsAuthorRecorder(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-3", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(strings.Repeat("a", 40), strings.Repeat("b", 40))
	runner := &reviewReceiptTestRunner{login: status.Author}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-3",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-3",
		ImplementerRunRef: "worker://implementer-run-3",
		DryRun:            true,
	}, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "pull request author") {
		t.Fatalf("author recorder must be rejected, got %v", err)
	}
}

func TestBuildReviewReceiptRequiresReviewerRole(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "worker-run", "implementer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(strings.Repeat("a", 40), strings.Repeat("b", 40))
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "worker-run",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-3",
		ImplementerRunRef: "worker://implementer-run-3",
		DryRun:            true,
	}, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "reviewer run is required") {
		t.Fatalf("non-reviewer run must be rejected, got %v", err)
	}
}

func TestRecordedReviewRejectsAuthorReceipt(t *testing.T) {
	const (
		headSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	status.Author = "implementer"
	policy := FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"implementer"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
	receipt := IndependentReviewReceipt{
		SchemaVersion: IndependentReviewReceiptSchema,
		Repository:    repo.FullName(),
		PullRequest:   8,
		HeadSHA:       headSHA,
		BaseRef:       "dev",
		BaseSHA:       baseSHA,
		Verdict:       "GO",
		Reviewer:      IndependentReviewIdentity{ID: "review-run", Kind: "ai", RunRef: "gira-run:review-run"},
		Implementer:   IndependentReviewIdentity{ID: "implementer-run", Kind: "ai", RunRef: "worker://implementer-run"},
		Recorder:      "implementer",
		Independent:   true,
		EvidenceRefs:  []string{"https://github.com/StatPan/gira/pull/8"},
		Findings:      []IndependentReviewFinding{},
		Limitations:   []string{"test only"},
	}
	body := IndependentReviewReceiptMarker + "\n" + string(mustJSON(t, receipt)) + "\n"
	review := finishReview{ID: 5, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:00:00Z", Body: body}
	review.User.Login = "implementer"
	reviews := [][]finishReview{{review}}
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp": mustJSON(t, reviews),
	}}
	evidence := FinishReviewEvidence{HeadSHA: headSHA, BaseSHA: baseSHA, Decision: "COMMENTED"}
	got := recordedIndependentReviewEvidence(repo, status, policy, runner, evidence)
	if got.Blocker != "recorded_review_author" {
		t.Fatalf("author receipt blocker=%q, want recorded_review_author (%+v)", got.Blocker, got)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
