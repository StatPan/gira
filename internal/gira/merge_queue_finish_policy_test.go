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
type mergeQueuePinCall struct {
	number int
	head   string
}

type finishAwareMergeQueueClient struct {
	repo        RepoRef
	prs         []ReviewPR
	merged      []int
	finish      GHReviewGateClient
	finishCalls []int
	pinCalls    []mergeQueuePinCall
}

func (c *finishAwareMergeQueueClient) Repo() RepoRef { return c.repo }

func (c *finishAwareMergeQueueClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{
		OperationMode:  OperationModeManaged,
		DeliveryPolicy: DeliveryPolicyRequired,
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

func (c *finishAwareMergeQueueClient) MergePRAtHead(number int, headSHA, headRefName string) error {
	if err := c.finish.MergePRAtHead(number, headSHA, headRefName); err != nil {
		return err
	}
	c.pinCalls = append(c.pinCalls, mergeQueuePinCall{number: number, head: headSHA})
	c.merged = append(c.merged, number)
	return nil
}

func (c *finishAwareMergeQueueClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	c.finishCalls = append(c.finishCalls, number)
	return c.finish.EvaluateFinishReviewPolicy(number)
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
		fmt.Sprintf("gh pr view %d --repo %s --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber, repoName): prView,
		fmt.Sprintf("gh api repos/%s/contents/.gira/config.yaml --method GET -f ref=%s", repoName, baseSHA):                                                                                                            githubContentsFile(".gira/config.yaml", config),
		fmt.Sprintf("gh api repos/%s/contents/%s --method GET -f ref=%s", repoName, RecordedReviewGatePath, baseSHA):                                                                                                   githubContentsFile(RecordedReviewGatePath, gate),
		fmt.Sprintf("gh api repos/%s/git/ref/heads/main --jq .object.sha", repoName):                                                                                                                                   []byte(baseSHA + "\n"),
		fmt.Sprintf("gh api repos/%s/pulls/%d/reviews --paginate --slurp", repoName, prNumber):                                                                                                                         reviewsJSON,
		fmt.Sprintf("gh api -X PUT repos/%s/pulls/%d/merge -f merge_method=squash -f sha=%s", repoName, prNumber, headSHA):                                                                                             []byte(`{"sha":"` + headSHA + `","merged":true,"message":"Pull Request successfully merged"}`),
	}
	return &finishPolicyTestRunner{outputs: outputs, errs: map[string]error{}}
}

func recordedOnlyMergeQueueClient(t *testing.T, runner *finishPolicyTestRunner, prNumber int, headSHA string) *finishAwareMergeQueueClient {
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
			HeadSHA:        headSHA,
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
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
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
			if contains(blockers, BlockerMissingApproval) {
				t.Fatalf("active finish policy must supersede generic missing_approval: %v", blockers)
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
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"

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
	if len(client.pinCalls) != 1 || client.pinCalls[0].number != prNumber || client.pinCalls[0].head != headSHA {
		t.Fatalf("merge must be pinned to evaluated head %s: %+v", headSHA, client.pinCalls)
	}
	wantMerge := fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", prNumber, headSHA)
	foundMerge := false
	for _, call := range runner.calls {
		if call == wantMerge {
			foundMerge = true
		}
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("merge queue must not use gh pr merge (which can defer via auto-merge/merge queue): %v", runner.calls)
		}
	}
	if !foundMerge {
		t.Fatalf("merge command missing head pin %q: %v", wantMerge, runner.calls)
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
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"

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
			fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber): prView,
		},
		errs: map[string]error{
			fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
			fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.toml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
		},
	}
	runner.outputs[fmt.Sprintf("gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha")] = []byte(baseSHA + "\n")
	runner.outputs[fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", prNumber, headSHA)] = []byte(`{"sha":"` + headSHA + `","merged":true,"message":"Pull Request successfully merged"}`)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("apply err=%v", err)
	}
	if len(report.Blocked) != 0 || len(report.Merged) != 1 || report.Merged[0] != prNumber || len(client.merged) != 1 {
		t.Fatalf("missing committed policy must keep legacy merge behavior: report=%+v mergedCalls=%v", report, client.merged)
	}
	if len(client.pinCalls) != 1 || client.pinCalls[0].head != headSHA {
		t.Fatalf("legacy merge must still pin evaluated head %s: %+v", headSHA, client.pinCalls)
	}
}

type policyActivationOrderingClient struct {
	repo      RepoRef
	prs       []ReviewPR
	activated bool
	evalOrder []int
	merged    []int
}

func (c *policyActivationOrderingClient) Repo() RepoRef { return c.repo }

func (c *policyActivationOrderingClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{OperationMode: OperationModeObservation, DeliveryPolicy: DeliveryPolicyNone, Source: "ordering_test"}, nil
}

func (c *policyActivationOrderingClient) ListOpenPRs() ([]ReviewPR, error) { return c.prs, nil }

func (c *policyActivationOrderingClient) ListOpenIssues() ([]ReviewIssue, error) { return nil, nil }

func (c *policyActivationOrderingClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	c.evalOrder = append(c.evalOrder, number)
	if c.activated {
		return FinishPolicyDecision{Blocker: "review_required_but_absent", Remediation: "Record a current-head independent review receipt.", HeadSHA: strings.Repeat("d", 40), PolicyValue: FinishReviewPolicyRecordedOnly}, nil
	}
	return FinishPolicyDecision{HeadSHA: strings.Repeat("c", 40), PolicyValue: FinishReviewPolicyRecordedOnly}, nil
}

func (c *policyActivationOrderingClient) MergePRAtHead(number int, headSHA, headRefName string) error {
	c.merged = append(c.merged, number)
	if number == 95 {
		c.activated = true
	}
	return nil
}

func (c *policyActivationOrderingClient) MergePR(number int) error {
	c.merged = append(c.merged, number)
	if number == 95 {
		c.activated = true
	}
	return nil
}

