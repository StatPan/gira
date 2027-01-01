package gira

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type DevPROpenResult struct {
	Repo     string `json:"repo"`
	Issue    int    `json:"issue"`
	PRNumber int    `json:"pr_number"`
	PRURL    string `json:"pr_url"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Draft    bool   `json:"draft"`
	Base     string `json:"base,omitempty"`
}

type DevPRCreateOptions struct {
	Draft bool
	Base  string
	Title string
	Body  string
}

type DevPRStatusResult struct {
	Repo              string             `json:"repo"`
	Issue             int                `json:"issue"`
	PRNumber          int                `json:"pr_number,omitempty"`
	PRURL             string             `json:"pr_url,omitempty"`
	Author            string             `json:"author,omitempty"`
	State             string             `json:"state,omitempty"`
	Mergeable         string             `json:"mergeable,omitempty"`
	ReviewDecision    string             `json:"review_decision,omitempty"`
	IsDraft           bool               `json:"is_draft,omitempty"`
	Binding           DevPRBinding       `json:"binding,omitempty"`
	Blockers          []string           `json:"blockers"`
	Checks            []DevPRCheck       `json:"checks,omitempty"`
	ChecksUnavailable bool               `json:"checks_unavailable,omitempty"`
	ChecksPolicy      *DevPRChecksPolicy `json:"checks_policy,omitempty"`
	Ready             bool               `json:"ready"`
	LookupAttempts    int                `json:"lookup_attempts,omitempty"`
	HeadSHA           string             `json:"head_sha,omitempty"`
	BaseSHA           string             `json:"base_sha,omitempty"`
	MergeCommitSHA    string             `json:"merge_commit_sha,omitempty"`
	ClosingReference  bool               `json:"closing_reference"`
	LookupIncomplete  bool               `json:"lookup_incomplete,omitempty"`
}

const (
	DevPRChecksPolicyNoRequired = "no_required_checks"
	DevPRChecksPolicyRequired   = "required_checks"
	DevPRChecksPolicyUnknown    = "unknown"
)

// DevPRChecksPolicy records why a PR with zero reported checks is or is not
// allowed to finish. The policy is read from the PR base branch, never from
// local configuration, and only when no checks are reported.
type DevPRChecksPolicy struct {
	State          string   `json:"state"`
	Source         string   `json:"source,omitempty"`
	BaseRef        string   `json:"base_ref,omitempty"`
	RequiredChecks []string `json:"required_checks,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Attested       bool     `json:"attested,omitempty"`
}

type DevPRBinding struct {
	Trusted              bool     `json:"trusted"`
	Source               string   `json:"source"`
	HeadRef              string   `json:"head_ref,omitempty"`
	BaseRef              string   `json:"base_ref,omitempty"`
	ExpectedHeadPrefixes []string `json:"expected_head_prefixes,omitempty"`
	Blockers             []string `json:"blockers,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
	CandidatePRs         []int    `json:"candidate_prs,omitempty"`
}

type devPRBindingPolicy struct {
	RecordedWorkBranch string
	ResolvedWorkBranch string
}

type DevPRCheck struct {
	Name        string `json:"name,omitempty"`
	Workflow    string `json:"workflow,omitempty"`
	AppID       int    `json:"app_id,omitempty"`
	AppSlug     string `json:"app_slug,omitempty"`
	WorkflowID  int    `json:"workflow_id,omitempty"`
	HeadSHA     string `json:"head_sha,omitempty"`
	CompletedAt string `json:"completed_at,omitempty"`
	Superseded  bool   `json:"superseded,omitempty"`
	Status      string `json:"status,omitempty"`
	Conclusion  string `json:"conclusion,omitempty"`
	URL         string `json:"url,omitempty"`
	State       string `json:"state"`

	// Workflow run provenance used only to pick the newest separate run of one
	// check identity; never serialized.
	runID     int
	runNumber int
	runEvent  string
}

type prSummary struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	State  string `json:"state"`
	URL    string `json:"url"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	ReviewDecision string `json:"reviewDecision"`
	IsDraft        bool   `json:"isDraft"`
	MergeState     string `json:"mergeStateStatus"`
	HeadRefName    string `json:"headRefName"`
	BaseRefName    string `json:"baseRefName"`
	HeadRefOID     string `json:"headRefOid"`
	BaseRefOID     string `json:"baseRefOid"`
	MergeCommit    *struct {
		OID string `json:"oid"`
	} `json:"mergeCommit"`
	StatusRollup []struct {
		Name       string `json:"name"`
		Workflow   string `json:"workflowName"`
		Conclusion string `json:"conclusion"`
		Status     string `json:"status"`
		URL        string `json:"detailsUrl"`
	} `json:"statusCheckRollup"`
}

type restTimelineEvent struct {
	Event  string `json:"event"`
	Source struct {
		Issue *struct {
			Number      int    `json:"number"`
			Title       string `json:"title"`
			Body        string `json:"body"`
			State       string `json:"state"`
			HTMLURL     string `json:"html_url"`
			PullRequest *struct {
				URL     string `json:"url"`
				HTMLURL string `json:"html_url"`
			} `json:"pull_request"`
		} `json:"issue"`
	} `json:"source"`
}

type restPull struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	State   string `json:"state"`
	HTMLURL string `json:"html_url"`
	User    struct {
		Login string `json:"login"`
	} `json:"user"`
	Draft          bool    `json:"draft"`
	MergedAt       *string `json:"merged_at"`
	MergeCommitSHA string  `json:"merge_commit_sha"`
	MergeableState string  `json:"mergeable_state"`
	Head           struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
}

type restPullListItem struct {
	Number int `json:"number"`
}

type restReview struct {
	State       string `json:"state"`
	SubmittedAt string `json:"submitted_at"`
}

type restCheckRuns struct {
	TotalCount *int `json:"total_count"`
	CheckRuns  []struct {
		Name        string `json:"name"`
		Status      string `json:"status"`
		Conclusion  string `json:"conclusion"`
		HTMLURL     string `json:"html_url"`
		CompletedAt string `json:"completed_at"`
		App         *struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"app"`
	} `json:"check_runs"`
}

type restWorkflowRun struct {
	WorkflowID int    `json:"workflow_id"`
	HeadSHA    string `json:"head_sha"`
	RunNumber  int    `json:"run_number"`
	Event      string `json:"event"`
}

type restCombinedStatus struct {
	Statuses []struct {
		Context     string `json:"context"`
		State       string `json:"state"`
		TargetURL   string `json:"target_url"`
		Description string `json:"description"`
	} `json:"statuses"`
}

func OpenDevPR(repo RepoRef, issueNumber int, runner CommandRunner) (DevPROpenResult, error) {
	return OpenDevPRWithOptions(repo, issueNumber, false, runner)
}

func OpenDevPRWithOptions(repo RepoRef, issueNumber int, draft bool, runner CommandRunner) (DevPROpenResult, error) {
	return OpenDevPRWithCreateOptions(repo, issueNumber, DevPRCreateOptions{Draft: draft}, runner)
}

func OpenDevPRWithCreateOptions(repo RepoRef, issueNumber int, options DevPRCreateOptions, runner CommandRunner) (DevPROpenResult, error) {
	return openDevPRWithCreateOptions(repo, issueNumber, options, runner, nil)
}

func openDevPRWithCreateOptions(repo RepoRef, issueNumber int, options DevPRCreateOptions, runner CommandRunner, prepare func(devStartIssue) (DevPRCreateOptions, error)) (DevPROpenResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return DevPROpenResult{}, err
	}
	if prepare != nil {
		prepared, err := prepare(issue)
		if err != nil {
			return DevPROpenResult{}, err
		}
		options = prepared
	}
	title := options.Title
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("feat: %s", issue.Title)
	}
	body := options.Body
	if strings.TrimSpace(body) == "" {
		body = releaseImpactPRBody(issueNumber, issue.Body)
	}
	if strings.ContainsRune(title, '\x00') || strings.ContainsRune(body, '\x00') {
		return DevPROpenResult{}, fmt.Errorf("PR title and body must not contain NUL bytes")
	}
	if !hasClosingKeyword(body, issueNumber) {
		return DevPROpenResult{}, fmt.Errorf("PR body must include a closing reference for issue #%d, such as `Closes #%d`", issueNumber, issueNumber)
	}
	args := []string{"pr", "create", "--repo", repo.FullName(), "--title", title, "--body", body}
	base := strings.TrimSpace(options.Base)
	if base != "" {
		args = append(args, "--base", base)
	}
	if options.Draft {
		args = append(args, "--draft")
	}
	out, err := runner.Run("gh", args...)
	if err != nil {
		return DevPROpenResult{}, err
	}
	url := strings.TrimSpace(string(out))
	prNumber := extractPRNumber(url)
	return DevPROpenResult{Repo: repo.FullName(), Issue: issueNumber, PRNumber: prNumber, PRURL: url, Title: title, Body: body, Draft: options.Draft, Base: base}, nil
}

