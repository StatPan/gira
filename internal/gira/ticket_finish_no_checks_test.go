package gira

import (
	"fmt"
	"strings"
	"testing"
)

func finishZeroChecksPRList(state string, draft bool, reviewDecision string) []byte {
	return []byte(fmt.Sprintf(`[{"number":220,"title":"Zero checks","body":"Closes #219","state":%q,"url":"https://github.com/StatPan/gira/pull/220","reviewDecision":%q,"isDraft":%t,"mergeStateStatus":"CLEAN","headRefName":"issue-219-finish","baseRefName":"main","headRefOid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","statusCheckRollup":[]}]`, state, reviewDecision, draft))
}

func finishZeroChecksRunner(prList []byte, extra map[string][][]byte, errs map[string]error) *finishRunner {
	issue := []byte(`{"number":219,"title":"Finish","state":"open","labels":[{"name":"status:in-review"}]}`)
	runner := &finishRunner{outputs: map[string][][]byte{
		finishPRListKey:                        {prList, prList},
		"gh api repos/StatPan/gira/issues/219": {issue, issue, issue, issue},
	}, errs: map[string]error{}}
	for key, values := range extra {
		runner.outputs[key] = append([][]byte(nil), values...)
	}
	for key, err := range errs {
		runner.errs[key] = err
	}
	return runner
}

func TestFinishWorkZeroChecksConfirmedNoRequiredIsReady(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := finishZeroChecksRunner(finishZeroChecksPRList("OPEN", false, "APPROVED"), map[string][][]byte{
		policyRulesKey: {[]byte(`[[]]`)},
	}, map[string]error{
		policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)"),
	})
	result, err := FinishWork(repo, 219, true, 0, runner)
	if err != nil {
		t.Fatalf("FinishWork error: %v", err)
	}
	if !result.Readiness.Ready || len(result.Readiness.Blockers) != 0 || len(result.Blockers) != 0 {
		t.Fatalf("confirmed no required checks must be finish-ready: result=%+v readiness=%+v", result, result.Readiness)
	}
	if result.Readiness.Checks.Status != "not_required" || result.Readiness.Checks.Total != 0 || result.Readiness.Checks.Missing {
		t.Fatalf("unexpected checks readiness: %+v", result.Readiness.Checks)
	}
	if result.Readiness.Checks.Policy == nil || result.Readiness.Checks.Policy.State != DevPRChecksPolicyNoRequired || result.Readiness.Checks.Policy.Source != "branch_protection+ruleset" {
		t.Fatalf("readiness checks policy = %+v", result.Readiness.Checks.Policy)
	}
	if result.ChecksPolicy == nil || result.ChecksPolicy.State != DevPRChecksPolicyNoRequired {
		t.Fatalf("finish result checks policy = %+v", result.ChecksPolicy)
	}
	if !finishActionStatus(result.Actions, "checks:policy", "observed") {
		t.Fatalf("missing checks policy evidence action: %+v", result.Actions)
	}
	if !finishActionStatus(result.Actions, "pr:merge", "planned") || !strings.Contains(result.Receipt.RenderedBody, "policy=no_required_checks") {
		t.Fatalf("expected planned merge and receipt policy evidence: actions=%+v body=%s", result.Actions, result.Receipt.RenderedBody)
	}
	if result.NextStep != "gira ticket finish --repo StatPan/gira --ticket 219 --apply" {
		t.Fatalf("next step = %q", result.NextStep)
	}
}

