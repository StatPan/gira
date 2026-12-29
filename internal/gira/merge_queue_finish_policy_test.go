package gira

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// finishAwareMergeQueueClient wraps the production finish-policy evaluator
// with fixture PR listing and merge recording so tests can observe whether a
// merge is actually attempted.
type finishAwareMergeQueueClient struct {
	repo        RepoRef
	prs         []ReviewPR
	merged      []int
	finish      GHReviewGateClient
	finishCalls []int
}

func (c *finishAwareMergeQueueClient) Repo() RepoRef { return c.repo }

func (c *finishAwareMergeQueueClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{
		OperationMode:  OperationModeObservation,
		DeliveryPolicy: DeliveryPolicyNone,
		Source:         "merge_queue_finish_policy_test",
	}, nil
}

func (c *finishAwareMergeQueueClient) ListOpenPRs() ([]ReviewPR, error) { return c.prs, nil }

func (c *finishAwareMergeQueueClient) ListOpenIssues() ([]ReviewIssue, error) {
	return nil, nil
}

func (c *finishAwareMergeQueueClient) MergePR(number int) error {
	c.merged = append(c.merged, number)
	return nil
}

func (c *finishAwareMergeQueueClient) FinishReviewBlocker(number int) (string, string, error) {
	c.finishCalls = append(c.finishCalls, number)
	return c.finish.FinishReviewBlocker(number)
}

func recordedOnlyMergeQueueRunner(t *testing.T, prNumber int, headSHA, baseSHA string, reviews []finishReview) *finishPolicyTestRunner {
	t.Helper()
	const repoName = "StatPan/gira"
	config := "repo: StatPan/gira\nfinish_review_policy: recorded_only\nprofiles:\n  default:\n    labels: []\n"
	gate := fmt.Sprintf(
		`{"schema_version":%q,"policy":%q,"allowed_recorders":["qa-recorder"],"allowed_base_branches":["main"]}`,
		RecordedReviewGateSchema,
		FinishReviewPolicyRecordedOnly,
	)
	prView, err := json.Marshal(map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            fmt.Sprintf("https://github.com/%s/pull/%d", repoName, prNumber),
		"author":         map[string]string{"login": "pr-author-fixture"},
	})
	if err != nil {
		t.Fatalf("marshal PR fixture: %v", err)
	}
	reviewsJSON, err := json.Marshal([][]finishReview{reviews})
	if err != nil {
		t.Fatalf("marshal review fixture: %v", err)
	}
	outputs := map[string][]byte{
		fmt.Sprintf("gh pr view %d --repo %s --json number,state,isDraft,reviewDecision,headRefOid,baseRefOid,baseRefName,url,author", prNumber, repoName): prView,
		fmt.Sprintf("gh api repos/%s/contents/.gira/config.yaml --method GET -f ref=%s", repoName, baseSHA):                                                githubContentsFile(".gira/config.yaml", config),
		fmt.Sprintf("gh api repos/%s/contents/%s --method GET -f ref=%s", repoName, RecordedReviewGatePath, baseSHA):                                       githubContentsFile(RecordedReviewGatePath, gate),
		fmt.Sprintf("gh api repos/%s/git/ref/heads/main --jq .object.sha", repoName):                                                                       []byte(baseSHA + "\n"),
		fmt.Sprintf("gh api repos/%s/pulls/%d/reviews --paginate --slurp", repoName, prNumber):                                                             reviewsJSON,
	}
	return &finishPolicyTestRunner{outputs: outputs, errs: map[string]error{}}
}

func recordedOnlyMergeQueueClient(t *testing.T, runner *finishPolicyTestRunner, prNumber int) *finishAwareMergeQueueClient {
	t.Helper()
	repo, err := ParseRepoRef("StatPan/gira")
	if err != nil {
		t.Fatal(err)
	}
	return &finishAwareMergeQueueClient{
		repo: repo,
		prs: []ReviewPR{{
			Number:         prNumber,
			Body:           fmt.Sprintf("Closes #%d", prNumber),
			ReviewDecision: "APPROVED",
			CheckStatus:    "passing",
			UpdatedAt:      "2026-04-30T00:00:00Z",
		}},
		finish: NewGHReviewGateClient(repo, runner),
	}
}

func mergeQueueBlockedBlockers(report MergeQueueReport) ([]string, []ReviewGateFinding) {
	for _, item := range report.Blocked {
		return item.Blockers, item.Findings
	}
	return nil, nil
}