func DevPRStatus(repo RepoRef, issueNumber int, runner CommandRunner) (DevPRStatusResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	bindingPolicy := resolveDevPRBindingPolicy(repo, issueNumber, runner)
	if status, ok := devPRStatusRESTFirst(repo, issueNumber, bindingPolicy, runner); ok {
		return finalizeDevPRStatus(repo, status, runner), nil
	}
	if status, ok, incomplete := devPRStatusRESTSearchFallback(repo, issueNumber, bindingPolicy, runner); ok {
		status.LookupIncomplete = status.LookupIncomplete || incomplete
		return finalizeDevPRStatus(repo, status, runner), nil
	} else if devPRGraphQLFallbackEnabled() {
		status, err := devPRStatusGraphQLFallback(repo, issueNumber, bindingPolicy, runner)
		if err != nil {
			return DevPRStatusResult{}, err
		}
		if incomplete {
			// A bounded GraphQL search cannot establish completeness after the
			// REST discovery path failed, even when it returns a match.
			status.LookupIncomplete = true
		}
		return finalizeDevPRStatus(repo, status, runner), nil
	}
	result := DevPRStatusResult{Repo: repo.FullName(), Issue: issueNumber, Blockers: []string{}}
	result.Blockers = append(result.Blockers, "missing_linked_pr")
	result.Ready = false
	// Neither the issue timeline nor the REST pull search produced a verified
	// answer, so absence of a linked pull request is not confirmed.
	result.LookupIncomplete = true
	return result, nil
}

func devPRGraphQLFallbackEnabled() bool {
	value := strings.TrimSpace(os.Getenv("GIRA_DEV_PR_GRAPHQL_FALLBACK"))
	return value == "1" || strings.EqualFold(value, "true") || strings.EqualFold(value, "yes")
}

func devPRStatusGraphQLFallback(repo RepoRef, issueNumber int, bindingPolicy devPRBindingPolicy, runner CommandRunner) (DevPRStatusResult, error) {
	search := fmt.Sprintf("repo:%s is:pr %d", repo.FullName(), issueNumber)
	out, err := runner.Run("gh", "pr", "list", "--repo", repo.FullName(), "--state", "all", "--search", search, "--json", "number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid", "--limit", "20")
	if err != nil {
		return DevPRStatusResult{}, err
	}
	var prs []prSummary
	if err := json.Unmarshal(out, &prs); err != nil {
		return DevPRStatusResult{}, fmt.Errorf("parse pr list JSON: %w", err)
	}
	candidates := []prSummary{}
	for _, pr := range prs {
		if hasClosingKeyword(pr.Body, issueNumber) {
			candidates = append(candidates, pr)
		}
	}
	selected, ambiguity := selectClosingPRSummary(issueNumber, candidates, bindingPolicy)
	if selected.Number == 0 {
		if ambiguity != nil {
			return ambiguousDevPRStatus(repo, issueNumber, candidates[0], *ambiguity), nil
		}
		return DevPRStatusResult{Repo: repo.FullName(), Issue: issueNumber, Blockers: []string{"missing_linked_pr"}}, nil
	}
	result := devPRStatusFromSummary(repo, issueNumber, selected, bindingPolicy)
	rollupValid := graphQLStatusRollupValidByNumber(out, prs)
	if ok := rollupValid[selected.Number]; !ok {
		result.Checks = nil
		result.ChecksUnavailable = true
		result.Blockers = appendUniqueStrings(removeString(result.Blockers, "checks_pending"), "checks")
	}
	if ambiguity != nil {
		result.Binding = *ambiguity
		result.Blockers = appendUniqueStrings(result.Blockers, ambiguity.Blockers...)
	}
	result.Ready = len(result.Blockers) == 0
	return result, nil
}

func graphQLStatusRollupValidByNumber(out []byte, prs []prSummary) map[int]bool {
	valid := map[int]bool{}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(out, &rows) != nil {
		return valid
	}
	for index, row := range rows {
		if index >= len(prs) || prs[index].Number <= 0 {
			continue
		}
		rawRollup, ok := row["statusCheckRollup"]
		if !ok {
			valid[prs[index].Number] = false
			continue
		}
		trimmed := bytes.TrimSpace(rawRollup)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			valid[prs[index].Number] = false
			continue
		}
		var items []json.RawMessage
		if json.Unmarshal(trimmed, &items) != nil {
			valid[prs[index].Number] = false
			continue
		}
		good := true
		for _, item := range items {
			t := bytes.TrimSpace(item)
			if len(t) == 0 || t[0] != '{' {
				good = false
				break
			}
		}
		valid[prs[index].Number] = good
	}
	return valid
}

func devPRStatusRESTFirst(repo RepoRef, issueNumber int, bindingPolicy devPRBindingPolicy, runner CommandRunner) (DevPRStatusResult, bool) {
	prNumbers, ok, refIncomplete := linkedPRNumbersFromIssueTimeline(repo, issueNumber, runner)
	if !ok {
		return DevPRStatusResult{}, false
	}
	result := DevPRStatusResult{Repo: repo.FullName(), Issue: issueNumber, Blockers: []string{}}
	if len(prNumbers) == 0 {
		result.Blockers = append(result.Blockers, "missing_linked_pr")
		result.Ready = false
		result.LookupIncomplete = refIncomplete
		return result, true
	}
	candidates := []restPull{}
	detailFailed := false
	for _, prNumber := range prNumbers {
		pr, ok := fetchRESTPull(repo, prNumber, runner)
		if !ok {
			detailFailed = true
			continue
		}
		if !hasClosingKeyword(pr.Body, issueNumber) {
			continue
		}
		candidates = append(candidates, pr)
	}
	result = devPRStatusFromRESTCandidates(repo, issueNumber, candidates, bindingPolicy, runner)
	if detailFailed || refIncomplete {
		result.LookupIncomplete = true
	}
	return result, true
}

// devPRStatusRESTSearchFallback returns (result, found, incomplete). It reports
// incomplete when a request fails or a matching pull request cannot be ruled
// out, so callers never treat a failed lookup as confirmed absence.
func devPRStatusRESTSearchFallback(repo RepoRef, issueNumber int, bindingPolicy devPRBindingPolicy, runner CommandRunner) (DevPRStatusResult, bool, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/pulls", repo.FullName()), "-X", "GET", "-f", "state=all", "-f", "sort=updated", "-f", "direction=desc", "-f", "per_page=100")
	if err != nil {
		return DevPRStatusResult{}, false, true
	}
	var pulls []restPullListItem
	if err := json.Unmarshal(out, &pulls); err != nil {
		return DevPRStatusResult{}, false, true
	}
	candidates := []restPull{}
	for _, item := range pulls {
		if item.Number <= 0 {
			continue
		}
		pr, ok := fetchRESTPull(repo, item.Number, runner)
		if !ok {
			continue
		}
		if !hasClosingKeyword(pr.Body, issueNumber) {
			continue
		}
		candidates = append(candidates, pr)
	}
	if len(candidates) == 0 {
		// The timeline was unavailable and the bounded pull search did not
		// verify absence, so this lookup is incomplete.
		return DevPRStatusResult{}, false, true
	}
	result := devPRStatusFromRESTCandidates(repo, issueNumber, candidates, bindingPolicy, runner)
	// The REST pull list inspects only its first bounded page after the
	// authoritative timeline failed, so a match there is not a complete lookup.
	result.LookupIncomplete = true
	return result, true, true
}

