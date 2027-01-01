package gira

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	BlockerMissingApproval   = "missing_approval"
	BlockerFailingChecks     = "failing_checks"
	BlockerChecksPending     = "checks_pending"
	BlockerUnresolvedBlocker = "unresolved_blockers"
	BlockerPolicyViolation   = "policy_violation"

	ReviewFindingClassProvider = "provider_observation"
	ReviewFindingClassPolicy   = "managed_policy"
)

type ReviewPR struct {
	Number             int      `json:"number"`
	Title              string   `json:"title"`
	Body               string   `json:"body"`
	URL                string   `json:"url"`
	HeadSHA            string   `json:"head_sha,omitempty"`
	IsDraft            bool     `json:"is_draft"`
	ReviewDecision     string   `json:"review_decision"`
	CheckStatus        string   `json:"check_status"`
	Labels             []string `json:"labels"`
	RequestedReviewers []string `json:"requested_reviewers"`
	Assignees          []string `json:"assignees"`
	UpdatedAt          string   `json:"updated_at"`
}

type ReviewIssue struct {
	Number int      `json:"number"`
	Labels []string `json:"labels"`
}

type ReviewGateClient interface {
	Repo() RepoRef
	ListOpenPRs() ([]ReviewPR, error)
	ListOpenIssues() ([]ReviewIssue, error)
	MergePR(number int) error
}

// ReviewGateFinding separates facts supplied by GitHub from checks that only
// exist because a repository explicitly opted into managed delivery policy.
// The fields are additive so existing blockers consumers remain compatible.
type ReviewGateFinding struct {
	FindingClass string `json:"finding_class"`
	Code         string `json:"code"`
	Enforced     bool   `json:"enforced"`
	Message      string `json:"message"`
	Target       string `json:"target,omitempty"`
}

type GHReviewGateClient struct {
	repo   RepoRef
	runner CommandRunner
}

func (c GHReviewGateClient) ResolveOperationPolicy() (ResolvedOperationPolicy, error) {
	return ResolveRepoOperationPolicy(c.repo, c.runner)
}

func NewGHReviewGateClient(repo RepoRef, runner CommandRunner) GHReviewGateClient {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	return GHReviewGateClient{repo: repo, runner: runner}
}

func (c GHReviewGateClient) Repo() RepoRef { return c.repo }

type checkRollupRow struct {
	State      string `json:"state"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func checkStatusFromRollup(rows []checkRollupRow) string {
	if len(rows) == 0 {
		return "none"
	}
	allPass := true
	anyFail := false
	for _, s := range rows {
		value := strings.ToUpper(strings.TrimSpace(s.State))
		if value == "" {
			value = strings.ToUpper(strings.TrimSpace(s.Conclusion))
		}
		switch value {
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			anyFail = true
		}
		if value != "SUCCESS" && value != "NEUTRAL" && value != "SKIPPED" {
			allPass = false
		}
	}
	if anyFail {
		return "failing"
	}
	if allPass {
		return "passing"
	}
	return "pending"
}

func (c GHReviewGateClient) ListOpenPRs() ([]ReviewPR, error) {
	out, err := c.runner.Run("gh", "pr", "list", "--repo", c.repo.FullName(), "--state", "open", "--limit", "200", "--json", "number,title,body,url,headRefOid,isDraft,reviewDecision,statusCheckRollup,labels,reviewRequests,assignees,updatedAt")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number         int              `json:"number"`
		Title          string           `json:"title"`
		Body           string           `json:"body"`
		URL            string           `json:"url"`
		HeadRefOid     string           `json:"headRefOid"`
		IsDraft        bool             `json:"isDraft"`
		ReviewDecision string           `json:"reviewDecision"`
		StatusRollup   []checkRollupRow `json:"statusCheckRollup"`
		Labels         []struct {
			Name string `json:"name"`
		} `json:"labels"`
		ReviewRequests []struct {
			RequestedReviewer struct {
				Login string `json:"login"`
			} `json:"requestedReviewer"`
		} `json:"reviewRequests"`
		Assignees []struct {
			Login string `json:"login"`
		} `json:"assignees"`
		UpdatedAt string `json:"updatedAt"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("parse pr list: %w", err)
	}
	prs := make([]ReviewPR, 0, len(rows))
	for _, row := range rows {
		labels := make([]string, 0, len(row.Labels))
		for _, l := range row.Labels {
			labels = append(labels, l.Name)
		}
		sort.Strings(labels)
		reviewers := make([]string, 0, len(row.ReviewRequests))
		for _, rr := range row.ReviewRequests {
			if rr.RequestedReviewer.Login != "" {
				reviewers = append(reviewers, rr.RequestedReviewer.Login)
			}
		}
		sort.Strings(reviewers)
		assignees := make([]string, 0, len(row.Assignees))
		for _, a := range row.Assignees {
			assignees = append(assignees, a.Login)
		}
		sort.Strings(assignees)
		check := checkStatusFromRollup(row.StatusRollup)
		prs = append(prs, ReviewPR{Number: row.Number, Title: row.Title, Body: row.Body, URL: row.URL, HeadSHA: strings.TrimSpace(row.HeadRefOid), IsDraft: row.IsDraft, ReviewDecision: strings.ToUpper(row.ReviewDecision), CheckStatus: check, Labels: labels, RequestedReviewers: reviewers, Assignees: assignees, UpdatedAt: row.UpdatedAt})
	}
	sort.Slice(prs, func(i, j int) bool { return prs[i].Number < prs[j].Number })
	return prs, nil
}

