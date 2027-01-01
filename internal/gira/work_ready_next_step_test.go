package gira

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkStatusNextStepStartsStatuslessOpenIssue(t *testing.T) {
	result := WorkStatusResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		State:      "open",
		Status:     "null",
		NextAction: "start_work",
		Labels:     []string{"type:task"},
	}

	got := workStatusNextStep(result)
	want := "gira work start --repo StatPan/statpan-infra --issue 33 --dry-run"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestWorkStatusNextStepGuidesUnknownStatusToAdoptReady(t *testing.T) {
	result := WorkStatusResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		State:      "open",
		Status:     "null",
		NextAction: "start_work",
		Labels:     []string{"type:task", "status:queued"},
	}

	got := workStatusNextStep(result)
	want := "gira adopt issues --repo StatPan/statpan-infra --issue 33 --label status:ready --dry-run"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestWorkStatusNextStepStartsReadyIssue(t *testing.T) {
	result := WorkStatusResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		State:      "open",
		Status:     "Ready",
		NextAction: "start_work",
	}

	got := workStatusNextStep(result)
	want := "gira work start --repo StatPan/statpan-infra --issue 33 --dry-run"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestWorkStatusNextStepDoesNotAdoptBareBlockedIssue(t *testing.T) {
	result := WorkStatusResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		State:      "open",
		Status:     "null",
		NextAction: "start_work",
		Labels:     []string{"type:task", "blocked"},
	}

	got := workStatusNextStep(result)
	want := "resolve blockers, then set status:ready before starting work"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestWorkStatusNextStepDoesNotAdoptExplicitBlockedStatus(t *testing.T) {
	result := WorkStatusResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		State:      "open",
		Status:     "Blocked",
		NextAction: "resolve_blockers",
	}

	got := workStatusNextStep(result)
	want := "resolve blockers, then set status:ready before starting work"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestNextWorkActionResolvesBlockedIssueBeforeStart(t *testing.T) {
	action := nextWorkAction("open", "Blocked", DevPRStatusResult{})
	if action != "resolve_blockers" {
		t.Fatalf("next action = %q, want resolve_blockers", action)
	}
}

func TestWorkStartDryRunGuidesToApplyBeforePR(t *testing.T) {
	got := workStartNextStep("StatPan/statpan-infra", 33, "open", "Ready", true)
	want := "gira work start --repo StatPan/statpan-infra --issue 33 --apply"
	if got != want {
		t.Fatalf("next step = %q, want %q", got, want)
	}
}

func TestStartWorkStatuslessOpenIssueDryRunGuidesToApply(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	issueJSON := []byte(`{"number":33,"title":"RAG Docling","state":"open","labels":[{"name":"type:task"}]}`)
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/33": issueJSON,
		"git branch --show-current":           []byte("main\n"),
	}, errs: map[string]error{
		"git show-ref --verify --quiet refs/heads/issue-33-rag-docling":            fmt.Errorf("exit status 1"),
		"git ls-remote --exit-code --heads origin refs/heads/issue-33-rag-docling": fmt.Errorf("exit status 2"),
	}}

	result, err := StartWorkWithOptions(repo, 33, WorkStartOptions{DryRun: true, Branch: "auto"}, runner)
	if err != nil {
		t.Fatalf("statusless open issue dry-run error: %v", err)
	}
	want := "gira work start --repo StatPan/gira --issue 33 --branch new --apply"
	if result.NextStep != want {
		t.Fatalf("next step = %q, want %q (result=%+v)", result.NextStep, want, result)
	}
	if result.Approval == nil || result.Approval.ApplyCommand != want {
		t.Fatalf("approval apply command = %+v, want %q", result.Approval, want)
	}
}

func TestStartWorkStatuslessOpenIssueDryRunNextStepPreservesBranchAndBase(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    release: release\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	issueJSON := []byte(`{"number":33,"title":"RAG Docling","state":"open","labels":[{"name":"type:task"}]}`)
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/33":                         issueJSON,
		"git branch --show-current":                                   []byte("feature/current\n"),
		"git ls-remote --exit-code --heads origin refs/heads/release": []byte("abc\trefs/heads/release\n"),
	}}

	result, err := StartWorkWithOptions(repo, 33, WorkStartOptions{DryRun: true, Branch: "current", BaseOverride: "release"}, runner)
	if err != nil {
		t.Fatalf("statusless open issue dry-run error: %v", err)
	}
	want := "gira work start --repo StatPan/gira --issue 33 --base release --branch current --apply"
	if result.NextStep != want {
		t.Fatalf("next step = %q, want %q (result=%+v)", result.NextStep, want, result)
	}
	if result.Approval == nil || result.Approval.ApplyCommand != want {
		t.Fatalf("approval apply command = %+v, want %q", result.Approval, want)
	}
}

func TestStartWorkStatuslessEarlyErrorNextStepDoesNotSuggestAdopt(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    release: release\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	issueJSON := []byte(`{"number":33,"title":"RAG Docling","state":"open","labels":[{"name":"type:task"}]}`)
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/33":                         issueJSON,
		"git branch --show-current":                                   []byte("release\n"),
		"git ls-remote --exit-code --heads origin refs/heads/release": []byte("abc\trefs/heads/release\n"),
	}}

	result, err := StartWorkWithOptions(repo, 33, WorkStartOptions{DryRun: true, Branch: "current", BaseOverride: "release"}, runner)
	if err == nil || !strings.Contains(err.Error(), "cannot use resolved base branch") {
		t.Fatalf("expected invalid current branch error, got %v", err)
	}
	want := "gira work start --repo StatPan/gira --issue 33 --dry-run"
	if result.NextStep != want || strings.Contains(result.NextStep, "gira adopt issues") {
		t.Fatalf("next step = %q, want %q without adopt", result.NextStep, want)
	}
}

func TestFormatWorkStartUsesActionableReadyNextStep(t *testing.T) {
	result := WorkStartResult{
		Repo:       "StatPan/statpan-infra",
		Issue:      33,
		Branch:     "issue-33-rag-docling",
		Status:     "null",
		NextStatus: "In progress",
		NextStep:   "gira adopt issues --repo StatPan/statpan-infra --issue 33 --label status:ready --dry-run",
	}

	out := FormatWorkStart(result)
	if !strings.Contains(out, result.NextStep) {
		t.Fatalf("output missing actionable next step:\n%s", out)
	}
	if strings.Contains(out, "gira work start --repo StatPan/statpan-infra --issue 33 --apply") {
		t.Fatalf("output should not point back to the same blocked start command:\n%s", out)
	}
}
