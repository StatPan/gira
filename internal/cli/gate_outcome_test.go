package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
)

func TestFinishGateOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, mode, decision      string
		blockers                  []string
		merged, disabled, failure bool
	}{
		{name: "blocked", mode: "--dry-run", decision: "blocked", blockers: []string{"checks_pending"}},
		{name: "ready", mode: "--dry-run", decision: "ready"},
		{name: "merged", mode: "--apply", decision: "ready", merged: true},
		{name: "disabled", mode: "--dry-run", disabled: true},
		{name: "failure", mode: "--dry-run", failure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GIRA_OUTCOME_DIR", dir)
			t.Setenv("GIRA_GATE_OUTCOMES", "")
			if tc.disabled {
				t.Setenv("GIRA_GATE_OUTCOMES", "off")
			}
			if tc.failure {
				f := filepath.Join(dir, "file")
				if err := os.WriteFile(f, []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("GIRA_OUTCOME_DIR", f)
			}
			old := newWorkFinishResult
			t.Cleanup(func() { newWorkFinishResult = old })
			newWorkFinishResult = func(repo gira.RepoRef, issue int, dry bool, wait time.Duration, opts gira.WorkFinishOptions) (gira.WorkFinishResult, error) {
				r := gira.WorkFinishResult{Repo: repo.FullName(), Issue: issue, PRNumber: 12, Merged: tc.merged, Blockers: tc.blockers, Readiness: gira.WorkFinishReadinessReport{SchemaVersion: "finish-readiness/v1", Ready: len(tc.blockers) == 0, Blockers: tc.blockers, PullRequest: gira.WorkFinishReadinessPullRequest{HeadSHA: "abc"}}}
				if len(tc.blockers) > 0 {
					return r, errors.New("blocked")
				}
				return r, nil
			}
			var out, stderr bytes.Buffer
			code := runTicketFinish([]string{"--repo", "owner/repo", "--ticket", "7", tc.mode, "--json"}, &out, &stderr)
			wantCode := 0
			if len(tc.blockers) > 0 {
				wantCode = 1
			}
			if code != wantCode || !json.Valid(out.Bytes()) {
				t.Fatalf("code=%d out=%s err=%s", code, out.String(), stderr.String())
			}
			if tc.failure {
				if strings.Count(stderr.String(), "warning:") != 1 {
					t.Fatal(stderr.String())
				}
				t.Setenv("GIRA_OUTCOME_DIR", dir)
				var baseline, baselineErr bytes.Buffer
				baselineCode := runTicketFinish([]string{"--repo", "owner/repo", "--ticket", "7", tc.mode, "--json"}, &baseline, &baselineErr)
				if baselineCode != code || !bytes.Equal(baseline.Bytes(), out.Bytes()) {
					t.Fatalf("failure changed output or code: %d %d", code, baselineCode)
				}
				return
			}
			data, err := os.ReadFile(filepath.Join(dir, "owner_repo.jsonl"))
			if tc.disabled {
				if !os.IsNotExist(err) {
					t.Fatalf("unexpected file: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var r gira.GateOutcome
			if err = json.Unmarshal(bytes.TrimSpace(data), &r); err != nil {
				t.Fatal(err)
			}
			if r.Decision != tc.decision || r.PR != 12 || r.HeadSHA != "abc" || strings.Join(r.Blockers, ",") != strings.Join(tc.blockers, ",") {
				t.Fatalf("record: %+v", r)
			}
		})
	}
}

func TestTransitionGateOutcome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	old := transitionTicket
	t.Cleanup(func() { transitionTicket = old })
	transitionTicket = func(in gira.TicketTransitionInput) (gira.TicketTransitionReport, error) {
		return gira.TicketTransitionReport{Blockers: []string{"missing_transition"}}, errors.New("blocked")
	}
	var out, stderr bytes.Buffer
	if code := runTicketTransition([]string{"--repo", "owner/repo", "--ticket", "7", "--to=done", "--dry-run", "--json"}, &out, &stderr); code != 1 {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "owner_repo.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var record gira.GateOutcome
	if err = json.Unmarshal(bytes.TrimSpace(data), &record); err != nil {
		t.Fatal(err)
	}
	if record.Command != "ticket transition" || record.Decision != "blocked" || len(record.Blockers) != 1 || record.Blockers[0] != "missing_transition" {
		t.Fatalf("record: %+v", record)
	}
}

func TestBlockedApplyHasNoExecution(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	old := newWorkFinishResult
	t.Cleanup(func() { newWorkFinishResult = old })
	newWorkFinishResult = func(repo gira.RepoRef, issue int, dry bool, wait time.Duration, opts gira.WorkFinishOptions) (gira.WorkFinishResult, error) {
		return gira.WorkFinishResult{Repo: repo.FullName(), Issue: issue, Readiness: gira.WorkFinishReadinessReport{SchemaVersion: "finish-readiness/v1", Ready: false, Blockers: []string{"missing_linked_pr"}}, Actions: []gira.WorkFinishAction{{Action: "linked_pr:inspect", Status: "done"}}}, nil
	}
	var out, stderr bytes.Buffer
	if code := runTicketFinish([]string{"--repo", "owner/repo", "--ticket", "7", "--apply", "--json"}, &out, &stderr); code != 0 {
		t.Fatalf("code=%d err=%s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "owner_repo.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var record gira.GateOutcome
	if err = json.Unmarshal(bytes.TrimSpace(data), &record); err != nil {
		t.Fatal(err)
	}
	if record.Decision != "blocked" || record.Execution != "none" {
		t.Fatalf("outcome=%+v", record)
	}
}

func TestBlockedTransitionApplyHasNoExecution(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	old := transitionTicket
	t.Cleanup(func() { transitionTicket = old })
	transitionTicket = func(in gira.TicketTransitionInput) (gira.TicketTransitionReport, error) {
		return gira.TicketTransitionReport{OutcomeEvaluated: true, Blockers: []string{"missing_transition"}}, errors.New("blocked")
	}
	var out, stderr bytes.Buffer
	runTicketTransition([]string{"--repo", "owner/repo", "--ticket", "7", "--to=done", "--apply", "--json"}, &out, &stderr)
	data, err := os.ReadFile(filepath.Join(dir, "owner_repo.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var record gira.GateOutcome
	if err = json.Unmarshal(bytes.TrimSpace(data), &record); err != nil {
		t.Fatal(err)
	}
	if record.Decision != "blocked" || record.Execution != "none" {
		t.Fatalf("outcome=%+v", record)
	}
}
