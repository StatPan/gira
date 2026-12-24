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