func TestMergeQueueRecordedOnlyBlocksReceiptlessPRAndReportsBlocker(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 90
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)

	for _, apply := range []bool{false, true} {
		name := "dry-run"
		if apply {
			name = "apply"
		}
		t.Run(name, func(t *testing.T) {
			runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, nil)
			client := recordedOnlyMergeQueueClient(t, runner, prNumber)
			report, err := BuildMergeQueue(client, now, apply)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if report.Mode != name {
				t.Fatalf("mode=%q want %q", report.Mode, name)
			}
			if len(report.Candidates) != 0 || len(report.Merged) != 0 || len(client.merged) != 0 {
				t.Fatalf("receipt-less PR must not be merged: report=%+v mergedCalls=%v", report, client.merged)
			}
			if len(report.Blocked) != 1 || report.Blocked[0].PR.Number != prNumber {
				t.Fatalf("blocked report must identify PR #%d: %+v", prNumber, report.Blocked)
			}
			blockers, findings := mergeQueueBlockedBlockers(report)
			if !contains(blockers, "review_required_but_absent") {
				t.Fatalf("blockers=%v want review_required_but_absent", blockers)
			}
			if len(findings) == 0 || findings[len(findings)-1].Code != "review_required_but_absent" || findings[len(findings)-1].Enforced != true {
				t.Fatalf("finish blocker finding missing or not enforced: %+v", findings)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "gh pr merge ") {
					t.Fatalf("blocked PR must not issue a merge command: %v", runner.calls)
				}
			}
			if len(client.finishCalls) != 1 || client.finishCalls[0] != prNumber {
				t.Fatalf("finish policy was not evaluated for PR #%d: %v", prNumber, client.finishCalls)
			}
		})
	}
}

func TestMergeQueueRecordedOnlyMergesCurrentHeadGOReceipt(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 91
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "APPROVED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 701, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber)

	dryRun, err := BuildMergeQueue(client, now, false)
	if err != nil {
		t.Fatalf("dry-run err=%v", err)
	}
	if len(dryRun.Blocked) != 0 || len(dryRun.Candidates) != 1 || len(dryRun.Merged) != 0 || len(client.merged) != 0 {
		t.Fatalf("valid receipt dry-run should offer one candidate without merging: %+v calls=%v", dryRun, client.merged)
	}
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("apply err=%v", err)
	}
	if len(report.Blocked) != 0 || len(report.Candidates) != 1 || len(report.Merged) != 1 || report.Merged[0] != prNumber {
		t.Fatalf("valid current-head receipt should merge PR #%d: %+v", prNumber, report)
	}
	if len(client.merged) != 1 || client.merged[0] != prNumber {
		t.Fatalf("merge calls=%v want [%d]", client.merged, prNumber)
	}
}

func TestMergeQueueRecordedOnlyBlocksStaleReceipt(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 92
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		oldHead  = "cccccccccccccccccccccccccccccccccccccccc"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	oldStatus := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        oldHead,
		BaseSHA:        baseSHA,
		ReviewDecision: "APPROVED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(oldStatus, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 702, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber)

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("apply err=%v", err)
	}
	if len(report.Candidates) != 0 || len(report.Merged) != 0 || len(client.merged) != 0 {
		t.Fatalf("stale receipt must not merge: report=%+v mergedCalls=%v", report, client.merged)
	}
	blockers, _ := mergeQueueBlockedBlockers(report)
	if !contains(blockers, "recorded_review_stale") {
		t.Fatalf("blockers=%v want recorded_review_stale", blockers)
	}
}

func TestMergeQueueWithoutCommittedFinishPolicyKeepsLegacyBehavior(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 93
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	prView, _ := json.Marshal(map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/93",
		"author":         map[string]string{"login": "pr-author-fixture"},
	})
	runner := &finishPolicyTestRunner{
		outputs: map[string][]byte{
			fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,baseRefOid,baseRefName,url,author", prNumber): prView,
		},
		errs: map[string]error{
			fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
			fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.toml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
		},
	}
	client := recordedOnlyMergeQueueClient(t, runner, prNumber)
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("apply err=%v", err)
	}
	if len(report.Blocked) != 0 || len(report.Merged) != 1 || report.Merged[0] != prNumber || len(client.merged) != 1 {
		t.Fatalf("missing committed policy must keep legacy merge behavior: report=%+v mergedCalls=%v", report, client.merged)
	}
}

func TestMergeQueueKeepsReviewLabelBlockerBehavior(t *testing.T) {
	t.Chdir(t.TempDir())
	repo, _ := ParseRepoRef("StatPan/gira")
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeReviewGateClient{repo: repo, prs: []ReviewPR{{
		Number:         94,
		Body:           "Closes #94",
		ReviewDecision: "APPROVED",
		CheckStatus:    "passing",
		Labels:         []string{"blocker"},
		UpdatedAt:      "2026-04-30T00:00:00Z",
	}}}
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
		t.Fatalf("label-blocked PR must stay blocked: report=%+v merged=%v", report, client.merged)
	}
	if !contains(report.Blocked[0].Blockers, BlockerUnresolvedBlocker) {
		t.Fatalf("blockers=%v want %s", report.Blocked[0].Blockers, BlockerUnresolvedBlocker)
	}
}