func (c GHReviewGateClient) ListOpenIssues() ([]ReviewIssue, error) {
	out, err := c.runner.Run("gh", "issue", "list", "--repo", c.repo.FullName(), "--state", "open", "--limit", "200", "--json", "number,labels")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number int `json:"number"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("parse issue list: %w", err)
	}
	issues := make([]ReviewIssue, 0, len(rows))
	for _, row := range rows {
		labels := make([]string, 0, len(row.Labels))
		for _, l := range row.Labels {
			labels = append(labels, l.Name)
		}
		issues = append(issues, ReviewIssue{Number: row.Number, Labels: labels})
	}
	return issues, nil
}

func (c GHReviewGateClient) MergePR(number int) error {
	_, err := c.runner.Run("gh", "pr", "merge", fmt.Sprintf("%d", number), "--repo", c.repo.FullName(), "--squash", "--delete-branch")
	return err
}

// MergePRAtHead merges the PR immediately through the REST merge endpoint,
// pinned to the evaluated head SHA. Unlike `gh pr merge`, this endpoint never
// enables auto-merge or enqueues a PR in a native merge queue: on a branch
// that requires a merge queue it fails instead of deferring the merge to a
// later time when Gira could not recheck finish_review_policy.
func (c GHReviewGateClient) MergePRAtHead(number int, headSHA, headRefName string) error {
	headSHA = strings.TrimSpace(headSHA)
	if !isFullCommitSHA(headSHA) {
		return fmt.Errorf("refuse merge: a full PR head SHA is required")
	}
	out, err := c.runner.Run("gh", "api", "-X", "PUT", fmt.Sprintf("repos/%s/pulls/%d/merge", c.repo.FullName(), number), "-f", "merge_method=squash", "-f", "sha="+headSHA)
	if err != nil {
		return fmt.Errorf("immediate REST merge PR #%d pinned to %s: %w", number, headSHA, err)
	}
	var result struct {
		SHA    string `json:"sha"`
		Merged bool   `json:"merged"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return fmt.Errorf("parse REST merge result for PR #%d: %w", number, err)
	}
	if !result.Merged {
		return fmt.Errorf("merge of PR #%d was not completed immediately; finish_review_policy cannot be rechecked for a deferred merge", number)
	}
	if headRefName = trimASCIIWhitespace(headRefName); headRefName != "" {
		// Branch cleanup is best effort after the already-completed merge.
		_, _ = c.runner.Run("gh", "api", "-X", "DELETE", fmt.Sprintf("repos/%s/git/refs/heads/%s", c.repo.FullName(), headRefName))
	}
	return nil
}

type ReviewQueueItem struct {
	PR           ReviewPR            `json:"pr"`
	RouteTo      string              `json:"route_to"`
	StaleReview  bool                `json:"stale_review"`
	Blockers     []string            `json:"blockers"`
	Findings     []ReviewGateFinding `json:"findings,omitempty"`
	QueueRank    int                 `json:"queue_rank"`
	RequeueToken string              `json:"requeue_token"`
	UpdatedTime  time.Time           `json:"-"`
}

type ReviewQueueReport struct {
	Repo      string                  `json:"repo"`
	Generated string                  `json:"generated_at"`
	Policy    ResolvedOperationPolicy `json:"policy"`
	Items     []ReviewQueueItem       `json:"items"`
}

type MergeQueueReport struct {
	Repo       string            `json:"repo"`
	Mode       string            `json:"mode"`
	Generated  string            `json:"generated_at"`
	Candidates []ReviewQueueItem `json:"candidates"`
	Blocked    []ReviewQueueItem `json:"blocked,omitempty"`
	Merged     []int             `json:"merged"`
}

type ReleaseReadinessReport struct {
	Repo            string                  `json:"repo"`
	Generated       string                  `json:"generated_at"`
	Policy          ResolvedOperationPolicy `json:"policy"`
	Ready           bool                    `json:"ready"`
	BlockingPRs     []ReviewQueueItem       `json:"blocking_prs"`
	OpenBlockers    []int                   `json:"open_blocker_issues"`
	OpenMustFix     []int                   `json:"open_must_fix_issues"`
	BlockerTaxonomy []string                `json:"blocker_taxonomy"`
	Findings        []ReviewGateFinding     `json:"findings,omitempty"`
}