func TestMergeQueueReevaluatesPolicyImmediatelyBeforeEachMerge(t *testing.T) {
	repo, _ := ParseRepoRef("StatPan/gira")
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	client := &policyActivationOrderingClient{
		repo: repo,
		prs: []ReviewPR{
			{Number: 95, Body: "Closes #95", HeadSHA: strings.Repeat("c", 40), ReviewDecision: "REVIEW_REQUIRED", CheckStatus: "passing", UpdatedAt: "2026-04-30T00:00:00Z"},
			{Number: 96, Body: "Closes #96", HeadSHA: strings.Repeat("c", 40), ReviewDecision: "REVIEW_REQUIRED", CheckStatus: "passing", UpdatedAt: "2026-04-30T00:00:00Z"},
		},
	}
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 1 || client.merged[0] != 95 || len(report.Merged) != 1 || report.Merged[0] != 95 {
		t.Fatalf("activation merge must prevent the later PR from merging: merged=%v report=%+v", client.merged, report)
	}
	if len(report.Blocked) != 1 || report.Blocked[0].PR.Number != 96 || !contains(report.Blocked[0].Blockers, "review_required_but_absent") {
		t.Fatalf("later PR must be blocked by the activated policy: %+v", report.Blocked)
	}
	if fmt.Sprint(client.evalOrder) != "[95 96]" {
		t.Fatalf("evaluation order=%v want [95 96]", client.evalOrder)
	}
}

type headDriftMergeQueueRunner struct {
	static      *finishPolicyTestRunner
	currentHead string
	driftHead   string
	mergeCalls  []string
}

func (r *headDriftMergeQueueRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if strings.HasPrefix(key, "gh pr view ") {
		out, err := r.static.Run(name, args...)
		if err == nil {
			r.currentHead = r.driftHead
		}
		return out, err
	}
	if strings.HasPrefix(key, "gh api -X PUT repos/StatPan/gira/pulls/") && strings.Contains(key, "/merge ") {
		r.mergeCalls = append(r.mergeCalls, key)
		match := ""
		for _, arg := range args {
			if arg == "sha="+r.currentHead {
				match = arg
			}
		}
		if match == "" {
			return nil, fmt.Errorf("merge refused: REST merge is not pinned to current head %s: %s", r.currentHead, key)
		}
		return []byte(fmt.Sprintf(`{"sha":%q,"merged":true}`, r.currentHead)), nil
	}
	return r.static.Run(name, args...)
}

func TestMergeQueueApplyRefusesHeadChangedAfterEvaluation(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber      = 97
		evaluatedHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		driftedHead   = "dddddddddddddddddddddddddddddddddddddddd"
		baseSHA       = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        evaluatedHead,
		BaseSHA:        baseSHA,
		ReviewDecision: "APPROVED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 703, "qa-recorder", receipt)}
	static := recordedOnlyMergeQueueRunner(t, prNumber, evaluatedHead, baseSHA, reviews)
	runner := &headDriftMergeQueueRunner{static: static, currentHead: evaluatedHead, driftHead: driftedHead}
	repo, _ := ParseRepoRef("StatPan/gira")
	client := &finishAwareMergeQueueClient{
		repo: repo,
		prs: []ReviewPR{{
			Number:         prNumber,
			Body:           fmt.Sprintf("Closes #%d", prNumber),
			HeadSHA:        evaluatedHead,
			ReviewDecision: "REVIEW_REQUIRED",
			CheckStatus:    "passing",
			UpdatedAt:      "2026-04-30T00:00:00Z",
		}},
		finish: NewGHReviewGateClient(repo, runner),
	}
	_, err := BuildMergeQueue(client, now, true)
	if err == nil {
		t.Fatal("merge must fail when the PR head moves after evaluation")
	}
	if len(client.merged) != 0 || len(client.pinCalls) != 0 {
		t.Fatalf("head-drift merge must not be recorded: merged=%v pins=%+v", client.merged, client.pinCalls)
	}
	want := fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", prNumber, evaluatedHead)
	if len(runner.mergeCalls) != 1 || runner.mergeCalls[0] != want {
		t.Fatalf("merge call must pin evaluated head: got %v want [%s]", runner.mergeCalls, want)
	}
}

func TestMergeQueueBlocksWhenHeadChangesBetweenListingAndFinishEvaluation(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber   = 98
		listedHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		freshHead  = "dddddddddddddddddddddddddddddddddddddddd"
		baseSHA    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        freshHead,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 704, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, freshHead, baseSHA, reviews)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, freshHead)
	client.prs[0].HeadSHA = listedHead
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "passing"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(report.Candidates) != 0 || len(report.Merged) != 0 || len(client.merged) != 0 {
		t.Fatalf("head drift between listing and finish evaluation must block merge: report=%+v merged=%v", report, client.merged)
	}
	if len(report.Blocked) != 1 || report.Blocked[0].PR.Number != prNumber || !contains(report.Blocked[0].Blockers, "merge_queue_head_changed") {
		t.Fatalf("blocked report=%+v want merge_queue_head_changed", report.Blocked)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("stale queue snapshot must not issue merge: %v", runner.calls)
		}
	}
}

func TestMergeQueueNonePolicyKeepsManagedApprovalBlocker(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 99
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	prView := mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "REVIEW_REQUIRED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/99",
		"author":         map[string]string{"login": "pr-author-fixture"},
	})
	config := "repo: StatPan/gira\nfinish_review_policy: none\nprofiles:\n  default:\n    labels: []\n"
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{
		fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber): prView,
		fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA):                                                                                                            githubContentsFile(".gira/config.yaml", config),
		"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha":                                                                                                                                                []byte(baseSHA + "\n"),
	}, errs: map[string]error{}}
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerMissingApproval) {
		t.Fatalf("none policy must keep managed approval blocker: report=%+v merged=%v", report, client.merged)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("unapproved PR under none policy must not be merged: %v", runner.calls)
		}
	}
}

