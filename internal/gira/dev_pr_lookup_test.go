package gira

import (
	"fmt"
	"strings"
	"testing"
)

func TestDevPRStatusMarksLookupIncompleteWhenRESTEndpointsFail(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{errs: map[string]error{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate":                                               fmt.Errorf("timeline unavailable"),
		"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": fmt.Errorf("list unavailable"),
		"gh issue view 60 --repo StatPan/gira --json number,title,body":                                         fmt.Errorf("issue view unavailable"),
	}}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.LookupIncomplete {
		t.Fatalf("expected lookup_incomplete for failed REST discovery: %+v", result)
	}
	if result.Ready || result.PRNumber != 0 || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("expected fail-closed status: %+v", result)
	}
}

func TestDevPRStatusMarksLookupIncompleteWhenCandidateDetailFails(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
				{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #60","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
			]`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/pulls/99":                            fmt.Errorf("pull detail unavailable"),
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
	}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.LookupIncomplete {
		t.Fatalf("expected lookup_incomplete when candidate detail fails: %+v", result)
	}
	if !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("expected missing_linked_pr blocker: %+v", result.Blockers)
	}
}

func TestDevPRStatusSearchFallbackDetailFailureIsIncomplete(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[{"number":99}]`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate":       fmt.Errorf("timeline unavailable"),
			"gh api repos/StatPan/gira/pulls/99":                            fmt.Errorf("pull detail unavailable"),
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
	}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.LookupIncomplete || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("expected incomplete missing lookup: %+v", result)
	}
}

func TestBuildTicketHandoffReportMarksIncompleteLookupUnavailable(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/1069": []byte(`{"number":1069,"title":"ticket","state":"open","body":"## Goal\nx\n","labels":[]}`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/1069/timeline --paginate":                                             fmt.Errorf("timeline unavailable"),
			"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": fmt.Errorf("list unavailable"),
			"gh issue view 1069 --repo StatPan/gira --json number,title,body":                                       fmt.Errorf("issue view unavailable"),
		},
	}
	report, err := BuildTicketHandoffReport(TicketHandoffInput{Repo: repo, Ticket: 1069, Role: "reviewer", Profile: "default"}, runner)
	if err != nil {
		t.Fatalf("BuildTicketHandoffReport err: %v", err)
	}
	if report.LinkedPR == nil {
		t.Fatalf("expected linked PR summary")
	}
	if report.LinkedPR.Available || !report.LinkedPR.LookupIncomplete || !strings.HasPrefix(report.LinkedPR.Status, "unavailable:") {
		t.Fatalf("incomplete lookup should be unavailable, got %+v", report.LinkedPR)
	}
}

func TestDevPRStatusGraphQLFallbackKeepsIncompleteFlag(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "1")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	graphQLSearch := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 60 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := devPRRunner{
		outputs: map[string][]byte{graphQLSearch: []byte(`[]`)},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate":                                               fmt.Errorf("timeline unavailable"),
			"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": fmt.Errorf("list unavailable"),
		},
	}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if !result.LookupIncomplete || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("failed REST fallback then empty GraphQL search must stay incomplete: %+v", result)
	}
}

func TestDevPRStatusRESTFallbackMatchIsStillIncomplete(t *testing.T) {
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := devPRRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[{"number":99}]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{
			"number":99,
			"body":"Closes #60",
			"state":"open",
			"html_url":"https://github.com/StatPan/gira/pull/99",
			"head":{"ref":"issue-60-rest-fallback","sha":"abc123"},
			"base":{"ref":"main","sha":"base60"}
		}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                       []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`),
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
	}, errs: map[string]error{
		"gh api repos/StatPan/gira/issues/60/timeline --paginate": fmt.Errorf("timeline unavailable"),
	}}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.PRNumber != 99 || !result.LookupIncomplete {
		t.Fatalf("bounded REST fallback match must stay incomplete: %+v", result)
	}
	linked := buildTicketHandoffLinkedPR(repo, 60, runner)
	if linked.Available || !linked.LookupIncomplete || !strings.HasPrefix(linked.Status, "unavailable:") {
		t.Fatalf("bounded fallback must not be offered as an available binding: %+v", linked)
	}
}

func TestDevPRStatusFiltersForeignTimelinePullReferences(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	foreign := `{"event":"cross-referenced","source":{"issue":{"number":99,"html_url":"https://github.com/Other/repo/pull/99","pull_request":{"url":"https://api.github.com/repos/Other/repo/pulls/99","html_url":"https://github.com/Other/repo/pull/99"}}}}`
	local := `{"event":"cross-referenced","source":{"issue":{"number":50,"html_url":"https://github.com/StatPan/gira/pull/50","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/50","html_url":"https://github.com/StatPan/gira/pull/50"}}}}`

	// Foreign reference alone: no local pull lookup, confirmed absence.
	calls := []string{}
	runner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[` + foreign + `]`),
		},
		errs: map[string]error{
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
		calls: &calls,
	}
	result, err := DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.PRNumber != 0 || result.LookupIncomplete || !containsString(result.Blockers, "missing_linked_pr") {
		t.Fatalf("foreign-only cross-reference should be confirmed local absence: %+v", result)
	}
	for _, call := range calls {
		if strings.Contains(call, "/pulls/99") {
			t.Fatalf("foreign PR number must not be fetched locally: %v", calls)
		}
	}

	// Foreign plus a valid local closing PR: local binding resolves cleanly.
	calls = []string{}
	runner = devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[` + foreign + `,` + local + `]`),
			"gh api repos/StatPan/gira/pulls/50": []byte(`{
				"number":50,
				"body":"Closes #60",
				"state":"open",
				"html_url":"https://github.com/StatPan/gira/pull/50",
				"head":{"ref":"issue-60-local","sha":"abc123"},
				"base":{"ref":"main","sha":"base60"}
			}`),
			"gh api repos/StatPan/gira/pulls/50/reviews --paginate":                                                       []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
			"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`),
			"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
		},
		errs: map[string]error{
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
		calls: &calls,
	}
	result, err = DevPRStatus(repo, 60, runner)
	if err != nil {
		t.Fatalf("DevPRStatus err: %v", err)
	}
	if result.PRNumber != 50 || result.LookupIncomplete || !result.Ready {
		t.Fatalf("local closing PR should resolve with foreign reference present: %+v", result)
	}
	for _, call := range calls {
		if strings.Contains(call, "/pulls/99") {
			t.Fatalf("foreign PR number must not be fetched locally: %v", calls)
		}
	}
}