func devPRStatusFromRESTCandidates(repo RepoRef, issueNumber int, candidates []restPull, bindingPolicy devPRBindingPolicy, runner CommandRunner) DevPRStatusResult {
	if len(candidates) == 0 {
		return DevPRStatusResult{Repo: repo.FullName(), Issue: issueNumber, Blockers: []string{"missing_linked_pr"}}
	}
	summaries := make([]prSummary, 0, len(candidates))
	byNumber := map[int]restPull{}
	for _, pr := range candidates {
		summary := restPullSummary(pr)
		summaries = append(summaries, summary)
		byNumber[pr.Number] = pr
	}
	selected, ambiguity := selectClosingPRSummary(issueNumber, summaries, bindingPolicy)
	if selected.Number == 0 {
		return ambiguousDevPRStatus(repo, issueNumber, summaries[0], *ambiguity)
	}
	result := devPRStatusFromRESTPull(repo, issueNumber, byNumber[selected.Number], bindingPolicy, runner)
	if ambiguity != nil {
		result.Binding = *ambiguity
		result.Blockers = appendUniqueStrings(result.Blockers, ambiguity.Blockers...)
		result.Ready = false
	}
	return result
}

func devPRStatusFromRESTPull(repo RepoRef, issueNumber int, pr restPull, bindingPolicy devPRBindingPolicy, runner CommandRunner) DevPRStatusResult {
	result := DevPRStatusResult{Repo: repo.FullName(), Issue: issueNumber, Blockers: []string{}}
	result.PRNumber = pr.Number
	result.PRURL = pr.HTMLURL
	result.Author = strings.TrimSpace(pr.User.Login)
	result.State = restPRState(pr)
	result.Mergeable = strings.ToUpper(strings.TrimSpace(pr.MergeableState))
	result.ReviewDecision = restPRReviewDecision(repo, pr.Number, pr.Base.Ref, runner)
	result.IsDraft = pr.Draft
	result.HeadSHA = strings.TrimSpace(pr.Head.SHA)
	result.BaseSHA = strings.TrimSpace(pr.Base.SHA)
	result.MergeCommitSHA = strings.TrimSpace(pr.MergeCommitSHA)
	result.ClosingReference = hasClosingKeyword(pr.Body, issueNumber)
	summary := restPullSummary(pr)
	summary.ReviewDecision = result.ReviewDecision
	summary.MergeState = result.Mergeable
	result.Binding = validateDevPRBinding(issueNumber, summary, bindingPolicy)
	result.Blockers = append(result.Blockers, result.Binding.Blockers...)
	if pr.Draft {
		result.Blockers = append(result.Blockers, "draft")
	}
	if result.ReviewDecision == "CHANGES_REQUESTED" || result.ReviewDecision == "REVIEW_REQUIRED" {
		result.Blockers = append(result.Blockers, "review")
	}
	result.Checks, result.ChecksUnavailable = restPRChecksWithAvailability(repo, pr.Head.SHA, runner)
	if result.ChecksUnavailable {
		result.Blockers = appendUniqueStrings(result.Blockers, "checks")
	}
	result.Blockers = append(result.Blockers, devPRCheckBlockers(result.Checks)...)
	result.Ready = len(result.Blockers) == 0
	return result
}

func restPullSummary(pr restPull) prSummary {
	summary := prSummary{Number: pr.Number, Title: pr.Title, Body: pr.Body, State: restPRState(pr), URL: pr.HTMLURL, IsDraft: pr.Draft, HeadRefName: pr.Head.Ref, BaseRefName: pr.Base.Ref, HeadRefOID: pr.Head.SHA, BaseRefOID: pr.Base.SHA}
	if strings.TrimSpace(pr.MergeCommitSHA) != "" {
		summary.MergeCommit = &struct {
			OID string `json:"oid"`
		}{OID: strings.TrimSpace(pr.MergeCommitSHA)}
	}
	return summary
}

func devPRStatusFromSummary(repo RepoRef, issueNumber int, pr prSummary, bindingPolicy devPRBindingPolicy) DevPRStatusResult {
	result := DevPRStatusResult{
		Repo:             repo.FullName(),
		Issue:            issueNumber,
		PRNumber:         pr.Number,
		PRURL:            pr.URL,
		Author:           strings.TrimSpace(pr.Author.Login),
		State:            pr.State,
		Mergeable:        pr.MergeState,
		ReviewDecision:   pr.ReviewDecision,
		IsDraft:          pr.IsDraft,
		Binding:          validateDevPRBinding(issueNumber, pr, bindingPolicy),
		Blockers:         []string{},
		HeadSHA:          strings.TrimSpace(pr.HeadRefOID),
		BaseSHA:          strings.TrimSpace(pr.BaseRefOID),
		ClosingReference: hasClosingKeyword(pr.Body, issueNumber),
	}
	if pr.MergeCommit != nil {
		result.MergeCommitSHA = strings.TrimSpace(pr.MergeCommit.OID)
	}
	result.Blockers = append(result.Blockers, result.Binding.Blockers...)
	if pr.IsDraft {
		result.Blockers = append(result.Blockers, "draft")
	}
	if pr.ReviewDecision == "CHANGES_REQUESTED" || pr.ReviewDecision == "REVIEW_REQUIRED" {
		result.Blockers = append(result.Blockers, "review")
	}
	for _, check := range pr.StatusRollup {
		result.Checks = append(result.Checks, DevPRCheck{Name: check.Name, Workflow: check.Workflow, Status: check.Status, Conclusion: check.Conclusion, URL: check.URL, State: classifyDevPRCheck(check.Status, check.Conclusion)})
	}
	result.Blockers = appendUniqueStrings(result.Blockers, devPRCheckBlockers(result.Checks)...)
	result.Ready = len(result.Blockers) == 0
	return result
}

func selectClosingPRSummary(issueNumber int, candidates []prSummary, bindingPolicy devPRBindingPolicy) (prSummary, *DevPRBinding) {
	if len(candidates) == 0 {
		return prSummary{}, nil
	}
	merged := []prSummary{}
	trustedOpen := []prSummary{}
	for _, candidate := range candidates {
		if strings.EqualFold(candidate.State, "MERGED") {
			merged = append(merged, candidate)
			continue
		}
		binding := validateDevPRBinding(issueNumber, candidate, bindingPolicy)
		if strings.EqualFold(candidate.State, "OPEN") && binding.Trusted {
			trustedOpen = append(trustedOpen, candidate)
		}
	}
	if len(merged) == 1 {
		return merged[0], nil
	}
	if len(merged) > 1 {
		return prSummary{}, ambiguousPRBinding(issueNumber, candidates, bindingPolicy, "ambiguous_multiple_merged_prs")
	}
	if len(trustedOpen) == 1 {
		return trustedOpen[0], nil
	}
	if len(trustedOpen) > 1 {
		return prSummary{}, ambiguousPRBinding(issueNumber, candidates, bindingPolicy, "ambiguous_multiple_trusted_open_prs")
	}
	if len(candidates) == 1 {
		candidate := candidates[0]
		if strings.EqualFold(candidate.State, "CLOSED") {
			return candidate, ambiguousPRBinding(issueNumber, candidates, bindingPolicy, "closed_unmerged_pr")
		}
		return candidate, nil
	}
	return prSummary{}, ambiguousPRBinding(issueNumber, candidates, bindingPolicy, "ambiguous_closing_prs")
}

func ambiguousPRBinding(issueNumber int, candidates []prSummary, bindingPolicy devPRBindingPolicy, source string) *DevPRBinding {
	binding := validateDevPRBinding(issueNumber, candidates[0], bindingPolicy)
	binding.Trusted = false
	binding.Source = source
	binding.Blockers = []string{"pr_binding"}
	binding.CandidatePRs = make([]int, 0, len(candidates))
	for _, candidate := range candidates {
		binding.CandidatePRs = append(binding.CandidatePRs, candidate.Number)
	}
	sort.Ints(binding.CandidatePRs)
	return &binding
}

func ambiguousDevPRStatus(repo RepoRef, issueNumber int, representative prSummary, binding DevPRBinding) DevPRStatusResult {
	result := devPRStatusFromSummary(repo, issueNumber, representative, devPRBindingPolicy{})
	result.Binding = binding
	result.Blockers = appendUniqueStrings(removeString(result.Blockers, "pr_binding"), "pr_binding")
	result.Ready = false
	return result
}

// linkedPRNumbersFromIssueTimeline returns (numbers, ok, incomplete). It reports
// incomplete when a local pull-request cross-reference cannot be resolved to a
// positive pull request number.
func linkedPRNumbersFromIssueTimeline(repo RepoRef, issueNumber int, runner CommandRunner) ([]int, bool, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/issues/%d/timeline", repo.FullName(), issueNumber), "--paginate")
	if err != nil {
		return nil, false, false
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false, false
	}
	var events []restTimelineEvent
	if err := json.Unmarshal(trimmed, &events); err != nil {
		return nil, false, false
	}
	numbers := []int{}
	incomplete := false
	for _, event := range events {
		source := event.Source.Issue
		if source == nil || source.PullRequest == nil {
			continue
		}
		if knownForeignPullReference(repo, source.PullRequest.URL, source.PullRequest.HTMLURL, source.HTMLURL) {
			continue
		}
		if source.Number <= 0 {
			incomplete = true
			continue
		}
		numbers = appendUniqueInts(numbers, source.Number)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(numbers)))
	return numbers, true, incomplete
}

