package gira

import (
	"fmt"
	"strings"
	"testing"
)

const (
	policyChecksKey   = "gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp"
	policyStatusKey   = "gh api repos/StatPan/gira/commits/abc123/status"
	policyProtectKey  = "gh api repos/StatPan/gira/branches/main/protection"
	policyRulesKey    = "gh api repos/StatPan/gira/rules/branches/main"
	policyTimelineKey = "gh api repos/StatPan/gira/issues/227/timeline --paginate"
	policyPullKey     = "gh api repos/StatPan/gira/pulls/228"
	policyReviewsKey  = "gh api repos/StatPan/gira/pulls/228/reviews --paginate"
)

func policyStatusRunner(checksJSON string, extraOutputs map[string][][]byte, extraErrs map[string]error) *finishRunner {
	runner := &finishRunner{outputs: map[string][][]byte{
		policyTimelineKey: {[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`)},
		policyPullKey:     {[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"https://github.com/StatPan/gira/pull/228","draft":false,"mergeable_state":"clean","head":{"ref":"issue-227-policy","sha":"abc123"},"base":{"ref":"main","sha":"base123"}}`)},
		policyReviewsKey:  {[]byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`)},
		policyChecksKey:   {[]byte(checksJSON)},
		policyStatusKey:   {[]byte(`{"statuses":[]}`)},
	}, errs: map[string]error{}}
	for key, values := range extraOutputs {
		runner.outputs[key] = append([][]byte(nil), values...)
	}
	for key, err := range extraErrs {
		runner.errs[key] = err
	}
	return runner
}

func TestDevPRStatusRequiredChecksPolicy(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	upgradeErr := fmt.Errorf("gh: Upgrade to GitHub Pro or make this repository public to enable this feature. (HTTP 403)")
	notProtectedErr := fmt.Errorf("gh: Branch not protected (HTTP 404)")

	tests := []struct {
		name           string
		protectionOut  []byte
		protectionErr  error
		rulesOut       []byte
		rulesErr       error
		wantState      string
		wantSource     string
		wantRequired   []string
		wantReason     string
		wantReady      bool
		wantBlocker    bool
		wantRulesCalls bool
	}{
		{
			name:           "unprotected branch and empty rules confirm no required checks",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`[]`),
			wantState:      DevPRChecksPolicyNoRequired,
			wantSource:     "branch_protection+ruleset",
			wantReady:      true,
			wantRulesCalls: true,
		},
		{
			name:           "plan without branch protection confirms no required checks",
			protectionErr:  upgradeErr,
			rulesErr:       upgradeErr,
			wantState:      DevPRChecksPolicyNoRequired,
			wantSource:     "branch_protection+ruleset",
			wantReady:      true,
			wantRulesCalls: true,
		},
		{
			name:           "protected branch without required status checks and empty rules",
			protectionOut:  []byte(`{"required_status_checks":null}`),
			rulesOut:       []byte(`[]`),
			wantState:      DevPRChecksPolicyNoRequired,
			wantSource:     "branch_protection+ruleset",
			wantReady:      true,
			wantRulesCalls: true,
		},
		{
			name:          "classic branch protection required checks",
			protectionOut: []byte(`{"required_status_checks":{"strict":true,"contexts":["ci","lint"],"checks":[{"context":"ci"},{"context":"docs"}]}}`),
			wantState:     DevPRChecksPolicyRequired,
			wantSource:    "branch_protection",
			wantRequired:  []string{"ci", "docs", "lint"},
			wantBlocker:   true,
		},
		{
			name:           "ruleset required checks",
			protectionOut:  []byte(`{"required_status_checks":null}`),
			rulesOut:       []byte(`[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"test"},{"context":"build"}]}},{"type":"pull_request"}]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"build", "test"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "branch protection lookup failure fails closed",
			protectionErr:  fmt.Errorf("gh: Server Error (HTTP 503)"),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "branch_protection_lookup_failed",
			wantBlocker:    true,
			wantRulesCalls: false,
		},
		{
			name:           "rules lookup failure fails closed",
			protectionErr:  notProtectedErr,
			rulesErr:       fmt.Errorf("gh: Server Error (HTTP 500)"),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "rules_lookup_failed",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "rules not found fails closed",
			protectionErr:  notProtectedErr,
			rulesErr:       fmt.Errorf("gh: Not Found (HTTP 404)"),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "rules_lookup_failed",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:          "invalid protection response fails closed",
			protectionOut: []byte(`not-json`),
			wantState:     DevPRChecksPolicyUnknown,
			wantSource:    "unavailable",
			wantReason:    "invalid_branch_protection_response",
			wantBlocker:   true,
		},
		{
			name:           "invalid rules response fails closed",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`{"rules":[]}`),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "invalid_rules_response",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "invalid ruleset parameters fail closed",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`[{"type":"required_status_checks","parameters":"bad"}]`),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "invalid_rules_response",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extras := map[string][]byte{}
			errs := map[string]error{policyProtectKey: tt.protectionErr}
			if tt.protectionOut != nil {
				extras[policyProtectKey] = tt.protectionOut
				delete(errs, policyProtectKey)
			}
			if tt.rulesOut != nil {
				extras[policyRulesKey] = tt.rulesOut
			}
			if tt.rulesErr != nil {
				errs[policyRulesKey] = tt.rulesErr
			}
			outputs := map[string][][]byte{}
			for key, value := range extras {
				outputs[key] = [][]byte{value}
			}
			runner := policyStatusRunner(`{"check_runs":[]}`, outputs, errs)
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if status.ChecksPolicy == nil || status.ChecksPolicy.State != tt.wantState || status.ChecksPolicy.Source != tt.wantSource || status.ChecksPolicy.Reason != tt.wantReason {
				t.Fatalf("checks policy = %+v, want state=%s source=%s reason=%s", status.ChecksPolicy, tt.wantState, tt.wantSource, tt.wantReason)
			}
			if strings.Join(status.ChecksPolicy.RequiredChecks, ",") != strings.Join(tt.wantRequired, ",") {
				t.Fatalf("required checks = %v, want %v", status.ChecksPolicy.RequiredChecks, tt.wantRequired)
			}
			if status.ChecksPolicy.BaseRef != "main" {
				t.Fatalf("policy base ref = %q", status.ChecksPolicy.BaseRef)
			}
			if status.Ready != tt.wantReady {
				t.Fatalf("ready = %t, want %t; blockers=%v", status.Ready, tt.wantReady, status.Blockers)
			}
			if containsString(status.Blockers, "checks") != tt.wantBlocker {
				t.Fatalf("blockers = %v, want checks blocker=%t", status.Blockers, tt.wantBlocker)
			}
			if got := containsCall(runner.calls, policyRulesKey); got != tt.wantRulesCalls {
				t.Fatalf("rules lookup called=%t, want %t; calls=%v", got, tt.wantRulesCalls, runner.calls)
			}
		})
	}
}