func BuildReviewQueue(client ReviewGateClient, now time.Time) (ReviewQueueReport, error) {
	policy, err := resolveReviewGatePolicy(client)
	if err != nil {
		return ReviewQueueReport{}, err
	}
	return buildReviewQueueWithPolicy(client, now, policy)
}

func buildReviewQueueWithPolicy(client ReviewGateClient, now time.Time, policy ResolvedOperationPolicy) (ReviewQueueReport, error) {
	prs, err := client.ListOpenPRs()
	if err != nil {
		return ReviewQueueReport{}, err
	}
	items := make([]ReviewQueueItem, 0, len(prs))
	for _, pr := range prs {
		updated, _ := time.Parse(time.RFC3339, pr.UpdatedAt)
		blockers, findings := classifyPRBlockersWithPolicy(pr, policy)
		route := "unassigned"
		if len(pr.RequestedReviewers) > 0 {
			route = pr.RequestedReviewers[0]
		} else if len(pr.Assignees) > 0 {
			route = pr.Assignees[0]
		}
		stale := false
		if !updated.IsZero() && updated.Before(now.Add(-72*time.Hour)) && contains(blockers, BlockerMissingApproval) {
			stale = true
		}
		items = append(items, ReviewQueueItem{PR: pr, RouteTo: route, StaleReview: stale, Blockers: blockers, Findings: findings, UpdatedTime: updated, RequeueToken: fmt.Sprintf("pr-%d:%s", pr.Number, updated.UTC().Format(time.RFC3339))})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StaleReview != items[j].StaleReview {
			return items[i].StaleReview
		}
		if !items[i].UpdatedTime.Equal(items[j].UpdatedTime) {
			if items[i].UpdatedTime.IsZero() {
				return false
			}
			if items[j].UpdatedTime.IsZero() {
				return true
			}
			return items[i].UpdatedTime.Before(items[j].UpdatedTime)
		}
		return items[i].PR.Number < items[j].PR.Number
	})
	for i := range items {
		items[i].QueueRank = i + 1
	}
	return ReviewQueueReport{Repo: client.Repo().FullName(), Generated: now.UTC().Format(time.RFC3339), Policy: policy, Items: items}, nil
}

func appendFinishBlocker(item *ReviewQueueItem, blocker, remediation string, cause error) {
	findingClass := ReviewFindingClassPolicy
	message := remediation
	if cause != nil {
		blocker = "finish_review_unavailable"
		message = cause.Error()
		findingClass = ReviewFindingClassProvider
	}
	if blocker == "" {
		return
	}
	if message == "" {
		message = "finish review policy blocks this merge: " + blocker
	}
	item.Blockers = appendUniqueStrings(item.Blockers, blocker)
	item.Findings = append(item.Findings, ReviewGateFinding{
		FindingClass: findingClass,
		Code:         blocker,
		Enforced:     true,
		Message:      message,
		Target:       fmt.Sprintf("pr#%d", item.PR.Number),
	})
}