// knownForeignPullReference reports whether any GitHub URL on a timeline
// cross-reference identifies a repository other than repo. Unparseable or
// absent URLs are not treated as foreign so local failures still fail closed.
func knownForeignPullReference(repo RepoRef, pullAPIURL string, pullHTMLURL string, issueHTMLURL string) bool {
	sawParsed := false
	for _, raw := range []string{pullAPIURL, pullHTMLURL} {
		owner, name, ok := parseGitHubRepoFromURL(raw)
		if !ok {
			continue
		}
		sawParsed = true
		if !strings.EqualFold(owner, repo.Owner) || !strings.EqualFold(name, repo.Name) {
			return true
		}
	}
	if !sawParsed {
		if owner, name, ok := parseGitHubRepoFromURL(issueHTMLURL); ok {
			return !strings.EqualFold(owner, repo.Owner) || !strings.EqualFold(name, repo.Name)
		}
	}
	return false
}

func parseGitHubRepoFromURL(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	path := raw
	if index := strings.Index(path, "://"); index >= 0 {
		rest := path[index+3:]
		slash := strings.Index(rest, "/")
		if slash < 0 {
			return "", "", false
		}
		path = rest[slash:]
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 4 && strings.EqualFold(parts[0], "repos") {
		return parts[1], parts[2], true
	}
	if len(parts) >= 3 && (strings.EqualFold(parts[2], "pull") || strings.EqualFold(parts[2], "pulls") || strings.EqualFold(parts[2], "issues")) {
		return parts[0], parts[1], true
	}
	return "", "", false
}

func fetchRESTPull(repo RepoRef, prNumber int, runner CommandRunner) (restPull, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/pulls/%d", repo.FullName(), prNumber))
	if err != nil {
		return restPull{}, false
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return restPull{}, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return restPull{}, false
	}
	// The body field is required to decide whether the pull request closes the
	// issue; an explicit null body is allowed and means an empty body.
	if _, hasBody := fields["body"]; !hasBody {
		return restPull{}, false
	}
	var pr restPull
	if err := json.Unmarshal(trimmed, &pr); err != nil {
		return restPull{}, false
	}
	if pr.Number <= 0 || pr.Number != prNumber {
		return restPull{}, false
	}
	return pr, true
}

func verifyMergedDevPR(repo RepoRef, issueNumber int, prNumber int, previous DevPRStatusResult, runner CommandRunner) (DevPRStatusResult, error) {
	pr, ok := fetchRESTPull(repo, prNumber, runner)
	if !ok {
		return unknownFinishPRStatus(previous), fmt.Errorf("verify merged PR #%d: current GitHub PR state is unavailable", prNumber)
	}
	observed := previous
	observed.PRNumber = pr.Number
	observed.PRURL = pr.HTMLURL
	observed.State = restPRState(pr)
	observed.IsDraft = pr.Draft
	observed.HeadSHA = strings.TrimSpace(pr.Head.SHA)
	observed.BaseSHA = strings.TrimSpace(pr.Base.SHA)
	observed.MergeCommitSHA = strings.TrimSpace(pr.MergeCommitSHA)
	observed.ClosingReference = hasClosingKeyword(pr.Body, issueNumber)
	observed.Binding = validateDevPRBinding(issueNumber, restPullSummary(pr), devPRBindingPolicy{})
	observed.Blockers = append([]string(nil), observed.Binding.Blockers...)
	observed.Ready = false
	if pr.Number != prNumber || !hasClosingKeyword(pr.Body, issueNumber) {
		return observed, fmt.Errorf("verify merged PR #%d: PR number or closing relationship does not match ticket #%d", prNumber, issueNumber)
	}
	if !strings.EqualFold(restPRState(pr), "MERGED") || strings.TrimSpace(pr.MergeCommitSHA) == "" || strings.TrimSpace(pr.Head.SHA) == "" {
		return observed, fmt.Errorf("verify merged PR #%d: merged state, merge commit SHA, and head SHA are required", prNumber)
	}
	observed.State = "MERGED"
	observed.Blockers = nil
	observed.Ready = true
	return observed, nil
}

func restPRState(pr restPull) string {
	if pr.MergedAt != nil && strings.TrimSpace(*pr.MergedAt) != "" {
		return "MERGED"
	}
	return strings.ToUpper(strings.TrimSpace(pr.State))
}

func restPRReviewDecision(repo RepoRef, prNumber int, baseRef string, runner CommandRunner) string {
	decision := restPRReviewsDecision(repo, prNumber, runner)
	if decision == "APPROVED" || decision == "CHANGES_REQUESTED" {
		return decision
	}
	if restBranchRequiresReviews(repo, baseRef, runner) {
		return "REVIEW_REQUIRED"
	}
	return decision
}

func restPRReviewsDecision(repo RepoRef, prNumber int, runner CommandRunner) string {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/pulls/%d/reviews", repo.FullName(), prNumber), "--paginate")
	if err != nil {
		return ""
	}
	var reviews []restReview
	if err := json.Unmarshal(out, &reviews); err != nil {
		return ""
	}
	latestState := ""
	latestAt := ""
	for _, review := range reviews {
		state := strings.ToUpper(strings.TrimSpace(review.State))
		if state != "APPROVED" && state != "CHANGES_REQUESTED" {
			continue
		}
		if strings.TrimSpace(review.SubmittedAt) >= latestAt {
			latestAt = strings.TrimSpace(review.SubmittedAt)
			latestState = state
		}
	}
	return latestState
}

func restBranchRequiresReviews(repo RepoRef, baseRef string, runner CommandRunner) bool {
	baseRef = strings.TrimSpace(baseRef)
	if baseRef == "" {
		return false
	}
	_, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/branches/%s/protection/required_pull_request_reviews", repo.FullName(), baseRef))
	return err == nil
}

func restPRChecks(repo RepoRef, headSHA string, runner CommandRunner) []DevPRCheck {
	checks, _ := restPRChecksWithAvailability(repo, headSHA, runner)
	return checks
}

func restPRChecksWithAvailability(repo RepoRef, headSHA string, runner CommandRunner) ([]DevPRCheck, bool) {
	headSHA = strings.TrimSpace(headSHA)
	if headSHA == "" {
		return nil, true
	}
	checkRuns, checkRunsAvailable := restCheckRunsForCommitWithAvailability(repo, headSHA, runner)
	statuses, statusesAvailable := restStatusesForCommitWithAvailability(repo, headSHA, runner)
	checks := append(checkRuns, statuses...)
	sort.Slice(checks, func(i, j int) bool {
		if checks[i].Workflow != checks[j].Workflow {
			return checks[i].Workflow < checks[j].Workflow
		}
		return checks[i].Name < checks[j].Name
	})
	return checks, !checkRunsAvailable || !statusesAvailable
}

func restCheckRunsForCommit(repo RepoRef, headSHA string, runner CommandRunner) []DevPRCheck {
	checks, _ := restCheckRunsForCommitWithAvailability(repo, headSHA, runner)
	return checks
}

func restCheckRunsForCommitWithAvailability(repo RepoRef, headSHA string, runner CommandRunner) ([]DevPRCheck, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/commits/%s/check-runs", repo.FullName(), headSHA), "-X", "GET", "-f", "per_page=100", "-f", "filter=all", "--paginate", "--slurp")
	if err != nil {
		return nil, false
	}
	payloads, ok := parseCheckRunsPages(out)
	if !ok {
		return nil, false
	}
	checks := []DevPRCheck{}
	workflowRuns := map[int]restWorkflowRun{}
	for _, payload := range payloads {
		for _, check := range payload.CheckRuns {
			workflow := ""
			if check.App != nil {
				workflow = check.App.Name
			}
			result := DevPRCheck{
				Name:        check.Name,
				Workflow:    workflow,
				Status:      strings.ToUpper(check.Status),
				Conclusion:  strings.ToUpper(check.Conclusion),
				URL:         check.HTMLURL,
				CompletedAt: strings.TrimSpace(check.CompletedAt),
				State:       classifyDevPRCheck(check.Status, check.Conclusion),
			}
			if check.App != nil {
				result.AppID = check.App.ID
				result.AppSlug = strings.TrimSpace(check.App.Slug)
			}
			if runID := githubActionsRunID(check.HTMLURL); isGitHubActionsCheck(result) && runID > 0 {
				run, ok := workflowRuns[runID]
				if !ok {
					run, ok = fetchWorkflowRun(repo, runID, runner)
					if ok {
						workflowRuns[runID] = run
					}
				}
				if ok {
					result.WorkflowID = run.WorkflowID
					result.HeadSHA = strings.TrimSpace(run.HeadSHA)
					result.runID = runID
					result.runNumber = run.RunNumber
					result.runEvent = strings.TrimSpace(run.Event)
				}
			}
			checks = append(checks, result)
		}
	}
	checks = latestWorkflowAttemptChecks(repo, checks, headSHA, runner)
	return markSupersededSeparateRuns(checks, headSHA), true
}

func parseCheckRunsPages(out []byte) ([]restCheckRuns, bool) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil, false
	}
	var payloads []restCheckRuns
	switch trimmed[0] {
	case '{':
		payload, ok := parseCheckRunsPage(trimmed)
		if !ok {
			return nil, false
		}
		payloads = []restCheckRuns{payload}
	case '[':
		var pages []json.RawMessage
		if json.Unmarshal(trimmed, &pages) != nil || len(pages) == 0 {
			return nil, false
		}
		payloads = make([]restCheckRuns, 0, len(pages))
		for _, pageRaw := range pages {
			page := bytes.TrimSpace(pageRaw)
			if len(page) == 0 || page[0] != '{' {
				return nil, false
			}
			payload, ok := parseCheckRunsPage(page)
			if !ok {
				return nil, false
			}
			payloads = append(payloads, payload)
		}
	default:
		return nil, false
	}
	totalItems := 0
	var totalCount *int
	for _, payload := range payloads {
		totalItems += len(payload.CheckRuns)
		if payload.TotalCount == nil {
			continue
		}
		if totalCount != nil && *totalCount != *payload.TotalCount {
			return nil, false
		}
		totalCount = payload.TotalCount
	}
	if totalCount != nil && *totalCount != totalItems {
		return nil, false
	}
	return payloads, true
}

