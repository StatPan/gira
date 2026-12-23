package gira

import (
	"strings"
	"testing"
)

func TestTicketNewWarnsOnDuplicateOpenTicket(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	outputs := ticketNewLabelOutputs("type:task", "status:ready")
	outputs["gh issue list --repo StatPan/gira --state open --limit 100 --json number,title,url"] = []byte(`[{"number":7,"title":"Add  Hello   Script","url":"https://github.com/StatPan/gira/issues/7"}]`)
	runner := &ticketNewRunner{outputs: outputs}

	report, err := BuildTicketNewReport(TicketNewInput{
		Repo:       repo,
		Title:      "add hello script",
		Goal:       "Print hello",
		Scope:      "scripts/hello.sh",
		Acceptance: []string{"prints hello"},
		DryRun:     true,
	}, runner)
	if err != nil {
		t.Fatalf("BuildTicketNewReport error: %v", err)
	}
	if len(report.DuplicateIssues) != 1 || report.DuplicateIssues[0].Number != 7 {
		t.Fatalf("expected duplicate issue #7, got %+v", report.DuplicateIssues)
	}

	dryRunText := FormatTicketNew(report)
	if !strings.Contains(dryRunText, "warning: open ticket #7 has the same title; reuse it with `gira ticket start 7`") {
		t.Fatalf("dry-run output missing duplicate warning:\n%s", dryRunText)
	}

	report.DryRun = false
	report.Created = TicketCreatedIssue{Repo: repo.FullName(), Number: 8, URL: "https://github.com/StatPan/gira/issues/8"}
	applyText := FormatTicketNew(report)
	if !strings.Contains(applyText, "warning: open ticket #7 has the same title") {
		t.Fatalf("apply output missing duplicate warning:\n%s", applyText)
	}

	// A different open title must not warn.
	outputs["gh issue list --repo StatPan/gira --state open --limit 100 --json number,title,url"] = []byte(`[{"number":9,"title":"Something else"}]`)
	report, err = BuildTicketNewReport(TicketNewInput{
		Repo:       repo,
		Title:      "add hello script",
		Goal:       "Print hello",
		Scope:      "scripts/hello.sh",
		Acceptance: []string{"prints hello"},
		DryRun:     true,
	}, runner)
	if err != nil {
		t.Fatalf("BuildTicketNewReport error: %v", err)
	}
	if len(report.DuplicateIssues) != 0 {
		t.Fatalf("unexpected duplicate issues: %+v", report.DuplicateIssues)
	}
}

func TestTicketNewIgnoresDuplicateLookupFailure(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &ticketNewRunner{outputs: ticketNewLabelOutputs("type:task", "status:ready")}

	report, err := BuildTicketNewReport(TicketNewInput{
		Repo:       repo,
		Title:      "add hello script",
		Goal:       "Print hello",
		Scope:      "scripts/hello.sh",
		Acceptance: []string{"prints hello"},
		DryRun:     true,
	}, runner)
	if err != nil {
		t.Fatalf("duplicate lookup failure must not fail ticket creation: %v", err)
	}
	if len(report.DuplicateIssues) != 0 {
		t.Fatalf("expected no duplicates on lookup failure, got %+v", report.DuplicateIssues)
	}
	if strings.Contains(FormatTicketNew(report), "warning: open ticket") {
		t.Fatalf("unexpected duplicate warning:\n%s", FormatTicketNew(report))
	}
}