func TestGHReviewGateClientListOpenPRsReadsCheckRunConclusion(t *testing.T) {
	const (
		passHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		failHead = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	const listCommand = "gh pr list --repo StatPan/gira --state open --limit 200 --json number,title,body,url,headRefOid,isDraft,reviewDecision,statusCheckRollup,labels,reviewRequests,assignees,updatedAt"
	rows := mustJSON(t, []map[string]any{
		{
			"number": 110, "title": "Passing", "body": "Closes #110", "url": "https://example.test/110", "headRefOid": passHead,
			"isDraft": false, "reviewDecision": "APPROVED", "statusCheckRollup": []map[string]any{{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS", "name": "ci"}},
			"labels": []any{}, "reviewRequests": []any{}, "assignees": []any{}, "updatedAt": "2026-04-30T00:00:00Z",
		},
		{
			"number": 111, "title": "Failing", "body": "Closes #111", "url": "https://example.test/111", "headRefOid": failHead,
			"isDraft": false, "reviewDecision": "REVIEW_REQUIRED", "statusCheckRollup": []map[string]any{{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "FAILURE", "name": "ci"}},
			"labels": []any{}, "reviewRequests": []any{}, "assignees": []any{}, "updatedAt": "2026-04-30T00:00:00Z",
		},
	})
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{listCommand: rows}, errs: map[string]error{}}
	repo, _ := ParseRepoRef("StatPan/gira")
	prs, err := NewGHReviewGateClient(repo, runner).ListOpenPRs()
	if err != nil {
		t.Fatalf("ListOpenPRs err=%v", err)
	}
	if len(prs) != 2 || prs[0].CheckStatus != "passing" || prs[0].HeadSHA != passHead || prs[1].CheckStatus != "failing" || prs[1].HeadSHA != failHead {
		t.Fatalf("check rollup conclusions not parsed: %+v", prs)
	}
}

func TestMergeQueueRecordedReceiptStillBlocksFailingCheckRun(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 112
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 705, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "failing"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerFailingChecks) {
		t.Fatalf("failing Actions check must block even with a valid receipt: report=%+v merged=%v", report, client.merged)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("failing-check PR must not be merged: %v", runner.calls)
		}
	}
}

func TestMergeQueueRecordedReceiptStillBlocksPendingCheckRun(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 113
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 709, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "pending"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerChecksPending) {
		t.Fatalf("pending Actions check must block even with a valid receipt: report=%+v merged=%v", report, client.merged)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("pending-check PR must not be merged: %v", runner.calls)
		}
	}
}

func TestMergeQueueBlocksSameHeadRerunPendingCheckFromFreshEvaluation(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 124
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 710, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	prView := mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/124",
		"author":         map[string]string{"login": "pr-author-fixture"},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "IN_PROGRESS", "conclusion": ""},
		},
	})
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = prView
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "passing"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerChecksPending) || report.Blocked[0].PR.CheckStatus != "pending" {
		t.Fatalf("same-head rerun pending checks must block dispatch and update status: report=%+v merged=%v", report, client.merged)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("pending rerun must not issue merge: %v", runner.calls)
		}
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

func TestMergeQueueNeverTriggersDeferredMergeDispatch(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 120
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 706, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	mergeKey := fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", prNumber, headSHA)
	runner.errs[mergeKey] = fmt.Errorf("HTTP 405: merge queue required for this branch")
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"

	report, err := BuildMergeQueue(client, now, true)
	if err == nil || !strings.Contains(err.Error(), "merge queue required") {
		t.Fatalf("REST merge refusal on merge-queue branch must fail closed, got %v", err)
	}
	if len(client.merged) != 0 || len(client.pinCalls) != 0 || len(report.Merged) != 0 {
		t.Fatalf("refused merge must not be reported as merged: merged=%v pins=%+v report=%+v", client.merged, client.pinCalls, report)
	}
	if len(report.Candidates) != 1 || report.Candidates[0].PR.Number != prNumber {
		t.Fatalf("partial report should still identify the failed candidate: %+v", report)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("merge queue must never call gh pr merge, which can enqueue or enable auto-merge: %v", runner.calls)
		}
	}
}

func TestMergeQueueBlocksSameHeadRerunFailingCheckFromFreshEvaluation(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 121
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 707, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	prView := mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/121",
		"author":         map[string]string{"login": "pr-author-fixture"},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "FAILURE"},
		},
	})
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = prView
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "passing"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerFailingChecks) {
		t.Fatalf("same-head rerun failure must block dispatch: report=%+v merged=%v", report, client.merged)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge ") {
			t.Fatalf("failing rerun must not issue merge: %v", runner.calls)
		}
	}
}

func TestMergeQueueReturnsPartialReportWhenLaterMergeFails(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		blockedPR = 122
		failedPR  = 123
		headSHA   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	config := "repo: StatPan/gira\nfinish_review_policy: recorded_only\nprofiles:\n  default:\n    labels: []\n"
	gate := fmt.Sprintf(
		`{"schema_version":%q,"policy":%q,"allowed_recorders":["qa-recorder"],"allowed_base_branches":["main"]}`,
		RecordedReviewGateSchema,
		FinishReviewPolicyRecordedOnly,
	)
	prView := func(number int) []byte {
		return mustJSON(t, map[string]any{
			"number":         number,
			"state":          "OPEN",
			"isDraft":        false,
			"reviewDecision": "APPROVED",
			"headRefOid":     headSHA,
			"baseRefOid":     baseSHA,
			"baseRefName":    "main",
			"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", number),
			"author":         map[string]string{"login": "pr-author-fixture"},
		})
	}
	status := DevPRStatusResult{
		PRNumber:       failedPR,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "APPROVED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 708, "qa-recorder", receipt)}
	emptyReviews := mustJSON(t, [][]finishReview{nil})
	validReviews := mustJSON(t, [][]finishReview{reviews})
	runner := &finishPolicyTestRunner{
		outputs: map[string][]byte{
			fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", blockedPR): prView(blockedPR),
			fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", failedPR):  prView(failedPR),
			fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA):                                                                                                             githubContentsFile(".gira/config.yaml", config),
			fmt.Sprintf("gh api repos/StatPan/gira/contents/%s --method GET -f ref=%s", RecordedReviewGatePath, baseSHA):                                                                                                    githubContentsFile(RecordedReviewGatePath, gate),
			"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha":                                                                                                                                                 []byte(baseSHA + "\n"),
			fmt.Sprintf("gh api repos/StatPan/gira/pulls/%d/reviews --paginate --slurp", blockedPR):                                                                                                                         emptyReviews,
			fmt.Sprintf("gh api repos/StatPan/gira/pulls/%d/reviews --paginate --slurp", failedPR):                                                                                                                          validReviews,
		},
		errs: map[string]error{
			fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", failedPR, headSHA): fmt.Errorf("merge backend unavailable"),
		},
	}
	repo, _ := ParseRepoRef("StatPan/gira")
	client := &finishAwareMergeQueueClient{
		repo: repo,
		prs: []ReviewPR{
			{Number: blockedPR, Body: fmt.Sprintf("Closes #%d", blockedPR), HeadSHA: headSHA, ReviewDecision: "APPROVED", CheckStatus: "passing", UpdatedAt: "2026-04-30T00:00:00Z"},
			{Number: failedPR, Body: fmt.Sprintf("Closes #%d", failedPR), HeadSHA: headSHA, ReviewDecision: "APPROVED", CheckStatus: "passing", UpdatedAt: "2026-04-30T00:00:00Z"},
		},
		finish: NewGHReviewGateClient(repo, runner),
	}

	report, err := BuildMergeQueue(client, now, true)
	if err == nil {
		t.Fatal("later merge failure must still return an error")
	}
	if len(report.Blocked) != 1 || report.Blocked[0].PR.Number != blockedPR || !contains(report.Blocked[0].Blockers, "review_required_but_absent") {
		t.Fatalf("partial report must retain the earlier finish blocker: report=%+v err=%v", report, err)
	}
	if len(report.Merged) != 0 || len(client.merged) != 0 {
		t.Fatalf("failed merge must not be reported as merged: report=%+v merged=%v", report, client.merged)
	}
}

