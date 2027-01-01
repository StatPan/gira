package gira

import (
	"fmt"
	"strings"
	"testing"
)

type ticketParentRunner struct {
	outputs map[string][]byte
	errs    map[string]error
	calls   []string
}

func (r *ticketParentRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, key)
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if out, ok := r.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestTicketParentSetDryRunPlansNativeLink(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                            []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
		"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10": []byte(`{"id":1000,"number":10,"title":"Old parent","state":"open","html_url":"https://github.com/StatPan/gira/issues/10"}`),
		"gh api repos/StatPan/gira/issues/11 -H Accept: application/vnd.github+json":                                            []byte(`{"id":1100,"number":11,"title":"New parent","state":"open","html_url":"https://github.com/StatPan/gira/issues/11"}`),
	}}

	report, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Set: 11, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildTicketParentReport error: %v", err)
	}
	if report.CurrentParent == nil || report.CurrentParent.Number != 10 || report.TargetParent == nil || report.TargetParent.Number != 11 {
		t.Fatalf("unexpected parent report: %+v", report)
	}
	if report.Approval == nil || !approvalHasAction(report.Approval.PlannedActions, "parent:set") {
		t.Fatalf("approval missing set action: %+v", report.Approval)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/sub_issues") {
			t.Fatalf("dry-run should not mutate sub-issues, calls=%+v", runner.calls)
		}
	}
}

func TestTicketParentSetApplyReplacesExistingParent(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                                                                                    []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
		"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10":                                                         []byte(`{"id":1000,"number":10,"title":"Old parent","state":"open","html_url":"https://github.com/StatPan/gira/issues/10"}`),
		"gh api repos/StatPan/gira/issues/11 -H Accept: application/vnd.github+json":                                                                                                    []byte(`{"id":1100,"number":11,"title":"New parent","state":"open","html_url":"https://github.com/StatPan/gira/issues/11"}`),
		"gh api repos/StatPan/gira/issues/11/sub_issues -X POST -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -F sub_issue_id=4200 -F replace_parent=true": []byte(`{"number":42}`),
	}}

	report, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Set: 11, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildTicketParentReport error: %v", err)
	}
	if len(report.Actions) != 1 || report.Actions[0].Status != "applied" {
		t.Fatalf("unexpected actions: %+v", report.Actions)
	}
}

func TestTicketParentClearApplyRemovesNativeLink(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                                                              []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
		"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10":                                   []byte(`{"id":1000,"number":10,"title":"Old parent","state":"open","html_url":"https://github.com/StatPan/gira/issues/10"}`),
		"gh api repos/StatPan/gira/issues/10/sub_issue -X DELETE -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -F sub_issue_id=4200": []byte(`{"number":42}`),
	}}

	report, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Clear: true, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildTicketParentReport error: %v", err)
	}
	if len(report.Actions) != 1 || report.Actions[0].Action != "parent:clear" || report.Actions[0].Status != "applied" {
		t.Fatalf("unexpected actions: %+v", report.Actions)
	}
}

func TestTicketParentStatusHandlesMissingParent(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json": []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10": fmt.Errorf("No parent issue found (HTTP 404)"),
		},
	}

	report, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42}, runner)
	if err != nil {
		t.Fatalf("BuildTicketParentReport error: %v", err)
	}
	if report.CurrentParent != nil || !strings.Contains(report.NextStep, "--set PARENT") {
		t.Fatalf("unexpected parent status: %+v", report)
	}
}