func parseCheckRunsPage(raw []byte) (restCheckRuns, bool) {
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil {
		return restCheckRuns{}, false
	}
	checksRaw, ok := root["check_runs"]
	if !ok {
		return restCheckRuns{}, false
	}
	trimmed := bytes.TrimSpace(checksRaw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return restCheckRuns{}, false
	}
	var items []json.RawMessage
	if json.Unmarshal(trimmed, &items) != nil {
		return restCheckRuns{}, false
	}
	for _, item := range items {
		t := bytes.TrimSpace(item)
		if len(t) == 0 || t[0] != '{' {
			return restCheckRuns{}, false
		}
	}
	var payload restCheckRuns
	if json.Unmarshal(raw, &payload) != nil {
		return restCheckRuns{}, false
	}
	payload.TotalCount = nil
	if rawTotal, exists := root["total_count"]; exists {
		totalTrim := bytes.TrimSpace(rawTotal)
		if bytes.Equal(totalTrim, []byte("null")) {
			return restCheckRuns{}, false
		}
		var total int
		if json.Unmarshal(totalTrim, &total) != nil || total < 0 {
			return restCheckRuns{}, false
		}
		payload.TotalCount = &total
	}
	return payload, true
}

// Separate workflow runs on the same head (a re-triggered event, a manual
// re-dispatch) each leave their own check runs, and the commit endpoint returns
// all of them. Only the newest run of one stable check identity represents the
// current result, so older runs of that identity are marked superseded and stop
// blocking, while staying visible as history. Identity is the Actions app,
// workflow, triggering event and job name (which carries matrix values).
// Anything ambiguous or lacking run provenance is left as is, so it can still
// block. A newest failing, cancelled or pending run keeps blocking on its own.
// This is also the only way a cancelled check stops blocking: completion time
// alone never supersedes a cancellation.
func markSupersededSeparateRuns(checks []DevPRCheck, headSHA string) []DevPRCheck {
	type identity struct {
		appID, workflowID int
		event, name       string
	}
	groups := make(map[identity][]int)
	for index, check := range checks {
		if !isGitHubActionsCheck(check) || check.WorkflowID <= 0 || check.HeadSHA != headSHA || check.Name == "" ||
			check.runID <= 0 || check.runNumber <= 0 || check.runEvent == "" {
			continue
		}
		key := identity{appID: check.AppID, workflowID: check.WorkflowID, event: check.runEvent, name: check.Name}
		groups[key] = append(groups[key], index)
	}

	for _, indexes := range groups {
		if len(indexes) < 2 {
			continue
		}
		byRunNumber := make(map[int]int, len(indexes))
		latestNumber, latestRunID := 0, 0
		valid := true
		for _, index := range indexes {
			check := checks[index]
			if _, exists := byRunNumber[check.runNumber]; exists {
				valid = false // Same-name checks within one run (unresolved attempts, unnamed matrix) are ambiguous.
				break
			}
			byRunNumber[check.runNumber] = index
			if check.runNumber > latestNumber {
				latestNumber = check.runNumber
			}
			if check.runID > latestRunID {
				latestRunID = check.runID
			}
		}
		if !valid || checks[byRunNumber[latestNumber]].runID != latestRunID {
			continue // Run number and run id must agree on which run is newest.
		}
		for number, index := range byRunNumber {
			if number < latestNumber {
				checks[index].Superseded = true
				checks[index].State = supersededCheckState(checks[index])
			}
		}
	}
	return checks
}

func isGitHubActionsCheck(check DevPRCheck) bool {
	return check.AppID > 0 && strings.EqualFold(strings.TrimSpace(check.AppSlug), "github-actions")
}

func githubActionsRunID(rawURL string) int {
	parts := strings.Split(strings.TrimSpace(rawURL), "/")
	for index := 0; index+2 < len(parts); index++ {
		if parts[index] != "actions" || parts[index+1] != "runs" {
			continue
		}
		runID, err := strconv.Atoi(parts[index+2])
		if err == nil && runID > 0 {
			return runID
		}
	}
	return 0
}

func fetchWorkflowRun(repo RepoRef, runID int, runner CommandRunner) (restWorkflowRun, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/actions/runs/%d", repo.FullName(), runID))
	if err != nil {
		return restWorkflowRun{}, false
	}
	var run restWorkflowRun
	if err := json.Unmarshal(out, &run); err != nil || run.WorkflowID <= 0 || strings.TrimSpace(run.HeadSHA) == "" {
		return restWorkflowRun{}, false
	}
	return run, true
}

// The commit check-runs endpoint with filter=all includes jobs from previous
// attempts of the same Actions run. Job metadata, unlike the workflow run
// itself, identifies the attempt to which each check belongs.
func latestWorkflowAttemptChecks(repo RepoRef, checks []DevPRCheck, headSHA string, runner CommandRunner) []DevPRCheck {
	type context struct {
		runID, appID, workflowID int
		name                     string
	}
	groups := make(map[context][]int)
	for index, check := range checks {
		if !isGitHubActionsCheck(check) || check.WorkflowID <= 0 || check.HeadSHA != headSHA || check.Name == "" {
			continue
		}
		if runID := githubActionsRunID(check.URL); runID > 0 {
			key := context{runID: runID, appID: check.AppID, workflowID: check.WorkflowID, name: check.Name}
			groups[key] = append(groups[key], index)
		}
	}

	var drop []bool
	for key, indexes := range groups {
		if len(indexes) < 2 {
			continue
		}
		attempts := make(map[int]int, len(indexes))
		latest := 0
		valid := true
		for _, index := range indexes {
			jobID := githubActionsJobID(checks[index].URL)
			if jobID == 0 {
				valid = false
				break
			}
			out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/actions/jobs/%d", repo.FullName(), jobID))
			if err != nil {
				valid = false
				break
			}
			var job struct {
				ID         int    `json:"id"`
				RunID      int    `json:"run_id"`
				RunAttempt int    `json:"run_attempt"`
				HeadSHA    string `json:"head_sha"`
				Name       string `json:"name"`
			}
			if json.Unmarshal(out, &job) != nil || job.ID != jobID || job.RunID != key.runID ||
				job.RunAttempt <= 0 || job.HeadSHA != headSHA || job.Name != key.name {
				valid = false
				break
			}
			if _, exists := attempts[job.RunAttempt]; exists {
				valid = false // Same-name jobs within one attempt are ambiguous.
				break
			}
			attempts[job.RunAttempt] = index
			if job.RunAttempt > latest {
				latest = job.RunAttempt
			}
		}
		if !valid {
			continue // Missing or inconsistent provenance must not hide a blocker.
		}
		if drop == nil {
			drop = make([]bool, len(checks))
		}
		for attempt, index := range attempts {
			if attempt < latest {
				drop[index] = true
			}
		}
	}
	if drop == nil {
		return checks
	}
	effective := make([]DevPRCheck, 0, len(checks))
	for index, check := range checks {
		if !drop[index] {
			effective = append(effective, check)
		}
	}
	return effective
}

