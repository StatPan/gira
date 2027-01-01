package gira

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

type devPRRunner struct {
	outputs map[string][]byte
	queues  map[string][]devPRRunResult
	errs    map[string]error
	calls   *[]string
}

type devPRRunResult struct {
	out []byte
	err error
}

func (r devPRRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if r.calls != nil {
		*r.calls = append(*r.calls, key)
	}
	if queue := r.queues[key]; len(queue) > 0 {
		next := queue[0]
		r.queues[key] = queue[1:]
		if next.err != nil {
			return nil, next.err
		}
		return next.out, nil
	}
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if out, ok := r.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestOpenDevPR(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60":                                          []byte(`{"number":60,"title":"Add PR loop","state":"open","labels":[{"name":"status:ready"}]}`),
		"gh pr create --repo StatPan/gira --title feat: Add PR loop --body Closes #60": []byte("https://github.com/StatPan/gira/pull/99\n"),
	}}
	result, err := OpenDevPR(repo, 60, runner)
	if err != nil {
		t.Fatalf("OpenDevPR err: %v", err)
	}
	if result.PRNumber != 99 {
		t.Fatalf("pr number = %d", result.PRNumber)
	}
}

func TestOpenDevPRWithCustomTitleAndBody(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	title := " ABC-123: final title "
	body := "## Summary\n\nBody from file\n\nCloses #60\n"
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60":                                                    []byte(`{"number":60,"title":"Add PR loop","state":"open","labels":[{"name":"status:ready"}]}`),
		"gh pr create --repo StatPan/gira --title " + title + " --body " + body + " --base main": []byte("https://github.com/StatPan/gira/pull/99\n"),
	}}
	result, err := OpenDevPRWithCreateOptions(repo, 60, DevPRCreateOptions{Title: title, Body: body, Base: "main"}, runner)
	if err != nil {
		t.Fatalf("OpenDevPRWithCreateOptions err: %v", err)
	}
	if result.Title != title || result.Body != body || result.PRNumber != 99 {
		t.Fatalf("unexpected custom PR result: %+v", result)
	}
}

func TestOpenDevPRWithCreateOptionsPreservesUnicodeWhitespaceBranchIdentity(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	base := "main\u00a0"
	head := "feature\u00a0"
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60": []byte(`{"number":60,"title":"Add PR loop","state":"open","labels":[{"name":"status:ready"}]}`),
		"gh pr create --repo StatPan/gira --title feat: Add PR loop --body Closes #60 --base " + base + " --head " + head: []byte("https://github.com/StatPan/gira/pull/99\n"),
	}}
	result, err := OpenDevPRWithCreateOptions(repo, 60, DevPRCreateOptions{Base: base, Head: head}, runner)
	if err != nil {
		t.Fatalf("OpenDevPRWithCreateOptions rejected Unicode whitespace branch refs: %v", err)
	}
	if result.Base != base || result.PRNumber != 99 {
		t.Fatalf("unexpected explicit ref result: %+v", result)
	}
}

func TestOpenDevPRRejectsCustomBodyWithoutClosingReference(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	calls := []string{}
	runner := devPRRunner{calls: &calls, outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60": []byte(`{"number":60,"title":"Add PR loop","state":"open","labels":[{"name":"status:ready"}]}`),
	}}
	_, err := OpenDevPRWithCreateOptions(repo, 60, DevPRCreateOptions{Title: "ABC-123: final title", Body: "## Summary\n\nMissing closing reference"}, runner)
	if err == nil || !strings.Contains(err.Error(), "closing reference") || !strings.Contains(err.Error(), "Closes #60") {
		t.Fatalf("expected missing closing reference error, got %v", err)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("invalid body must not create PR: %v", calls)
		}
	}
}

func TestHasClosingKeywordBoundaries(t *testing.T) {
	for _, tt := range []struct {
		body string
		want bool
	}{
		{"The separately unresolved #1462 migration must precede later proof-writing collectors", false},
		{"enclosed #1462", false}, {"prefixfixes #1462", false}, {"_resolved #1462", false},
		{"éresolved #1462", false}, {"resolvedness #1462", false}, {"fixesX #1462", false},
		{"Closes #14620", false}, {"Closes #146", false},
		{"close #1462", true}, {"Closes #1462.", true}, {"CLOSED #1462", true},
		{"fix #1462", true}, {"Fixes #1462,", true}, {"fixed #1462", true},
		{"resolve #1462", true}, {"resolves #1462", true}, {"(ReSoLvEd\t#1462)", true},
		{"fixes #14620 and closes #1462", true},
	} {
		t.Run(tt.body, func(t *testing.T) {
			if got := hasClosingKeyword(tt.body, 1462); got != tt.want {
				t.Errorf("hasClosingKeyword(%q, 1462) = %t, want %t", tt.body, got, tt.want)
			}
		})
	}
}