func TestMergePRAtHeadDeletesOnlySameRepositoryHeadBranch(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 130
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 709, "qa-recorder", receipt)}
	for _, tc := range []struct {
		name      string
		crossRepo bool
		refName   string
		wantDel   bool
	}{
		{name: "same repository deletes branch", refName: "issue/130-fix", wantDel: true},
		{name: "fork PR never deletes base repository branch", crossRepo: true, refName: "main", wantDel: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
			viewKey := fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)
			runner.outputs[viewKey] = mustJSON(t, map[string]any{
				"number":            prNumber,
				"state":             "OPEN",
				"isDraft":           false,
				"reviewDecision":    "APPROVED",
				"headRefOid":        headSHA,
				"headRefName":       tc.refName,
				"isCrossRepository": tc.crossRepo,
				"baseRefOid":        baseSHA,
				"baseRefName":       "main",
				"url":               fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
				"author":            map[string]string{"login": "pr-author-fixture"},
			})
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
			if _, err := BuildMergeQueue(client, now, true); err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			wantCall := fmt.Sprintf("gh api -X DELETE repos/StatPan/gira/git/refs/heads/%s", tc.refName)
			gotDelete := false
			for _, call := range runner.calls {
				if call == wantCall {
					gotDelete = true
				}
			}
			if gotDelete != tc.wantDel {
				t.Fatalf("delete call present=%t want %t; calls=%v", gotDelete, tc.wantDel, runner.calls)
			}
			if tc.crossRepo && tc.refName == "main" && gotDelete {
				t.Fatalf("fork PR must never delete base repository main: %v", runner.calls)
			}
		})
	}
}

func TestMergePRAtHeadRequiresImmediateMergedResponse(t *testing.T) {
	const (
		prNumber = 131
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	repo, _ := ParseRepoRef("StatPan/gira")
	mergeKey := fmt.Sprintf("gh api -X PUT repos/StatPan/gira/pulls/%d/merge -f merge_method=squash -f sha=%s", prNumber, headSHA)
	for _, tc := range []struct {
		name string
		out  string
	}{
		{name: "deferred not merged", out: `{"sha":"","merged":false,"message":"not ready"}`},
		{name: "malformed response", out: `not-json`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &finishPolicyTestRunner{outputs: map[string][]byte{mergeKey: []byte(tc.out)}, errs: map[string]error{}}
			if err := NewGHReviewGateClient(repo, runner).MergePRAtHead(prNumber, headSHA, ""); err == nil {
				t.Fatal("MergePRAtHead must fail when REST merge is not confirmed merged")
			}
		})
	}
	if err := NewGHReviewGateClient(repo, &finishPolicyTestRunner{outputs: map[string][]byte{}, errs: map[string]error{}}).MergePRAtHead(prNumber, "short", ""); err == nil {
		t.Fatal("MergePRAtHead must reject a non-full head SHA")
	}
}

type finishOnlyMergeQueueClient struct {
	repo   RepoRef
	prs    []ReviewPR
	merged []int
}

func (c *finishOnlyMergeQueueClient) Repo() RepoRef { return c.repo }
func (c *finishOnlyMergeQueueClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{OperationMode: OperationModeObservation, DeliveryPolicy: DeliveryPolicyNone, Source: "finish_only_test"}, nil
}
func (c *finishOnlyMergeQueueClient) ListOpenPRs() ([]ReviewPR, error) { return c.prs, nil }
func (c *finishOnlyMergeQueueClient) ListOpenIssues() ([]ReviewIssue, error) {
	return nil, nil
}
func (c *finishOnlyMergeQueueClient) MergePR(number int) error {
	c.merged = append(c.merged, number)
	return nil
}
func (c *finishOnlyMergeQueueClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	return FinishPolicyDecision{HeadSHA: strings.Repeat("a", 40), PolicyValue: FinishReviewPolicyRecordedOnly}, nil
}

