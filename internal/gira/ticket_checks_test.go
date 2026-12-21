package gira

import (
	"strings"
	"testing"
	"time"
)

func TestBuildTicketChecksReportShowsPendingChecks(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &finishRunner{outputs: map[string][][]byte{
		"gh api repos/StatPan/gira/issues/227/timeline --paginate": {[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`)},
		"gh api repos/StatPan/gira/pulls/228":                      {[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"u","draft":false,"mergeable_state":"unstable","head":{"ref":"issue-227-checks","sha":"abc123"},"base":{"ref":"main"}}`)},
		"gh api repos/StatPan/gira/pulls/228/reviews --paginate":   {[]byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`)},
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": {
			[]byte(`{"check_runs":[{"name":"Build linux","status":"in_progress","conclusion":"","html_url":"https://example.test/check","app":{"name":"Go release"}}]}`),
		},
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp": {[]byte(`{"statuses":[]}`)},
	}}

	report, err := BuildTicketChecksReport(repo, 227, TicketChecksOptions{}, runner)
	if err != nil {
		t.Fatalf("BuildTicketChecksReport error: %v", err)
	}
	if report.Ready || !containsString(report.Blockers, "checks_pending") {
		t.Fatalf("expected pending blocker, got %+v", report)
	}
	if len(report.Checks) != 1 || report.Checks[0].State != "pending" || report.Checks[0].Name != "Build linux" {
		t.Fatalf("unexpected checks: %+v", report.Checks)
	}
}

func TestBuildTicketChecksReportShowsSkippedAndNeutralStates(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &finishRunner{outputs: map[string][][]byte{
		"gh api repos/StatPan/gira/issues/227/timeline --paginate": {[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`)},
		"gh api repos/StatPan/gira/pulls/228":                      {[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"u","draft":false,"mergeable_state":"clean","head":{"ref":"issue-227-checks","sha":"abc123"},"base":{"ref":"main"}}`)},
		"gh api repos/StatPan/gira/pulls/228/reviews --paginate":   {[]byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`)},
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": {
			[]byte(`{"check_runs":[{"name":"Publish npm wrapper","status":"completed","conclusion":"skipped","html_url":"https://example.test/skipped","app":{"name":"Release"}},{"name":"Docs preview","status":"completed","conclusion":"neutral","html_url":"https://example.test/neutral","app":{"name":"Release"}}]}`),
		},
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp": {[]byte(`{"statuses":[]}`)},
	}}

	report, err := BuildTicketChecksReport(repo, 227, TicketChecksOptions{}, runner)
	if err != nil {
		t.Fatalf("BuildTicketChecksReport error: %v", err)
	}
	if !report.Ready || len(report.Blockers) != 0 {
		t.Fatalf("skipped/neutral checks must stay non-blocking: %+v", report)
	}
	states := map[string]string{}
	for _, check := range report.Checks {
		states[check.Name] = check.State
	}
	if states["Publish npm wrapper"] != "skipped" || states["Docs preview"] != "neutral" {
		t.Fatalf("unexpected check states: %+v", states)
	}
	text := FormatTicketChecks(report)
	if !strings.Contains(text, "- skipped Publish npm wrapper") || !strings.Contains(text, "- neutral Docs preview") {
		t.Fatalf("skipped/neutral display missing:\n%s", text)
	}
	if strings.Contains(text, "- passing Publish npm wrapper") || strings.Contains(text, "- passing Docs preview") {
		t.Fatalf("skipped/neutral displayed as passing:\n%s", text)
	}
}

func TestBuildTicketChecksReportWaitsUntilChecksPass(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &finishRunner{outputs: map[string][][]byte{
		"gh api repos/StatPan/gira/issues/227/timeline --paginate": {
			[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`),
			[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`),
		},
		"gh api repos/StatPan/gira/pulls/228": {
			[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"u","draft":false,"mergeable_state":"unstable","head":{"ref":"issue-227-checks","sha":"abc123"},"base":{"ref":"main"}}`),
			[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"u","draft":false,"mergeable_state":"clean","head":{"ref":"issue-227-checks","sha":"abc123"},"base":{"ref":"main"}}`),
		},
		"gh api repos/StatPan/gira/pulls/228/reviews --paginate": {
			[]byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
			[]byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		},
		"gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": {
			[]byte(`{"check_runs":[{"name":"Build linux","status":"in_progress","conclusion":"","app":{"name":"Go release"}}]}`),
			[]byte(`{"check_runs":[{"name":"Build linux","status":"completed","conclusion":"success","app":{"name":"Go release"}}]}`),
		},
		"gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp": {
			[]byte(`{"statuses":[]}`),
			[]byte(`{"statuses":[]}`),
		},
	}}

	report, err := BuildTicketChecksReport(repo, 227, TicketChecksOptions{Wait: time.Second}, runner)
	if err != nil {
		t.Fatalf("BuildTicketChecksReport error: %v", err)
	}
	if !report.Ready || len(report.Blockers) != 0 {
		t.Fatalf("expected ready after wait, got %+v", report)
	}
	if len(report.Checks) != 1 || report.Checks[0].State != "passing" {
		t.Fatalf("unexpected checks: %+v", report.Checks)
	}
}