func githubActionsJobID(rawURL string) int {
	parts := strings.Split(strings.TrimSpace(rawURL), "/")
	if len(parts) < 2 || parts[len(parts)-2] != "job" {
		return 0
	}
	jobID, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || jobID <= 0 {
		return 0
	}
	return jobID
}

func restStatusesForCommit(repo RepoRef, headSHA string, runner CommandRunner) []DevPRCheck {
	checks, _ := restStatusesForCommitWithAvailability(repo, headSHA, runner)
	return checks
}

func restStatusesForCommitWithAvailability(repo RepoRef, headSHA string, runner CommandRunner) ([]DevPRCheck, bool) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/commits/%s/status", repo.FullName(), headSHA), "-X", "GET", "-f", "per_page=100", "--paginate", "--slurp")
	if err != nil {
		return nil, false
	}
	payload, ok := parseCombinedStatusPages(out)
	if !ok {
		return nil, false
	}
	checks := []DevPRCheck{}
	for _, status := range payload.Statuses {
		checkStatus, conclusion := restCommitStatusState(status.State)
		checks = append(checks, DevPRCheck{
			Name:       status.Context,
			Status:     checkStatus,
			Conclusion: conclusion,
			URL:        status.TargetURL,
			State:      classifyDevPRCheck(checkStatus, conclusion),
		})
	}
	return checks, true
}

func parseCombinedStatusPages(out []byte) (restCombinedStatus, bool) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return restCombinedStatus{}, false
	}
	var pageRaws []json.RawMessage
	switch trimmed[0] {
	case '{':
		pageRaws = []json.RawMessage{trimmed}
	case '[':
		var pages []json.RawMessage
		if json.Unmarshal(trimmed, &pages) != nil || len(pages) == 0 {
			return restCombinedStatus{}, false
		}
		pageRaws = pages
	default:
		return restCombinedStatus{}, false
	}
	combined := restCombinedStatus{}
	var totalCount *int
	type combinedStatusPageState struct {
		state  string
		states []string
	}
	pageStates := []combinedStatusPageState{}
	for _, pageRaw := range pageRaws {
		pageTrim := bytes.TrimSpace(pageRaw)
		if len(pageTrim) == 0 || pageTrim[0] != '{' {
			return restCombinedStatus{}, false
		}
		var root map[string]json.RawMessage
		if json.Unmarshal(pageTrim, &root) != nil {
			return restCombinedStatus{}, false
		}
		statusesRaw, ok := root["statuses"]
		if !ok {
			return restCombinedStatus{}, false
		}
		statusesTrim := bytes.TrimSpace(statusesRaw)
		if len(statusesTrim) == 0 || statusesTrim[0] != '[' {
			return restCombinedStatus{}, false
		}
		var items []json.RawMessage
		if json.Unmarshal(statusesTrim, &items) != nil {
			return restCombinedStatus{}, false
		}
		itemStates := make([]string, 0, len(items))
		for _, item := range items {
			t := bytes.TrimSpace(item)
			if len(t) == 0 || t[0] != '{' {
				return restCombinedStatus{}, false
			}
			var itemState struct {
				State string `json:"state"`
			}
			if json.Unmarshal(t, &itemState) != nil {
				return restCombinedStatus{}, false
			}
			state := strings.ToLower(strings.TrimSpace(itemState.State))
			switch state {
			case "pending", "success", "failure", "error":
				itemStates = append(itemStates, state)
			default:
				return restCombinedStatus{}, false
			}
		}
		if rawTotal, ok := root["total_count"]; ok {
			totalTrim := bytes.TrimSpace(rawTotal)
			if bytes.Equal(totalTrim, []byte("null")) {
				return restCombinedStatus{}, false
			}
			var total int
			if json.Unmarshal(totalTrim, &total) != nil || total < 0 {
				return restCombinedStatus{}, false
			}
			if totalCount != nil && *totalCount != total {
				return restCombinedStatus{}, false
			}
			totalCount = &total
		}
		if rawState, ok := root["state"]; ok {
			stateTrim := bytes.TrimSpace(rawState)
			if bytes.Equal(stateTrim, []byte("null")) {
				return restCombinedStatus{}, false
			}
			var state string
			if json.Unmarshal(stateTrim, &state) != nil {
				return restCombinedStatus{}, false
			}
			state = strings.ToLower(strings.TrimSpace(state))
			switch state {
			case "pending", "success", "failure", "error":
				pageStates = append(pageStates, combinedStatusPageState{state: state, states: itemStates})
			default:
				return restCombinedStatus{}, false
			}
		}
		var page restCombinedStatus
		if json.Unmarshal(pageTrim, &page) != nil {
			return restCombinedStatus{}, false
		}
		combined.Statuses = append(combined.Statuses, page.Statuses...)
	}
	if totalCount != nil && *totalCount != len(combined.Statuses) {
		return restCombinedStatus{}, false
	}
	combinedStates := make([]string, 0, len(combined.Statuses))
	for _, status := range combined.Statuses {
		combinedStates = append(combinedStates, strings.ToLower(strings.TrimSpace(status.State)))
	}
	for _, page := range pageStates {
		if !combinedStatusStateMatchesItems(page.state, page.states) && !combinedStatusStateMatchesItems(page.state, combinedStates) {
			return restCombinedStatus{}, false
		}
	}
	return combined, true
}

func combinedStatusStateMatchesItems(state string, states []string) bool {
	if len(states) == 0 {
		return state == "pending"
	}
	hasFailure := false
	hasPending := false
	allSuccess := true
	for _, item := range states {
		switch strings.ToLower(strings.TrimSpace(item)) {
		case "failure", "error":
			hasFailure = true
			allSuccess = false
		case "pending":
			hasPending = true
			allSuccess = false
		case "success":
		default:
			allSuccess = false
		}
	}
	if hasFailure {
		return state == "failure" || state == "error"
	}
	if hasPending {
		return state == "pending"
	}
	return allSuccess && state == "success"
}

func restCommitStatusState(state string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "success":
		return "COMPLETED", "SUCCESS"
	case "failure", "error":
		return "COMPLETED", "FAILURE"
	case "pending":
		return "PENDING", ""
	default:
		return "", ""
	}
}

func finalizeDevPRStatus(repo RepoRef, result DevPRStatusResult, runner CommandRunner) DevPRStatusResult {
	if result.PRNumber <= 0 || len(result.Checks) > 0 || result.ChecksUnavailable || strings.EqualFold(strings.TrimSpace(result.State), "MERGED") {
		return result
	}
	policy := resolveDevPRRequiredChecksPolicy(repo, strings.TrimSpace(result.Binding.BaseRef), runner)
	result.ChecksPolicy = &policy
	if policy.State == DevPRChecksPolicyNoRequired {
		result.Blockers = removeString(result.Blockers, "checks")
		result.Ready = len(result.Blockers) == 0
	}
	return result
}