func TestMergeQueueApplyRefusesClientWithoutHeadPinnedMerge(t *testing.T) {
	repo, _ := ParseRepoRef("StatPan/gira")
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	client := &finishOnlyMergeQueueClient{
		repo: repo,
		prs: []ReviewPR{{
			Number:         132,
			Body:           "Closes #132",
			HeadSHA:        strings.Repeat("a", 40),
			ReviewDecision: "APPROVED",
			CheckStatus:    "passing",
			UpdatedAt:      "2026-04-30T00:00:00Z",
		}},
	}
	report, err := BuildMergeQueue(client, now, true)
	if err == nil || !strings.Contains(err.Error(), "cannot pin") {
		t.Fatalf("apply without a head-pinning merge client must fail closed, got %v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 {
		t.Fatalf("un-pinned fallback merge must not run: merged=%v report=%+v", client.merged, report)
	}
	if len(report.Candidates) != 1 || report.Candidates[0].PR.Number != 132 {
		t.Fatalf("partial report should retain candidate: %+v", report)
	}
}

func TestMergeQueueFreshPassingChecksClearStalePendingBlocker(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 125
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 811, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/125",
		"author":         map[string]string{"login": "pr-author-fixture"},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
		},
	})
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "pending"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(report.Blocked) != 0 || len(report.Candidates) != 1 || len(report.Merged) != 1 || report.Merged[0] != prNumber {
		t.Fatalf("fresh passing checks should clear stale pending blocker: report=%+v", report)
	}
	item := report.Candidates[0]
	if item.PR.CheckStatus != "passing" || contains(item.Blockers, BlockerChecksPending) || contains(item.Blockers, BlockerFailingChecks) {
		t.Fatalf("candidate retained stale check status or blocker: %+v", item)
	}
	for _, finding := range item.Findings {
		if finding.Code == BlockerChecksPending || finding.Code == BlockerFailingChecks {
			t.Fatalf("candidate retained stale check finding: %+v", finding)
		}
	}
}

func TestMergeQueueFreshPendingChecksReplaceStaleFailingBlocker(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 126
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 812, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/126",
		"author":         map[string]string{"login": "pr-author-fixture"},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "IN_PROGRESS", "conclusion": ""},
		},
	})
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "failing"

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Blocked) != 1 || len(report.Merged) != 0 {
		t.Fatalf("fresh pending checks must block dispatch: report=%+v", report)
	}
	item := report.Blocked[0]
	if item.PR.CheckStatus != "pending" || !contains(item.Blockers, BlockerChecksPending) || contains(item.Blockers, BlockerFailingChecks) {
		t.Fatalf("blocked item did not replace stale failing status with pending: %+v", item)
	}
	for _, finding := range item.Findings {
		if finding.Code == BlockerFailingChecks {
			t.Fatalf("blocked item retained stale failing finding: %+v", finding)
		}
	}
}

func TestMergeQueueHeadDriftDoesNotApplyFreshCheckStatusToListedItem(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber   = 127
		listedHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		freshHead  = "dddddddddddddddddddddddddddddddddddddddd"
		baseSHA    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        freshHead,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 813, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, freshHead, baseSHA, reviews)
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     freshHead,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            "https://github.com/StatPan/gira/pull/127",
		"author":         map[string]string{"login": "pr-author-fixture"},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
		},
	})
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, freshHead)
	client.prs[0].HeadSHA = listedHead
	client.prs[0].ReviewDecision = "REVIEW_REQUIRED"
	client.prs[0].CheckStatus = "failing"

	report, err := BuildMergeQueue(client, now, false)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(report.Candidates) != 0 || len(report.Blocked) != 1 {
		t.Fatalf("head drift must stay blocked: report=%+v", report)
	}
	item := report.Blocked[0]
	if item.PR.CheckStatus != "failing" || !contains(item.Blockers, "merge_queue_head_changed") || !contains(item.Blockers, BlockerFailingChecks) || contains(item.Blockers, BlockerChecksPending) {
		t.Fatalf("head drift attributed fresh passing checks to listed failing head: %+v", item)
	}
}

func TestApplyFreshMergeQueueCheckStatusTransitions(t *testing.T) {
	tests := []struct {
		name         string
		fresh        string
		wantStatus   string
		wantBlocker  string
		dropBlocker  string
		addedMessage string
	}{
		{name: "pending to passing", fresh: "passing", wantStatus: "passing", dropBlocker: BlockerChecksPending},
		{name: "failing to passing", fresh: "passing", wantStatus: "passing", dropBlocker: BlockerFailingChecks},
		{name: "pending to failing", fresh: "failing", wantStatus: "failing", wantBlocker: BlockerFailingChecks, dropBlocker: BlockerChecksPending, addedMessage: "pull request checks are failing"},
		{name: "failing to pending", fresh: "pending", wantStatus: "pending", wantBlocker: BlockerChecksPending, dropBlocker: BlockerFailingChecks, addedMessage: "pull request checks are still pending"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			oldBlocker := tc.dropBlocker
			item := ReviewQueueItem{
				PR:       ReviewPR{Number: 130, CheckStatus: oldBlocker},
				Blockers: []string{oldBlocker, "other_blocker"},
				Findings: []ReviewGateFinding{{Code: oldBlocker, Message: "stale"}},
			}
			applyFreshMergeQueueCheckStatus(&item, tc.fresh)
			if item.PR.CheckStatus != tc.wantStatus {
				t.Fatalf("check status = %q, want %q", item.PR.CheckStatus, tc.wantStatus)
			}
			if contains(item.Blockers, oldBlocker) {
				t.Fatalf("stale blocker %q was retained: %v", oldBlocker, item.Blockers)
			}
			if !contains(item.Blockers, "other_blocker") {
				t.Fatalf("unrelated blocker was removed: %v", item.Blockers)
			}
			for _, finding := range item.Findings {
				if finding.Code == oldBlocker {
					t.Fatalf("stale finding %q was retained: %+v", oldBlocker, item.Findings)
				}
			}
			if tc.wantBlocker != "" && !contains(item.Blockers, tc.wantBlocker) {
				t.Fatalf("missing fresh blocker %q: %v", tc.wantBlocker, item.Blockers)
			}
			if tc.addedMessage != "" {
				found := false
				for _, finding := range item.Findings {
					if finding.Code == tc.wantBlocker && finding.Message == tc.addedMessage {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing fresh finding %q: %+v", tc.wantBlocker, item.Findings)
				}
			}
		})
	}
}