func BuildMergeQueue(client ReviewGateClient, now time.Time, apply bool) (MergeQueueReport, error) {
	queue, err := BuildReviewQueue(client, now)
	if err != nil {
		return MergeQueueReport{}, err
	}
	finishClient, hasFinishPolicy := client.(FinishPolicyClient)
	pinnedClient, canPinHead := client.(HeadPinnedMergeClient)
	candidates := make([]ReviewQueueItem, 0)
	blocked := make([]ReviewQueueItem, 0)
	merged := make([]int, 0)
	for _, item := range queue.Items {
		decision := FinishPolicyDecision{}
		if hasFinishPolicy {
			// Evaluate each PR against the live base immediately before it can
			// be dispatched, so an earlier merge in this run cannot activate a
			// stricter policy after this PR was already judged.
			evaluated, finishErr := finishClient.EvaluateFinishReviewPolicy(item.PR.Number)
			if finishErr != nil {
				appendFinishBlocker(&item, "", "", finishErr)
				blocked = append(blocked, item)
				continue
			}
			decision = evaluated
			if decision.State != nil {
				liveState := strings.ToUpper(strings.TrimSpace(*decision.State))
				if liveState != "OPEN" {
					if liveState == "" {
						appendFinishBlocker(&item, "merge_queue_pr_state_unavailable", "live PR state is unavailable; rerun gira merge queue.", nil)
					} else {
						appendFinishBlocker(&item, "merge_queue_pr_not_open", "PR is no longer open according to the live provider view; rerun gira merge queue.", nil)
					}
					blocked = append(blocked, item)
					continue
				}
			}
			freshHeadMatches := mergeQueueFreshHeadMatches(decision.HeadSHA, item.PR.HeadSHA)
			if freshHeadMatches {
				// Re-apply native draft and approval state from the live PR view
				// so stale listing data cannot clear a blocker after approval
				// withdrawal or draft conversion.
				applyFreshMergeQueueNativeState(&item, decision, queue.Policy)
			}
			if isRecordedReviewPolicy(decision.PolicyValue) {
				// Recorded modes can accept a GO receipt submitted as a
				// COMMENTED review, so the finish policy owns review evidence
				// instead of the review gate's native-approval blocker.
				suppressReviewGateApprovalBlocker(&item)
			}
			refreshMergeQueueStaleReview(&item, now)
			if decision.Blocker != "" {
				if freshHeadMatches {
					applyFreshMergeQueueCheckStatus(&item, decision.CheckStatus)
				}
				appendFinishBlocker(&item, decision.Blocker, decision.Remediation, nil)
				refreshMergeQueueStaleReview(&item, now)
				blocked = append(blocked, item)
				continue
			}
			if canPinHead {
				if !isFullCommitSHA(decision.HeadSHA) {
					appendFinishBlocker(&item, "", "", fmt.Errorf("evaluated PR head SHA is unavailable"))
					blocked = append(blocked, item)
					continue
				}
				if !freshHeadMatches || !isFullCommitSHA(item.PR.HeadSHA) {
					appendFinishBlocker(&item, "merge_queue_head_changed", "PR head changed after the queue listing; rerun gira merge queue so CI and policy are evaluated for the current head.", nil)
					blocked = append(blocked, item)
					continue
				}
			} else if !freshHeadMatches {
				appendFinishBlocker(&item, "merge_queue_head_changed", "PR head changed after the queue listing; rerun gira merge queue so CI and policy are evaluated for the current head.", nil)
				blocked = append(blocked, item)
				continue
			}
			applyFreshMergeQueueCheckStatus(&item, decision.CheckStatus)
		}
		if len(item.Blockers) > 0 {
			blocked = append(blocked, item)
			continue
		}
		candidates = append(candidates, item)
		if apply {
			var mergeErr error
			switch {
			case hasFinishPolicy && canPinHead:
				mergeErr = pinnedClient.MergePRAtHead(item.PR.Number, decision.HeadSHA, decision.HeadRefName)
			case hasFinishPolicy:
				mergeErr = fmt.Errorf("refuse merge queue apply for PR #%d: client cannot pin the merge to the evaluated PR head", item.PR.Number)
			default:
				mergeErr = client.MergePR(item.PR.Number)
			}
			if mergeErr != nil {
				mode := "dry-run"
				if apply {
					mode = "apply"
				}
				report := MergeQueueReport{Repo: client.Repo().FullName(), Mode: mode, Generated: now.UTC().Format(time.RFC3339), Candidates: candidates, Blocked: blocked, Merged: merged}
				return report, mergeErr
			}
			merged = append(merged, item.PR.Number)
		}
	}
	mode := "dry-run"
	if apply {
		mode = "apply"
	}
	return MergeQueueReport{Repo: client.Repo().FullName(), Mode: mode, Generated: now.UTC().Format(time.RFC3339), Candidates: candidates, Blocked: blocked, Merged: merged}, nil
}

func BuildReleaseReadiness(client ReviewGateClient, now time.Time) (ReleaseReadinessReport, error) {
	policy, err := resolveReviewGatePolicy(client)
	if err != nil {
		return ReleaseReadinessReport{}, err
	}
	queue, err := buildReviewQueueWithPolicy(client, now, policy)
	if err != nil {
		return ReleaseReadinessReport{}, err
	}
	issues, err := client.ListOpenIssues()
	if err != nil {
		return ReleaseReadinessReport{}, err
	}
	blockers := make([]int, 0)
	mustFix := make([]int, 0)
	for _, issue := range issues {
		for _, label := range issue.Labels {
			lower := strings.ToLower(label)
			if strings.Contains(lower, "blocker") {
				blockers = append(blockers, issue.Number)
				break
			}
		}
		for _, label := range issue.Labels {
			lower := strings.ToLower(label)
			if strings.Contains(lower, "must-fix") || strings.Contains(lower, "must_fix") {
				mustFix = append(mustFix, issue.Number)
				break
			}
		}
	}
	sort.Ints(blockers)
	sort.Ints(mustFix)
	blockingPRs := make([]ReviewQueueItem, 0)
	findings := make([]ReviewGateFinding, 0)
	for _, item := range queue.Items {
		findings = append(findings, item.Findings...)
		if len(item.Blockers) > 0 {
			blockingPRs = append(blockingPRs, item)
		}
	}
	for _, issue := range blockers {
		findings = append(findings, managedPolicyFindingForTarget(policy, BlockerUnresolvedBlocker, "open issue has a blocker label", fmt.Sprintf("issue#%d", issue)))
	}
	for _, issue := range mustFix {
		findings = append(findings, managedPolicyFindingForTarget(policy, "must_fix_issue", "open issue has a must-fix label", fmt.Sprintf("issue#%d", issue)))
	}
	ready := len(blockingPRs) == 0 && (!policy.RequiresManagedDelivery() || (len(blockers) == 0 && len(mustFix) == 0))
	return ReleaseReadinessReport{Repo: client.Repo().FullName(), Generated: now.UTC().Format(time.RFC3339), Policy: policy, Ready: ready, BlockingPRs: blockingPRs, OpenBlockers: blockers, OpenMustFix: mustFix, BlockerTaxonomy: []string{BlockerMissingApproval, BlockerFailingChecks, BlockerChecksPending, BlockerUnresolvedBlocker, BlockerPolicyViolation}, Findings: findings}, nil
}