func TestFinishWorkZeroChecksUnknownPolicyRequiresAttestation(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	prList := finishZeroChecksPRList("OPEN", false, "APPROVED")
	lookupErr := fmt.Errorf("gh: Server Error (HTTP 503)")

	t.Run("default fails closed", func(t *testing.T) {
		runner := finishZeroChecksRunner(prList, nil, map[string]error{policyProtectKey: lookupErr})
		result, err := FinishWork(repo, 219, true, 0, runner)
		if err != nil {
			t.Fatalf("FinishWork error: %v", err)
		}
		if result.Readiness.Ready || !containsString(result.Readiness.Blockers, "checks") {
			t.Fatalf("unverified zero-check policy must block finish: %+v", result.Readiness)
		}
		if result.Readiness.Checks.Policy == nil || result.Readiness.Checks.Policy.State != DevPRChecksPolicyUnknown || result.Readiness.Checks.Policy.Reason != "branch_protection_lookup_failed" {
			t.Fatalf("policy evidence = %+v", result.Readiness.Checks.Policy)
		}
		if !strings.Contains(result.NextStep, "--allow-no-checks") || !strings.Contains(result.NextStep, "gira ticket finish --repo StatPan/gira --ticket 219 --allow-no-checks --dry-run") {
			t.Fatalf("next step should suggest explicit flag: %q", result.NextStep)
		}
		if finishActionStatus(result.Actions, "pr:merge", "planned") {
			t.Fatalf("unverified zero checks must not plan merge: %+v", result.Actions)
		}
	})

	t.Run("explicit flag attests zero checks", func(t *testing.T) {
		runner := finishZeroChecksRunner(prList, nil, map[string]error{policyProtectKey: lookupErr})
		result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
		if err != nil {
			t.Fatalf("FinishWorkWithOptions error: %v", err)
		}
		if !result.Readiness.Ready || len(result.Readiness.Blockers) != 0 {
			t.Fatalf("attested zero checks should be ready: %+v", result.Readiness)
		}
		policy := result.Readiness.Checks.Policy
		if policy == nil || policy.State != DevPRChecksPolicyUnknown || !policy.Attested {
			t.Fatalf("attested policy = %+v", policy)
		}
		if result.Readiness.Checks.Status != "not_required" || result.Readiness.Checks.Missing {
			t.Fatalf("attested checks readiness = %+v", result.Readiness.Checks)
		}
		if !result.AllowNoChecks || !finishActionStatus(result.Actions, "checks:attest_no_checks", "observed") {
			t.Fatalf("missing attestation evidence: allow=%t actions=%+v", result.AllowNoChecks, result.Actions)
		}
		if !strings.Contains(result.Receipt.RenderedBody, "policy=unknown attested=true") {
			t.Fatalf("receipt missing attestation: %s", result.Receipt.RenderedBody)
		}
		if result.Approval == nil || result.Approval.ApplyCommand != "gira ticket finish 219 --repo StatPan/gira --allow-no-checks --apply" || result.Approval.DryRunCommand != "gira ticket finish 219 --repo StatPan/gira --allow-no-checks --dry-run" {
			t.Fatalf("approval must preserve --allow-no-checks: %+v", result.Approval)
		}
	})
}

