package gira

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const DefaultDevBranchPattern = "issue-%d-%s"

type DevStartResult struct {
	Repo        string                     `json:"repo"`
	Issue       int                        `json:"issue"`
	Title       string                     `json:"title"`
	Branch      string                     `json:"branch"`
	Base        string                     `json:"base,omitempty"`
	DryRun      bool                       `json:"dry_run"`
	Created     bool                       `json:"created"`
	Checked     map[string]bool            `json:"checks"`
	Failures    map[string]string          `json:"failures,omitempty"`
	BranchReuse *DevStartBranchReuseCheck  `json:"branch_reuse,omitempty"`
	Preflight   *DevStartWorktreePreflight `json:"preflight,omitempty"`
}

// DevStartWorktreePreflight records the local context checked before a ticket
// start mutates branches. SuggestedWorktree is populated only when the target
// branch is already checked out in another clean linked worktree.
type DevStartWorktreePreflight struct {
	CurrentWorktree   string `json:"current_worktree,omitempty"`
	Dirty             bool   `json:"dirty"`
	ExpectedBranch    string `json:"expected_branch"`
	ReusableBranch    bool   `json:"reusable_branch"`
	SuggestedWorktree string `json:"suggested_worktree,omitempty"`
}

// DevStartBranchReuseCheck describes whether an existing local work branch is
// safe to reuse against the requested base. It is returned for dry-runs too so
// agents can repair stale history before ticket status is changed.
type DevStartBranchReuseCheck struct {
	ExistingLocalBranch bool     `json:"existing_local_branch"`
	BaseRef             string   `json:"base_ref"`
	MergeBase           string   `json:"merge_base,omitempty"`
	Ahead               int      `json:"ahead"`
	Behind              int      `json:"behind"`
	DuplicatePatches    []string `json:"duplicate_patches"`
	Safe                bool     `json:"safe"`
	Diagnostics         []string `json:"diagnostics"`
	Recovery            []string `json:"recovery"`
}

type DevStartOptions struct {
	Pattern              string
	Branch               string
	Base                 string
	DryRun               bool
	Force                bool
	RequireCleanWorktree bool
	validate             func(devStartIssue) error
}

type devStartIssue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	Body      string   `json:"body"`
	Labels    []string `json:"labels"`
	Milestone string   `json:"milestone,omitempty"`
	IsPR      bool     `json:"is_pr"`
}

func StartDevBranch(repo RepoRef, issueNumber int, pattern string, dryRun bool, force bool, runner CommandRunner) (DevStartResult, error) {
	return StartDevBranchWithOptions(repo, issueNumber, DevStartOptions{Pattern: pattern, DryRun: dryRun, Force: force}, runner)
}