func TestDevPRStatusSkipsRequiredChecksPolicyWhenChecksOrEvidenceExist(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	t.Run("reported checks do not query branch policy", func(t *testing.T) {
		runner := policyStatusRunner(`{"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`, nil, nil)
		status, err := DevPRStatus(repo, 227, runner)
		if err != nil {
			t.Fatalf("DevPRStatus error: %v", err)
		}
		if status.ChecksPolicy != nil {
			t.Fatalf("policy should be absent when checks are reported: %+v", status.ChecksPolicy)
		}
		for _, key := range []string{policyProtectKey, policyRulesKey} {
			if containsCall(runner.calls, key) {
				t.Fatalf("unexpected policy call %q: %v", key, runner.calls)
			}
		}
	})
	t.Run("unavailable check evidence fails closed without policy lookup", func(t *testing.T) {
		runner := policyStatusRunner(`{"check_runs":[]}`, nil, map[string]error{policyChecksKey: fmt.Errorf("checks API unavailable")})
		status, err := DevPRStatus(repo, 227, runner)
		if err != nil {
			t.Fatalf("DevPRStatus error: %v", err)
		}
		if !status.ChecksUnavailable || status.ChecksPolicy != nil || !containsString(status.Blockers, "checks") {
			t.Fatalf("unavailable checks must stay blocked without policy evidence: %+v", status)
		}
		for _, key := range []string{policyProtectKey, policyRulesKey} {
			if containsCall(runner.calls, key) {
				t.Fatalf("unexpected policy call %q: %v", key, runner.calls)
			}
		}
	})
	t.Run("missing base ref cannot be verified", func(t *testing.T) {
		runner := &finishRunner{outputs: map[string][][]byte{}, errs: map[string]error{}}
		policy := resolveDevPRRequiredChecksPolicy(repo, "", runner)
		if policy.State != DevPRChecksPolicyUnknown || policy.Reason != "missing_base_ref" || len(runner.calls) != 0 {
			t.Fatalf("missing base ref policy = %+v calls=%v", policy, runner.calls)
		}
	})
}