func TestMergeQueueRefreshesFreshNativeApprovalAndDraftState(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 141
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name          string
		freshIsDraft  bool
		freshDecision string
		wantBlocker   string
	}{
		{name: "approval withdrawn", freshIsDraft: false, freshDecision: "REVIEW_REQUIRED", wantBlocker: BlockerMissingApproval},
		{name: "draft converted", freshIsDraft: true, freshDecision: "APPROVED", wantBlocker: BlockerPolicyViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prView := mustJSON(t, map[string]any{
				"number":         prNumber,
				"state":          "OPEN",
				"isDraft":        tc.freshIsDraft,
				"reviewDecision": tc.freshDecision,
				"headRefOid":     headSHA,
				"baseRefOid":     baseSHA,
				"baseRefName":    "main",
				"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
				"author":         map[string]string{"login": "pr-author-fixture"},
			})
			runner := &finishPolicyTestRunner{
				outputs: map[string][]byte{
					fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber): prView,
					"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha": []byte(baseSHA + "\n"),
				},
				errs: map[string]error{
					fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
					fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.toml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
				},
			}
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].ReviewDecision = "APPROVED"
			client.prs[0].IsDraft = false
			client.prs[0].CheckStatus = "passing"

			report, err := BuildMergeQueue(client, now, true)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 {
				t.Fatalf("stale native state must not merge: report=%+v merged=%v", report, client.merged)
			}
			if len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, tc.wantBlocker) {
				t.Fatalf("blocked=%+v want blocker %q", report.Blocked, tc.wantBlocker)
			}
		})
	}
}

type nonPinningHeadDriftClient struct {
	repo   RepoRef
	prs    []ReviewPR
	merged []int
}

func (c *nonPinningHeadDriftClient) Repo() RepoRef { return c.repo }
func (c *nonPinningHeadDriftClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{OperationMode: OperationModeObservation, DeliveryPolicy: DeliveryPolicyNone, Source: "non_pinning_drift_test"}, nil
}
func (c *nonPinningHeadDriftClient) ListOpenPRs() ([]ReviewPR, error) { return c.prs, nil }
func (c *nonPinningHeadDriftClient) ListOpenIssues() ([]ReviewIssue, error) {
	return nil, nil
}
func (c *nonPinningHeadDriftClient) MergePR(number int) error {
	c.merged = append(c.merged, number)
	return nil
}
func (c *nonPinningHeadDriftClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	return FinishPolicyDecision{HeadSHA: strings.Repeat("b", 40), PolicyValue: FinishReviewPolicyRecordedOnly, CheckStatus: "passing"}, nil
}

func TestMergeQueueBlocksHeadDriftForNonPinningClient(t *testing.T) {
	repo, _ := ParseRepoRef("StatPan/gira")
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	client := &nonPinningHeadDriftClient{
		repo: repo,
		prs: []ReviewPR{{
			Number:         142,
			Body:           "Closes #142",
			HeadSHA:        strings.Repeat("a", 40),
			ReviewDecision: "APPROVED",
			CheckStatus:    "passing",
			UpdatedAt:      "2026-04-30T00:00:00Z",
		}},
	}
	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
		t.Fatalf("non-pinning head drift must block dispatch: report=%+v merged=%v", report, client.merged)
	}
	if !contains(report.Blocked[0].Blockers, "merge_queue_head_changed") {
		t.Fatalf("blockers=%v want merge_queue_head_changed", report.Blocked[0].Blockers)
	}
}

func TestMergeQueueRefreshesFreshBodyAndLabelsBeforeClearingPendingChecks(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 143
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	status := DevPRStatusResult{
		PRNumber:       prNumber,
		HeadSHA:        headSHA,
		BaseSHA:        baseSHA,
		ReviewDecision: "REVIEW_REQUIRED",
		Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
	}
	receipt := qaIndependentReceipt(status, "qa-recorder")
	reviews := []finishReview{qaReceiptReview(t, 814, "qa-recorder", receipt)}
	runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
	runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
		"number":         prNumber,
		"state":          "OPEN",
		"isDraft":        false,
		"reviewDecision": "APPROVED",
		"headRefOid":     headSHA,
		"baseRefOid":     baseSHA,
		"baseRefName":    "main",
		"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
		"author":         map[string]string{"login": "pr-author-fixture"},
		"body":           "No closing reference remains",
		"labels":         []map[string]string{{"name": "blocker"}},
		"statusCheckRollup": []map[string]any{
			{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
		},
	})
	client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
	client.prs[0].Body = fmt.Sprintf("Closes #%d", prNumber)
	client.prs[0].ReviewDecision = "APPROVED"
	client.prs[0].CheckStatus = "pending"
	client.prs[0].Labels = nil

	report, err := BuildMergeQueue(client, now, true)
	if err != nil {
		t.Fatalf("BuildMergeQueue err=%v", err)
	}
	if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
		t.Fatalf("fresh labels/body blockers must block dispatch: report=%+v merged=%v", report, client.merged)
	}
	blockers := report.Blocked[0].Blockers
	if !contains(blockers, BlockerUnresolvedBlocker) || !contains(blockers, BlockerPolicyViolation) {
		t.Fatalf("fresh state blockers missing: %v", blockers)
	}
}

func TestApplyFreshMergeQueueCheckStatusEmptyRollupKeepsFailClosed(t *testing.T) {
	for _, oldBlocker := range []string{BlockerChecksPending, BlockerFailingChecks} {
		item := ReviewQueueItem{
			PR:       ReviewPR{Number: 144, CheckStatus: oldBlocker},
			Blockers: []string{oldBlocker},
			Findings: []ReviewGateFinding{{Code: oldBlocker, Message: "stale"}},
		}
		applyFreshMergeQueueCheckStatus(&item, "none")
		if item.PR.CheckStatus != oldBlocker || !contains(item.Blockers, oldBlocker) {
			t.Fatalf("empty rollup cleared %q blocker: status=%q blockers=%v", oldBlocker, item.PR.CheckStatus, item.Blockers)
		}
	}
}