func TestFinishWorkAllowNoChecksNeverBypassesOtherCheckBlockers(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}

	t.Run("configured required checks are never bypassed", func(t *testing.T) {
		runner := finishZeroChecksRunner(finishZeroChecksPRList("OPEN", false, "APPROVED"), map[string][][]byte{
			policyProtectKey: {[]byte(`{"required_status_checks":{"contexts":["ci"]}}`)},
		}, nil)
		result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
		if err != nil {
			t.Fatalf("FinishWorkWithOptions error: %v", err)
		}
		if result.Readiness.Ready || !containsString(result.Readiness.Blockers, "checks") {
			t.Fatalf("configured required checks must block: %+v", result.Readiness)
		}
		policy := result.Readiness.Checks.Policy
		if policy == nil || policy.State != DevPRChecksPolicyRequired || policy.Attested || strings.Join(policy.RequiredChecks, ",") != "ci" {
			t.Fatalf("required policy = %+v", policy)
		}
		if !containsString(result.Warnings, "--allow-no-checks ignored: required checks are configured but none reported") {
			t.Fatalf("missing ignored-flag warning: %+v", result.Warnings)
		}
		if !strings.Contains(result.NextStep, "required checks are configured but none reported") {
			t.Fatalf("next step = %q", result.NextStep)
		}
		if finishActionStatus(result.Actions, "pr:merge", "planned") {
			t.Fatalf("configured required checks must not plan merge: %+v", result.Actions)
		}
	})

	t.Run("failing checks are never bypassed", func(t *testing.T) {
		failing := []byte(`[{"number":220,"title":"Zero checks","body":"Closes #219","state":"OPEN","url":"https://github.com/StatPan/gira/pull/220","reviewDecision":"APPROVED","isDraft":false,"mergeStateStatus":"UNSTABLE","headRefName":"issue-219-finish","baseRefName":"main","headRefOid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","statusCheckRollup":[{"conclusion":"FAILURE","status":"COMPLETED"}]}]`)
		runner := finishZeroChecksRunner(failing, nil, nil)
		result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
		if err != nil {
			t.Fatalf("FinishWorkWithOptions error: %v", err)
		}
		if result.Readiness.Ready || !containsString(result.Readiness.Blockers, "checks") {
			t.Fatalf("failing checks must block: %+v", result.Readiness)
		}
		if !containsString(result.Warnings, "--allow-no-checks ignored: PR reports checks; the flag only applies when zero checks are reported") {
			t.Fatalf("missing ignored-flag warning: %+v", result.Warnings)
		}
		if !strings.Contains(result.NextStep, "fix failing checks") {
			t.Fatalf("next step = %q", result.NextStep)
		}
	})

	t.Run("pending checks are never bypassed", func(t *testing.T) {
		pending := []byte(`[{"number":220,"title":"Zero checks","body":"Closes #219","state":"OPEN","url":"https://github.com/StatPan/gira/pull/220","reviewDecision":"APPROVED","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-219-finish","baseRefName":"main","headRefOid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","statusCheckRollup":[{"conclusion":"","status":"IN_PROGRESS"}]}]`)
		runner := finishZeroChecksRunner(pending, nil, nil)
		result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
		if err != nil {
			t.Fatalf("FinishWorkWithOptions error: %v", err)
		}
		if result.Readiness.Ready || !containsString(result.Readiness.Blockers, "checks_pending") {
			t.Fatalf("pending checks must block: %+v", result.Readiness)
		}
		if finishActionStatus(result.Actions, "pr:merge", "planned") {
			t.Fatalf("pending checks must not plan merge: %+v", result.Actions)
		}
	})
}

func TestFinishAllowNoChecksAttestationSkipsUnavailableChecks(t *testing.T) {
	status := DevPRStatusResult{
		PRNumber:          220,
		State:             "OPEN",
		ChecksUnavailable: true,
		Blockers:          []string{"checks"},
		ChecksPolicy:      &DevPRChecksPolicy{State: DevPRChecksPolicyUnknown},
	}
	applyFinishNoChecksAttestation(&status, true)
	if !containsString(status.Blockers, "checks") || status.ChecksPolicy.Attested {
		t.Fatalf("unavailable check evidence must not be attested away: %+v", status)
	}
	if got := finishAllowNoChecksIgnoredWarning(status); got != "--allow-no-checks ignored: PR check state is unavailable" {
		t.Fatalf("ignored warning = %q", got)
	}
}