func FormatReviewQueueText(report ReviewQueueReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "review queue: %s\n", report.Repo)
	fmt.Fprintf(&b, "policy: mode=%s delivery=%s source=%s\n", report.Policy.OperationMode, report.Policy.DeliveryPolicy, report.Policy.Source)
	fmt.Fprintf(&b, "items: %d\n", len(report.Items))
	for _, item := range report.Items {
		blockers := strings.Join(item.Blockers, ",")
		if blockers == "" {
			blockers = "none"
		}
		fmt.Fprintf(&b, "- #%d %s route=%s blockers=%s\n", item.PR.Number, item.PR.Title, item.RouteTo, blockers)
		for _, finding := range item.Findings {
			fmt.Fprintf(&b, "  finding: %s finding_class=%s enforced=%t\n", finding.Code, finding.FindingClass, finding.Enforced)
		}
	}
	fmt.Fprintf(&b, "next step: %s\n", reviewQueueNextStep(report))
	return b.String()
}

func FormatReleaseReadinessText(report ReleaseReadinessReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "release readiness: %s ready=%t\n", report.Repo, report.Ready)
	fmt.Fprintf(&b, "policy: mode=%s delivery=%s source=%s\n", report.Policy.OperationMode, report.Policy.DeliveryPolicy, report.Policy.Source)
	fmt.Fprintf(&b, "blocking PRs: %d open blockers: %d open must-fix: %d\n", len(report.BlockingPRs), len(report.OpenBlockers), len(report.OpenMustFix))
	for _, finding := range report.Findings {
		fmt.Fprintf(&b, "- finding: %s finding_class=%s enforced=%t target=%s\n", finding.Code, finding.FindingClass, finding.Enforced, finding.Target)
	}
	if report.Ready {
		b.WriteString("next step: proceed with release review\n")
	} else {
		b.WriteString("next step: resolve blocking readiness findings\n")
	}
	return b.String()
}

func reviewQueueNextStep(report ReviewQueueReport) string {
	if len(report.Items) == 0 {
		return "gira status --repo " + report.Repo
	}
	return fmt.Sprintf("review PR #%d", report.Items[0].PR.Number)
}

func classifyPRBlockers(pr ReviewPR) []string {
	blockers, _ := classifyPRBlockersWithPolicy(pr, ResolvedOperationPolicy{OperationMode: OperationModeManaged, DeliveryPolicy: DeliveryPolicyRequired, Source: "compatibility"})
	return blockers
}