func TestTicketChecksReportUsesRequiredChecksPolicyMessages(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	tests := []struct {
		name        string
		protection  []byte
		protectionE error
		rules       []byte
		rulesE      error
		wantReady   bool
		wantText    string
		wantNext    string
	}{
		{
			name:        "confirmed no required checks is ready",
			protectionE: fmt.Errorf("gh: Branch not protected (HTTP 404)"),
			rules:       []byte(`[]`),
			wantReady:   true,
			wantText:    "checks: none (no required checks configured)",
			wantNext:    "gira ticket finish --repo StatPan/gira --ticket 227 --dry-run",
		},
		{
			name:       "configured required checks with none reported explains the gap",
			protection: []byte(`{"required_status_checks":{"contexts":["ci"]}}`),
			wantReady:  false,
			wantText:   "checks: none (required checks configured: ci)",
			wantNext:   "required checks are configured but none reported",
		},
		{
			name:        "unverified policy suggests the explicit no-checks flag",
			protectionE: fmt.Errorf("gh: Server Error (HTTP 503)"),
			wantReady:   false,
			wantText:    "checks: none (required-check policy unverified)",
			wantNext:    "--allow-no-checks --dry-run",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputs := map[string][][]byte{}
			errs := map[string]error{policyProtectKey: tt.protectionE}
			if tt.protection != nil {
				outputs[policyProtectKey] = [][]byte{tt.protection}
				delete(errs, policyProtectKey)
			}
			if tt.rules != nil {
				outputs[policyRulesKey] = [][]byte{tt.rules}
			}
			if tt.rulesE != nil {
				errs[policyRulesKey] = tt.rulesE
			}
			runner := policyStatusRunner(`{"check_runs":[]}`, outputs, errs)
			report, err := BuildTicketChecksReport(repo, 227, TicketChecksOptions{}, runner)
			if err != nil {
				t.Fatalf("BuildTicketChecksReport error: %v", err)
			}
			if report.Ready != tt.wantReady {
				t.Fatalf("ready = %t, want %t; blockers=%v", report.Ready, tt.wantReady, report.Blockers)
			}
			text := FormatTicketChecks(report)
			if !strings.Contains(text, tt.wantText) || !strings.Contains(text, tt.wantNext) {
				t.Fatalf("checks text missing %q or %q:\n%s", tt.wantText, tt.wantNext, text)
			}
		})
	}
}

func TestOperationalContractHandlesNotRequiredChecks(t *testing.T) {
	base := WorkStatusResult{
		SchemaVersion: TicketStatusSchemaVersion,
		Repo:          "StatPan/gira",
		Issue:         767,
		State:         "open",
		Status:        "In review",
		PRNumber:      768,
		PullRequest:   &TicketStatusPullRequest{Available: true, Number: 768, State: "open"},
		ChecksStatus:  "not_required",
		ChecksPolicy:  &DevPRChecksPolicy{State: DevPRChecksPolicyNoRequired},
		ReviewStatus:  "approved",
		NextAction:    "merge_when_policy_allows",
		Evidence:      &TicketStatusEvidence{ClosingReference: true, FinishReady: true},
		PRReadiness:   &PRReadinessReport{SchemaVersion: PRReadinessSchemaVersion, PullRequest: 768, Readiness: "ready_for_finish", NextAction: "finish_ticket"},
	}
	if findings := ValidateWorkStatusContract(base); len(findings) > 0 {
		t.Fatalf("not_required with confirmed policy should be valid: %+v", findings)
	}
	attested := base
	attested.ChecksPolicy = &DevPRChecksPolicy{State: DevPRChecksPolicyUnknown, Attested: true}
	if findings := ValidateWorkStatusContract(attested); len(findings) > 0 {
		t.Fatalf("not_required with attested policy should be valid: %+v", findings)
	}
	missingPolicy := base
	missingPolicy.ChecksPolicy = nil
	if findings := ValidateWorkStatusContract(missingPolicy); !hasContractFinding(findings, "not_required_checks_require_policy_evidence") {
		t.Fatalf("missing policy evidence must be rejected: %+v", findings)
	}
	requiredConfigured := base
	requiredConfigured.ChecksPolicy = &DevPRChecksPolicy{State: DevPRChecksPolicyRequired, RequiredChecks: []string{"ci"}}
	if findings := ValidateWorkStatusContract(requiredConfigured); !hasContractFinding(findings, "not_required_checks_require_policy_evidence") {
		t.Fatalf("configured required checks must not be not_required: %+v", findings)
	}
	withChecks := base
	withChecks.Checks = []DevPRCheck{{Name: "ci", State: "passing"}}
	if findings := ValidateWorkStatusContract(withChecks); !hasContractFinding(findings, "not_required_checks_conflict_with_check_evidence") {
		t.Fatalf("not_required with reported checks must be rejected: %+v", findings)
	}
}