func TestDevPRStatusClosingReferenceBoundaries(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/1462/timeline --paginate": []byte(`[
			{"source":{"issue":{"number":1463,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/1463"}}}},
			{"source":{"issue":{"number":1464,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/1464"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/1463":                                                                          []byte(`{"number":1463,"body":"Closes #1461\nThe separately unresolved #1462 migration must precede later proof-writing collectors","state":"closed","merged_at":"2026-07-18T10:00:00Z","merge_commit_sha":"merge1463","head":{"ref":"issue-1461","sha":"head1463"},"base":{"ref":"main"}}`),
		"gh api repos/StatPan/gira/pulls/1464":                                                                          []byte(`{"number":1464,"body":"Closes #1462","state":"open","draft":true,"mergeable_state":"blocked","head":{"ref":"issue-1462","sha":"head1464"},"base":{"ref":"main"}}`),
		"gh api repos/StatPan/gira/pulls/1464/reviews --paginate":                                                       []byte(`[]`),
		"gh api repos/StatPan/gira/branches/main/protection/required_pull_request_reviews":                              []byte(`{"required_approving_review_count":1}`),
		"gh api repos/StatPan/gira/commits/head1464/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"queued","conclusion":""}]}`),
		"gh api repos/StatPan/gira/commits/head1464/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}}
	status, err := DevPRStatus(repo, 1462, runner)
	if err != nil {
		t.Fatal(err)
	}
	if status.PRNumber != 1464 || status.State != "OPEN" || status.Ready || !status.ClosingReference {
		t.Fatalf("expected unfinished closing PR 1464: %+v", status)
	}
	for _, blocker := range []string{"draft", "review", "checks_pending"} {
		if !containsString(status.Blockers, blocker) {
			t.Errorf("missing %s blocker: %+v", blocker, status)
		}
	}

	runner.outputs["gh api repos/StatPan/gira/pulls/1464"] = []byte(`{"number":1464,"body":"Closes #1462","state":"closed","merged_at":"2026-07-18T11:00:00Z","merge_commit_sha":"merge1464","head":{"ref":"issue-1462","sha":"head1464"},"base":{"ref":"main"}}`)
	after, err := DevPRStatus(repo, 1462, runner)
	if err != nil {
		t.Fatal(err)
	}
	if after.PRNumber != 1464 || after.State != "MERGED" || !after.ClosingReference || after.Binding.Source == "ambiguous_multiple_merged_prs" {
		t.Fatalf("expected only actual closing PR after merge: %+v", after)
	}
}

func TestVerifyMergedDevPRClosingReferenceBoundaries(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls/1463": []byte(`{"number":1463,"body":"Closes #1461\nThe separately unresolved #1462 migration must precede later proof-writing collectors","state":"closed","merged_at":"2026-07-18T10:00:00Z","merge_commit_sha":"merge1463","head":{"ref":"issue-1461","sha":"head1463"}}`),
		"gh api repos/StatPan/gira/pulls/1464": []byte(`{"number":1464,"body":"Closes #1462","state":"closed","merged_at":"2026-07-18T11:00:00Z","merge_commit_sha":"merge1464","head":{"ref":"issue-1462","sha":"head1464"}}`),
	}}
	bad, err := verifyMergedDevPR(repo, 1462, 1463, DevPRStatusResult{}, runner)
	if err == nil || bad.ClosingReference || bad.Ready {
		t.Fatalf("false relationship accepted: %+v, err=%v", bad, err)
	}
	good, err := verifyMergedDevPR(repo, 1462, 1464, DevPRStatusResult{}, runner)
	if err != nil || !good.ClosingReference || !good.Ready || good.State != "MERGED" {
		t.Fatalf("true delivery rejected: %+v, err=%v", good, err)
	}
}

func TestDevPRStatusBlocked(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #60","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{
			"number":99,
			"title":"x",
			"body":"Closes #60",
			"state":"open",
			"html_url":"u",
			"draft":false,
			"mergeable_state":"blocked",
			"head":{"ref":"issue-60-blocked","sha":"abc123"},
			"base":{"ref":"main"}
		}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[]`),
		"gh api repos/StatPan/gira/branches/main/protection/required_pull_request_reviews":                            []byte(`{"required_approving_review_count":1}`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"conclusion":"success","status":"completed"}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.Ready {
		t.Fatalf("expected not ready")
	}
	if len(result.Blockers) == 0 || result.Blockers[0] != "review" {
		t.Fatalf("unexpected blockers: %+v", result.Blockers)
	}
}

func TestDevPRStatusUsesRESTFirstLinkedPRSnapshot(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	calls := []string{}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"title":"x","body":"Closes #60","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{
			"number":99,
			"title":"x",
			"body":"Closes #60",
			"state":"open",
			"html_url":"https://github.com/StatPan/gira/pull/99",
			"draft":false,
			"mergeable_state":"clean",
			"head":{"ref":"issue-60-rest-first","sha":"abc123"},
			"base":{"ref":"main"}
		}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success","html_url":"https://ci.example","app":{"name":"GitHub Actions"}}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}, calls: &calls}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.Ready || result.PRNumber != 99 || result.ReviewDecision != "APPROVED" || result.Mergeable != "CLEAN" {
		t.Fatalf("unexpected REST-first status: %+v", result)
	}
	if len(result.Checks) != 1 || result.Checks[0].State != "passing" {
		t.Fatalf("unexpected checks: %+v", result.Checks)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "gh pr list ") {
			t.Fatalf("REST-first path should not call GraphQL-heavy gh pr list: %v", calls)
		}
	}
}

func TestRestCheckRunsLatestAttemptPerWorkflowJob(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tt := range []struct {
		name, first, second, secondStatus, wantState, wantBlocker string
	}{
		{name: "successful rerun", first: "failure", second: "success", secondStatus: "completed", wantState: "passing"},
		{name: "failed rerun", first: "success", second: "failure", secondStatus: "completed", wantState: "failing", wantBlocker: "checks"},
		{name: "pending rerun", first: "failure", secondStatus: "in_progress", wantState: "pending", wantBlocker: "checks_pending"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := devPRRunner{outputs: map[string][]byte{
				"gh api repos/StatPan/gira/commits/head123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(fmt.Sprintf(`{"check_runs":[
					{"name":"Ops and Terraform","status":"completed","conclusion":%q,"html_url":"https://github.com/StatPan/gira/actions/runs/100/job/10","app":{"id":15368,"slug":"github-actions"}},
					{"name":"Ops and Terraform","status":%q,"conclusion":%q,"html_url":"https://github.com/StatPan/gira/actions/runs/100/job/11","app":{"id":15368,"slug":"github-actions"}}
				]}`, tt.first, tt.secondStatus, tt.second)),
				"gh api repos/StatPan/gira/actions/runs/100": []byte(`{"workflow_id":42,"head_sha":"head123"}`),
				"gh api repos/StatPan/gira/actions/jobs/10":  []byte(`{"id":10,"run_id":100,"run_attempt":1,"head_sha":"head123","name":"Ops and Terraform"}`),
				"gh api repos/StatPan/gira/actions/jobs/11":  []byte(`{"id":11,"run_id":100,"run_attempt":2,"head_sha":"head123","name":"Ops and Terraform"}`),
			}}
			checks := restCheckRunsForCommit(repo, "head123", runner)
			if len(checks) != 1 || checks[0].State != tt.wantState {
				t.Fatalf("effective checks = %+v, want one %s check", checks, tt.wantState)
			}
			if blockers := devPRCheckBlockers(checks); (len(blockers) > 0 && blockers[0] != tt.wantBlocker) ||
				(len(blockers) == 0 && tt.wantBlocker != "") {
				t.Fatalf("check blockers = %v, want %q", blockers, tt.wantBlocker)
			}
		})
	}
}

func TestTicketStatusAndFinishUseCurrentRerunChecks(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	const baseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	outputs := map[string][]byte{
		"gh api repos/StatPan/gira/issues/219":                                                                                        []byte(`{"number":219,"title":"Finish","state":"open","labels":[{"name":"status:in-review"}]}`),
		"gh api repos/StatPan/gira/issues/219/timeline --paginate":                                                                    []byte(`[{"source":{"issue":{"number":220,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/220"}}}}]`),
		"gh api repos/StatPan/gira/pulls/220":                                                                                         []byte(`{"number":220,"body":"Closes #219","state":"open","html_url":"https://github.com/StatPan/gira/pull/220","mergeable_state":"clean","head":{"ref":"issue-219-finish","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"base":{"ref":"main","sha":"` + baseSHA + `"}}`),
		"gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + baseSHA:                                         githubContentsFile(".gira/config.yaml", "repo: StatPan/gira\nfinish_review_policy: required\nprofiles:\n  default:\n    labels: []\n"),
		"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha":                                                               []byte(baseSHA + "\n"),
		"gh api repos/StatPan/gira/pulls/220/reviews --paginate":                                                                      []byte(`[{"state":"APPROVED","submitted_at":"2026-09-26T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/pulls/220/reviews --paginate --slurp":                                                              []byte(`[[{"state":"APPROVED","commit_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]]`),
		"gh api repos/StatPan/gira/actions/runs/100":                                                                                  []byte(`{"workflow_id":42,"head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`),
		"gh api repos/StatPan/gira/commits/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/status -X GET -f per_page=100 --paginate --slurp": []byte(`{"statuses":[]}`),
	}
	var runs strings.Builder
	runs.WriteString(`{"check_runs":[`)
	names := []string{"Frontend quality", "Backend quality", "Backend PostgreSQL migration/live", "Browser e2e", "Ops and Terraform"}
	for attempt := 1; attempt <= 2; attempt++ {
		for index, name := range names {
			if attempt != 1 || index != 0 {
				runs.WriteByte(',')
			}
			jobID := attempt*10 + index
			conclusion := "success"
			if attempt == 1 && index == 4 {
				conclusion = "failure"
			}
			fmt.Fprintf(&runs, `{"name":%q,"status":"completed","conclusion":%q,"html_url":"https://github.com/StatPan/gira/actions/runs/100/job/%d","app":{"id":15368,"slug":"github-actions"}}`, name, conclusion, jobID)
			outputs[fmt.Sprintf("gh api repos/StatPan/gira/actions/jobs/%d", jobID)] = []byte(fmt.Sprintf(`{"id":%d,"run_id":100,"run_attempt":%d,"head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":%q}`, jobID, attempt, name))
		}
	}
	runs.WriteString(`]}`)
	outputs["gh api repos/StatPan/gira/commits/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp"] = []byte(runs.String())
	runner := devPRRunner{outputs: outputs}
	status, err := GetWorkStatus(repo, 219, runner)
	if err != nil {
		t.Fatal(err)
	}
	if status.ChecksStatus != "passed" || len(status.Checks) != 5 || containsString(status.Blockers, "checks") {
		t.Fatalf("ticket status must show five current passing contexts: %+v", status)
	}
	finish, err := FinishWork(repo, 219, true, 0, runner)
	if err != nil {
		t.Fatal(err)
	}
	if !finish.Readiness.Ready || finish.Readiness.Checks.Total != 5 || finish.Readiness.Checks.Passing != 5 ||
		finish.Readiness.Checks.Failing != 0 || containsString(finish.Blockers, "checks") {
		t.Fatalf("finish must use the same five current contexts: %+v", finish.Readiness)
	}
	outputs["gh api repos/StatPan/gira/pulls/220/reviews --paginate"] = []byte(`[]`)
	outputs["gh api repos/StatPan/gira/pulls/220/reviews --paginate --slurp"] = []byte(`[[]]`)
	unapproved, err := FinishWork(repo, 219, true, 0, runner)
	if err != nil {
		t.Fatal(err)
	}
	if unapproved.Readiness.Ready || len(unapproved.Readiness.Blockers) == 0 ||
		unapproved.Readiness.Checks.Total != 5 || unapproved.Readiness.Checks.Failing != 0 {
		t.Fatalf("passing checks must not bypass missing approval: %+v", unapproved.Readiness)
	}
}

func TestRestCheckRunsKeepUnrerunAndUnverifiedContexts(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tt := range []struct {
		name, secondRun, secondJob string
		wantChecks                 int
		wantBlocked                bool
	}{
		{name: "partial rerun retains other context", secondRun: "100", secondJob: `{"id":11,"run_id":100,"run_attempt":2,"head_sha":"head123","name":"Ops"}`, wantChecks: 2},
		{name: "missing job metadata retains failed context", secondRun: "100", wantChecks: 3, wantBlocked: true},
		{name: "different run keeps separate failure", secondRun: "101", secondJob: `{"id":11,"run_id":101,"run_attempt":2,"head_sha":"head123","name":"Ops"}`, wantChecks: 3, wantBlocked: true},
		{name: "inconsistent job metadata retains failure", secondRun: "100", secondJob: `{"id":11,"run_id":100,"run_attempt":2,"head_sha":"other-head","name":"Ops"}`, wantChecks: 3, wantBlocked: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outputs := map[string][]byte{
				"gh api repos/StatPan/gira/commits/head123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(fmt.Sprintf(`{"check_runs":[
					{"name":"Frontend quality","status":"completed","conclusion":"success","html_url":"https://github.com/StatPan/gira/actions/runs/100/job/9","app":{"id":15368,"slug":"github-actions"}},
					{"name":"Ops","status":"completed","conclusion":"failure","html_url":"https://github.com/StatPan/gira/actions/runs/100/job/10","app":{"id":15368,"slug":"github-actions"}},
					{"name":"Ops","status":"completed","conclusion":"success","html_url":"https://github.com/StatPan/gira/actions/runs/%s/job/11","app":{"id":15368,"slug":"github-actions"}}
				]}`, tt.secondRun)),
				"gh api repos/StatPan/gira/actions/runs/100": []byte(`{"workflow_id":42,"head_sha":"head123"}`),
				"gh api repos/StatPan/gira/actions/runs/101": []byte(`{"workflow_id":42,"head_sha":"head123"}`),
				"gh api repos/StatPan/gira/actions/jobs/10":  []byte(`{"id":10,"run_id":100,"run_attempt":1,"head_sha":"head123","name":"Ops"}`),
			}
			if tt.secondJob != "" {
				outputs["gh api repos/StatPan/gira/actions/jobs/11"] = []byte(tt.secondJob)
			}
			checks := restCheckRunsForCommit(repo, "head123", devPRRunner{outputs: outputs})
			if len(checks) != tt.wantChecks {
				t.Fatalf("effective checks = %+v, want %d contexts", checks, tt.wantChecks)
			}
			if blocked := containsString(devPRCheckBlockers(checks), "checks"); blocked != tt.wantBlocked {
				t.Fatalf("checks blocker = %t, want %t", blocked, tt.wantBlocked)
			}
		})
	}
}

func TestRestCheckRunsOnlySupersedesCancelledChecksWithNewerSameWorkflowSuccess(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	checkRuns := func(replacementStatus string, replacementConclusion string, replacementHead string, includeReplacement bool) string {
		rows := `[{
"name":"Linked Issue","status":"completed","conclusion":"cancelled","completed_at":"2026-08-02T01:00:00Z","html_url":"https://github.com/StatPan/gira/actions/runs/100/job/1","app":{"id":15368,"name":"GitHub Actions","slug":"github-actions"}
}]`
		if includeReplacement {
			rows = `[{
"name":"Linked Issue","status":"completed","conclusion":"cancelled","completed_at":"2026-08-02T01:00:00Z","html_url":"https://github.com/StatPan/gira/actions/runs/100/job/1","app":{"id":15368,"name":"GitHub Actions","slug":"github-actions"}
},{
"name":"Linked Issue","status":"` + replacementStatus + `","conclusion":"` + replacementConclusion + `","completed_at":"2026-08-02T02:00:00Z","html_url":"https://github.com/StatPan/gira/actions/runs/101/job/2","app":{"id":15368,"name":"GitHub Actions","slug":"github-actions"}
}]`
		}
		return `{"check_runs":` + rows + `}`
	}

	tests := []struct {
		name              string
		replacement       bool
		replacementStatus string
		replacementResult string
		replacementHead   string
		wantSuperseded    bool
		wantChecksBlocker bool
	}{
		{name: "newer success without run provenance does not supersede", replacement: true, replacementStatus: "completed", replacementResult: "success", replacementHead: "head123", wantChecksBlocker: true},
		{name: "cancelled without replacement", replacement: false, wantChecksBlocker: true},
		{name: "newer equivalent failure remains blocking", replacement: true, replacementStatus: "completed", replacementResult: "failure", replacementHead: "head123", wantChecksBlocker: true},
		{name: "newer equivalent pending remains blocking", replacement: true, replacementStatus: "in_progress", replacementHead: "head123", wantChecksBlocker: true},
		{name: "success on another head is not a replacement", replacement: true, replacementStatus: "completed", replacementResult: "success", replacementHead: "other-head", wantChecksBlocker: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputs := map[string][]byte{
				"gh api repos/StatPan/gira/commits/head123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(checkRuns(tt.replacementStatus, tt.replacementResult, tt.replacementHead, tt.replacement)),
				"gh api repos/StatPan/gira/actions/runs/100": []byte(`{"workflow_id":42,"head_sha":"head123"}`),
			}
			if tt.replacement {
				outputs["gh api repos/StatPan/gira/actions/runs/101"] = []byte(`{"workflow_id":42,"head_sha":` + strconv.Quote(tt.replacementHead) + `}`)
			}
			checks := restCheckRunsForCommit(repo, "head123", devPRRunner{outputs: outputs})
			if len(checks) == 0 {
				t.Fatal("expected check runs")
			}
			if checks[0].Superseded != tt.wantSuperseded {
				t.Fatalf("cancelled check superseded=%t, want %t: %+v", checks[0].Superseded, tt.wantSuperseded, checks)
			}
			if got := containsString(devPRCheckBlockers(checks), "checks"); got != tt.wantChecksBlocker {
				t.Fatalf("checks blocker=%t, want %t: %+v", got, tt.wantChecksBlocker, checks)
			}
		})
	}
}

func TestMarkSupersededCancelledChecksRequiresStableProviderAndWorkflowIdentity(t *testing.T) {
	base := []DevPRCheck{
		{Name: "Linked Issue", AppID: 15368, AppSlug: "github-actions", WorkflowID: 42, HeadSHA: "head123", CompletedAt: "2026-08-02T01:00:00Z", Conclusion: "CANCELLED", State: "failing"},
		{Name: "Linked Issue", AppID: 15368, AppSlug: "github-actions", WorkflowID: 42, HeadSHA: "head123", CompletedAt: "2026-08-02T02:00:00Z", Conclusion: "SUCCESS", State: "passing"},
	}
	tests := []struct {
		name   string
		mutate func([]DevPRCheck)
	}{
		{name: "different provider", mutate: func(checks []DevPRCheck) { checks[1].AppID = 999; checks[1].AppSlug = "external-checks" }},
		{name: "different workflow", mutate: func(checks []DevPRCheck) { checks[1].WorkflowID = 99 }},
		{name: "missing provider identity", mutate: func(checks []DevPRCheck) { checks[0].AppID = 0; checks[0].AppSlug = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checks := append([]DevPRCheck(nil), base...)
			tt.mutate(checks)
			checks = markSupersededSeparateRuns(checks, "head123")
			if checks[0].Superseded || !containsString(devPRCheckBlockers(checks), "checks") {
				t.Fatalf("unstable provenance must remain blocking: %+v", checks)
			}
		})
	}
}

func TestDevPRStatusTrustsExactRecordedWorkBranch(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	body := RenderTicketLifecycleBlock(TicketLifecycleState{WorkBranch: "feat/i60-a2a-unary-adapter"})
	runner := devPRRunner{outputs: map[string][]byte{
		"gh issue view 60 --repo StatPan/gira --json number,title,body":                                               []byte(`{"number":60,"title":"A2A unary adapter","body":` + strconv.Quote(body) + `}`),
		"gh api repos/StatPan/gira/issues/60/timeline --paginate":                                                     []byte(`[{"source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}]`),
		"gh api repos/StatPan/gira/pulls/99":                                                                          []byte(`{"number":99,"body":"Closes #60","state":"open","html_url":"u","mergeable_state":"clean","head":{"ref":"feat/i60-a2a-unary-adapter","sha":"abc123"},"base":{"ref":"dev"}}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}}

	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus error: %v", err)
	}
	if !result.Binding.Trusted || result.Binding.Source != "recorded_work_branch" || containsString(result.Blockers, "pr_binding") {
		t.Fatalf("recorded branch was not trusted: %+v", result)
	}
}

func TestValidateDevPRBindingKeepsStrategiesDistinct(t *testing.T) {
	recorded := validateDevPRBinding(60, prSummary{State: "OPEN", HeadRefName: "feat/i60-adapter"}, devPRBindingPolicy{RecordedWorkBranch: "feat/i60-adapter", ResolvedWorkBranch: "work/60-adapter"})
	resolved := validateDevPRBinding(60, prSummary{State: "OPEN", HeadRefName: "work/60-adapter"}, devPRBindingPolicy{RecordedWorkBranch: "feat/i60-adapter", ResolvedWorkBranch: "work/60-adapter"})
	legacy := validateDevPRBinding(60, prSummary{State: "OPEN", HeadRefName: "issue-60-adapter"}, devPRBindingPolicy{})
	mismatch := validateDevPRBinding(60, prSummary{State: "OPEN", HeadRefName: "feat/i61-unrelated"}, devPRBindingPolicy{RecordedWorkBranch: "feat/i60-adapter"})
	if recorded.Source != "recorded_work_branch" || resolved.Source != "branch_policy.feature_branch_pattern" || legacy.Source != "legacy_issue_branch" {
		t.Fatalf("unexpected strategy sources: recorded=%+v resolved=%+v legacy=%+v", recorded, resolved, legacy)
	}
	if !recorded.Trusted || !resolved.Trusted || !legacy.Trusted || !mismatch.Trusted || mismatch.Source != "closing_reference" || !containsString(mismatch.Warnings, "branch_name_differs_from_suggestion") || containsString(mismatch.Blockers, "pr_binding") {
		t.Fatalf("unexpected strategy trust: recorded=%+v resolved=%+v legacy=%+v mismatch=%+v", recorded, resolved, legacy, mismatch)
	}
}

func TestDevPRStatusPreservesReplacementPRBeforeAndAfterMerge(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	body := RenderTicketLifecycleBlock(TicketLifecycleState{WorkBranch: "issue-597-replacement"})
	runner := devPRRunner{
		outputs: map[string][]byte{
			"gh issue view 597 --repo StatPan/gira --json number,title,body": []byte(`{"number":597,"title":"Replacement delivery","body":` + strconv.Quote(body) + `}`),
			"gh api repos/StatPan/gira/issues/597/timeline --paginate": []byte(`[
				{"source":{"issue":{"number":599,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/599"}}}},
				{"source":{"issue":{"number":634,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/634"}}}}
			]`),
			"gh api repos/StatPan/gira/pulls/634/reviews --paginate":                                                       []byte(`[{"state":"APPROVED","submitted_at":"2026-07-18T09:00:00Z"}]`),
			"gh api repos/StatPan/gira/commits/head634/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"status":"completed","conclusion":"success"}]}`),
			"gh api repos/StatPan/gira/commits/head634/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
		},
		queues: map[string][]devPRRunResult{
			"gh api repos/StatPan/gira/pulls/599": {
				{out: []byte(`{"number":599,"body":"Closes #597","state":"closed","html_url":"old","head":{"ref":"issue-597-old","sha":"head599"},"base":{"ref":"main"}}`)},
				{out: []byte(`{"number":599,"body":"Closes #597","state":"closed","html_url":"old","head":{"ref":"issue-597-old","sha":"head599"},"base":{"ref":"main"}}`)},
			},
			"gh api repos/StatPan/gira/pulls/634": {
				{out: []byte(`{"number":634,"body":"Closes #597","state":"open","html_url":"replacement","mergeable_state":"clean","head":{"ref":"issue-597-replacement","sha":"head634"},"base":{"ref":"main"}}`)},
				{out: []byte(`{"number":634,"body":"Closes #597","state":"closed","merged_at":"2026-07-18T10:00:00Z","merge_commit_sha":"merge634","html_url":"replacement","head":{"ref":"issue-597-replacement","sha":"head634"},"base":{"ref":"main"}}`)},
			},
		},
	}

	before, err := DevPRStatus(repo, 597, runner)
	if err != nil {
		t.Fatal(err)
	}
	after, err := DevPRStatus(repo, 597, runner)
	if err != nil {
		t.Fatal(err)
	}
	if before.PRNumber != 634 || before.State != "OPEN" || !before.Binding.Trusted {
		t.Fatalf("pre-finish replacement binding regressed: %+v", before)
	}
	if after.PRNumber != 634 || after.State != "MERGED" || after.HeadSHA != "head634" || after.MergeCommitSHA != "merge634" || !after.ClosingReference {
		t.Fatalf("post-finish replacement binding regressed: %+v", after)
	}
}

func TestSelectClosingPRSummaryFailsClosedOnAmbiguityAndClosedUnmerged(t *testing.T) {
	policy := devPRBindingPolicy{RecordedWorkBranch: "issue-597-replacement"}
	tests := []struct {
		name       string
		candidates []prSummary
		wantSource string
	}{
		{name: "multiple merged", candidates: []prSummary{{Number: 599, State: "MERGED"}, {Number: 634, State: "MERGED"}}, wantSource: "ambiguous_multiple_merged_prs"},
		{name: "multiple trusted open", candidates: []prSummary{{Number: 633, State: "OPEN", HeadRefName: "issue-597-replacement"}, {Number: 634, State: "OPEN", HeadRefName: "issue-597-replacement"}}, wantSource: "ambiguous_multiple_trusted_open_prs"},
		{name: "closed unmerged", candidates: []prSummary{{Number: 599, State: "CLOSED", HeadRefName: "issue-597-old"}}, wantSource: "closed_unmerged_pr"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, binding := selectClosingPRSummary(597, tt.candidates, policy)
			if binding == nil || binding.Trusted || binding.Source != tt.wantSource || !containsString(binding.Blockers, "pr_binding") {
				t.Fatalf("ambiguity did not fail closed: %+v", binding)
			}
		})
	}
}

func TestApplyDevPRBindingPolicyDoesNotEraseAmbiguity(t *testing.T) {
	status := DevPRStatusResult{
		PRNumber: 634,
		State:    "MERGED",
		Binding:  DevPRBinding{Source: "ambiguous_multiple_merged_prs", CandidatePRs: []int{599, 634}, Blockers: []string{"pr_binding"}},
		Blockers: []string{"pr_binding"},
	}
	applyDevPRBindingPolicy(&status, 597, devPRBindingPolicy{RecordedWorkBranch: "issue-597-replacement"})
	if status.Binding.Trusted || status.Binding.Source != "ambiguous_multiple_merged_prs" || !containsString(status.Blockers, "pr_binding") || status.Ready {
		t.Fatalf("binding revalidation erased ambiguity: %+v", status)
	}
}

func TestDevPRStatusRESTFirstMapsPendingChecks(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #60","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{
			"number":99,
			"body":"Closes #60",
			"state":"open",
			"html_url":"https://github.com/StatPan/gira/pull/99",
			"mergeable_state":"clean",
			"head":{"ref":"issue-60-rest-first","sha":"abc123"},
			"base":{"ref":"main"}
		}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"queued","conclusion":""}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.Ready || !containsString(result.Blockers, "checks_pending") {
		t.Fatalf("expected pending checks blocker: %+v", result)
	}
}

func TestDevPRCheckBlockersFailClosedForUnknownAndEmptyChecks(t *testing.T) {
	tests := []struct {
		name    string
		checks  []DevPRCheck
		blocked bool
	}{
		{name: "empty", checks: nil, blocked: true},
		{name: "unknown", checks: []DevPRCheck{{Name: "required", State: "unknown"}}, blocked: true},
		{name: "empty state", checks: []DevPRCheck{{Name: "required"}}, blocked: true},
		{name: "explicitly skipped", checks: []DevPRCheck{{Name: "release", State: "passing", Conclusion: "SKIPPED"}}, blocked: false},
		{name: "skipped state", checks: []DevPRCheck{{Name: "release", State: "skipped", Conclusion: "SKIPPED"}}, blocked: false},
		{name: "neutral state", checks: []DevPRCheck{{Name: "docs", State: "neutral", Conclusion: "NEUTRAL"}}, blocked: false},
		{name: "passing", checks: []DevPRCheck{{Name: "required", State: "passing", Conclusion: "SUCCESS"}}, blocked: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := containsString(devPRCheckBlockers(tt.checks), "checks")
			if got != tt.blocked {
				t.Fatalf("checks blocker=%t, want %t: %+v", got, tt.blocked, tt.checks)
			}
		})
	}
}

func TestClassifyDevPRCheckCompletedWithoutConclusionIsUnknown(t *testing.T) {
	if got := classifyDevPRCheck("completed", ""); got != "unknown" {
		t.Fatalf("completed check without conclusion=%q, want unknown", got)
	}
}

func TestClassifyDevPRCheckKeepsSkippedAndNeutralDistinct(t *testing.T) {
	tests := []struct {
		status, conclusion, want string
	}{
		{status: "completed", conclusion: "skipped", want: "skipped"},
		{status: "completed", conclusion: "neutral", want: "neutral"},
		{status: "completed", conclusion: "success", want: "passing"},
		{status: "completed", conclusion: "failure", want: "failing"},
		{status: "queued", conclusion: "", want: "pending"},
	}
	for _, tt := range tests {
		if got := classifyDevPRCheck(tt.status, tt.conclusion); got != tt.want {
			t.Fatalf("classifyDevPRCheck(%q, %q) = %q, want %q", tt.status, tt.conclusion, got, tt.want)
		}
	}
}

func TestDevPRStatusFailsClosedWhenChecksAreUnavailable(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #60","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99":                                                        []byte(`{"number":99,"body":"Closes #60","state":"open","html_url":"u","mergeable_state":"clean","head":{"ref":"issue-60-checks","sha":"abc123"},"base":{"ref":"main"}}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                     []byte(`[]`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp": []byte(`{"statuses":[{"context":"commit-status","state":"success"}]}`),
	}, errs: map[string]error{
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": fmt.Errorf("check-runs unavailable"),
	}}

	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus error: %v", err)
	}
	if result.Ready || !result.ChecksUnavailable || !containsString(result.Blockers, "checks") {
		t.Fatalf("unavailable checks must block readiness: %+v", result)
	}
}

func TestDevPRStatusAllowsExplicitlySkippedChecks(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #60","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99":                                                                          []byte(`{"number":99,"body":"Closes #60","state":"open","html_url":"u","mergeable_state":"clean","head":{"ref":"issue-60-checks","sha":"abc123"},"base":{"ref":"main"}}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"release","status":"completed","conclusion":"skipped"},{"name":"docs","status":"completed","conclusion":"neutral"}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}}

	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus error: %v", err)
	}
	if !result.Ready || result.ChecksUnavailable || containsString(result.Blockers, "checks") {
		t.Fatalf("explicitly skipped and neutral checks should remain non-blocking: %+v", result)
	}
	states := map[string]string{}
	for _, check := range result.Checks {
		states[check.Name] = check.State
	}
	if states["release"] != "skipped" || states["docs"] != "neutral" {
		t.Fatalf("skipped/neutral check states = %+v, want skipped and neutral", states)
	}
}

func TestDevPRStatusRESTFirstMissingPRDoesNotFallBackToGraphQL(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	calls := []string{}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[]`),
	}, calls: &calls}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.Ready || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("expected missing linked PR: %+v", result)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "gh pr list ") {
			t.Fatalf("empty REST timeline should not call GraphQL-heavy gh pr list: %v", calls)
		}
	}
}

func TestDevPRStatusUsesRESTSearchFallbackWhenTimelineUnavailable(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	calls := []string{}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[{"number":99},{"number":98}]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{
			"number":99,
			"title":"x",
			"body":"Closes #60",
			"state":"open",
			"html_url":"https://github.com/StatPan/gira/pull/99",
			"mergeable_state":"clean",
			"head":{"ref":"issue-60-rest-fallback","sha":"abc123"},
			"base":{"ref":"main"}
		}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}, errs: map[string]error{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": fmt.Errorf("timeline unavailable"),
	}, calls: &calls}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.Ready || result.PRNumber != 99 || result.Binding.HeadRef != "issue-60-rest-fallback" {
		t.Fatalf("unexpected REST search fallback status: %+v", result)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "gh pr list ") {
			t.Fatalf("REST search fallback should avoid GraphQL-heavy gh pr list: %v", calls)
		}
	}
}

func TestDevPRStatusDoesNotUseGraphQLFallbackWhenRESTUnavailable(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	calls := []string{}
	restSearch := "gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100"
	graphQLSearch := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 60 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := devPRRunner{outputs: map[string][]byte{
		graphQLSearch: []byte(`[{"number":99,"body":"Closes #60"}]`),
	}, errs: map[string]error{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": fmt.Errorf("timeline unavailable"),
		restSearch: fmt.Errorf("temporary REST list failure"),
	}, calls: &calls}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.Ready || result.PRNumber != 0 || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("expected fail-closed missing PR status: %+v", result)
	}
	if countString(calls, restSearch) != 1 {
		t.Fatalf("REST search calls = %v, want one; all calls=%v", countString(calls, restSearch), calls)
	}
	if countString(calls, graphQLSearch) != 0 {
		t.Fatalf("GraphQL search calls = %v, want zero; all calls=%v", countString(calls, graphQLSearch), calls)
	}
}

func countString(values []string, want string) int {
	count := 0
	for _, value := range values {
		if value == want {
			count++
		}
	}
	return count
}