func classifyPRBlockersWithPolicy(pr ReviewPR, policy ResolvedOperationPolicy) ([]string, []ReviewGateFinding) {
	blockers := make([]string, 0)
	findings := make([]ReviewGateFinding, 0)
	if pr.IsDraft {
		blockers = append(blockers, BlockerPolicyViolation)
		findings = append(findings, ReviewGateFinding{FindingClass: ReviewFindingClassProvider, Code: "draft_pr", Enforced: false, Message: "pull request is still a draft", Target: fmt.Sprintf("pr#%d", pr.Number)})
	}
	if pr.ReviewDecision != "APPROVED" {
		finding := managedPolicyFinding(policy, BlockerMissingApproval, "pull request does not have an approving review", pr.Number)
		findings = append(findings, finding)
		if finding.Enforced {
			blockers = append(blockers, BlockerMissingApproval)
		}
	}
	switch strings.ToLower(strings.TrimSpace(pr.CheckStatus)) {
	case "failing":
		blockers = append(blockers, BlockerFailingChecks)
		findings = append(findings, ReviewGateFinding{FindingClass: ReviewFindingClassProvider, Code: BlockerFailingChecks, Enforced: false, Message: "pull request checks are failing", Target: fmt.Sprintf("pr#%d", pr.Number)})
	case "pending":
		blockers = append(blockers, BlockerChecksPending)
		findings = append(findings, ReviewGateFinding{FindingClass: ReviewFindingClassProvider, Code: BlockerChecksPending, Enforced: false, Message: "pull request checks are still pending", Target: fmt.Sprintf("pr#%d", pr.Number)})
	}
	if len(ExtractClosureIssueNumbers(pr.Body)) == 0 && !hasSubstring(pr.Labels, "docs") && !hasSubstring(pr.Labels, "chore") {
		finding := managedPolicyFinding(policy, BlockerPolicyViolation, "pull request has no Gira closure link", pr.Number)
		findings = append(findings, finding)
		if finding.Enforced {
			blockers = append(blockers, BlockerPolicyViolation)
		}
	}
	for _, label := range pr.Labels {
		if strings.Contains(strings.ToLower(label), "blocker") {
			finding := managedPolicyFindingForTarget(policy, BlockerUnresolvedBlocker, "pull request has a blocker label", fmt.Sprintf("pr#%d", pr.Number))
			findings = append(findings, finding)
			if finding.Enforced {
				blockers = append(blockers, BlockerUnresolvedBlocker)
			}
			break
		}
	}
	sort.Strings(blockers)
	return blockers, findings
}

func managedPolicyFinding(policy ResolvedOperationPolicy, code, message string, pr int) ReviewGateFinding {
	return managedPolicyFindingForTarget(policy, code, message, fmt.Sprintf("pr#%d", pr))
}

func managedPolicyFindingForTarget(policy ResolvedOperationPolicy, code, message, target string) ReviewGateFinding {
	return ReviewGateFinding{FindingClass: ReviewFindingClassPolicy, Code: code, Enforced: policy.RequiresManagedDelivery(), Message: message, Target: target}
}

type reviewGatePolicyProvider interface {
	ResolveOperationPolicy() (ResolvedOperationPolicy, error)
}

func resolveReviewGatePolicy(client ReviewGateClient) (ResolvedOperationPolicy, error) {
	if provider, ok := client.(reviewGatePolicyProvider); ok {
		policy, err := provider.ResolveOperationPolicy()
		if err != nil {
			return ResolvedOperationPolicy{}, fmt.Errorf("resolve review gate operation policy: %w", err)
		}
		if strings.TrimSpace(policy.OperationMode) == "" || strings.TrimSpace(policy.DeliveryPolicy) == "" || strings.TrimSpace(policy.Source) == "" {
			return ResolvedOperationPolicy{}, fmt.Errorf("resolve review gate operation policy: incomplete resolved policy")
		}
		return policy, nil
	}
	// Preserve the compatibility behavior for downstream ReviewGateClient
	// implementations that predate the operation-policy contract. The
	// GitHub-backed CLI client resolves the real repository policy above.
	return ResolveOperationPolicy(OperationPolicyConfig{}, "legacy_review_gate_client", true)
}

var closureKeywordPattern = regexp.MustCompile(`(?i)\b(?:closes|fixes|resolves)\s+#([0-9]+)\b`)

func ExtractClosureIssueNumbers(body string) []int {
	matches := closureKeywordPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[int]struct{}{}
	issues := make([]int, 0, len(matches))
	for _, m := range matches {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		issues = append(issues, n)
	}
	sort.Ints(issues)
	return issues
}

// FinishPolicyDecision is the live finish-review evaluation for one PR.
type FinishPolicyDecision struct {
	Blocker        string    `json:"blocker,omitempty"`
	Remediation    string    `json:"remediation,omitempty"`
	HeadSHA        string    `json:"head_sha,omitempty"`
	HeadRefName    string    `json:"head_ref_name,omitempty"`
	PolicyValue    string    `json:"policy_value,omitempty"`
	CheckStatus    string    `json:"check_status,omitempty"`
	IsDraft        *bool     `json:"is_draft,omitempty"`
	ReviewDecision *string   `json:"review_decision,omitempty"`
	Body           *string   `json:"body,omitempty"`
	Labels         *[]string `json:"labels,omitempty"`
	State          *string   `json:"state,omitempty"`
}

// FinishPolicyClient is optional. A client that can evaluate the committed
// finish review policy exposes it so the merge queue cannot bypass the same
// gate that ticket finish enforces.
type FinishPolicyClient interface {
	EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error)
}

// HeadPinnedMergeClient optionally lets a client pin a merge request to the
// exact PR head that was evaluated.
type HeadPinnedMergeClient interface {
	MergePRAtHead(number int, headSHA, headRefName string) error
}