func hasContractFinding(findings []OperationalContractFinding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestPRReadinessAcceptsNotRequiredChecks(t *testing.T) {
	report := evaluatePRReadiness(prReadinessInput{
		Repo:             "StatPan/gira",
		Issue:            42,
		PullRequest:      43,
		PRAvailable:      true,
		ClosingReference: true,
		ChecksStatus:     "not_required",
		ReviewPolicy:     &FinishReviewPolicy{Value: FinishReviewPolicyNone},
		ReviewDecision:   "APPROVED",
		FinishReady:      true,
		Acceptance:       &TicketStatusAcceptance{Status: "complete", Total: 1, Complete: 1},
	})
	if report.Readiness != "ready_for_finish" || report.NextAction != "finish_ticket" {
		t.Fatalf("not_required checks should be finish ready: %+v", report)
	}
	for _, finding := range report.Findings {
		if finding.Kind == "checks_unavailable" || finding.Kind == "checks_missing" || finding.Kind == "checks_failing" {
			t.Fatalf("unexpected checks finding: %+v", finding)
		}
	}
}

func TestWorkStatusChecksPolicyShapesNotRequiredStatus(t *testing.T) {
	pr := DevPRStatusResult{
		PRNumber:     220,
		State:        "OPEN",
		Blockers:     []string{},
		ChecksPolicy: &DevPRChecksPolicy{State: DevPRChecksPolicyNoRequired, Source: "branch_protection+ruleset", BaseRef: "main"},
		Ready:        true,
	}
	if got := ticketStatusChecksStatus(pr); got != "not_required" {
		t.Fatalf("checks status = %q, want not_required", got)
	}
	pr.ChecksPolicy = &DevPRChecksPolicy{State: DevPRChecksPolicyUnknown, Attested: true}
	if got := ticketStatusChecksStatus(pr); got != "not_required" {
		t.Fatalf("attested checks status = %q, want not_required", got)
	}
	pr.ChecksPolicy = &DevPRChecksPolicy{State: DevPRChecksPolicyUnknown}
	if got := ticketStatusChecksStatus(pr); got != "unknown" {
		t.Fatalf("unverified policy checks status = %q, want unknown", got)
	}
	pr.ChecksPolicy = &DevPRChecksPolicy{State: DevPRChecksPolicyRequired, RequiredChecks: []string{"ci"}}
	if got := ticketStatusChecksStatus(pr); got != "unknown" {
		t.Fatalf("required-with-none-reported checks status = %q, want unknown", got)
	}
	pr.Checks = []DevPRCheck{{Name: "ci", State: "passing"}}
	pr.ChecksPolicy = nil
	if got := ticketStatusChecksStatus(pr); got != "passed" {
		t.Fatalf("reported passing checks status = %q, want passed", got)
	}

	issue := devStartIssue{Number: 219, Title: "Finish", State: "open", Labels: []string{"status:in-review"}}
	pr = DevPRStatusResult{
		PRNumber:         220,
		State:            "OPEN",
		Blockers:         []string{},
		Binding:          DevPRBinding{Trusted: true, HeadRef: "issue-219-finish", BaseRef: "main", Source: "recorded_work_branch"},
		ChecksPolicy:     &DevPRChecksPolicy{State: DevPRChecksPolicyNoRequired, Source: "branch_protection+ruleset", BaseRef: "main"},
		ClosingReference: true,
		Ready:            true,
	}
	status := workStatusFromIssueAndPR(RepoRef{Owner: "StatPan", Name: "gira"}, 219, issue, pr)
	if status.ChecksStatus != "not_required" || status.ChecksPolicy == nil || status.ChecksPolicy.State != DevPRChecksPolicyNoRequired {
		t.Fatalf("work status checks evidence = status:%q policy:%+v", status.ChecksStatus, status.ChecksPolicy)
	}
	if status.NextAction != "merge_when_policy_allows" || containsString(status.Blockers, "checks") {
		t.Fatalf("work status should be finish-eligible: next=%q blockers=%v", status.NextAction, status.Blockers)
	}

	for _, tt := range []struct {
		name   string
		status WorkStatusResult
		want   string
	}{
		{name: "required checks configured", status: WorkStatusResult{NextAction: "wait_for_checks", ChecksPolicy: &DevPRChecksPolicy{State: DevPRChecksPolicyRequired}}, want: "required checks are configured but none reported; push a commit or fix workflow triggers, then rerun ticket status"},
		{name: "unverified policy", status: WorkStatusResult{NextAction: "wait_for_checks", ChecksPolicy: &DevPRChecksPolicy{State: DevPRChecksPolicyUnknown}}, want: "verify whether the base branch requires checks; if none are required, rerun ticket finish with --allow-no-checks"},
		{name: "reported checks", status: WorkStatusResult{NextAction: "wait_for_checks", Checks: []DevPRCheck{{Name: "ci", State: "failing"}}}, want: "wait for required checks to finish or fix failing checks"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := WorkStatusWaitForChecksNextStep(tt.status); got != tt.want {
				t.Fatalf("next step = %q, want %q", got, tt.want)
			}
		})
	}
}