func TestFinishWorkApplyZeroChecksRecordsPolicyInReceipt(t *testing.T) {
	tests := []struct {
		name       string
		allow      bool
		extra      map[string][][]byte
		errs       map[string]error
		wantPolicy string
		wantSuffix string
	}{
		{
			name:       "confirmed no required checks",
			extra:      map[string][][]byte{policyRulesKey: {[]byte(`[[]]`), []byte(`[[]]`)}},
			errs:       map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")},
			wantPolicy: "no_required_checks",
			wantSuffix: "policy=no_required_checks",
		},
		{
			name:       "explicit attestation for unverified policy",
			allow:      true,
			errs:       map[string]error{policyProtectKey: fmt.Errorf("gh: Server Error (HTTP 503)")},
			wantPolicy: "unknown",
			wantSuffix: "policy=unknown attested=true",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useFinishReviewPolicy(t, FinishReviewPolicyNone)
			repo := RepoRef{Owner: "StatPan", Name: "gira"}
			prList := finishZeroChecksPRList("OPEN", false, "APPROVED")
			issue := []byte(`{"number":219,"title":"Finish","state":"closed","labels":[]}`)
			runner := &finishRunner{outputs: map[string][][]byte{
				finishPRListKey: {prList, prList},
				"gh pr merge 220 --repo StatPan/gira --squash --delete-branch --match-head-commit " + finishExpectedHeadSHA: {nil},
				"gh api repos/StatPan/gira/pulls/220":  {finishMergedPR(finishExpectedHeadSHA)},
				"gh api repos/StatPan/gira/issues/219": {issue, issue, issue, issue, issue, issue},
			}, errs: map[string]error{}}
			for key, values := range tt.extra {
				runner.outputs[key] = append([][]byte(nil), values...)
			}
			for key, err := range tt.errs {
				runner.errs[key] = err
			}
			result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{ExpectedHeadSHA: finishExpectedHeadSHA, AllowNoChecks: tt.allow}, runner)
			if err != nil {
				t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
			}
			if !result.Merged || result.MergeRequestStatus != "accepted_native_verified" || len(result.Blockers) != 0 || !result.Readiness.Ready {
				t.Fatalf("unexpected apply result: merged=%t status=%s blockers=%v readiness=%+v", result.Merged, result.MergeRequestStatus, result.Blockers, result.Readiness)
			}
			if result.ChecksPolicy == nil || result.ChecksPolicy.State != tt.wantPolicy || result.Receipt.ChecksSummary.Policy == nil || result.Receipt.ChecksSummary.Policy.State != tt.wantPolicy {
				t.Fatalf("checks policy missing from apply result/receipt: result=%+v receipt=%+v", result.ChecksPolicy, result.Receipt.ChecksSummary.Policy)
			}
			if !strings.Contains(result.Receipt.RenderedBody, "- Checks: not_required total=0 passing=0 pending=0 failing=0 "+tt.wantSuffix) {
				t.Fatalf("receipt checks line missing policy evidence:\n%s", result.Receipt.RenderedBody)
			}
			posted := false
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "gh issue comment 219 --repo StatPan/gira --body ") && strings.Contains(call, tt.wantSuffix) {
					posted = true
				}
			}
			if !posted {
				t.Fatalf("receipt comment with policy evidence was not posted: %v", runner.calls)
			}
		})
	}
}

func TestFinishAllowNoChecksIgnoredOnReportedChecksIsNotRetained(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	passing := finishHeadPRListOnBase(finishExpectedHeadSHA, "OPEN", false, "COMPLETED", "main")
	runner := finishZeroChecksRunner(passing, nil, nil)
	result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v", err)
	}
	if !result.Readiness.Ready || len(result.Blockers) != 0 {
		t.Fatalf("passing checks must be finish-ready: %+v", result.Readiness)
	}
	if result.AllowNoChecks {
		t.Fatalf("ignored --allow-no-checks must not be retained as effective attestation: %+v", result)
	}
	if !containsString(result.Warnings, "--allow-no-checks ignored: PR reports checks; the flag only applies when zero checks are reported") {
		t.Fatalf("missing ignored-flag warning: %+v", result.Warnings)
	}
	if result.Approval == nil || strings.Contains(result.Approval.ApplyCommand, "--allow-no-checks") || strings.Contains(result.Approval.DryRunCommand, "--allow-no-checks") {
		t.Fatalf("approval must omit ignored flag: %+v", result.Approval)
	}
	if strings.Contains(result.NextStep, "--allow-no-checks") || strings.Contains(result.Readiness.NextStep, "--allow-no-checks") || strings.Contains(result.Receipt.FinalState.NextStep, "--allow-no-checks") {
		t.Fatalf("next steps must omit ignored flag: top=%q readiness=%q receipt=%q", result.NextStep, result.Readiness.NextStep, result.Receipt.FinalState.NextStep)
	}
	if finishActionStatus(result.Actions, "checks:attest_no_checks", "observed") {
		t.Fatalf("ignored flag must not record attestation evidence: %+v", result.Actions)
	}
}