// EvaluateFinishReviewPolicy evaluates the committed finish_review_policy at
// the PR base commit and returns the same blocker finish would report.
// Repositories with no committed policy keep the legacy merge-queue behavior
// when their base is fresh.
func (c GHReviewGateClient) EvaluateFinishReviewPolicy(number int) (FinishPolicyDecision, error) {
	out, err := c.runner.Run("gh", "pr", "view", fmt.Sprintf("%d", number), "--repo", c.repo.FullName(), "--json", "number,state,isDraft,reviewDecision,headRefOid,headRefName,isCrossRepository,baseRefOid,baseRefName,url,author,statusCheckRollup,body,labels")
	if err != nil {
		return FinishPolicyDecision{}, err
	}
	var pr struct {
		Number            int             `json:"number"`
		State             string          `json:"state"`
		IsDraft           json.RawMessage `json:"isDraft"`
		ReviewDecision    string          `json:"reviewDecision"`
		HeadRefOid        string          `json:"headRefOid"`
		HeadRefName       string          `json:"headRefName"`
		IsCrossRepository bool            `json:"isCrossRepository"`
		BaseRefOid        string          `json:"baseRefOid"`
		BaseRefName       string          `json:"baseRefName"`
		URL               string          `json:"url"`
		Body              json.RawMessage `json:"body"`
		Labels            json.RawMessage `json:"labels"`
		Author            struct {
			Login string `json:"login"`
		} `json:"author"`
		StatusRollup []checkRollupRow `json:"statusCheckRollup"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return FinishPolicyDecision{}, fmt.Errorf("parse pr view: %w", err)
	}
	if pr.Number == 0 {
		pr.Number = number
	}
	isDraftValue := false
	var isDraftPtr *bool
	if len(pr.IsDraft) > 0 && strings.TrimSpace(string(pr.IsDraft)) != "null" {
		if err := json.Unmarshal(pr.IsDraft, &isDraftValue); err != nil {
			return FinishPolicyDecision{}, fmt.Errorf("parse pr view isDraft: %w", err)
		}
		parsedDraft := isDraftValue
		isDraftPtr = &parsedDraft
	}
	status := DevPRStatusResult{
		Repo:           c.repo.FullName(),
		PRNumber:       pr.Number,
		PRURL:          pr.URL,
		State:          pr.State,
		IsDraft:        isDraftValue,
		ReviewDecision: pr.ReviewDecision,
		HeadSHA:        pr.HeadRefOid,
		BaseSHA:        pr.BaseRefOid,
		Author:         pr.Author.Login,
		Binding:        DevPRBinding{Trusted: true, Source: "merge_queue", BaseRef: pr.BaseRefName},
	}
	// A fork PR's headRefName belongs to the fork, not the base repository.
	// Only same-repository branches are safe to delete in the base repo.
	headRefName := ""
	if !pr.IsCrossRepository {
		headRefName = trimASCIIWhitespace(pr.HeadRefName)
	}
	reviewDecision := strings.ToUpper(strings.TrimSpace(pr.ReviewDecision))
	state := strings.ToUpper(strings.TrimSpace(pr.State))
	decision := FinishPolicyDecision{
		HeadSHA:        status.HeadSHA,
		HeadRefName:    headRefName,
		CheckStatus:    checkStatusFromRollup(pr.StatusRollup),
		IsDraft:        isDraftPtr,
		ReviewDecision: &reviewDecision,
		State:          &state,
	}
	if len(pr.Body) > 0 {
		body := ""
		if strings.TrimSpace(string(pr.Body)) != "null" {
			if err := json.Unmarshal(pr.Body, &body); err != nil {
				return FinishPolicyDecision{}, fmt.Errorf("parse pr view body: %w", err)
			}
		}
		decision.Body = &body
	}
	if len(pr.Labels) > 0 && strings.TrimSpace(string(pr.Labels)) != "null" {
		labels, err := parseFreshPRLabels(pr.Labels)
		if err != nil {
			return FinishPolicyDecision{}, fmt.Errorf("parse pr view labels: %w", err)
		}
		decision.Labels = &labels
	}
	policy := resolveFinishReviewPolicy(c.repo, status, c.runner)
	if policy.Value == FinishReviewPolicyMissing && policy.ValidationError == "" {
		// Repositories without a committed finish policy keep the legacy
		// review-gate behavior once the PR base is still fresh. If the base
		// moved, an earlier merge could have activated a stricter policy, so
		// fail closed instead of trusting the stale base.
		if _, _, blocker, remediation := finishReviewBaseFreshness(c.repo, status, c.runner); blocker != "" {
			decision.Blocker = blocker
			decision.Remediation = remediation
		}
		return decision, nil
	}
	decision.PolicyValue = policy.Value
	evidence := finishReviewEvidence(c.repo, status, policy, c.runner)
	decision.Blocker = evidence.Blocker
	decision.Remediation = evidence.Remediation
	return decision, nil
}

func mergeQueueFreshHeadMatches(decisionHead, listedHead string) bool {
	decisionHead = strings.TrimSpace(decisionHead)
	listedHead = strings.TrimSpace(listedHead)
	if !isFullCommitSHA(decisionHead) || !isFullCommitSHA(listedHead) {
		return false
	}
	return strings.EqualFold(decisionHead, listedHead)
}

func parseFreshPRLabels(raw json.RawMessage) ([]string, error) {
	if strings.TrimSpace(string(raw)) == "null" {
		return []string{}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	labels := make([]string, 0, len(items))
	for _, item := range items {
		var name string
		if err := json.Unmarshal(item, &name); err == nil {
			if strings.TrimSpace(name) != "" {
				labels = append(labels, name)
			}
			continue
		}
		var obj struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(item, &obj); err != nil {
			return nil, err
		}
		if strings.TrimSpace(obj.Name) != "" {
			labels = append(labels, obj.Name)
		}
	}
	sort.Strings(labels)
	return labels, nil
}

func refreshMergeQueueStaleReview(item *ReviewQueueItem, now time.Time) {
	item.StaleReview = !item.UpdatedTime.IsZero() && item.UpdatedTime.Before(now.Add(-72*time.Hour)) && contains(item.Blockers, BlockerMissingApproval)
}

func applyFreshMergeQueueNativeState(item *ReviewQueueItem, decision FinishPolicyDecision, policy ResolvedOperationPolicy) {
	if decision.IsDraft == nil && decision.ReviewDecision == nil && decision.Body == nil && decision.Labels == nil {
		return
	}
	if decision.IsDraft != nil {
		item.PR.IsDraft = *decision.IsDraft
	}
	if decision.ReviewDecision != nil {
		item.PR.ReviewDecision = strings.ToUpper(strings.TrimSpace(*decision.ReviewDecision))
	}
	if decision.Body != nil {
		item.PR.Body = *decision.Body
	}
	if decision.Labels != nil {
		item.PR.Labels = append([]string(nil), (*decision.Labels)...)
	}
	item.Blockers, item.Findings = classifyPRBlockersWithPolicy(item.PR, policy)
}

func applyFreshMergeQueueCheckStatus(item *ReviewQueueItem, fresh string) {
	status := strings.ToLower(strings.TrimSpace(fresh))
	if status == "" {
		return
	}
	switch status {
	case "failing":
		// A same-head rerun can fail after the queue listing was read.
		removeMergeQueueCheckBlocker(item, BlockerChecksPending)
		item.PR.CheckStatus = "failing"
		if !contains(item.Blockers, BlockerFailingChecks) {
			item.Blockers = append(item.Blockers, BlockerFailingChecks)
			item.Findings = append(item.Findings, ReviewGateFinding{
				FindingClass: ReviewFindingClassProvider,
				Code:         BlockerFailingChecks,
				Enforced:     false,
				Message:      "pull request checks are failing",
				Target:       fmt.Sprintf("pr#%d", item.PR.Number),
			})
		}
	case "pending":
		// A same-head rerun can become pending again after the queue listing was
		// read. Never dispatch while checks are unfinished.
		removeMergeQueueCheckBlocker(item, BlockerFailingChecks)
		item.PR.CheckStatus = "pending"
		if !contains(item.Blockers, BlockerChecksPending) {
			item.Blockers = append(item.Blockers, BlockerChecksPending)
			item.Findings = append(item.Findings, ReviewGateFinding{
				FindingClass: ReviewFindingClassProvider,
				Code:         BlockerChecksPending,
				Enforced:     false,
				Message:      "pull request checks are still pending",
				Target:       fmt.Sprintf("pr#%d", item.PR.Number),
			})
		}
	case "passing":
		removeMergeQueueCheckBlocker(item, BlockerFailingChecks)
		removeMergeQueueCheckBlocker(item, BlockerChecksPending)
		item.PR.CheckStatus = "passing"
	}
}

func removeMergeQueueCheckBlocker(item *ReviewQueueItem, blocker string) {
	item.Blockers = removeString(item.Blockers, blocker)
	if len(item.Findings) == 0 {
		return
	}
	filtered := make([]ReviewGateFinding, 0, len(item.Findings))
	for _, finding := range item.Findings {
		if finding.Code == blocker {
			continue
		}
		filtered = append(filtered, finding)
	}
	item.Findings = filtered
}

func suppressReviewGateApprovalBlocker(item *ReviewQueueItem) {
	item.Blockers = removeString(item.Blockers, BlockerMissingApproval)
	if len(item.Findings) == 0 {
		return
	}
	filtered := item.Findings[:0]
	for _, finding := range item.Findings {
		if finding.Code == BlockerMissingApproval {
			continue
		}
		filtered = append(filtered, finding)
	}
	item.Findings = filtered
}