func resolveDevPRRequiredChecksPolicy(repo RepoRef, baseRef string, runner CommandRunner) DevPRChecksPolicy {
	baseRef = strings.TrimSpace(baseRef)
	if baseRef == "" {
		return DevPRChecksPolicy{State: DevPRChecksPolicyUnknown, Source: "unavailable", Reason: "missing_base_ref"}
	}
	escapedBaseRef := url.PathEscape(baseRef)
	classicRequired, classicNone, classicReason := lookupClassicRequiredChecks(repo, escapedBaseRef, runner)
	rulesRequired, rulesNone, rulesReason := lookupRulesetRequiredChecks(repo, escapedBaseRef, runner)
	if len(classicRequired) > 0 || len(rulesRequired) > 0 {
		source := "branch_protection"
		required := classicRequired
		if len(rulesRequired) > 0 {
			if len(classicRequired) > 0 {
				source = "branch_protection+ruleset"
				required = normalizeRequiredCheckNames(append(append([]string(nil), classicRequired...), rulesRequired...))
			} else {
				source = "ruleset"
				required = rulesRequired
			}
		}
		return DevPRChecksPolicy{State: DevPRChecksPolicyRequired, Source: source, BaseRef: baseRef, RequiredChecks: required}
	}
	if classicNone && rulesNone {
		return DevPRChecksPolicy{State: DevPRChecksPolicyNoRequired, Source: "branch_protection+ruleset", BaseRef: baseRef}
	}
	reason := classicReason
	if reason == "" {
		reason = rulesReason
	}
	if reason == "" {
		reason = "policy_lookup_incomplete"
	}
	return DevPRChecksPolicy{State: DevPRChecksPolicyUnknown, Source: "unavailable", BaseRef: baseRef, Reason: reason}
}

func lookupClassicRequiredChecks(repo RepoRef, escapedBaseRef string, runner CommandRunner) ([]string, bool, string) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/branches/%s/protection", repo.FullName(), escapedBaseRef))
	if err == nil {
		required, none, ok := parseClassicRequiredChecks(out)
		if len(required) > 0 {
			return required, false, ""
		}
		if !ok {
			return nil, false, "invalid_branch_protection_response"
		}
		return required, none, ""
	}
	switch classifyRequiredChecksLookupError(err) {
	case "not_protected", "plan_unavailable":
		return nil, true, ""
	default:
		return nil, false, "branch_protection_lookup_failed"
	}
}

func lookupRulesetRequiredChecks(repo RepoRef, escapedBaseRef string, runner CommandRunner) ([]string, bool, string) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/rules/branches/%s", repo.FullName(), escapedBaseRef), "-X", "GET", "-f", "per_page=100", "--paginate", "--slurp")
	if err == nil {
		required, ok := parseRulesetRequiredChecks(out)
		if len(required) > 0 {
			return required, false, ""
		}
		if !ok {
			return nil, false, "invalid_rules_response"
		}
		return nil, true, ""
	}
	if classifyRequiredChecksLookupError(err) == "plan_unavailable" {
		return nil, true, ""
	}
	return nil, false, "rules_lookup_failed"
}

func parseClassicRequiredChecks(out []byte) ([]string, bool, bool) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, false
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(trimmed, &root) != nil {
		return nil, false, false
	}
	raw, ok := root["required_status_checks"]
	if !ok {
		return nil, false, false
	}
	rawTrim := bytes.TrimSpace(raw)
	if bytes.Equal(rawTrim, []byte("null")) {
		return nil, true, true
	}
	if len(rawTrim) == 0 || rawTrim[0] != '{' {
		return nil, false, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawTrim, &fields) != nil {
		return nil, false, false
	}
	contextsRaw, hasContexts := fields["contexts"]
	checksRaw, hasChecks := fields["checks"]
	if !hasContexts && !hasChecks {
		return nil, false, false
	}
	valid := true
	names := []string{}
	if hasContexts {
		trimmedContexts := bytes.TrimSpace(contextsRaw)
		if len(trimmedContexts) == 0 || trimmedContexts[0] != '[' {
			valid = false
		} else {
			var items []json.RawMessage
			if json.Unmarshal(trimmedContexts, &items) != nil {
				valid = false
			} else {
				for _, item := range items {
					var name string
					if json.Unmarshal(item, &name) != nil || strings.TrimSpace(name) == "" {
						valid = false
						continue
					}
					names = append(names, name)
				}
			}
		}
	}
	if hasChecks {
		trimmedChecks := bytes.TrimSpace(checksRaw)
		if len(trimmedChecks) == 0 || trimmedChecks[0] != '[' {
			valid = false
		} else {
			var items []json.RawMessage
			if json.Unmarshal(trimmedChecks, &items) != nil {
				valid = false
			} else {
				for _, item := range items {
					entryRaw := bytes.TrimSpace(item)
					if len(entryRaw) == 0 || entryRaw[0] != '{' {
						valid = false
						continue
					}
					var entry map[string]json.RawMessage
					if json.Unmarshal(entryRaw, &entry) != nil {
						valid = false
						continue
					}
					rawContext, ok := entry["context"]
					if !ok {
						valid = false
						continue
					}
					var name string
					if json.Unmarshal(rawContext, &name) != nil || strings.TrimSpace(name) == "" {
						valid = false
						continue
					}
					names = append(names, name)
				}
			}
		}
	}
	names = normalizeRequiredCheckNames(names)
	if !valid {
		return names, false, false
	}
	if len(names) > 0 {
		return names, false, true
	}
	return nil, true, true
}

func parseRulesetRequiredChecks(out []byte) ([]string, bool) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}
	var pages []json.RawMessage
	if json.Unmarshal(trimmed, &pages) != nil || len(pages) == 0 {
		return nil, false
	}
	valid := true
	names := []string{}
	for _, pageRaw := range pages {
		page := bytes.TrimSpace(pageRaw)
		if len(page) == 0 || page[0] != '[' {
			valid = false
			continue
		}
		var rules []json.RawMessage
		if json.Unmarshal(page, &rules) != nil {
			valid = false
			continue
		}
		for _, ruleRaw := range rules {
			ruleTrim := bytes.TrimSpace(ruleRaw)
			if len(ruleTrim) == 0 || ruleTrim[0] != '{' {
				valid = false
				continue
			}
			var rule map[string]json.RawMessage
			if json.Unmarshal(ruleTrim, &rule) != nil {
				valid = false
				continue
			}
			rawType, ok := rule["type"]
			if !ok {
				valid = false
				continue
			}
			var ruleType string
			if json.Unmarshal(rawType, &ruleType) != nil || strings.TrimSpace(ruleType) == "" {
				valid = false
				continue
			}
			if ruleType != "required_status_checks" {
				continue
			}
			rawParameters, ok := rule["parameters"]
			if !ok {
				valid = false
				continue
			}
			parametersTrim := bytes.TrimSpace(rawParameters)
			if len(parametersTrim) == 0 || parametersTrim[0] != '{' {
				valid = false
				continue
			}
			var parameters map[string]json.RawMessage
			if json.Unmarshal(parametersTrim, &parameters) != nil {
				valid = false
				continue
			}
			rawChecks, ok := parameters["required_status_checks"]
			if !ok {
				valid = false
				continue
			}
			checksTrim := bytes.TrimSpace(rawChecks)
			if len(checksTrim) == 0 || checksTrim[0] != '[' {
				valid = false
				continue
			}
			var checks []json.RawMessage
			if json.Unmarshal(checksTrim, &checks) != nil || len(checks) == 0 {
				valid = false
				continue
			}
			for _, checkRaw := range checks {
				checkTrim := bytes.TrimSpace(checkRaw)
				if len(checkTrim) == 0 || checkTrim[0] != '{' {
					valid = false
					continue
				}
				var check map[string]json.RawMessage
				if json.Unmarshal(checkTrim, &check) != nil {
					valid = false
					continue
				}
				rawContext, ok := check["context"]
				if !ok {
					valid = false
					continue
				}
				var name string
				if json.Unmarshal(rawContext, &name) != nil || strings.TrimSpace(name) == "" {
					valid = false
					continue
				}
				names = append(names, name)
			}
		}
	}
	return normalizeRequiredCheckNames(names), valid
}

func classifyRequiredChecksLookupError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "branch not protected") && strings.Contains(message, "http 404"):
		return "not_protected"
	case strings.Contains(message, "http 403") && (strings.Contains(message, "upgrade to github pro") || strings.Contains(message, "make this repository public")):
		return "plan_unavailable"
	default:
		return "unavailable"
	}
}

