package gira

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reviewReceiptTestHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const reviewReceiptTestBase = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

const reviewReceiptTestConfig = `repo: StatPan/gira
finish_review_policy: required_or_recorded_independent
branch_policy:
  development_base: dev
  production_base: main
recorded_review:
  allowed_recorders:
    - review-bot
  allowed_base_branches:
    - dev
profiles:
  default:
    labels: []
`

const reviewReceiptTestGate = `{"schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":["review-bot","implementer"],"allowed_base_branches":["dev"]}`

type reviewReceiptTestRunner struct {
	login      string
	posts      []string
	postCommit string
	reviews    []finishReview
	config     string
	gate       string
	noGate     bool
}

func (r *reviewReceiptTestRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	switch key {
	case "gh api user --jq .login":
		return []byte(r.login + "\n"), nil
	case "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + reviewReceiptTestBase:
		config := r.config
		if config == "" {
			config = reviewReceiptTestConfig
		}
		content := base64.StdEncoding.EncodeToString([]byte(config))
		return json.Marshal(map[string]string{
			"type": "file", "path": ".gira/config.yaml", "encoding": "base64", "content": content,
		})
	case "gh api repos/StatPan/gira/contents/config/independent-review-gate.v1.json --method GET -f ref=" + reviewReceiptTestBase:
		if r.noGate {
			return nil, fmt.Errorf("HTTP 404: Not Found")
		}
		gate := r.gate
		if gate == "" {
			gate = reviewReceiptTestGate
		}
		return githubContentsFile(RecordedReviewGatePath, gate), nil
	case "gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp":
		return json.Marshal([][]finishReview{r.reviews})
	}
	if name == "gh" && len(args) >= 6 && args[0] == "api" && args[1] == "--method" && args[2] == "POST" && strings.HasSuffix(args[3], "/pulls/8/reviews") {
		r.posts = append(r.posts, key)
		commit := ""
		for _, arg := range args {
			if strings.HasPrefix(arg, "commit_id=") {
				commit = strings.TrimPrefix(arg, "commit_id=")
			}
		}
		if r.postCommit != "" {
			commit = r.postCommit
		}
		return json.Marshal(map[string]any{"id": 1, "commit_id": commit, "state": "COMMENTED"})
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
		PullRequest:   8,
		HeadSHA:       reviewReceiptTestHead,
		BaseRef:       "dev",
		BaseSHA:       reviewReceiptTestBase,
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
		{name: "uppercase json fence", text: "```JSON\n{\"recommended_action\":\"approve\"}\n```", want: "approve"},
		{name: "case varied verdict field", text: "```json\n{\"Verdict\":\"approve\"}\n```", want: "approve"},
		{name: "line request changes", text: "Recommended action: request_changes\n", want: "request_changes"},
		{name: "verdict line", text: "Verdict = APPROVE\n", want: "approve"},
		{name: "conflicting", text: "recommended_action: approve\nverdict: request_changes\n", wantErr: true},
		{name: "conflicting json fields", text: `{"recommended_action":"approve","verdict":"request_changes"}`, wantErr: true},
		{name: "unsupported action", text: "recommended_action: ask_human\n", wantErr: true},
		{name: "missing", text: "the review finished\n", wantErr: true},
		{name: "empty", text: "   \n", wantErr: true},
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

func TestReviewReceiptVerdictRejectsContradictingOverride(t *testing.T) {
	_, err := reviewReceiptVerdict("recommended_action: request_changes\n", "approve")
	if err == nil || !strings.Contains(err.Error(), "contradicts") {
		t.Fatalf("an override must not reverse the reviewer result, got %v", err)
	}
	verdict, err := reviewReceiptVerdict("notes only\n", "approve")
	if err != nil || verdict.Action != "approve" {
		t.Fatalf("an override may confirm a missing verdict: %+v err=%v", verdict, err)
	}
}

func TestReviewReceiptVerdictRejectsMalformedMetadataOverride(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{
			name: "string test gaps",
			text: "```json\n{\"recommended_action\":\"request_changes\",\"reviewer_notes\":\"Blocking defect remains.\",\"test_gaps\":\"Integration tests missing.\"}\n```",
		},
		{
			name: "wrong type notes",
			text: "```json\n{\"recommended_action\":\"request_changes\",\"reviewer_notes\":42}\n```",
		},
		{
			name: "malformed json fence",
			text: "```json\n{\"recommended_action\":\"request_changes\",\n```",
		},
		{
			name: "unclosed json fence",
			text: "```json\n{\"recommended_action\":\"request_changes\"}",
		},
		{
			name: "uppercase json fence",
			text: "```JSON\n{\"recommended_action\":\"request_changes\"}\n```",
		},
		{
			name: "duplicate verdict keys",
			text: `{"verdict":"request_changes","verdict":"approve"}`,
		},
		{
			name: "duplicate mixed-case verdict keys",
			text: `{"Verdict":"request_changes","verdict":"approve"}`,
		},
		{
			name: "case varied verdict field",
			text: `{"Verdict":"request_changes"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := reviewReceiptVerdict(tt.text, "approve")
			if err == nil {
				t.Fatal("an override must not bypass an explicit or malformed reviewer verdict")
			}
		})
	}
}

func TestBuildReviewReceiptRequiresCurrentReviewedBinding(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-stale", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(strings.Repeat("c", 40), reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-stale",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "start a new reviewer run") {
		t.Fatalf("a reviewer run bound to another head must be rejected, got %v", err)
	}
}

func TestBuildReviewReceiptRequiresRecordedPolicyAndAllowlistedRecorder(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-policy", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	input := ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-policy",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}

	runner := &reviewReceiptTestRunner{login: "untrusted-recorder"}
	_, err := BuildReviewReceiptReport(input, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "not in recorded_review.allowed_recorders") {
		t.Fatalf("a recorder outside the committed allowlist must be rejected, got %v", err)
	}

	runner = &reviewReceiptTestRunner{login: "review-bot", config: "repo: StatPan/gira\nfinish_review_policy: none\nprofiles:\n  default:\n    labels: []\n"}
	_, err = BuildReviewReceiptReport(input, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "finish_review_policy") {
		t.Fatalf("a repository without recorded review must be rejected, got %v", err)
	}
}

func TestBuildReviewReceiptRejectsReviewBoundToAnotherCommit(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-push", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot", postCommit: strings.Repeat("d", 40)}
	_, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-push",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		Apply:             true,
	}, &status, runner)
	if err == nil || !strings.Contains(err.Error(), "not reviewed head") {
		t.Fatalf("a review bound to another commit must be rejected, got %v", err)
	}
}

func TestBuildReviewReceiptResolvesEarlierFinding(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-blocked", "reviewer", "recommended_action: request_changes\n")
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	blockedRunner := &reviewReceiptTestRunner{login: "review-bot"}
	blocked, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-blocked",
		StateRoot:         stateRoot,
		ReviewerID:        "reviewer-a",
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}, &status, blockedRunner)
	if err != nil {
		t.Fatal(err)
	}
	prior := finishReview{ID: 21, State: "COMMENTED", CommitID: reviewReceiptTestHead, SubmittedAt: "2026-12-23T10:00:00Z", Body: blocked.Body}
	prior.User.Login = "review-bot"

	writeReviewerRunFixture(t, stateRoot, "review-approved", "reviewer", "recommended_action: approve\n")
	runner := &reviewReceiptTestRunner{login: "review-bot", reviews: []finishReview{prior}}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-approved",
		StateRoot:         stateRoot,
		ReviewerID:        "reviewer-a",
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		ResolveFindingIDs: []string{"review-result"},
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatal(err)
	}
	if report.Verdict != "GO" || report.Receipt == nil || len(report.Receipt.Findings) != 1 {
		t.Fatalf("approving run must resolve the earlier finding: %+v", report.Receipt)
	}
	if finding := report.Receipt.Findings[0]; finding.Status != "resolved" || finding.ID != "review-result" {
		t.Fatalf("unexpected resolution finding: %+v", finding)
	}
	policy := FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"review-bot"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
	resolution := finishReview{ID: 22, State: "COMMENTED", CommitID: reviewReceiptTestHead, SubmittedAt: "2026-12-23T10:05:00Z", Body: report.Body}
	resolution.User.Login = "review-bot"
	evaluation, _, _, _, _ := evaluateIndependentReviewReceipts(RepoRef{Owner: "StatPan", Name: "gira"}, status, policy, []finishReview{prior, resolution})
	if evaluation.Status != "independent_recorded" {
		t.Fatalf("resolved finding must unblock the recorded lane: %+v", evaluation)
	}
}

func TestBuildReviewReceiptNextStepPreservesInputs(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-next", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-next",
		StateRoot:         stateRoot,
		ReviewerID:        "reviewer-a",
		ImplementerID:     "implementer-run",
		ImplementerKind:   "human",
		ImplementerRunRef: "worker://implementer-run",
		VerdictOverride:   "approve",
		EvidenceRefs:      []string{"https://example.test/evidence"},
		Limitations:       []string{"fixture limitation"},
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--reviewer-id reviewer-a", "--implementer-kind human", "--verdict approve", "--evidence-ref https://example.test/evidence", "--limitation", "fixture limitation", "--apply"} {
		if !strings.Contains(report.NextStep, want) {
			t.Fatalf("next step %q missing %q", report.NextStep, want)
		}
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
	if !applied.Applied || len(runner.posts) != 1 || !strings.Contains(runner.posts[0], "/pulls/8/reviews") || !strings.Contains(runner.posts[0], "commit_id="+headSHA) {
		t.Fatalf("apply must post exactly one review pinned to the reviewed head: %+v posts=%v", applied, runner.posts)
	}

	review := finishReview{ID: 11, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:00:00Z", Body: applied.Body}
	review.User.Login = "review-bot"
	policy := FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"review-bot"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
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

func TestBuildReviewReceiptAllowsAuthorRecorder(t *testing.T) {
	stateRoot := t.TempDir()
	writeReviewerRunFixture(t, stateRoot, "review-run-3", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(strings.Repeat("a", 40), strings.Repeat("b", 40))
	runner := &reviewReceiptTestRunner{login: status.Author}
	report, err := BuildReviewReceiptReport(ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-3",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run-3",
		ImplementerRunRef: "worker://implementer-run-3",
		DryRun:            true,
	}, &status, runner)
	if err != nil {
		t.Fatalf("the PR author may record a receipt when reviewer and implementer runs differ: %v", err)
	}
	if report.Receipt == nil || report.Receipt.Recorder != status.Author ||
		report.Receipt.Reviewer.RunRef == report.Receipt.Implementer.RunRef ||
		report.Receipt.Reviewer.ID == report.Receipt.Implementer.ID {
		t.Fatalf("receipt must keep the recorder account and distinct run identities: %+v", report.Receipt)
	}
	review := finishReview{ID: 5, State: "COMMENTED", CommitID: reviewReceiptTestHead, SubmittedAt: "2026-12-23T10:00:00Z", Body: report.Body}
	review.User.Login = status.Author
	resolved, _, _, _, _ := evaluateIndependentReviewReceipts(RepoRef{Owner: "StatPan", Name: "gira"}, status, FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"implementer"},
			AllowedBaseBranches: []string{"dev"},
		},
	}, []finishReview{review})
	if resolved.Status != "independent_recorded" {
		t.Fatalf("an author-recorded receipt with separate run identities must satisfy the verifier: %+v", resolved)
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

func TestRecordedReviewAcceptsAuthorRecordedReceipt(t *testing.T) {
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
	if got.Status != "independent_recorded" || got.Blocker != "" || got.Recorder != "implementer" {
		t.Fatalf("author-recorded receipt with distinct reviewer run must satisfy the gate: %+v", got)
	}
}

func TestRecordedReviewBlocksWithoutAnyReceipt(t *testing.T) {
	const (
		headSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	policy := FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"review-bot"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp": mustJSON(t, [][]finishReview{{}}),
	}}
	evidence := FinishReviewEvidence{HeadSHA: headSHA, BaseSHA: baseSHA, Decision: "REVIEW_REQUIRED"}
	got := recordedIndependentReviewEvidence(repo, status, policy, runner, evidence)
	if got.Blocker != "review_required_but_absent" {
		t.Fatalf("recorded mode without a receipt must block finish, got %+v", got)
	}
}

func TestRecordedReviewDoesNotDependOnAuthorMetadata(t *testing.T) {
	const (
		headSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	status.Author = ""
	policy := FinishReviewPolicy{
		Value: FinishReviewPolicyRecordedIndependent,
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"review-bot"},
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
		Reviewer:      IndependentReviewIdentity{ID: "reviewer-a", Kind: "ai", RunRef: "gira-run:reviewer-a"},
		Implementer:   IndependentReviewIdentity{ID: "implementer-run", Kind: "ai", RunRef: "worker://implementer-run"},
		Recorder:      "review-bot",
		Independent:   true,
		EvidenceRefs:  []string{"https://github.com/StatPan/gira/pull/8"},
		Findings:      []IndependentReviewFinding{},
		Limitations:   []string{"test only"},
	}
	review := finishReview{ID: 9, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:00:00Z", Body: IndependentReviewReceiptMarker + "\n" + string(mustJSON(t, receipt)) + "\n"}
	review.User.Login = "review-bot"
	reviewsKey := "gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp"

	evidence := FinishReviewEvidence{HeadSHA: headSHA, BaseSHA: baseSHA, Decision: "COMMENTED"}
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{reviewsKey: mustJSON(t, [][]finishReview{{review}})}}
	if got := recordedIndependentReviewEvidence(repo, status, policy, runner, evidence); got.Status != "independent_recorded" || got.Blocker != "" {
		t.Fatalf("a valid receipt must not require pull request author metadata, got %+v", got)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "author") {
			t.Fatalf("finish must not read author metadata to evaluate independence: %v", runner.calls)
		}
	}
}

func TestBuildReviewReceiptRequiresCompletedRunAndTrustedBinding(t *testing.T) {
	stateRoot := t.TempDir()
	manifest := writeReviewerRunFixture(t, stateRoot, "review-run-state", "reviewer", "recommended_action: approve\n")
	status := reviewReceiptTestStatus(reviewReceiptTestHead, reviewReceiptTestBase)
	input := ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             "review-run-state",
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		DryRun:            true,
	}

	prepared := manifest
	prepared.Status = "prepared"
	data, err := json.Marshal(prepared)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	if _, err := BuildReviewReceiptReport(input, &status, runner); err == nil || !strings.Contains(err.Error(), "completed reviewer run") {
		t.Fatalf("an incomplete reviewer run must be rejected, got %v", err)
	}

	if err := os.WriteFile(manifest.ManifestPath, mustJSON(t, manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	untrusted := status
	untrusted.Binding.Trusted = false
	if _, err := BuildReviewReceiptReport(input, &untrusted, runner); err == nil || !strings.Contains(err.Error(), "ambiguous or untrusted") {
		t.Fatalf("an untrusted PR binding must be rejected, got %v", err)
	}
}

func TestRecordedReviewUsesLatestReceiptFromSameAccount(t *testing.T) {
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
			AllowedRecorders:    []string{"review-bot", "implementer"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
	makeReceipt := func(recorder string, reviewerID string) string {
		receipt := IndependentReviewReceipt{
			SchemaVersion: IndependentReviewReceiptSchema,
			Repository:    repo.FullName(),
			PullRequest:   8,
			HeadSHA:       headSHA,
			BaseRef:       "dev",
			BaseSHA:       baseSHA,
			Verdict:       "GO",
			Reviewer:      IndependentReviewIdentity{ID: reviewerID, Kind: "ai", RunRef: "gira-run:" + reviewerID},
			Implementer:   IndependentReviewIdentity{ID: "implementer-run", Kind: "ai", RunRef: "worker://implementer-run"},
			Recorder:      recorder,
			Independent:   true,
			EvidenceRefs:  []string{"https://github.com/StatPan/gira/pull/8"},
			Findings:      []IndependentReviewFinding{},
			Limitations:   []string{"test only"},
		}
		return IndependentReviewReceiptMarker + "\n" + string(mustJSON(t, receipt)) + "\n"
	}
	authorReview := finishReview{ID: 5, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:00:00Z", Body: makeReceipt("implementer", "author-run")}
	authorReview.User.Login = "implementer"
	validReview := finishReview{ID: 6, State: "COMMENTED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:05:00Z", Body: makeReceipt("review-bot", "reviewer-a")}
	validReview.User.Login = "review-bot"
	nativeReview := finishReview{ID: 7, State: "APPROVED", CommitID: headSHA, SubmittedAt: "2026-12-23T10:06:00Z"}
	nativeReview.User.Login = "maintainer"
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp": mustJSON(t, [][]finishReview{{authorReview, validReview, nativeReview}}),
	}}

	evidence := FinishReviewEvidence{HeadSHA: headSHA, BaseSHA: baseSHA, Decision: "COMMENTED"}
	got := recordedIndependentReviewEvidence(repo, status, policy, runner, evidence)
	if got.Status != "independent_recorded" || got.Blocker != "" || got.ReviewerID != "reviewer-a" {
		t.Fatalf("the latest valid receipt from the same recorder must win: %+v", got)
	}

	mainOnly := status
	mainOnly.Binding.BaseRef = "main"
	nativeEvidence := FinishReviewEvidence{HeadSHA: headSHA, BaseSHA: baseSHA, Decision: "APPROVED"}
	got = recordedIndependentReviewEvidence(repo, mainOnly, policy, runner, nativeEvidence)
	if got.Status != "approved" || got.Source != "github_approval" || got.Blocker != "" {
		t.Fatalf("a receipt from an allowlisted base must not veto a native current-head approval: %+v", got)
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

func TestDecodeIndependentReviewReceiptRejectsDuplicateKeys(t *testing.T) {
	body := IndependentReviewReceiptMarker + "\n" + `{"schema_version":"gira-independent-review/v1","verdict":"BLOCKED","Verdict":"GO"}` + "\n"
	_, marked, err := decodeIndependentReviewReceipt(body)
	if !marked {
		t.Fatal("receipt marker must be recognized")
	}
	if err == nil || !strings.Contains(err.Error(), "duplicate JSON key") {
		t.Fatalf("duplicate receipt keys must be rejected, got %v", err)
	}
}

func TestBuildReviewReceiptPersistsCompletionBeforePosting(t *testing.T) {
	stateRoot := t.TempDir()
	runID := "review-receipt-persist"
	manifest := writeReviewerRunFixture(t, stateRoot, runID, "reviewer", "```json\n{\"recommended_action\":\"approve\"}\n```\n")
	manifest.Status = "running"
	manifest.PID = 999999
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest.ManifestPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	headSHA := strings.Repeat("a", 40)
	baseSHA := strings.Repeat("b", 40)
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	input := ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             runID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		Apply:             true,
	}
	if _, err := BuildReviewReceiptReport(input, &status, runner); err != nil {
		t.Fatalf("apply review receipt: %v", err)
	}
	storedBytes, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored RunManifest
	if err := json.Unmarshal(storedBytes, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status != "completed" || stored.ResultIdentity == "" || stored.ResultSHA256 == "" {
		t.Fatalf("receipt apply did not persist completion identity/digest: %+v", stored)
	}
	if err := os.WriteFile(manifest.ResultPath, []byte("```json\n{\"recommended_action\":\"request_changes\"}\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	input.DryRun = true
	input.Apply = false
	if _, err := BuildReviewReceiptReport(input, &status, runner); err == nil {
		t.Fatal("rewritten reviewer result was accepted after persisted completion")
	}
	if len(runner.posts) != 1 {
		t.Fatalf("posted receipts = %d, want 1", len(runner.posts))
	}
}

func TestBuildReviewReceiptEstablishesLegacyCompletedIdentity(t *testing.T) {
	stateRoot := t.TempDir()
	runID := "review-legacy-completed"
	manifest := writeReviewerRunFixture(t, stateRoot, runID, "reviewer", "```json\n{\"recommended_action\":\"approve\"}\n```\n")
	headSHA := strings.Repeat("a", 40)
	baseSHA := strings.Repeat("b", 40)
	status := reviewReceiptTestStatus(headSHA, baseSHA)
	runner := &reviewReceiptTestRunner{login: "review-bot"}
	input := ReviewReceiptInput{
		Repo:              RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:            7,
		RunID:             runID,
		StateRoot:         stateRoot,
		ImplementerID:     "implementer-run",
		ImplementerRunRef: "worker://implementer-run",
		Apply:             true,
	}
	if _, err := BuildReviewReceiptReport(input, &status, runner); err != nil {
		t.Fatalf("legacy completed receipt apply: %v", err)
	}
	storedBytes, err := os.ReadFile(manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored RunManifest
	if err := json.Unmarshal(storedBytes, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status != "completed" || stored.ResultIdentity == "" || stored.ResultSHA256 == "" {
		t.Fatalf("legacy completed receipt did not establish ownership: %+v", stored)
	}
	if err := os.WriteFile(manifest.ResultPath, []byte("```json\n{\"recommended_action\":\"request_changes\"}\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	input.Apply = false
	input.DryRun = true
	if _, err := BuildReviewReceiptReport(input, &status, runner); err == nil {
		t.Fatal("rewritten legacy result was accepted for a second receipt")
	}
	if len(runner.posts) != 1 {
		t.Fatalf("posted receipts = %d, want 1", len(runner.posts))
	}
}