func StartDevBranchWithOptions(repo RepoRef, issueNumber int, options DevStartOptions, runner CommandRunner) (DevStartResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	if issueNumber <= 0 {
		return DevStartResult{}, fmt.Errorf("issue must be > 0")
	}
	pattern := options.Pattern
	if strings.TrimSpace(pattern) == "" {
		pattern = DefaultDevBranchPattern
	}
	base := trimASCIIWhitespace(options.Base)
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return DevStartResult{}, err
	}
	branch := trimASCIIWhitespace(options.Branch)
	if branch == "" {
		branch = formatDevBranch(pattern, issue.Number, issue.Title)
	}
	if err := validateGitBranchPushName(branch); err != nil {
		return DevStartResult{}, fmt.Errorf("invalid work branch: %w", err)
	}
	result := DevStartResult{Repo: repo.FullName(), Issue: issue.Number, Title: issue.Title, Branch: branch, Base: base, DryRun: options.DryRun, Checked: map[string]bool{}, Failures: map[string]string{}}
	if options.validate != nil {
		if err := options.validate(issue); err != nil {
			return result, err
		}
	}

	result.Checked["issue_exists"] = true
	if issue.IsPR {
		result.Failures["issue_type"] = "pull_request"
		return result, fmt.Errorf("issue #%d resolves to a pull request", issueNumber)
	}
	result.Checked["issue_open"] = strings.EqualFold(issue.State, "open")
	if !result.Checked["issue_open"] && !options.Force {
		result.Failures["issue_open"] = "not_open"
		return result, fmt.Errorf("issue #%d is not open", issue.Number)
	}
	if hasTicketReadinessBlockedLabel(issue.Labels) {
		result.Failures["ready_label"] = "blocked"
		return result, fmt.Errorf("issue #%d is not ready for start: blocked; missing label status:ready; resolve blockers and set its status to status:ready before retrying", issue.Number)
	}
	result.Checked["ready_label"] = hasReadyLabel(issue.Labels)
	if !result.Checked["ready_label"] && !options.Force && !isStatuslessOpenIssue(issue.State, issue.Labels) {
		result.Failures["ready_label"] = "missing_status:ready"
		return result, fmt.Errorf("issue #%d is not ready for start: missing label status:ready; resolve blockers and set its status to status:ready before retrying", issue.Number)
	}

	if base != "" {
		if err := validateGitBranchPushName(base); err != nil {
			result.Failures["base_branch"] = "invalid"
			return result, fmt.Errorf("invalid base branch: %w", err)
		}
		if err := validateRemoteBranchExists("origin", base, runner); err != nil {
			result.Failures["base_branch"] = "missing"
			return result, err
		}
		result.Checked["base_branch_exists"] = true
	}

	localExists, err := gitLocalBranchExists(branch, runner)
	if err != nil {
		return result, err
	}
	result.Checked["local_branch_absent_or_reusable"] = true
	if localExists && base != "" {
		reuse, reuseErr := inspectExistingBranchReuse(branch, base, runner)
		result.BranchReuse = &reuse
		result.Checked["branch_reuse_preflight"] = reuseErr == nil && reuse.Safe
		if reuseErr != nil {
			result.Failures["branch_reuse"] = "preflight_unavailable"
			return result, reuseErr
		}
		if !reuse.Safe {
			result.Checked["local_branch_absent_or_reusable"] = false
			result.Failures["branch_reuse"] = strings.Join(reuse.Diagnostics, ",")
			return result, fmt.Errorf("unsafe branch reuse for %q: %s; %s", branch, strings.Join(reuse.Diagnostics, "; "), strings.Join(reuse.Recovery, "; "))
		}
	}

	remoteExists, err := gitRemoteBranchExists(branch, runner)
	if err != nil {
		return result, err
	}
	result.Checked["remote_branch_absent"] = !remoteExists
	if remoteExists && !localExists {
		result.Failures["branch_conflict"] = "remote_exists"
		return result, fmt.Errorf("branch conflict: remote branch %q already exists", branch)
	}

	if options.DryRun {
		return result, nil
	}

	if options.RequireCleanWorktree {
		preflight, err := inspectWorktreeBeforeBranchMutation(branch, localExists, result.BranchReuse, runner)
		result.Preflight = &preflight
		if err != nil {
			if preflight.Dirty {
				result.Failures["worktree"] = "dirty"
			} else {
				result.Failures["worktree"] = "preflight_unavailable"
			}
			return result, err
		}
	}
	if localExists {
		if _, err := runner.Run("git", "checkout", branch); err != nil {
			return result, err
		}
		return result, nil
	}

	args := []string{"checkout", "-b", branch}
	if base != "" {
		args = append(args, "origin/"+base)
	}
	if _, err := runner.Run("git", args...); err != nil {
		return result, err
	}
	result.Created = true
	return result, nil
}