func normalizeRequiredCheckNames(names []string) []string {
	out := []string{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && !containsString(out, name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func devPRChecksPolicyAllowsNoChecks(policy *DevPRChecksPolicy) bool {
	if policy == nil {
		return false
	}
	return policy.State == DevPRChecksPolicyNoRequired || (policy.State == DevPRChecksPolicyUnknown && policy.Attested)
}

func cloneDevPRChecksPolicy(policy *DevPRChecksPolicy) *DevPRChecksPolicy {
	if policy == nil {
		return nil
	}
	copied := *policy
	copied.RequiredChecks = append([]string(nil), policy.RequiredChecks...)
	return &copied
}

func devPRCheckBlockers(checks []DevPRCheck) []string {
	if len(checks) == 0 {
		return []string{"checks"}
	}
	for _, check := range checks {
		if isNonBlockingCheckConclusion(check) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(check.State), "failing") {
			return []string{"checks"}
		}
	}
	for _, check := range checks {
		if isNonBlockingCheckConclusion(check) {
			continue
		}
		if strings.TrimSpace(check.State) == "" || strings.EqualFold(strings.TrimSpace(check.State), "unknown") {
			return []string{"checks"}
		}
	}
	for _, check := range checks {
		if isNonBlockingCheckConclusion(check) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(check.State), "pending") {
			return []string{"checks_pending"}
		}
	}
	return nil
}

func isNonBlockingCheckConclusion(check DevPRCheck) bool {
	conclusion := strings.ToLower(strings.TrimSpace(check.Conclusion))
	return conclusion == "skipped" || conclusion == "neutral"
}

func appendUniqueInts(values []int, next int) []int {
	for _, value := range values {
		if value == next {
			return values
		}
	}
	return append(values, next)
}

func DevPRStatusWithMissingPRRetry(repo RepoRef, issueNumber int, runner CommandRunner, attempts int, delay time.Duration) (DevPRStatusResult, error) {
	if attempts < 1 {
		attempts = 1
	}
	status, err := DevPRStatus(repo, issueNumber, runner)
	return retryDevPRStatusAfterMissing(repo, issueNumber, runner, status, attempts, delay, err)
}

func retryDevPRStatusAfterMissing(repo RepoRef, issueNumber int, runner CommandRunner, status DevPRStatusResult, attempts int, delay time.Duration, err error) (DevPRStatusResult, error) {
	if attempts < 1 {
		attempts = 1
	}
	if err != nil || !containsString(status.Blockers, "missing_linked_pr") || attempts == 1 {
		return status, err
	}
	status.LookupAttempts = 1
	for attempt := 2; attempt <= attempts; attempt++ {
		if delay > 0 {
			time.Sleep(delay)
		}
		next, err := DevPRStatus(repo, issueNumber, runner)
		if err != nil {
			return next, err
		}
		next.LookupAttempts = attempt
		if !containsString(next.Blockers, "missing_linked_pr") {
			return next, nil
		}
		status = next
	}
	return status, nil
}

func resolveDevPRBindingPolicy(repo RepoRef, issueNumber int, runner CommandRunner) devPRBindingPolicy {
	policy := devPRBindingPolicy{}
	out, err := runner.Run("gh", "issue", "view", strconv.Itoa(issueNumber), "--repo", repo.FullName(), "--json", "number,title,body")
	if err != nil {
		return policy
	}
	var raw struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	if json.Unmarshal(out, &raw) != nil || raw.Number != issueNumber {
		return policy
	}
	issue := devStartIssue{Number: raw.Number, Title: raw.Title, Body: raw.Body}
	return devPRBindingPolicyFromIssue(issue, runner, repo)
}

func devPRBindingPolicyFromIssue(issue devStartIssue, runner CommandRunner, repo RepoRef) devPRBindingPolicy {
	state := ParseTicketLifecycleState(issue.Body)
	policy := devPRBindingPolicy{RecordedWorkBranch: strings.TrimSpace(state.WorkBranch)}
	if runner == nil {
		return policy
	}
	resolved, err := resolveRepoBranchPolicy(repo, runner)
	if err == nil && resolved.Source == "config" && strings.TrimSpace(resolved.FeatureBranchPattern) != "" {
		policy.ResolvedWorkBranch = formatDevBranch(resolved.FeatureBranchPattern, issue.Number, issue.Title)
	}
	return policy
}

func applyDevPRBindingPolicy(status *DevPRStatusResult, issueNumber int, policy devPRBindingPolicy) {
	if status == nil || status.PRNumber == 0 {
		return
	}
	if strings.HasPrefix(status.Binding.Source, "ambiguous_") || status.Binding.Source == "closed_unmerged_pr" {
		status.Blockers = appendUniqueStrings(status.Blockers, "pr_binding")
		status.Ready = false
		return
	}
	status.Blockers = removeString(status.Blockers, "pr_binding")
	status.Binding = validateDevPRBinding(issueNumber, prSummary{
		State:       status.State,
		HeadRefName: status.Binding.HeadRef,
		BaseRefName: status.Binding.BaseRef,
	}, policy)
	status.Blockers = appendUniqueStrings(status.Blockers, status.Binding.Blockers...)
	status.Ready = len(status.Blockers) == 0
}

func removeString(values []string, target string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != target {
			result = append(result, value)
		}
	}
	return result
}

func validateDevPRBinding(issueNumber int, pr prSummary, policy devPRBindingPolicy) DevPRBinding {
	legacyExact := fmt.Sprintf("issue-%d", issueNumber)
	legacyPrefix := legacyExact + "-"
	expected := []string{}
	for _, branch := range []string{strings.TrimSpace(policy.RecordedWorkBranch), strings.TrimSpace(policy.ResolvedWorkBranch), legacyPrefix, legacyExact} {
		if branch != "" && !containsString(expected, branch) {
			expected = append(expected, branch)
		}
	}
	binding := DevPRBinding{
		Source:               "untrusted_branch",
		HeadRef:              strings.TrimSpace(pr.HeadRefName),
		BaseRef:              strings.TrimSpace(pr.BaseRefName),
		ExpectedHeadPrefixes: expected,
	}
	if strings.EqualFold(pr.State, "MERGED") {
		binding.Trusted = true
		binding.Source = "merged_delivery"
		return binding
	}
	if binding.HeadRef == "" {
		return binding
	}
	if policy.RecordedWorkBranch != "" && binding.HeadRef == strings.TrimSpace(policy.RecordedWorkBranch) {
		binding.Trusted = true
		binding.Source = "recorded_work_branch"
		return binding
	}
	if policy.ResolvedWorkBranch != "" && binding.HeadRef == strings.TrimSpace(policy.ResolvedWorkBranch) {
		binding.Trusted = true
		binding.Source = "branch_policy.feature_branch_pattern"
		return binding
	}
	if binding.HeadRef == legacyExact || strings.HasPrefix(binding.HeadRef, legacyPrefix) {
		binding.Trusted = true
		binding.Source = "legacy_issue_branch"
		return binding
	}
	// A branch name is useful context, not ticket ownership proof. A single PR
	// with a closing reference is already linked by GitHub; keep the naming
	// difference visible without blocking repositories that use another naming
	// convention.
	binding.Trusted = true
	binding.Source = "closing_reference"
	binding.Warnings = append(binding.Warnings, "branch_name_differs_from_suggestion")
	return binding
}

func classifyDevPRCheck(status string, conclusion string) string {
	if strings.EqualFold(conclusion, "failure") || strings.EqualFold(conclusion, "cancelled") || strings.EqualFold(conclusion, "timed_out") {
		return "failing"
	}
	if strings.EqualFold(status, "in_progress") || strings.EqualFold(status, "queued") || strings.EqualFold(status, "pending") {
		return "pending"
	}
	if strings.EqualFold(conclusion, "success") {
		return "passing"
	}
	if strings.EqualFold(conclusion, "neutral") {
		return "neutral"
	}
	if strings.EqualFold(conclusion, "skipped") {
		return "skipped"
	}
	return "unknown"
}

func supersededCheckState(check DevPRCheck) string {
	switch strings.ToLower(strings.TrimSpace(check.Conclusion)) {
	case "skipped":
		return "skipped"
	case "neutral":
		return "neutral"
	}
	if isSkippedOrNeutralCheckState(check.State) {
		return strings.ToLower(strings.TrimSpace(check.State))
	}
	return "passing"
}

var closingReferencePattern = regexp.MustCompile(`(?i)(?:^|[^\pL\pM\pN_])(?:close|closes|closed|fix|fixes|fixed|resolve|resolves|resolved)[[:space:]]+#([0-9]+)`)

func hasClosingKeyword(body string, issueNumber int) bool {
	needle := strconv.Itoa(issueNumber)
	for _, match := range closingReferencePattern.FindAllStringSubmatch(body, -1) {
		if match[1] == needle {
			return true
		}
	}
	return false
}

func extractPRNumber(url string) int {
	parts := strings.Split(strings.TrimSpace(url), "/")
	if len(parts) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(parts[len(parts)-1])
	return n
}