func TestFinishRequestedAllowNoChecksDoesNotActivateWhenEvidenceChangesToUnknown(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	passing := finishHeadPRListOnBase(finishExpectedHeadSHA, "OPEN", false, "COMPLETED", "main")
	unknownZero := finishZeroChecksPRList("OPEN", false, "APPROVED")
	runner := finishZeroChecksRunner(passing, map[string][][]byte{
		policyRulesKey: {[]byte(`[[]]`)},
	}, map[string]error{
		policyProtectKey: fmt.Errorf("gh: Server Error (HTTP 503)"),
	})
	runner.outputs[finishPRListKey] = [][]byte{passing, unknownZero}
	result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{ExpectedHeadSHA: finishExpectedHeadSHA, AllowNoChecks: true}, runner)
	if err == nil || !strings.Contains(err.Error(), "checks") {
		t.Fatalf("expected pre-merge refresh to block on fresh unknown zero checks, got %v; result=%+v calls=%v", err, result, runner.calls)
	}
	if containsCall(runner.calls, "gh pr merge 220 --repo StatPan/gira --squash --delete-branch --match-head-commit "+finishExpectedHeadSHA) {
		t.Fatalf("fresh unknown zero checks must not merge: %v", runner.calls)
	}
	if result.AllowNoChecks {
		t.Fatalf("requested flag must not become effective after initial intake rejected it: %+v", result)
	}
	if !containsString(result.Warnings, "--allow-no-checks ignored: PR reports checks; the flag only applies when zero checks are reported") {
		t.Fatalf("expected intake ignored warning: %+v", result.Warnings)
	}
}

func TestFinishAttestedZeroChecksDryRunNextStepsCarryAllowNoChecks(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := finishZeroChecksRunner(finishZeroChecksPRList("OPEN", false, "APPROVED"), map[string][][]byte{
		policyRulesKey: {[]byte(`[[]]`)},
	}, map[string]error{policyProtectKey: fmt.Errorf("gh: Server Error (HTTP 503)")})
	result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v", err)
	}
	if !result.Readiness.Ready || !result.AllowNoChecks {
		t.Fatalf("attested zero checks must be ready: %+v", result.Readiness)
	}
	wantNext := "gira ticket finish --repo StatPan/gira --ticket 219 --allow-no-checks --apply"
	if result.NextStep != wantNext || result.Readiness.NextStep != wantNext || result.Receipt.FinalState.NextStep != wantNext {
		t.Fatalf("next steps = top=%q readiness=%q receipt=%q, want %q", result.NextStep, result.Readiness.NextStep, result.Receipt.FinalState.NextStep, wantNext)
	}
	if result.Approval == nil || result.Approval.ApplyCommand != "gira ticket finish 219 --repo StatPan/gira --allow-no-checks --apply" {
		t.Fatalf("approval = %+v", result.Approval)
	}
}

func TestFinishDraftReadyRefreshClearsIneffectiveAttestationFlag(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	draftZero := finishZeroChecksPRList("OPEN", true, "APPROVED")
	passingReady := finishHeadPRListOnBase(finishExpectedHeadSHA, "OPEN", false, "COMPLETED", "main")
	runner := finishZeroChecksRunner(draftZero, map[string][][]byte{
		policyRulesKey:                        {[]byte(`[[]]`)},
		"gh pr ready 220 --repo StatPan/gira": {nil},
	}, map[string]error{policyProtectKey: fmt.Errorf("gh: Server Error (HTTP 503)")})
	runner.outputs[finishPRListKey] = [][]byte{draftZero, passingReady}
	result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
	}
	if result.AllowNoChecks {
		t.Fatalf("ready transition refresh with reported checks must clear effective attestation: %+v", result)
	}
	if result.ChecksPolicy != nil {
		t.Fatalf("refreshed reported checks must clear policy evidence: %+v", result.ChecksPolicy)
	}
	if strings.Contains(result.NextStep, "--allow-no-checks") || strings.Contains(result.Readiness.NextStep, "--allow-no-checks") {
		t.Fatalf("ready-transition next step must omit ineffective flag: top=%q readiness=%q", result.NextStep, result.Readiness.NextStep)
	}
	if result.Readiness.Checks.Status != "passed" || result.Readiness.Checks.Total != 1 {
		t.Fatalf("readiness must reflect refreshed checks: %+v", result.Readiness.Checks)
	}
}

type draftReadyPolicySequenceRunner struct {
	*finishRunner
	protectionCalls int
}

func (r *draftReadyPolicySequenceRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "gh api repos/StatPan/gira/branches/main/protection" {
		r.protectionCalls++
		if r.protectionCalls == 1 {
			return nil, fmt.Errorf("gh: Server Error (HTTP 503)")
		}
		return []byte(`{"required_status_checks":{"contexts":["ci"]}}`), nil
	}
	return r.finishRunner.Run(name, args...)
}

func TestFinishDraftReadyRefreshDiscoversRequiredChecksClearsAttestation(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	draftZero := finishZeroChecksPRList("OPEN", true, "APPROVED")
	readyZero := finishZeroChecksPRList("OPEN", false, "APPROVED")
	baseRunner := finishZeroChecksRunner(draftZero, map[string][][]byte{
		policyRulesKey:                        {[]byte(`[[]]`), []byte(`[[]]`)},
		"gh pr ready 220 --repo StatPan/gira": {nil},
	}, nil)
	baseRunner.outputs[finishPRListKey] = [][]byte{draftZero, readyZero}
	runner := &draftReadyPolicySequenceRunner{finishRunner: baseRunner}
	result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{AllowNoChecks: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
	}
	if result.AllowNoChecks || result.ChecksPolicy == nil || result.ChecksPolicy.State != DevPRChecksPolicyRequired || strings.Join(result.ChecksPolicy.RequiredChecks, ",") != "ci" {
		t.Fatalf("ready transition discovery must clear attestation and record required policy: allow=%t policy=%+v", result.AllowNoChecks, result.ChecksPolicy)
	}
	if !containsString(result.Blockers, "checks") && !containsString(result.Readiness.Blockers, "checks") {
		t.Fatalf("discovered required checks must block: blockers=%v readiness=%+v", result.Blockers, result.Readiness)
	}
	if strings.Contains(result.NextStep, "--allow-no-checks") || strings.Contains(result.Readiness.NextStep, "--allow-no-checks") {
		t.Fatalf("ready-transition next step must omit ineffective flag: top=%q readiness=%q", result.NextStep, result.Readiness.NextStep)
	}
}

func TestFinishPreMergeRefreshReportedChecksClearIntakeAttestation(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyNone)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	initialZero := finishZeroChecksPRList("OPEN", false, "APPROVED")
	freshPassing := finishHeadPRListOnBase(finishExpectedHeadSHA, "OPEN", false, "COMPLETED", "main")
	issue := []byte(`{"number":219,"title":"Finish","state":"closed","labels":[]}`)
	runner := &finishRunner{outputs: map[string][][]byte{
		finishPRListKey: {initialZero, freshPassing},
		policyRulesKey:  {[]byte(`[[]]`)},
		"gh pr merge 220 --repo StatPan/gira --squash --delete-branch --match-head-commit " + finishExpectedHeadSHA: {nil},
		"gh api repos/StatPan/gira/pulls/220":  {finishMergedPR(finishExpectedHeadSHA)},
		"gh api repos/StatPan/gira/issues/219": {issue, issue, issue, issue, issue, issue},
	}, errs: map[string]error{
		policyProtectKey: fmt.Errorf("gh: Server Error (HTTP 503)"),
	}}
	result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{ExpectedHeadSHA: finishExpectedHeadSHA, AllowNoChecks: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
	}
	if !result.Merged || result.AllowNoChecks || result.ChecksPolicy != nil {
		t.Fatalf("pre-merge refresh passing checks must clear attestation: merged=%t allow=%t policy=%+v", result.Merged, result.AllowNoChecks, result.ChecksPolicy)
	}
	if result.Readiness.Checks.Status != "passed" || result.Readiness.Checks.Total != 1 || result.Readiness.Checks.Policy != nil {
		t.Fatalf("readiness checks must reflect fresh evidence: %+v", result.Readiness.Checks)
	}
	if strings.Contains(result.Receipt.RenderedBody, "attested=true") || !strings.Contains(result.Receipt.RenderedBody, "- Checks: passed total=1 passing=1 pending=0 failing=0\n") {
		t.Fatalf("receipt must reflect fresh passing checks:\n%s", result.Receipt.RenderedBody)
	}
}