func inspectExistingBranchReuse(branch string, base string, runner CommandRunner) (DevStartBranchReuseCheck, error) {
	baseRef := "origin/" + strings.TrimSpace(base)
	report := DevStartBranchReuseCheck{
		ExistingLocalBranch: true,
		BaseRef:             baseRef,
		DuplicatePatches:    []string{},
		Diagnostics:         []string{},
		Recovery:            []string{"rebase the branch onto " + baseRef, "recreate the work branch from " + baseRef},
	}
	mergeBase, err := runner.Run("git", "merge-base", branch, baseRef)
	if err != nil {
		return report, fmt.Errorf("inspect branch reuse for %q: merge base against %s is unavailable; fetch the requested base before retrying: %w", branch, baseRef, err)
	}
	report.MergeBase = strings.TrimSpace(string(mergeBase))
	counts, err := runner.Run("git", "rev-list", "--left-right", "--count", branch+"..."+baseRef)
	if err != nil {
		return report, fmt.Errorf("inspect branch reuse for %q: compare against %s: %w", branch, baseRef, err)
	}
	if _, err := fmt.Sscanf(strings.TrimSpace(string(counts)), "%d\t%d", &report.Ahead, &report.Behind); err != nil {
		return report, fmt.Errorf("inspect branch reuse for %q: parse ahead/behind %q: %w", branch, strings.TrimSpace(string(counts)), err)
	}
	cherry, err := runner.Run("git", "cherry", "-v", baseRef, branch)
	if err != nil {
		return report, fmt.Errorf("inspect branch reuse for %q: detect duplicate patches against %s: %w", branch, baseRef, err)
	}
	for _, line := range strings.Split(string(cherry), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "-" {
			report.DuplicatePatches = append(report.DuplicatePatches, fields[1])
		}
	}
	if report.Behind > 0 {
		report.Diagnostics = append(report.Diagnostics, fmt.Sprintf("behind_base=%d", report.Behind))
	}
	if report.Ahead > 0 {
		report.Diagnostics = append(report.Diagnostics, fmt.Sprintf("ahead_base=%d", report.Ahead))
	}
	if len(report.DuplicatePatches) > 0 {
		report.Diagnostics = append(report.Diagnostics, fmt.Sprintf("duplicate_patch_candidates=%d", len(report.DuplicatePatches)))
	}
	report.Safe = report.Behind == 0 && len(report.DuplicatePatches) == 0
	if report.Safe {
		report.Diagnostics = append(report.Diagnostics, "safe_reuse")
	}
	return report, nil
}

func fetchDevIssue(repo RepoRef, issueNumber int, runner CommandRunner) (devStartIssue, error) {
	output, err := runner.Run("gh", "api", "repos/"+repo.FullName()+"/issues/"+strconv.Itoa(issueNumber))
	if err != nil {
		return devStartIssue{}, fmt.Errorf("fetch issue: %w", err)
	}
	var raw struct {
		Number      int     `json:"number"`
		Title       string  `json:"title"`
		State       string  `json:"state"`
		Body        *string `json:"body"`
		PullRequest *any    `json:"pull_request"`
		Labels      []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Milestone *struct {
			Title string `json:"title"`
		} `json:"milestone"`
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return devStartIssue{}, fmt.Errorf("parse issue JSON: %w", err)
	}
	if raw.Number <= 0 {
		return devStartIssue{}, fmt.Errorf("parse issue JSON: missing or invalid issue number")
	}
	if raw.Number != issueNumber {
		return devStartIssue{}, fmt.Errorf("parse issue JSON: expected issue #%d, got #%d", issueNumber, raw.Number)
	}
	labels := make([]string, 0, len(raw.Labels))
	for _, label := range raw.Labels {
		labels = append(labels, label.Name)
	}
	body := ""
	if raw.Body != nil {
		body = *raw.Body
	}
	milestone := ""
	if raw.Milestone != nil {
		milestone = raw.Milestone.Title
	}
	return devStartIssue{Number: raw.Number, Title: raw.Title, State: raw.State, Body: body, Labels: labels, Milestone: milestone, IsPR: raw.PullRequest != nil}, nil
}

func hasReadyLabel(labels []string) bool {
	for _, label := range labels {
		if strings.EqualFold(strings.TrimSpace(label), "status:ready") {
			return true
		}
	}
	return false
}

func hasAnyStatusLabel(labels []string) bool {
	for _, label := range labels {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(label)), "status:") {
			return true
		}
	}
	return false
}

// isStatuslessOpenIssue treats an open issue created outside Gira without any
// status label as ready to start. Explicit status labels such as status:blocked
// still require their normal workflow path.
func isStatuslessOpenIssue(issueState string, labels []string) bool {
	return strings.EqualFold(strings.TrimSpace(issueState), "open") && !hasAnyStatusLabel(labels) && !hasTicketReadinessBlockedLabel(labels)
}

// IsStatuslessOpenIssue reports whether an open issue has no status or blocker
// label and may therefore use the normal ready-to-start path.
func IsStatuslessOpenIssue(issueState string, labels []string) bool {
	return isStatuslessOpenIssue(issueState, labels)
}

