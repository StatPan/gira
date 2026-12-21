package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
)

func TestTicketFinishAllowNoChecksFlagPassesOption(t *testing.T) {
	restore := newWorkFinishResult
	t.Cleanup(func() { newWorkFinishResult = restore })
	newWorkFinishResult = func(repo gira.RepoRef, issue int, dryRun bool, wait time.Duration, options gira.WorkFinishOptions) (gira.WorkFinishResult, error) {
		if repo.FullName() != "StatPan/gira" || issue != 219 || !dryRun || wait != 0 || !options.AllowNoChecks {
			t.Fatalf("unexpected args repo=%s issue=%d dryRun=%t wait=%s options=%+v", repo.FullName(), issue, dryRun, wait, options)
		}
		return gira.WorkFinishResult{
			Repo:          repo.FullName(),
			Issue:         issue,
			DryRun:        true,
			AllowNoChecks: true,
			Readiness: gira.WorkFinishReadinessReport{
				SchemaVersion: "finish-readiness/v2",
				Ready:         true,
				Blockers:      []string{},
				Checks: gira.WorkFinishReadinessChecks{
					Status: "not_required",
					Policy: &gira.DevPRChecksPolicy{State: gira.DevPRChecksPolicyUnknown, Attested: true},
				},
			},
			NextStep: "gira ticket finish --repo StatPan/gira --ticket 219 --allow-no-checks --apply",
		}, nil
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{"ticket", "finish", "219", "--repo", "StatPan/gira", "--dry-run", "--allow-no-checks", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr.String())
	}
	var report gira.WorkFinishResult
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode ticket finish JSON: %v\n%s", err, stdout.String())
	}
	if !report.AllowNoChecks || report.Readiness.Checks.Policy == nil || !report.Readiness.Checks.Policy.Attested {
		t.Fatalf("allow-no-checks evidence missing from JSON:\n%s", stdout.String())
	}
	if report.Approval == nil || report.Approval.ApplyCommand != "gira ticket finish 219 --repo StatPan/gira --allow-no-checks --apply" || report.Approval.DryRunCommand != "gira ticket finish 219 --repo StatPan/gira --allow-no-checks --dry-run" {
		t.Fatalf("approval must preserve --allow-no-checks: %+v", report.Approval)
	}
	if !strings.Contains(stdout.String(), `"state": "unknown"`) || !strings.Contains(stdout.String(), `"attested": true`) {
		t.Fatalf("checks policy JSON missing attested state:\n%s", stdout.String())
	}
}