func TestMergeQueueBlocksFreshClosedOrMergedPR(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 145
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, state := range []string{"CLOSED", "MERGED"} {
		t.Run(state, func(t *testing.T) {
			status := DevPRStatusResult{
				PRNumber:       prNumber,
				HeadSHA:        headSHA,
				BaseSHA:        baseSHA,
				ReviewDecision: "APPROVED",
				Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
			}
			receipt := qaIndependentReceipt(status, "qa-recorder")
			reviews := []finishReview{qaReceiptReview(t, 815, "qa-recorder", receipt)}
			runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
			runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
				"number":         prNumber,
				"state":          state,
				"isDraft":        false,
				"reviewDecision": "APPROVED",
				"headRefOid":     headSHA,
				"baseRefOid":     baseSHA,
				"baseRefName":    "main",
				"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
				"author":         map[string]string{"login": "pr-author-fixture"},
				"body":           fmt.Sprintf("Closes #%d", prNumber),
				"labels":         []any{},
				"statusCheckRollup": []map[string]any{
					{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
				},
			})
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].CheckStatus = "pending"

			report, err := BuildMergeQueue(client, now, true)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
				t.Fatalf("non-open PR must not become a merge candidate: report=%+v merged=%v", report, client.merged)
			}
			if !contains(report.Blocked[0].Blockers, "merge_queue_pr_not_open") {
				t.Fatalf("blockers=%v want merge_queue_pr_not_open", report.Blocked[0].Blockers)
			}
		})
	}
}

func TestMergeQueueIncompleteLivePRStateDoesNotClearDraftOrAssumeOpen(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 146
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	buildView := func(omitState, nullState, omitDraft, nullDraft bool) []byte {
		fields := map[string]any{
			"number":         prNumber,
			"state":          "OPEN",
			"isDraft":        false,
			"reviewDecision": "APPROVED",
			"headRefOid":     headSHA,
			"baseRefOid":     baseSHA,
			"baseRefName":    "main",
			"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
			"author":         map[string]string{"login": "pr-author-fixture"},
			"body":           fmt.Sprintf("Closes #%d", prNumber),
			"labels":         []any{},
			"statusCheckRollup": []map[string]any{
				{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
			},
		}
		if omitState {
			delete(fields, "state")
		}
		if nullState {
			fields["state"] = nil
		}
		if omitDraft {
			delete(fields, "isDraft")
		}
		if nullDraft {
			fields["isDraft"] = nil
		}
		return mustJSON(t, fields)
	}
	for _, tc := range []struct {
		name        string
		omitState   bool
		nullState   bool
		omitDraft   bool
		nullDraft   bool
		listedDraft bool
		wantBlocker string
	}{
		{name: "null draft preserves listed draft", nullDraft: true, listedDraft: true, wantBlocker: BlockerPolicyViolation},
		{name: "missing draft preserves listed draft", omitDraft: true, listedDraft: true, wantBlocker: BlockerPolicyViolation},
		{name: "null state is not open", nullState: true, wantBlocker: "merge_queue_pr_state_unavailable"},
		{name: "missing state is not open", omitState: true, wantBlocker: "merge_queue_pr_state_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := DevPRStatusResult{
				PRNumber:       prNumber,
				HeadSHA:        headSHA,
				BaseSHA:        baseSHA,
				ReviewDecision: "APPROVED",
				Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
			}
			receipt := qaIndependentReceipt(status, "qa-recorder")
			reviews := []finishReview{qaReceiptReview(t, 816, "qa-recorder", receipt)}
			runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
			runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = buildView(tc.omitState, tc.nullState, tc.omitDraft, tc.nullDraft)
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].IsDraft = tc.listedDraft
			client.prs[0].ReviewDecision = "APPROVED"
			client.prs[0].CheckStatus = "passing"

			report, err := BuildMergeQueue(client, now, true)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
				t.Fatalf("incomplete live PR state must block dispatch: report=%+v merged=%v", report, client.merged)
			}
			if !contains(report.Blocked[0].Blockers, tc.wantBlocker) {
				t.Fatalf("blockers=%v want %q", report.Blocked[0].Blockers, tc.wantBlocker)
			}
		})
	}
}

func TestMergeQueueLabelsNullPreservesBlockerButExplicitEmptyClears(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 147
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		labelsValue any
		wantBlocked bool
		wantMerged  bool
	}{
		{name: "null labels preserve listed blocker", labelsValue: nil, wantBlocked: true},
		{name: "explicit empty labels clear blocker", labelsValue: []any{}, wantMerged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := DevPRStatusResult{
				PRNumber:       prNumber,
				HeadSHA:        headSHA,
				BaseSHA:        baseSHA,
				ReviewDecision: "APPROVED",
				Binding:        DevPRBinding{Trusted: true, BaseRef: "main"},
			}
			receipt := qaIndependentReceipt(status, "qa-recorder")
			reviews := []finishReview{qaReceiptReview(t, 817, "qa-recorder", receipt)}
			runner := recordedOnlyMergeQueueRunner(t, prNumber, headSHA, baseSHA, reviews)
			runner.outputs[fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber)] = mustJSON(t, map[string]any{
				"number":         prNumber,
				"state":          "OPEN",
				"isDraft":        false,
				"reviewDecision": "APPROVED",
				"headRefOid":     headSHA,
				"baseRefOid":     baseSHA,
				"baseRefName":    "main",
				"url":            fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
				"author":         map[string]string{"login": "pr-author-fixture"},
				"body":           fmt.Sprintf("Closes #%d", prNumber),
				"labels":         tc.labelsValue,
				"statusCheckRollup": []map[string]any{
					{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"},
				},
			})
			client := recordedOnlyMergeQueueClient(t, runner, prNumber, headSHA)
			client.prs[0].Labels = []string{"blocker"}
			client.prs[0].CheckStatus = "passing"
			client.prs[0].ReviewDecision = "APPROVED"

			report, err := BuildMergeQueue(client, now, true)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if tc.wantBlocked {
				if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 || !contains(report.Blocked[0].Blockers, BlockerUnresolvedBlocker) {
					t.Fatalf("null labels must preserve blocker: report=%+v merged=%v", report, client.merged)
				}
			}
			if tc.wantMerged {
				if len(client.merged) != 1 || len(report.Merged) != 1 || len(report.Candidates) != 1 || len(report.Blocked) != 0 {
					t.Fatalf("explicit empty labels must clear blocker: report=%+v merged=%v", report, client.merged)
				}
			}
		})
	}
}