// HasTicketBlockerLabel reports whether labels include legacy or managed blocker labels.
func HasTicketBlockerLabel(labels []string) bool {
	return hasTicketReadinessBlockedLabel(labels)
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func formatDevBranch(pattern string, issue int, title string) string {
	title = strings.ToLower(strings.TrimSpace(title))
	title = nonAlnum.ReplaceAllString(title, "-")
	title = strings.Trim(title, "-")
	if title == "" {
		title = "issue"
	}
	if strings.Contains(pattern, "{number}") || strings.Contains(pattern, "{slug}") {
		formatted := strings.ReplaceAll(pattern, "{number}", strconv.Itoa(issue))
		return strings.ReplaceAll(formatted, "{slug}", title)
	}
	return fmt.Sprintf(pattern, issue, title)
}

func gitLocalBranchExists(branch string, runner CommandRunner) (bool, error) {
	if _, err := runner.Run("git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		if strings.Contains(err.Error(), "exit status 1") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func gitRemoteBranchExists(branch string, runner CommandRunner) (bool, error) {
	if err := validateGitBranchPushName(branch); err != nil {
		return false, err
	}
	out, err := runner.Run("git", "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		if isGitRemoteBranchAbsentError(err) {
			return false, nil
		}
		return false, err
	}
	_, ok := exactRemoteBranchHeadFromLSRemote(out, branch)
	return ok, nil
}

func validateRemoteBranchExists(remote string, branch string, runner CommandRunner) error {
	if err := validateGitRemoteName(remote); err != nil {
		return err
	}
	if err := validateGitBranchPushName(branch); err != nil {
		return fmt.Errorf("invalid base branch %q: %w", branch, err)
	}
	out, err := runner.Run("git", "ls-remote", "--exit-code", "--heads", remote, "refs/heads/"+branch)
	if err != nil {
		if isGitRemoteBranchAbsentError(err) {
			return fmt.Errorf("base branch %q does not exist on %s", branch, remote)
		}
		return fmt.Errorf("validate base branch %q on %s: %w", branch, remote, err)
	}
	if sha, ok := exactRemoteBranchHeadFromLSRemote(out, branch); !ok || sha == "" {
		return fmt.Errorf("base branch %q does not exist on %s", branch, remote)
	}
	return nil
}

func inspectWorktreeBeforeBranchMutation(branch string, localExists bool, reuse *DevStartBranchReuseCheck, runner CommandRunner) (DevStartWorktreePreflight, error) {
	preflight := DevStartWorktreePreflight{
		ExpectedBranch: branch,
		ReusableBranch: !localExists || (reuse != nil && reuse.Safe),
	}
	if out, err := runner.Run("git", "rev-parse", "--show-toplevel"); err == nil {
		preflight.CurrentWorktree = strings.TrimSpace(string(out))
	}
	out, err := runner.Run("git", "status", "--porcelain")
	if err != nil {
		return preflight, fmt.Errorf("check worktree before branch mutation: %w", err)
	}
	preflight.Dirty = strings.TrimSpace(string(out)) != ""
	if preflight.Dirty {
		preflight.SuggestedWorktree = findCleanLinkedWorktreeForBranch(branch, preflight.CurrentWorktree, runner)
		return preflight, fmt.Errorf("dirty worktree before branch mutation; commit, stash, or intentionally clear local changes before running ticket start")
	}
	return preflight, nil
}

func findCleanLinkedWorktreeForBranch(branch string, currentWorktree string, runner CommandRunner) string {
	out, err := runner.Run("git", "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	for _, record := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		var path, checkedOut string
		for _, line := range strings.Split(record, "\n") {
			if value, ok := strings.CutPrefix(line, "worktree "); ok {
				path = strings.TrimSpace(value)
			}
			if value, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				checkedOut = strings.TrimSpace(value)
			}
		}
		if path == "" || path == currentWorktree || checkedOut != branch {
			continue
		}
		status, statusErr := runner.Run("git", "-C", path, "status", "--porcelain")
		if statusErr == nil && strings.TrimSpace(string(status)) == "" {
			return path
		}
	}
	return ""
}