func TestBuildTicketHandoffLinkedPRRefusesAmbiguousBinding(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	prDetail := func(number int) []byte {
		return []byte(fmt.Sprintf(`{"number":%d,"body":"Closes #60","state":"closed","html_url":"https://github.com/StatPan/gira/pull/%d","head":{"ref":"issue-60-x","sha":"abc%d"},"base":{"ref":"main","sha":"base60"}}`, number, number, number))
	}
	// Unique open PR 99 is a trusted binding first.
	uniqueRunner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
				{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
			]`),
			"gh api repos/StatPan/gira/pulls/99":                                                                         []byte(`{"number":99,"body":"Closes #60","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-60-x","sha":"abc99"},"base":{"ref":"main","sha":"base60"}}`),
			"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                      []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
			"gh api repos/StatPan/gira/commits/abc99/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`),
			"gh api repos/StatPan/gira/commits/abc99/status -X GET -f per_page=100 --paginate --slurp":                   []byte(`{"statuses":[]}`),
		},
		errs: map[string]error{
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
	}
	unique := buildTicketHandoffLinkedPR(repo, 60, uniqueRunner)
	if !unique.Available || unique.Number != 99 {
		t.Fatalf("unique trusted PR should be available: %+v", unique)
	}

	// A second closing PR makes the selection ambiguous while the
	// representative PR number stays 99; the handoff must refuse it.
	ambiguousRunner := devPRRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
				{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}},
				{"event":"cross-referenced","source":{"issue":{"number":98,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/98"}}}}
			]`),
			"gh api repos/StatPan/gira/pulls/99": prDetail(99),
			"gh api repos/StatPan/gira/pulls/98": prDetail(98),
		},
		errs: map[string]error{
			"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
		},
	}
	ambiguous := buildTicketHandoffLinkedPR(repo, 60, ambiguousRunner)
	if ambiguous.Available || !ambiguous.LookupIncomplete || !strings.HasPrefix(ambiguous.Status, "unavailable:") {
		t.Fatalf("ambiguous binding must not be available: %+v", ambiguous)
	}
}

func TestBuildTicketHandoffLinkedPRRequiresRevisionMetadata(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	cases := []struct {
		name string
		pr   string
	}{
		{name: "missing_base_sha", pr: `{"number":99,"body":"Closes #60","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-60-x","sha":"abc99"},"base":{"ref":"main"}}`},
		{name: "missing_head_sha", pr: `{"number":99,"body":"Closes #60","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-60-x"},"base":{"ref":"main","sha":"base99"}}`},
		{name: "missing_base_ref", pr: `{"number":99,"body":"Closes #60","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-60-x","sha":"abc99"},"base":{"sha":"base99"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := devPRRunner{
				outputs: map[string][]byte{
					"gh api repos/StatPan/gira/issues/60/timeline --paginate": []byte(`[
						{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}
					]`),
					"gh api repos/StatPan/gira/pulls/99": []byte(tc.pr),
				},
				errs: map[string]error{
					"gh issue view 60 --repo StatPan/gira --json number,title,body": fmt.Errorf("issue view unavailable"),
				},
			}
			linked := buildTicketHandoffLinkedPR(repo, 60, runner)
			if linked.Available || !linked.LookupIncomplete || !strings.Contains(linked.Status, "revision metadata is incomplete") {
				t.Fatalf("%s should refuse positive binding: %+v", tc.name, linked)
			}
		})
	}
}