type nonPinningHeadStateClient struct {
	repo     RepoRef
	prs      []ReviewPR
	decision FinishPolicyDecision
	merged   []int
}

func (c *nonPinningHeadStateClient) Repo() RepoRef { return c.repo }
func (c *nonPinningHeadStateClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolvedOperationPolicy{OperationMode: OperationModeObservation, DeliveryPolicy: DeliveryPolicyNone, Source: "non_pinning_state_test"}, nil
}
func (c *nonPinningHeadStateClient) ListOpenPRs() ([]ReviewPR, error) { return c.prs, nil }
func (c *nonPinningHeadStateClient) ListOpenIssues() ([]ReviewIssue, error) {
	return nil, nil
}
func (c *nonPinningHeadStateClient) MergePR(number int) error {
	c.merged = append(c.merged, number)
	return nil
}
func (c *nonPinningHeadStateClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	return c.decision, nil
}

func TestMergeQueueBlocksNonPinningMissingHeadIdentity(t *testing.T) {
	repo, _ := ParseRepoRef("StatPan/gira")
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	fullHead := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name         string
		listedHead   string
		decisionHead string
	}{
		{name: "missing listed head", listedHead: "", decisionHead: fullHead},
		{name: "missing evaluated head", listedHead: fullHead, decisionHead: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &nonPinningHeadStateClient{
				repo: repo,
				prs: []ReviewPR{{
					Number:         148,
					Body:           "Closes #148",
					HeadSHA:        tc.listedHead,
					ReviewDecision: "APPROVED",
					CheckStatus:    "failing",
					UpdatedAt:      "2026-04-30T00:00:00Z",
				}},
				decision: FinishPolicyDecision{HeadSHA: tc.decisionHead, PolicyValue: FinishReviewPolicyRecordedOnly, CheckStatus: "passing"},
			}
			report, err := BuildMergeQueue(client, now, true)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if len(client.merged) != 0 || len(report.Merged) != 0 || len(report.Candidates) != 0 || len(report.Blocked) != 1 {
				t.Fatalf("missing head identity must block: report=%+v merged=%v", report, client.merged)
			}
			if !contains(report.Blocked[0].Blockers, "merge_queue_head_changed") {
				t.Fatalf("blockers=%v want merge_queue_head_changed", report.Blocked[0].Blockers)
			}
			if contains(report.Blocked[0].Blockers, BlockerFailingChecks) == false {
				t.Fatalf("fresh passing checks must not clear listed failure without head identity: %v", report.Blocked[0].Blockers)
			}
		})
	}
}

func TestMergeQueueRecomputesStaleReviewAfterRefreshingLiveApproval(t *testing.T) {
	t.Chdir(t.TempDir())
	const (
		prNumber = 142
		headSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baseSHA  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name           string
		listedDecision string
		freshDecision  string
		wantCandidate  bool
		wantStale      bool
	}{
		{name: "fresh approval clears stale review", listedDecision: "REVIEW_REQUIRED", freshDecision: "APPROVED", wantCandidate: true, wantStale: false},
		{name: "fresh approval withdrawal marks stale review", listedDecision: "APPROVED", freshDecision: "REVIEW_REQUIRED", wantCandidate: false, wantStale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prView := mustJSON(t, map[string]any{
				"number":            prNumber,
				"state":             "OPEN",
				"isDraft":           false,
				"reviewDecision":    tc.freshDecision,
				"headRefOid":        headSHA,
				"baseRefOid":        baseSHA,
				"baseRefName":       "main",
				"url":               fmt.Sprintf("https://github.com/StatPan/gira/pull/%d", prNumber),
				"body":              fmt.Sprintf("Closes #%d", prNumber),
				"labels":            []string{},
				"author":            map[string]string{"login": "pr-author-fixture"},
				"statusCheckRollup": []any{},
			})
			runner := &finishPolicyTestRunner{
				outputs: map[string][]byte{
					fmt.Sprintf("gh pr view %d --repo StatPan/gira --json number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels", prNumber): prView,
					"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha": []byte(baseSHA + "\n"),
				},
				errs: map[string]error{
					fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
					fmt.Sprintf("gh api repos/StatPan/gira/contents/.gira/config.toml --method GET -f ref=%s", baseSHA): fmt.Errorf("HTTP 404: Not Found"),
				},
			}
			repo, err := ParseRepoRef("StatPan/gira")
			if err != nil {
				t.Fatal(err)
			}
			client := &finishAwareMergeQueueClient{
				repo: repo,
				prs: []ReviewPR{{
					Number:         prNumber,
					Body:           fmt.Sprintf("Closes #%d", prNumber),
					HeadSHA:        headSHA,
					ReviewDecision: tc.listedDecision,
					CheckStatus:    "passing",
					UpdatedAt:      "2026-04-20T00:00:00Z",
				}},
				finish: NewGHReviewGateClient(repo, runner),
			}
			listed, err := BuildReviewQueue(client, now)
			if err != nil {
				t.Fatalf("BuildReviewQueue err=%v", err)
			}
			wantListedStale := tc.listedDecision != "APPROVED"
			if len(listed.Items) != 1 || listed.Items[0].StaleReview != wantListedStale {
				t.Fatalf("listed stale=%v want %v: %+v", listed.Items[0].StaleReview, wantListedStale, listed.Items)
			}
			report, err := BuildMergeQueue(client, now, false)
			if err != nil {
				t.Fatalf("BuildMergeQueue err=%v", err)
			}
			if tc.wantCandidate {
				if len(report.Candidates) != 1 || report.Candidates[0].StaleReview != tc.wantStale {
					t.Fatalf("fresh approved PR candidate stale=%v, want %v: %+v", report.Candidates, tc.wantStale, report)
				}
				return
			}
			if len(report.Blocked) != 1 || report.Blocked[0].StaleReview != tc.wantStale || !contains(report.Blocked[0].Blockers, BlockerMissingApproval) {
				t.Fatalf("fresh approval withdrawal must block with refreshed stale flag=%v: %+v", tc.wantStale, report.Blocked)
			}
		})
	}
}