func TestTicketParentSetCrossRepositoryAllowsSameNumberAndRoutesToParentRepo(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	parentRepo := RepoRef{Owner: "StatPan", Name: "backlog"}
	dryRunner := &ticketParentRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":    []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
			"gh api repos/StatPan/backlog/issues/42 -H Accept: application/vnd.github+json": []byte(`{"id":9942,"number":42,"title":"Cross repo parent","state":"open","html_url":"https://github.com/StatPan/backlog/issues/42"}`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10": fmt.Errorf("No parent issue found (HTTP 404)"),
		},
	}
	dry, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Set: 42, SetRepo: parentRepo, DryRun: true}, dryRunner)
	if err != nil {
		t.Fatalf("cross-repo dry-run error: %v", err)
	}
	if dry.TargetParent == nil || dry.TargetParent.Repo != "StatPan/backlog" || dry.TargetParent.Number != 42 || dry.Approval == nil {
		t.Fatalf("unexpected cross-repo dry-run report: %+v", dry)
	}
	if !strings.Contains(dry.Approval.ApplyCommand, "--set StatPan/backlog#42") {
		t.Fatalf("approval command lost cross-repo parent: %q", dry.Approval.ApplyCommand)
	}
	for _, call := range dryRunner.calls {
		if strings.Contains(call, "/sub_issues") {
			t.Fatalf("dry-run mutated sub-issues: %v", dryRunner.calls)
		}
	}

	applyRunner := &ticketParentRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                                                                []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
			"gh api repos/StatPan/backlog/issues/42 -H Accept: application/vnd.github+json":                                                                             []byte(`{"id":9942,"number":42,"title":"Cross repo parent","state":"open","html_url":"https://github.com/StatPan/backlog/issues/42"}`),
			"gh api repos/StatPan/backlog/issues/42/sub_issues -X POST -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -F sub_issue_id=4200": []byte(`{"number":42}`),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10": fmt.Errorf("No parent issue found (HTTP 404)"),
		},
	}
	applied, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Set: 42, SetRepo: parentRepo, Apply: true}, applyRunner)
	if err != nil {
		t.Fatalf("cross-repo apply error: %v", err)
	}
	if len(applied.Actions) != 1 || applied.Actions[0].Status != "applied" {
		t.Fatalf("unexpected cross-repo actions: %+v", applied.Actions)
	}
}

func TestTicketParentClearCrossRepositoryUsesParentRepo(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                                                                 []byte(`{"id":4200,"number":42,"title":"Child","state":"open","html_url":"https://github.com/StatPan/gira/issues/42"}`),
		"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10":                                      []byte(`{"id":9942,"number":42,"title":"Cross repo parent","state":"open","html_url":"https://github.com/StatPan/backlog/issues/42"}`),
		"gh api repos/StatPan/backlog/issues/42/sub_issue -X DELETE -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -F sub_issue_id=4200": []byte(`{"number":42}`),
	}}
	report, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42, Clear: true, Apply: true}, runner)
	if err != nil {
		t.Fatalf("cross-repo clear error: %v", err)
	}
	if report.CurrentParent == nil || report.CurrentParent.Repo != "StatPan/backlog" || len(report.Actions) != 1 || report.Actions[0].Status != "applied" {
		t.Fatalf("unexpected cross-repo clear report: %+v", report)
	}
}

func TestTicketParentRejectsUnreadableCurrentParentURL(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketParentRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/42 -H Accept: application/vnd.github+json":                                            []byte(`{"id":4200,"number":42,"title":"Child","state":"open"}`),
		"gh api repos/StatPan/gira/issues/42/parent -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10": []byte(`{"id":1000,"number":10,"title":"Old parent","state":"open","html_url":"not-a-url"}`),
	}}
	_, err := BuildTicketParentReport(TicketParentInput{Repo: repo, Ticket: 42}, runner)
	if err == nil || !strings.Contains(err.Error(), "resolve current parent repository") {
		t.Fatalf("expected unreadable current parent URL failure, got %v", err)
	}
}

func TestTicketParentTextQualifiesCrossRepositoryParent(t *testing.T) {
	report := TicketParentReport{
		Repo:          "StatPan/gira",
		Ticket:        42,
		CurrentParent: &TicketParentIssue{Repo: "StatPan/backlog", Number: 42, Title: "Old"},
		TargetParent:  &TicketParentIssue{Repo: "StatPan/agentree", Number: 42, Title: "New"},
	}
	text := FormatTicketParent(report)
	for _, want := range []string{"parent=StatPan/backlog#42", "target parent: StatPan/agentree#42"} {
		if !strings.Contains(text, want) {
			t.Fatalf("parent text missing qualified reference %q:\n%s", want, text)
		}
	}
}
