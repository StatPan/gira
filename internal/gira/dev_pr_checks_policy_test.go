package gira

import (
	"fmt"
	"strings"
	"testing"
)

const (
	policyChecksKey   = "gh api repos/StatPan/gira/commits/abc123/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp"
	policyStatusKey   = "gh api repos/StatPan/gira/commits/abc123/status -X GET -f per_page=100 --paginate --slurp"
	policyProtectKey  = "gh api repos/StatPan/gira/branches/main/protection"
	policyRulesKey    = "gh api repos/StatPan/gira/rules/branches/main -X GET -f per_page=100 --paginate --slurp"
	policyTimelineKey = "gh api repos/StatPan/gira/issues/227/timeline --paginate"
	policyPullKey     = "gh api repos/StatPan/gira/pulls/228"
	policyReviewsKey  = "gh api repos/StatPan/gira/pulls/228/reviews --paginate"
)

func policyStatusRunner(checksJSON string, extraOutputs map[string][][]byte, extraErrs map[string]error) *finishRunner {
	return policyStatusRunnerForBase("main", checksJSON, extraOutputs, extraErrs)
}

func policyStatusRunnerForBase(baseRef string, checksJSON string, extraOutputs map[string][][]byte, extraErrs map[string]error) *finishRunner {
	runner := &finishRunner{outputs: map[string][][]byte{
		policyTimelineKey: {[]byte(`[{"event":"cross-referenced","source":{"issue":{"number":228,"body":"Closes #227","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/228"}}}}]`)},
		policyPullKey:     {[]byte(fmt.Sprintf(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"https://github.com/StatPan/gira/pull/228","draft":false,"mergeable_state":"clean","head":{"ref":"issue-227-policy","sha":"abc123"},"base":{"ref":%q,"sha":"base123"}}`, baseRef))},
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
			rulesOut:       []byte(`[[]]`),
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
			rulesOut:       []byte(`[[]]`),
			wantState:      DevPRChecksPolicyNoRequired,
			wantSource:     "branch_protection+ruleset",
			wantReady:      true,
			wantRulesCalls: true,
		},
		{
			name:           "classic branch protection required checks",
			protectionOut:  []byte(`{"required_status_checks":{"strict":true,"contexts":["ci","lint"],"checks":[{"context":"ci"},{"context":"docs"}]}}`),
			rulesOut:       []byte(`[[]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "branch_protection",
			wantRequired:   []string{"ci", "docs", "lint"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "classic and ruleset required checks are combined",
			protectionOut:  []byte(`{"required_status_checks":{"contexts":["ci"]}}`),
			rulesOut:       []byte(`[[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"lint"}]}}]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "branch_protection+ruleset",
			wantRequired:   []string{"ci", "lint"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "classic requirement survives malformed later entry in same source",
			protectionOut:  []byte(`{"required_status_checks":{"contexts":["ci",""],"checks":[null]}}`),
			rulesOut:       []byte(`[null]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "branch_protection",
			wantRequired:   []string{"ci"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "ruleset requirement on page one survives invalid page two",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`[[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"}]}}],[null]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"ci"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "ruleset requirement on page two survives invalid page one",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`[[null],[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"}]}}]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"ci"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "branch not protected message without HTTP 404 fails closed",
			protectionErr:  fmt.Errorf("gh: Branch not protected (HTTP 503)"),
			rulesOut:       []byte(`[[]]`),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "branch_protection_lookup_failed",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "ruleset required checks",
			protectionOut:  []byte(`{"required_status_checks":null}`),
			rulesOut:       []byte(`[[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"test"},{"context":"build"}]}},{"type":"pull_request"}]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"build", "test"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "classic lookup failure still honors a ruleset requirement",
			protectionErr:  fmt.Errorf("gh: Server Error (HTTP 503)"),
			rulesOut:       []byte(`[[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"}]}}]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"ci"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "ruleset requirement on page two is honored",
			protectionErr:  notProtectedErr,
			rulesOut:       []byte(`[[],[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"}]}}]]`),
			wantState:      DevPRChecksPolicyRequired,
			wantSource:     "ruleset",
			wantRequired:   []string{"ci"},
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "ruleset page two failure fails closed",
			protectionErr:  notProtectedErr,
			rulesErr:       fmt.Errorf("gh: Server Error (HTTP 500) while fetching page 2"),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "rules_lookup_failed",
			wantBlocker:    true,
			wantRulesCalls: true,
		},
		{
			name:           "generic 404 is not treated as unprotected",
			protectionErr:  fmt.Errorf("gh: Not Found (HTTP 404)"),
			rulesOut:       []byte(`[[]]`),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "branch_protection_lookup_failed",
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
			wantRulesCalls: true,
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
			name:           "invalid protection response fails closed",
			protectionOut:  []byte(`not-json`),
			wantState:      DevPRChecksPolicyUnknown,
			wantSource:     "unavailable",
			wantReason:     "invalid_branch_protection_response",
			wantBlocker:    true,
			wantRulesCalls: true,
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
			rulesOut:       []byte(`[[{"type":"required_status_checks","parameters":"bad"}]]`),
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
			rules:       []byte(`[[]]`),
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

func TestRequiredChecksPolicyRejectsMalformedShapes(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	notProtected := fmt.Errorf("gh: Branch not protected (HTTP 404)")
	tests := []struct {
		name         string
		protection   string
		protectionE  error
		rules        string
		rulesE       error
		wantReason   string
		wantSource   string
		wantState    string
		wantRequired []string
	}{
		{name: "protection top-level null", protection: `null`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection missing required_status_checks", protection: `{}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection required_status_checks wrong type", protection: `{"required_status_checks":"none"}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection missing contexts and checks", protection: `{"required_status_checks":{"strict":true}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection contexts null", protection: `{"required_status_checks":{"contexts":null,"checks":[]}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection contexts blank", protection: `{"required_status_checks":{"contexts":[""],"checks":[]}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection checks null", protection: `{"required_status_checks":{"contexts":[],"checks":null}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection checks missing context", protection: `{"required_status_checks":{"contexts":[],"checks":[{"app_id":1}]}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "protection checks blank context", protection: `{"required_status_checks":{"contexts":[],"checks":[{"context":" "}]}}`, rules: `[[]]`, wantReason: "invalid_branch_protection_response"},
		{name: "rules empty outer pages", protectionE: notProtected, rules: `[]`, wantReason: "invalid_rules_response"},
		{name: "rules top-level null", protectionE: notProtected, rules: `null`, wantReason: "invalid_rules_response"},
		{name: "rules page null", protectionE: notProtected, rules: `[null]`, wantReason: "invalid_rules_response"},
		{name: "rules rule null", protectionE: notProtected, rules: `[[null]]`, wantReason: "invalid_rules_response"},
		{name: "rules rule missing type", protectionE: notProtected, rules: `[[{}]]`, wantReason: "invalid_rules_response"},
		{name: "rules rule blank type", protectionE: notProtected, rules: `[[{"type":" "}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule missing parameters", protectionE: notProtected, rules: `[[{"type":"required_status_checks"}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule null parameters", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":null}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule parameters string", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":"bad"}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule missing required_status_checks", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{}}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule null checks array", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{"required_status_checks":null}}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule empty checks array", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{"required_status_checks":[]}}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule null check entry", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{"required_status_checks":[null]}}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule missing context", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{"required_status_checks":[{}]}}]]`, wantReason: "invalid_rules_response"},
		{name: "required rule blank context", protectionE: notProtected, rules: `[[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":""}]}}]]`, wantReason: "invalid_rules_response"},
		{name: "legitimate empty arrays are preserved", protection: `{"required_status_checks":{"contexts":[],"checks":[]}}`, rules: `[[]]`, wantState: DevPRChecksPolicyNoRequired, wantSource: "branch_protection+ruleset"},
		{name: "classic required wins when rules source is malformed", protection: `{"required_status_checks":{"contexts":["ci"],"checks":[{"context":"ci"}]}}`, rules: `bad`, wantState: DevPRChecksPolicyRequired, wantSource: "branch_protection", wantRequired: []string{"ci"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputs := map[string][][]byte{}
			errs := map[string]error{}
			if tt.protection != "" {
				outputs[policyProtectKey] = [][]byte{[]byte(tt.protection)}
			}
			if tt.protectionE != nil {
				errs[policyProtectKey] = tt.protectionE
			}
			if tt.rules != "" {
				outputs[policyRulesKey] = [][]byte{[]byte(tt.rules)}
			}
			if tt.rulesE != nil {
				errs[policyRulesKey] = tt.rulesE
			}
			runner := policyStatusRunner(`{"check_runs":[]}`, outputs, errs)
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			wantState := tt.wantState
			if wantState == "" {
				wantState = DevPRChecksPolicyUnknown
			}
			wantSource := tt.wantSource
			if wantSource == "" {
				wantSource = "unavailable"
			}
			if status.ChecksPolicy == nil || status.ChecksPolicy.State != wantState || status.ChecksPolicy.Source != wantSource || status.ChecksPolicy.Reason != tt.wantReason {
				t.Fatalf("policy = %+v, want state=%s source=%s reason=%s", status.ChecksPolicy, wantState, wantSource, tt.wantReason)
			}
			if strings.Join(status.ChecksPolicy.RequiredChecks, ",") != strings.Join(tt.wantRequired, ",") {
				t.Fatalf("required = %v, want %v", status.ChecksPolicy.RequiredChecks, tt.wantRequired)
			}
		})
	}
}

func TestDevPRStatusRejectsIncompleteRestCheckEvidence(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	invalidChecks := []string{`null`, `{}`, `[{}]`, `[null]`, `{"check_runs":null}`, `{"check_runs":{}}`, `{"check_runs":[null]}`, `[]`, `[{"check_runs":[]},null]`, `{"total_count":1,"check_runs":[]}`, `{"total_count":0,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]}`, `{"total_count":-1,"check_runs":[]}`, `{"total_count":"1","check_runs":[]}`, `{"total_count":null,"check_runs":[]}`, `[{"total_count":2,"check_runs":[]},{"total_count":2,"check_runs":[]}]`, `[{"total_count":1,"check_runs":[{"name":"ci","status":"completed","conclusion":"success"}]},{"total_count":2,"check_runs":[]}]`}
	for _, payload := range invalidChecks {
		t.Run("check-runs "+payload, func(t *testing.T) {
			runner := policyStatusRunner(payload, map[string][][]byte{
				policyRulesKey: {[]byte(`[[]]`)},
			}, map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")})
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if !status.ChecksUnavailable || status.ChecksPolicy != nil || !containsString(status.Blockers, "checks") || status.Ready {
				t.Fatalf("incomplete check-runs payload %q must fail closed: %+v", payload, status)
			}
			for _, key := range []string{policyProtectKey, policyRulesKey} {
				if containsCall(runner.calls, key) {
					t.Fatalf("incomplete check evidence must not query policy %q: %v", key, runner.calls)
				}
			}
		})
	}
	invalidStatuses := []string{`null`, `{}`, `{"statuses":null}`, `{"statuses":{}}`, `{"statuses":[null]}`, `{"statuses":[1]}`, `{"state":"failure","total_count":1,"statuses":[]}`, `{"state":"failure","statuses":[]}`, `{"state":"success","statuses":[]}`, `{"state":"bogus","statuses":[]}`, `{"state":"pending","total_count":1,"statuses":[]}`, `{"total_count":null,"statuses":[]}`, `{"state":null,"statuses":[]}`, `{"state":"failure","total_count":1,"statuses":[{"state":"success","context":"ci"}]}`, `{"state":"success","statuses":[{"state":"failure"}]}`, `{"state":"pending","statuses":[{"state":"success"}]}`, `{"state":"success","statuses":[{"state":"pending"}]}`, `{"state":"failure","statuses":[{"state":"success"}]}`, `{"statuses":[{"state":"bogus"}]}`, `{"statuses":[{"context":"missing-state"}]}`, `{"state":"failure","total_count":2,"statuses":[{"state":"success","context":"ci"}]}`, `[{"state":"success","total_count":2,"statuses":[{"state":"success","context":"ci"}]},{"state":"success","total_count":2,"statuses":[{"state":"failure","context":"docs"}]}]`, `[{"state":"success","total_count":2,"statuses":[{"state":"success","context":"ci"}]},{"state":"failure","total_count":2,"statuses":[{"state":"success","context":"docs"}]}]`, `[{"state":"success","total_count":2,"statuses":[{"state":"success","context":"ci"}]},{"state":"pending","total_count":2,"statuses":[{"state":"success","context":"docs"}]}]`, `[{"state":"failure","total_count":2,"statuses":[{"state":"success","context":"ci"}]},{"state":"failure","total_count":2,"statuses":[{"state":"success","context":"docs"}]}]`}
	for _, payload := range invalidStatuses {
		t.Run("statuses "+payload, func(t *testing.T) {
			runner := policyStatusRunner(`{"check_runs":[]}`, map[string][][]byte{
				policyStatusKey: {[]byte(payload)},
				policyRulesKey:  {[]byte(`[[]]`)},
			}, map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")})
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if !status.ChecksUnavailable || status.ChecksPolicy != nil || !containsString(status.Blockers, "checks") || status.Ready {
				t.Fatalf("incomplete statuses payload %q must fail closed: %+v", payload, status)
			}
			for _, key := range []string{policyProtectKey, policyRulesKey} {
				if containsCall(runner.calls, key) {
					t.Fatalf("incomplete status evidence must not query policy %q: %v", key, runner.calls)
				}
			}
		})
	}
	t.Run("slurped valid empty check-runs page stays available", func(t *testing.T) {
		runner := policyStatusRunner(`[{"check_runs":[]}]`, map[string][][]byte{
			policyRulesKey: {[]byte(`[[]]`)},
		}, map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")})
		status, err := DevPRStatus(repo, 227, runner)
		if err != nil {
			t.Fatalf("DevPRStatus error: %v", err)
		}
		if status.ChecksUnavailable || status.ChecksPolicy == nil || status.ChecksPolicy.State != DevPRChecksPolicyNoRequired || !status.Ready {
			t.Fatalf("valid slurped empty check-runs should allow confirmed no-required policy: %+v", status)
		}
	})
}

func TestDevPRStatusGraphQLRollupPresenceIsRequiredForZeroChecks(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	base := `{"number":220,"title":"x","body":"Closes #219","state":"OPEN","url":"u","reviewDecision":"APPROVED","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-219-finish","baseRefName":"main","headRefOid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",%s}`
	emptyRollup := fmt.Sprintf(base, `"statusCheckRollup":[]`)
	absentRollup := fmt.Sprintf(base, `"reviewDecision":"APPROVED"`)
	for _, tt := range []struct {
		name      string
		prJSON    string
		wantReady bool
	}{
		{name: "explicit empty rollup confirmed no required checks", prJSON: `[` + emptyRollup + `]`, wantReady: true},
		{name: "absent rollup fails closed", prJSON: `[` + absentRollup + `]`, wantReady: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &finishRunner{outputs: map[string][][]byte{
				finishPRListKey: {[]byte(tt.prJSON)},
				policyRulesKey:  {[]byte(`[[]]`)},
			}, errs: map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")}}
			status, err := DevPRStatus(repo, 219, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if status.Ready != tt.wantReady {
				t.Fatalf("ready=%t want %t; status=%+v", status.Ready, tt.wantReady, status)
			}
			if tt.wantReady {
				if status.ChecksUnavailable || status.ChecksPolicy == nil || status.ChecksPolicy.State != DevPRChecksPolicyNoRequired {
					t.Fatalf("empty rollup policy = %+v", status.ChecksPolicy)
				}
			} else {
				if !status.ChecksUnavailable || status.ChecksPolicy != nil || !containsString(status.Blockers, "checks") {
					t.Fatalf("absent rollup must be unavailable: %+v", status)
				}
				if containsCall(runner.calls, policyProtectKey) {
					t.Fatalf("absent rollup must not query policy: %v", runner.calls)
				}
			}
		})
	}
}

func TestRequiredChecksPolicyEscapesBaseRefInAPIpaths(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tt := range []struct {
		baseRef string
		escaped string
	}{
		{baseRef: "release%32", escaped: "release%2532"},
		{baseRef: "release/2.0", escaped: "release%2F2.0"},
	} {
		t.Run(tt.baseRef, func(t *testing.T) {
			protectionKey := "gh api repos/StatPan/gira/branches/" + tt.escaped + "/protection"
			rulesKey := "gh api repos/StatPan/gira/rules/branches/" + tt.escaped + " -X GET -f per_page=100 --paginate --slurp"
			runner := policyStatusRunnerForBase(tt.baseRef, `{"check_runs":[]}`, map[string][][]byte{
				rulesKey: {[]byte(`[[]]`)},
			}, map[string]error{protectionKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")})
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if status.ChecksPolicy == nil || status.ChecksPolicy.State != DevPRChecksPolicyNoRequired || status.ChecksPolicy.BaseRef != tt.baseRef || !status.Ready {
				t.Fatalf("escaped policy = %+v", status.ChecksPolicy)
			}
			if !containsCall(runner.calls, protectionKey) || !containsCall(runner.calls, rulesKey) {
				t.Fatalf("expected escaped lookups %q and %q in %v", protectionKey, rulesKey, runner.calls)
			}
		})
	}
}

func TestDevPRStatusEmptyHeadSHAIsUnavailableChecks(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := policyStatusRunner(`{"check_runs":[]}`, map[string][][]byte{
		policyPullKey: {[]byte(`{"number":228,"title":"x","body":"Closes #227","state":"open","html_url":"https://github.com/StatPan/gira/pull/228","draft":false,"mergeable_state":"clean","head":{"ref":"issue-227-policy","sha":""},"base":{"ref":"main","sha":"base123"}}`)},
	}, nil)
	status, err := DevPRStatus(repo, 227, runner)
	if err != nil {
		t.Fatalf("DevPRStatus error: %v", err)
	}
	if !status.ChecksUnavailable || status.ChecksPolicy != nil || !containsString(status.Blockers, "checks") || status.Ready {
		t.Fatalf("empty head SHA must make checks unavailable: %+v", status)
	}
	for _, key := range []string{policyChecksKey, policyStatusKey, policyProtectKey, policyRulesKey} {
		if containsCall(runner.calls, key) {
			t.Fatalf("empty head SHA must not query %q: %v", key, runner.calls)
		}
	}
}

func TestDevPRStatusConsistentZeroCheckPayloadsRemainAvailable(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tt := range []struct {
		name   string
		checks string
		status string
	}{
		{name: "check-runs total_count zero", checks: `{"total_count":0,"check_runs":[]}`, status: `{"statuses":[]}`},
		{name: "combined status pending zero", checks: `{"check_runs":[]}`, status: `{"state":"pending","total_count":0,"statuses":[]}`},
		{name: "slurped pages total_count zero", checks: `[{"total_count":0,"check_runs":[]},{"total_count":0,"check_runs":[]}]`, status: `{"statuses":[]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := policyStatusRunner(tt.checks, map[string][][]byte{
				policyRulesKey:  {[]byte(`[[]]`)},
				policyStatusKey: {[]byte(tt.status)},
			}, map[string]error{policyProtectKey: fmt.Errorf("gh: Branch not protected (HTTP 404)")})
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if status.ChecksUnavailable || status.ChecksPolicy == nil || status.ChecksPolicy.State != DevPRChecksPolicyNoRequired || !status.Ready {
				t.Fatalf("consistent zero-check payload must allow policy resolution: %+v", status)
			}
		})
	}
}

func TestDevPRStatusPaginatesCombinedStatusPages(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	tests := []struct {
		name          string
		statusPayload string
		wantReady     bool
		wantFailing   int
		wantBlockers  bool
	}{
		{
			name:          "multi-page all green",
			statusPayload: `[{"state":"success","total_count":2,"statuses":[{"context":"ci","state":"success"}]},{"state":"success","total_count":2,"statuses":[{"context":"docs","state":"success"}]}]`,
			wantReady:     true,
		},
		{
			name:          "multi-page later failure with per-page states",
			statusPayload: `[{"state":"success","total_count":2,"statuses":[{"context":"ci","state":"success"}]},{"state":"failure","total_count":2,"statuses":[{"context":"docs","state":"failure"}]}]`,
			wantFailing:   1,
			wantBlockers:  true,
		},
		{
			name:          "multi-page later failure with global failure state",
			statusPayload: `[{"state":"failure","total_count":2,"statuses":[{"context":"ci","state":"success"}]},{"state":"failure","total_count":2,"statuses":[{"context":"docs","state":"failure"}]}]`,
			wantFailing:   1,
			wantBlockers:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := policyStatusRunner(`{"check_runs":[]}`, map[string][][]byte{
				policyStatusKey: {[]byte(tt.statusPayload)},
			}, nil)
			status, err := DevPRStatus(repo, 227, runner)
			if err != nil {
				t.Fatalf("DevPRStatus error: %v", err)
			}
			if status.ChecksUnavailable || len(status.Checks) != 2 {
				t.Fatalf("multi-page combined status should yield both checks: %+v", status)
			}
			if status.Ready != tt.wantReady || containsString(status.Blockers, "checks") != tt.wantBlockers {
				t.Fatalf("ready=%t blockers=%v want ready=%t blockers=%t", status.Ready, status.Blockers, tt.wantReady, tt.wantBlockers)
			}
			failing := 0
			for _, check := range status.Checks {
				if check.State == "failing" {
					failing++
				}
			}
			if failing != tt.wantFailing {
				t.Fatalf("failing checks = %d, want %d: %+v", failing, tt.wantFailing, status.Checks)
			}
			if !containsCall(runner.calls, policyStatusKey) {
				t.Fatalf("combined status must be requested with pagination/slurp: %v", runner.calls)
			}
		})
	}
}
