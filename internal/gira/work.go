package gira

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const WorkStartResultSchemaVersion = "work-start-result/v1"
const WorkPRResultSchemaVersion = "work-pr-result/v1"

const (
	WorkStartExecutionPlanned               = "planned"
	WorkStartExecutionBlockedBeforeMutation = "blocked_before_mutation"
	WorkStartExecutionPartiallyApplied      = "partially_applied"
	WorkStartExecutionApplied               = "applied"
)

type WorkStartResult struct {
	SchemaVersion     string                     `json:"schema_version"`
	Repo              string                     `json:"repo"`
	Issue             int                        `json:"issue"`
	JiraKey           string                     `json:"jira_key,omitempty"`
	MirrorIssue       int                        `json:"mirror_issue,omitempty"`
	Title             string                     `json:"title"`
	Branch            string                     `json:"branch"`
	BaseBranch        string                     `json:"base_branch,omitempty"`
	BaseSource        string                     `json:"base_source,omitempty"`
	PolicyMode        string                     `json:"branch_policy_mode,omitempty"`
	BranchStrategy    string                     `json:"branch_strategy,omitempty"`
	BranchSource      string                     `json:"branch_source,omitempty"`
	BranchSelection   string                     `json:"branch_selection,omitempty"`
	SuggestedBranch   string                     `json:"suggested_branch,omitempty"`
	SelectionRequired bool                       `json:"selection_required,omitempty"`
	Policy            *ResolvedOperationPolicy   `json:"policy,omitempty"`
	TicketReadiness   *TicketReadinessReport     `json:"ticket_readiness,omitempty"`
	DryRun            bool                       `json:"dry_run"`
	Started           bool                       `json:"started"`
	ExecutionState    string                     `json:"execution_state"`
	CreatedBranch     bool                       `json:"created_branch"`
	Status            string                     `json:"status"`
	NextStatus        string                     `json:"next_status"`
	NextStep          string                     `json:"next_step,omitempty"`
	Checks            map[string]bool            `json:"checks"`
	BranchReuse       *DevStartBranchReuseCheck  `json:"branch_reuse,omitempty"`
	Preflight         *DevStartWorktreePreflight `json:"preflight,omitempty"`
	Approval          *ApprovalEvidence          `json:"approval,omitempty"`

	nextStatusLabel string
}

func EnsureWorkStartResultSchema(result *WorkStartResult) {
	if result == nil {
		return
	}
	if strings.TrimSpace(result.SchemaVersion) == "" {
		result.SchemaVersion = WorkStartResultSchemaVersion
	}
	if strings.TrimSpace(result.ExecutionState) == "" {
		if result.DryRun {
			result.ExecutionState = WorkStartExecutionPlanned
		} else if result.Started {
			result.ExecutionState = WorkStartExecutionApplied
		} else {
			result.ExecutionState = WorkStartExecutionBlockedBeforeMutation
		}
	}
}

type WorkStartOptions struct {
	DryRun       bool
	BaseOverride string
	// Branch accepts auto, new, current, or an existing branch name. The
	// legacy Create/Current/AdoptBranch fields remain supported for callers
	// compiled against the pre-unified interface.
	Branch      string
	Create      bool
	Current     bool
	AdoptBranch string
}

type WorkPRResult struct {
	Repo               string `json:"repo"`
	Issue              int    `json:"issue"`
	DryRun             bool   `json:"dry_run"`
	Draft              bool   `json:"draft"`
	PRNumber           int    `json:"pr_number,omitempty"`
	PRURL              string `json:"pr_url,omitempty"`
	Created            bool   `json:"created"`
	Status             string `json:"status"`
	NextStatus         string `json:"next_status"`
	Branch             string `json:"branch,omitempty"`
	BranchPush         string `json:"branch_push,omitempty"`
	PushRemote         string `json:"push_remote,omitempty"`
	LocalGit           string `json:"local_git,omitempty"`
	RecordedBase       string `json:"recorded_base,omitempty"`
	RecordedBaseSource string `json:"recorded_base_source,omitempty"`
	ActualBase         string `json:"actual_base,omitempty"`
	BaseMismatch       bool   `json:"base_mismatch,omitempty"`
	NextStep           string `json:"next_step,omitempty"`

	Blockers    []string          `json:"blockers"`
	Warnings    []string          `json:"warnings,omitempty"`
	Title       string            `json:"title,omitempty"`
	Body        string            `json:"body,omitempty"`
	ClosingBody string            `json:"closing_body"`
	Approval    *ApprovalEvidence `json:"approval,omitempty"`

	customTitle bool
	customBody  bool
}

// HasCustomPRMetadata reports whether the result was created with explicit
// title or body options instead of the generated defaults.
func (result WorkPRResult) HasCustomPRMetadata() bool {
	return result.customTitle || result.customBody
}

type WorkPROptions struct {
	DryRun bool
	Draft  bool
	Title  string
	Body   string
}

type WorkStatusResult struct {
	Command          string                    `json:"command,omitempty"`
	SchemaVersion    string                    `json:"schema_version,omitempty"`
	Repo             string                    `json:"repo"`
	Issue            int                       `json:"issue"`
	Title            string                    `json:"title"`
	State            string                    `json:"state"`
	Status           string                    `json:"status"`
	Labels           []string                  `json:"labels,omitempty"`
	Milestone        string                    `json:"milestone"`
	PRNumber         int                       `json:"pr_number,omitempty"`
	PRURL            string                    `json:"pr_url,omitempty"`
	PRState          string                    `json:"pr_state,omitempty"`
	PRLookupAttempts int                       `json:"pr_lookup_attempts,omitempty"`
	Blockers         []string                  `json:"blockers"`
	NextAction       string                    `json:"next_action"`
	NextStep         string                    `json:"next_step"`
	Branch           *TicketStatusBranch       `json:"branch,omitempty"`
	BranchPolicy     *TicketStatusBranchPolicy `json:"branch_policy,omitempty"`
	PullRequest      *TicketStatusPullRequest  `json:"pull_request,omitempty"`
	ChecksStatus     string                    `json:"checks_status,omitempty"`
	Checks           []DevPRCheck              `json:"checks,omitempty"`
	ChecksPolicy     *DevPRChecksPolicy        `json:"checks_policy,omitempty"`
	ReviewStatus     string                    `json:"review_status,omitempty"`
	ReviewPolicy     *FinishReviewPolicy       `json:"review_policy,omitempty"`
	ReviewEvidence   *FinishReviewEvidence     `json:"review_evidence,omitempty"`
	Evidence         *TicketStatusEvidence     `json:"evidence,omitempty"`
	Acceptance       *TicketStatusAcceptance   `json:"acceptance_criteria,omitempty"`
	ReleaseImpact    *TicketReleaseImpact      `json:"release_impact,omitempty"`
	Telemetry        *TicketStatusTelemetry    `json:"telemetry,omitempty"`
	Policy           *ResolvedOperationPolicy  `json:"policy,omitempty"`
	TicketReadiness  *TicketReadinessReport    `json:"ticket_readiness,omitempty"`
	PRReadiness      *PRReadinessReport        `json:"pr_readiness,omitempty"`
	Warnings         []string                  `json:"warnings,omitempty"`
}

type TicketStatusBranch struct {
	Expected     string `json:"expected"`
	Suggestion   string `json:"suggestion,omitempty"`
	BindingState string `json:"binding_state,omitempty"`
	Current      string `json:"current"`
	Trusted      bool   `json:"trusted"`
	Source       string `json:"source"`
}

type TicketStatusBranchPolicy struct {
	RecordedBase       string   `json:"recorded_base,omitempty"`
	RecordedBaseSource string   `json:"recorded_base_source,omitempty"`
	PolicyMode         string   `json:"policy_mode,omitempty"`
	StartMode          string   `json:"start_mode,omitempty"`
	BranchStrategy     string   `json:"branch_strategy,omitempty"`
	WorkBranch         string   `json:"work_branch,omitempty"`
	WorkBranchSource   string   `json:"work_branch_source,omitempty"`
	ActualPRBase       string   `json:"actual_pr_base,omitempty"`
	BaseMismatch       bool     `json:"base_mismatch"`
	Diagnostics        []string `json:"diagnostics"`
}

type TicketStatusPullRequest struct {
	Available        bool   `json:"available"`
	Number           int    `json:"number"`
	URL              string `json:"url"`
	State            string `json:"state"`
	Mergeable        string `json:"mergeable"`
	HeadRefName      string `json:"head_ref_name"`
	BaseRefName      string `json:"base_ref_name"`
	ReviewDecision   string `json:"review_decision"`
	IsDraft          bool   `json:"is_draft"`
	HeadSHA          string `json:"head_sha,omitempty"`
	BaseSHA          string `json:"base_sha,omitempty"`
	MergeCommitSHA   string `json:"merge_commit_sha,omitempty"`
	ClosingReference bool   `json:"closing_reference"`
}

type TicketStatusEvidence struct {
	ClosingReference bool     `json:"closing_reference"`
	BranchTrusted    bool     `json:"branch_trusted"`
	FinishReady      bool     `json:"finish_ready"`
	Sources          []string `json:"sources"`
}

type TicketStatusAcceptance struct {
	Status     string `json:"status"`
	Total      int    `json:"total"`
	Complete   int    `json:"complete"`
	Incomplete int    `json:"incomplete"`
}

type TicketStatusTelemetry struct {
	Required bool     `json:"required"`
	Present  bool     `json:"present"`
	Status   string   `json:"status"`
	Sources  []string `json:"sources"`
	Warnings []string `json:"warnings,omitempty"`
}

var workStatusMissingPRRetryAttempts = 3
var workStatusMissingPRRetryDelay = time.Second

const (
	ticketBaseTargetOverride = "override"
	ticketBaseSourceExplicit = "explicit --base"
)

type ticketStartBaseResolution struct {
	BaseBranch           string
	BaseSource           string
	PolicyMode           string
	Target               string
	WorkBranch           string
	WorkBranchSource     string
	FeatureBranchPattern string
	StartMode            string
}

func resolveTicketStartBase(repo RepoRef, issue devStartIssue, explicitBase string, runner CommandRunner) (ticketStartBaseResolution, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	if base := strings.TrimSpace(explicitBase); base != "" {
		policy, err := resolveRepoBranchPolicy(repo, runner)
		if err != nil {
			return ticketStartBaseResolution{}, err
		}
		if !branchPolicyAllowsBase(policy, base) {
			return ticketStartBaseResolution{}, fmt.Errorf("explicit base branch %q is not allowed by repository branch policy", base)
		}
		return ticketStartBaseResolution{
			BaseBranch:           base,
			BaseSource:           ticketBaseSourceExplicit,
			PolicyMode:           policy.Mode,
			Target:               ticketBaseTargetOverride,
			FeatureBranchPattern: configuredFeatureBranchPattern(policy),
			StartMode:            policy.StartMode,
		}, nil
	}
	recorded := ParseTicketLifecycleState(issue.Body)
	if strings.TrimSpace(recorded.BaseBranch) != "" {
		policy, err := resolveRepoBranchPolicy(repo, runner)
		if err != nil {
			return ticketStartBaseResolution{}, err
		}
		if err := validateRecordedTicketBase(policy, recorded); err != nil {
			return ticketStartBaseResolution{}, err
		}
		return recordedTicketStartBase(recorded), nil
	}
	policy, err := resolveRepoBranchPolicy(repo, runner)
	if err != nil {
		return ticketStartBaseResolution{}, err
	}
	target := strings.TrimSpace(policy.DefaultTarget)
	base := strings.TrimSpace(policy.Targets[target])
	if base == "" {
		base = strings.TrimSpace(policy.DefaultBase)
	}
	return ticketStartBaseResolution{
		BaseBranch:           base,
		BaseSource:           branchPolicyBaseSource(policy, target),
		PolicyMode:           policy.Mode,
		Target:               target,
		FeatureBranchPattern: configuredFeatureBranchPattern(policy),
		StartMode:            policy.StartMode,
	}, nil
}

func resolveTicketPRBase(repo RepoRef, issue devStartIssue, runner CommandRunner) (ticketStartBaseResolution, error) {
	base, recorded, err := resolveTicketPRBaseDeferred(repo, issue, runner)
	if err != nil {
		return ticketStartBaseResolution{}, err
	}
	if recorded {
		if err := validateRecordedTicketPRBase(repo, issue, runner); err != nil {
			return ticketStartBaseResolution{}, err
		}
	}
	return base, nil
}

func resolveTicketPRBaseDeferred(repo RepoRef, issue devStartIssue, runner CommandRunner) (ticketStartBaseResolution, bool, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	recorded := ParseTicketLifecycleState(issue.Body)
	if strings.TrimSpace(recorded.BaseBranch) != "" {
		return recordedTicketStartBase(recorded), true, nil
	}
	policy, err := resolveRepoBranchPolicy(repo, runner)
	if err != nil {
		return ticketStartBaseResolution{}, false, err
	}
	target := strings.TrimSpace(policy.DefaultTarget)
	base := strings.TrimSpace(policy.Targets[target])
	if base == "" {
		base = strings.TrimSpace(policy.DefaultBase)
	}
	return ticketStartBaseResolution{BaseBranch: base, BaseSource: branchPolicyBaseSource(policy, target), PolicyMode: policy.Mode, Target: target, FeatureBranchPattern: configuredFeatureBranchPattern(policy), StartMode: policy.StartMode}, false, nil
}

func validateRecordedTicketPRBase(repo RepoRef, issue devStartIssue, runner CommandRunner) error {
	recorded := ParseTicketLifecycleState(issue.Body)
	if strings.TrimSpace(recorded.BaseBranch) == "" {
		return nil
	}
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	policy, err := resolveRepoBranchPolicy(repo, runner)
	if err != nil {
		return err
	}
	return validateRecordedTicketBase(policy, recorded)
}

func recordedTicketStartBase(recorded TicketLifecycleState) ticketStartBaseResolution {
	source := strings.TrimSpace(recorded.BaseSource)
	if source == "" {
		source = "recorded_ticket_base"
	}
	startMode := strings.TrimSpace(recorded.StartMode)
	if startMode == "" {
		startMode = BranchStartModeLegacyCreate
	}
	return ticketStartBaseResolution{
		BaseBranch:       strings.TrimSpace(recorded.BaseBranch),
		BaseSource:       source,
		PolicyMode:       recorded.BranchPolicyMode,
		Target:           recorded.Target,
		WorkBranch:       strings.TrimSpace(recorded.WorkBranch),
		WorkBranchSource: strings.TrimSpace(recorded.WorkBranchSource),
		StartMode:        startMode,
	}
}

func validateRecordedTicketBase(policy ResolvedBranchPolicy, recorded TicketLifecycleState) error {
	base := strings.TrimSpace(recorded.BaseBranch)
	if !branchPolicyAllowsBase(policy, base) {
		return fmt.Errorf("recorded base branch %q is not allowed by repository branch policy", base)
	}
	target := strings.TrimSpace(recorded.Target)
	source := strings.TrimSpace(recorded.BaseSource)
	if target == ticketBaseTargetOverride && source == ticketBaseSourceExplicit {
		return nil
	}
	if target == "" {
		return nil
	}
	if mapped, ok := policy.Targets[target]; ok && strings.TrimSpace(mapped) != "" {
		if strings.TrimSpace(mapped) != base {
			return fmt.Errorf("recorded base branch %q does not match branch policy target %q (%q)", base, target, strings.TrimSpace(mapped))
		}
		return nil
	}
	switch target {
	case ticketBaseTargetOverride:
		return fmt.Errorf("recorded base branch %q uses override target without explicit base source", base)
	case "release":
		if branchPolicyPatternMatches(policy.ReleaseBranchPattern, base) {
			return nil
		}
		return fmt.Errorf("recorded base branch %q does not match branch policy release pattern %q", base, strings.TrimSpace(policy.ReleaseBranchPattern))
	case "hotfix":
		if branchPolicyPatternMatches(policy.HotfixBranchPattern, base) {
			return nil
		}
		return fmt.Errorf("recorded base branch %q does not match branch policy hotfix pattern %q", base, strings.TrimSpace(policy.HotfixBranchPattern))
	default:
		return fmt.Errorf("recorded base branch %q references unknown branch policy target %q", base, target)
	}
}

func branchPolicyBaseSource(policy ResolvedBranchPolicy, target string) string {
	parts := []string{"branch_policy"}
	if source := strings.TrimSpace(policy.ConfigSource); source != "" {
		parts = append(parts, source)
	}
	return strings.Join(append(parts, strings.TrimSpace(target)), ".")
}

func configuredFeatureBranchPattern(policy ResolvedBranchPolicy) string {
	if policy.Source != "config" {
		return ""
	}
	return strings.TrimSpace(policy.FeatureBranchPattern)
}

func applyPRBaseMismatch(result *WorkPRResult, expectedBase string, actualBase string) {
	result.RecordedBase = strings.TrimSpace(expectedBase)
	result.ActualBase = strings.TrimSpace(actualBase)
	if result.RecordedBase == "" || result.ActualBase == "" || result.RecordedBase == result.ActualBase {
		return
	}
	result.BaseMismatch = true
	result.Blockers = appendMissingWorkBlocker(result.Blockers, "pr_base_mismatch")
}

func resolveRepoBranchPolicy(repo RepoRef, runner CommandRunner) (ResolvedBranchPolicy, error) {
	defaultBranch := "main"
	if view, err := fetchRepoView(runner, repo); err == nil && view.DefaultBranchRef != nil && strings.TrimSpace(view.DefaultBranchRef.Name) != "" {
		defaultBranch = strings.TrimSpace(view.DefaultBranchRef.Name)
	} else if err != nil {
		return ResolvedBranchPolicy{}, fmt.Errorf("resolve GitHub default branch: %w", err)
	}
	config, source, err := loadBranchPolicyConfig(repo, runner)
	if err != nil {
		return ResolvedBranchPolicy{}, err
	}
	policy, err := ResolveBranchPolicy(config, defaultBranch)
	if err != nil {
		return ResolvedBranchPolicy{}, err
	}
	policy.ConfigSource = source
	return policy, nil
}

func loadBranchPolicyConfig(repo RepoRef, runner CommandRunner) (*BranchPolicyConfig, string, error) {
	config, err := loadLocalBranchPolicyConfig(repo, runner)
	if err != nil || config != nil {
		return config, "repo_local_contract", err
	}
	return loadRegisteredBranchPolicyConfig(repo)
}

func loadLocalBranchPolicyConfig(repo RepoRef, runner CommandRunner) (*BranchPolicyConfig, error) {
	paths := []string{DefaultInitConfigPath("."), ".gira/config.toml"}
	if output, err := runner.Run("git", "rev-parse", "--show-toplevel"); err == nil {
		root := strings.TrimSpace(string(output))
		if root != "" && root != "." {
			paths = append(paths, filepath.Join(root, ".gira", "config.yaml"), filepath.Join(root, ".gira", "config.toml"))
		}
	}
	seen := map[string]struct{}{}
	for _, path := range paths {
		clean := filepath.Clean(path)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		if _, err := os.Stat(clean); err != nil {
			continue
		}
		cfg, err := LoadInitConfig(clean)
		if err != nil {
			return nil, err
		}
		if configuredRepo := strings.TrimSpace(cfg.Repo); configuredRepo != "" {
			parsed, err := ParseRepoRef(configuredRepo)
			if err != nil || !sameRepoRef(parsed, repo) {
				continue
			}
		}
		if cfg.BranchPolicy != nil {
			return cfg.BranchPolicy, nil
		}
	}
	return nil, nil
}

func loadRegisteredBranchPolicyConfig(repo RepoRef) (*BranchPolicyConfig, string, error) {
	root, err := globalConfigRoot("")
	if err != nil {
		return nil, "", fmt.Errorf("resolve global branch policy registry: %w", err)
	}

	entry, err := LoadGlobalRepoRegistryEntry(root, repo)
	if err == nil {
		if entry.BranchPolicy != nil {
			return entry.BranchPolicy, "global_repo_registry", nil
		}
		if workspace := strings.TrimSpace(entry.Workspace.Name); workspace != "" {
			return loadWorkspaceBranchPolicyConfig(root, repo, workspace, true)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("load global repo branch policy: %w", err)
	}

	global, err := LoadGlobalConfig(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("load global branch policy config: %w", err)
	}
	workspace := strings.TrimSpace(global.DefaultWorkspace)
	if workspace == "" {
		return nil, "", nil
	}
	return loadWorkspaceBranchPolicyConfig(root, repo, workspace, false)
}

func loadWorkspaceBranchPolicyConfig(root string, repo RepoRef, workspace string, required bool) (*BranchPolicyConfig, string, error) {
	entry, err := LoadGlobalWorkspaceRegistryEntry(root, workspace)
	if err != nil {
		if !required && errors.Is(err, os.ErrNotExist) {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("load global workspace branch policy %q: %w", workspace, err)
	}
	if !workspaceConfigContainsRepo(entry.Workspace, repo) {
		if required {
			return nil, "", fmt.Errorf("global repo registry workspace %q does not contain %s", workspace, repo.FullName())
		}
		return nil, "", nil
	}
	if entry.BranchPolicy == nil {
		return nil, "", nil
	}
	return entry.BranchPolicy, "global_workspace_registry", nil
}

func workspaceConfigContainsRepo(workspace WorkspaceConfig, repo RepoRef) bool {
	for _, configured := range workspace.Repos {
		parsed, err := ParseRepoRef(configured)
		if err == nil && strings.EqualFold(parsed.FullName(), repo.FullName()) {
			return true
		}
	}
	return false
}

func StartWork(repo RepoRef, issueNumber int, dryRun bool, runner CommandRunner) (WorkStartResult, error) {
	return StartWorkWithOptions(repo, issueNumber, WorkStartOptions{DryRun: dryRun}, runner)
}

func StartWorkWithOptions(repo RepoRef, issueNumber int, options WorkStartOptions, runner CommandRunner) (WorkStartResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	if strings.TrimSpace(options.Branch) != "" && countWorkStartLegacyStrategies(options) > 0 {
		return WorkStartResult{}, fmt.Errorf("--branch cannot be combined with --create, --current, or --adopt")
	}
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return WorkStartResult{}, err
	}
	if issue.IsPR {
		return WorkStartResult{}, fmt.Errorf("issue #%d resolves to a pull request", issueNumber)
	}
	operationPolicy, err := ResolveRepoOperationPolicy(repo, runner)
	if err != nil {
		return WorkStartResult{}, fmt.Errorf("resolve operation policy for %s before ticket start: %w", repo.FullName(), err)
	}
	ticketReadiness := EvaluateTicketReadinessWithPolicy(issue.Body, issue.Labels, issue.State, operationPolicy)
	status := displayStatus(deriveStatus(issue.Labels).managed)
	alreadyStarted := status == "In progress"
	if alreadyStarted && !strings.EqualFold(issue.State, "open") {
		return WorkStartResult{}, fmt.Errorf("issue #%d is not open", issue.Number)
	}
	gate, err := loadWorkflowGate(repo)
	if err != nil {
		return WorkStartResult{}, err
	}
	statuslessReady := isStatuslessOpenIssue(issue.State, issue.Labels)
	nextStatusLabel := "status:in-progress"
	var startMove declaredStatusMove
	if gate.declared {
		if startMove, err = gate.moveForIssue("start", issue.Labels, issue.State); err != nil {
			if statuslessReady {
				return WorkStartResult{}, fmt.Errorf("%w; configure a declared start transition from a ready status in .gira/config.yaml before retrying", err)
			}
			return WorkStartResult{}, err
		}
		if strings.TrimSpace(startMove.label) != "" {
			nextStatusLabel = startMove.label
		}
	}
	initialNextStep := func(st string) string {
		if statuslessReady && isMissingWorkStatus(st) {
			return fmt.Sprintf("gira work start --repo %s --issue %d --dry-run", repo.FullName(), issueNumber)
		}
		return workStartNextStep(repo.FullName(), issueNumber, issue.State, st, options.DryRun)
	}
	explicitBlocked := hasTicketReadinessBlockedLabel(issue.Labels)
	if explicitBlocked || (!alreadyStarted && (!strings.EqualFold(issue.State, "open") || ((!hasReadyLabel(issue.Labels) && !statuslessReady) && operationPolicy.RequiresManagedDelivery()))) {
		start, startErr := StartDevBranchWithOptions(repo, issueNumber, DevStartOptions{Pattern: DefaultDevBranchPattern, DryRun: true}, runner)
		result := WorkStartResult{
			SchemaVersion:   WorkStartResultSchemaVersion,
			Repo:            repo.FullName(),
			Issue:           issueNumber,
			Title:           start.Title,
			Branch:          start.Branch,
			DryRun:          options.DryRun,
			Status:          status,
			NextStatus:      status,
			NextStep:        initialNextStep(status),
			Checks:          start.Checked,
			Preflight:       start.Preflight,
			ExecutionState:  WorkStartExecutionBlockedBeforeMutation,
			Policy:          &operationPolicy,
			TicketReadiness: &ticketReadiness,
			nextStatusLabel: nextStatusLabel,
		}
		if startErr != nil {
			err = startErr
		} else {
			switch {
			case explicitBlocked:
				err = fmt.Errorf("issue #%d is not ready for start: blocked; missing label status:ready; resolve blockers and set its status to status:ready before retrying", issueNumber)
			case !strings.EqualFold(issue.State, "open"):
				err = fmt.Errorf("issue #%d is not open", issue.Number)
			default:
				err = fmt.Errorf("issue #%d is not ready for start: missing label status:ready; resolve blockers and set its status to status:ready before retrying", issueNumber)
			}
		}
		if err != nil {
			if explicitBlocked {
				result.NextStep = fmt.Sprintf("resolve blockers and set status:ready, then gira work start --repo %s --issue %d --dry-run", repo.FullName(), issueNumber)
			} else if !strings.HasPrefix(strings.TrimSpace(result.NextStep), "gira adopt issues ") {
				result.NextStep = retryWorkStartNextStep(repo.FullName(), issueNumber)
			}
		}
		return result, err
	}

	base, err := resolveTicketStartBase(repo, issue, options.BaseOverride, runner)
	if err != nil {
		return WorkStartResult{}, err
	}
	pattern := strings.TrimSpace(base.FeatureBranchPattern)
	if pattern == "" {
		pattern = DefaultDevBranchPattern
	}
	if countWorkStartStrategies(options) > 1 {
		return WorkStartResult{}, fmt.Errorf("choose only one of --create, --current, or --adopt")
	}
	suggested := strings.TrimSpace(base.WorkBranch)
	if suggested == "" {
		suggested = formatDevBranch(pattern, issue.Number, issue.Title)
	}
	result := WorkStartResult{
		SchemaVersion:   WorkStartResultSchemaVersion,
		Repo:            repo.FullName(),
		Issue:           issueNumber,
		Title:           issue.Title,
		Branch:          suggested,
		BaseBranch:      base.BaseBranch,
		BaseSource:      base.BaseSource,
		PolicyMode:      base.PolicyMode,
		SuggestedBranch: suggested,
		DryRun:          options.DryRun,
		Status:          status,
		NextStatus:      status,
		NextStep:        initialNextStep(status),
		Checks:          map[string]bool{"issue_exists": true, "issue_open": true, "ready_label": hasReadyLabel(issue.Labels)},
		ExecutionState:  WorkStartExecutionBlockedBeforeMutation,
		Policy:          &operationPolicy,
		TicketReadiness: &ticketReadiness,
		nextStatusLabel: nextStatusLabel,
	}
	result.BranchSelection = strings.TrimSpace(options.Branch)
	if base.WorkBranch == "" && base.StartMode == BranchStartModeExplicit && strings.TrimSpace(options.Branch) == "" && !options.Create && !options.Current && strings.TrimSpace(options.AdoptBranch) == "" {
		result.BranchStrategy = "selection-required"
		result.SelectionRequired = true
		result.NextStep = explicitBranchSelectionNextStep(repo.FullName(), issueNumber)
		if options.DryRun {
			result.ExecutionState = WorkStartExecutionPlanned
			return result, nil
		}
		return result, fmt.Errorf("branch strategy is required: choose --branch auto|new|current|NAME, or --create, --current, or --adopt BRANCH")
	}

	strategy, selection, err := resolveWorkStartStrategy(options, base, runner)
	if err != nil {
		return result, err
	}
	if strategy == "create" || strategy == "current" || strategy == "adopt" {
		if err := validateWorkBranchRepository(repo, runner); err != nil {
			return result, err
		}
	}
	if strategy == "current" || strategy == "adopt" || strategy == "new" || strategy == "auto" {
		if err := validateRemoteBranchExists("origin", base.BaseBranch, runner); err != nil {
			return result, err
		}
		result.Checks["base_branch_exists"] = true
	}

	var start DevStartResult
	branchSource := strings.TrimSpace(base.WorkBranchSource)
	statusLabels := append([]string{}, issue.Labels...)
	lifecycleBody := issue.Body
	validateFreshIssue := func(fresh devStartIssue) error {
		if fresh.IsPR {
			return fmt.Errorf("issue #%d resolves to a pull request", fresh.Number)
		}
		if !strings.EqualFold(fresh.State, "open") {
			return fmt.Errorf("issue #%d is not open", fresh.Number)
		}
		statusLabels = append([]string{}, fresh.Labels...)
		if hasTicketReadinessBlockedLabel(fresh.Labels) {
			return fmt.Errorf("issue #%d is not ready for start: blocked; missing label status:ready; resolve blockers and set its status to status:ready before retrying", fresh.Number)
		}
		if !gate.declared && operationPolicy.RequiresManagedDelivery() && !strings.EqualFold(displayStatus(deriveStatus(fresh.Labels).managed), "In progress") && !hasReadyLabel(fresh.Labels) && !isStatuslessOpenIssue(fresh.State, fresh.Labels) {
			return fmt.Errorf("issue #%d is not ready for start: missing label status:ready; resolve blockers and set its status to status:ready before retrying", fresh.Number)
		}
		if gate.declared {
			freshMove, moveErr := gate.moveForIssue("start", fresh.Labels, fresh.State)
			if moveErr != nil {
				if isStatuslessOpenIssue(fresh.State, fresh.Labels) {
					return fmt.Errorf("%w; configure a declared start transition from a ready status in .gira/config.yaml before retrying", moveErr)
				}
				return moveErr
			}
			startMove = freshMove
			if label := strings.TrimSpace(freshMove.label); label != "" {
				nextStatusLabel = label
				result.nextStatusLabel = label
			}
		}
		lifecycleBody = fresh.Body
		return nil
	}
	switch strategy {
	case "current":
		branch, err := currentWorkBranch(runner)
		if err != nil {
			return result, err
		}
		if err := validateAdoptedWorkBranch(branch, base.BaseBranch, runner, false); err != nil {
			return result, err
		}
		if selection == "auto" {
			if other, ok := issueNumberFromWorkBranch(branch); ok && other != issueNumber {
				result.NextStep = fmt.Sprintf("switch to the base branch %s, or pass --branch new (or --current) to bind deliberately, then rerun `gira ticket start %d --apply`", base.BaseBranch, issueNumber)
				return result, fmt.Errorf("current branch %q belongs to ticket #%d; switch to the base branch %s or pass --branch new (or --current to bind this branch explicitly)", branch, other, base.BaseBranch)
			}
		}
		result.Branch = branch
		result.BranchStrategy = strategy
		result.BranchSelection = selection
		result.BranchSource = "current"
		branchSource = "current"
	case "adopt":
		branch := strings.TrimSpace(options.AdoptBranch)
		if branch == "" {
			branch = strings.TrimSpace(options.Branch)
		}
		if err := validateAdoptedWorkBranch(branch, base.BaseBranch, runner, true); err != nil {
			return result, err
		}
		result.Branch = branch
		result.BranchStrategy = strategy
		result.BranchSelection = selection
		result.BranchSource = "adopted"
		branchSource = "adopted"
	default:
		start, err = StartDevBranchWithOptions(repo, issueNumber, DevStartOptions{Pattern: pattern, Branch: base.WorkBranch, Base: base.BaseBranch, DryRun: options.DryRun, Force: alreadyStarted || (!operationPolicy.RequiresManagedDelivery() && strings.EqualFold(issue.State, "open") && !explicitBlocked), RequireCleanWorktree: true, validate: validateFreshIssue}, runner)
		result.Title = start.Title
		result.Branch = start.Branch
		result.CreatedBranch = start.Created
		result.Checks = start.Checked
		result.BranchReuse = start.BranchReuse
		result.Preflight = start.Preflight
		result.BranchStrategy = strategy
		result.BranchSelection = selection
		result.BranchSource = "generated"
		if branchSource == "" {
			branchSource = "generated"
		}
	}
	if err != nil {
		if result.Preflight != nil && result.Preflight.Dirty {
			result.NextStep = blockedWorkStartNextStep(repo.FullName(), issueNumber, result.Preflight)
		} else {
			result.NextStep = retryWorkStartNextStep(repo.FullName(), issueNumber)
		}
		return result, err
	}
	if strategy == "current" || strategy == "adopt" {
		freshIssue, freshErr := fetchDevIssue(repo, issueNumber, runner)
		if freshErr != nil {
			return result, freshErr
		}
		if err := validateFreshIssue(freshIssue); err != nil {
			if hasTicketReadinessBlockedLabel(freshIssue.Labels) {
				result.NextStep = fmt.Sprintf("resolve blockers and set status:ready, then gira work start --repo %s --issue %d --dry-run", repo.FullName(), issueNumber)
			} else {
				result.NextStep = retryWorkStartNextStep(repo.FullName(), issueNumber)
			}
			return result, err
		}
	}
	if options.DryRun {
		result.ExecutionState = WorkStartExecutionPlanned
		result.NextStatus = "In progress"
		if statuslessReady && isMissingWorkStatus(result.Status) {
			result.NextStep = workStartApprovalCommand(result, "gira work start", "--apply")
		}
		result.Approval = WorkStartApprovalEvidence(result, "gira work start")
		return result, nil
	}
	if err := recordTicketLifecycleState(repo, issueNumber, lifecycleBody, TicketLifecycleState{
		BaseBranch:       base.BaseBranch,
		BaseSource:       base.BaseSource,
		BranchPolicyMode: base.PolicyMode,
		StartMode:        base.StartMode,
		BranchStrategy:   result.BranchStrategy,
		Target:           base.Target,
		WorkBranch:       result.Branch,
		WorkBranchSource: branchSource,
	}, runner); err != nil {
		result.ExecutionState = WorkStartExecutionPartiallyApplied
		result.NextStep = partialWorkStartNextStep(repo.FullName(), issueNumber)
		return result, err
	}
	setStatus := func() error { return setIssueStatus(repo, issueNumber, statusLabels, "status:in-progress", runner) }
	if gate.declared {
		setStatus = func() error { return gate.setStatus(repo, issueNumber, statusLabels, startMove, runner) }
	}
	if err := setStatus(); err != nil {
		result.ExecutionState = WorkStartExecutionPartiallyApplied
		result.NextStep = partialWorkStartNextStep(repo.FullName(), issueNumber)
		return result, err
	}
	result.Status = "In progress"
	result.NextStatus = "In progress"
	result.NextStep = workStartNextStep(repo.FullName(), issueNumber, issue.State, result.Status, false)
	result.Started = true
	result.ExecutionState = WorkStartExecutionApplied
	return result, nil
}

func countWorkStartStrategies(options WorkStartOptions) int {
	return countWorkStartLegacyStrategies(options)
}

func countWorkStartLegacyStrategies(options WorkStartOptions) int {
	count := 0
	if options.Create {
		count++
	}
	if options.Current {
		count++
	}
	if strings.TrimSpace(options.AdoptBranch) != "" {
		count++
	}
	return count
}

// resolveWorkStartStrategy resolves both the unified --branch spelling and
// the compatibility flags. It deliberately decides auto before any branch
// mutation, so a non-base checkout is only bound and a base/detached checkout
// is safely created from the recorded remote base.
func resolveWorkStartStrategy(options WorkStartOptions, base ticketStartBaseResolution, runner CommandRunner) (string, string, error) {
	requested := strings.TrimSpace(options.Branch)
	if requested != "" {
		switch strings.ToLower(requested) {
		case "auto":
			current, err := currentWorkBranchOptional(runner)
			if err != nil {
				return "", "", err
			}
			if current != "" && current != strings.TrimSpace(base.BaseBranch) {
				if err := validateAdoptedWorkBranch(current, base.BaseBranch, runner, false); err != nil {
					return "", "", err
				}
				return "current", "auto", nil
			}
			return "create", "auto", nil
		case "new":
			return "create", "new", nil
		case "current":
			return "current", "current", nil
		default:
			return "adopt", requested, nil
		}
	}
	if options.Current {
		return "current", "", nil
	}
	if strings.TrimSpace(options.AdoptBranch) != "" {
		return "adopt", "", nil
	}
	if options.Create {
		return "create", "", nil
	}
	// A recorded work branch is authoritative for retries. Legacy configs
	// retain their historical create/reuse behavior; new presets default to
	// automatic selection.
	if strings.TrimSpace(base.WorkBranch) != "" || base.StartMode == BranchStartModeLegacyCreate {
		return "create", "", nil
	}
	current, err := currentWorkBranchOptional(runner)
	if err != nil {
		return "", "", err
	}
	if current != "" && current != strings.TrimSpace(base.BaseBranch) {
		if err := validateAdoptedWorkBranch(current, base.BaseBranch, runner, false); err != nil {
			return "", "", err
		}
		return "current", "auto", nil
	}
	return "create", "auto", nil
}

func currentWorkBranchOptional(runner CommandRunner) (string, error) {
	output, err := runner.Run("git", "branch", "--show-current")
	if err != nil {
		return "", fmt.Errorf("read current work branch: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// issueNumberFromWorkBranch extracts the issue number from generated work
// branch names such as issue-42-title or issue/42-title.
func issueNumberFromWorkBranch(branch string) (int, bool) {
	branch = strings.TrimSpace(branch)
	var rest string
	switch {
	case strings.HasPrefix(branch, "issue/"):
		rest = strings.TrimPrefix(branch, "issue/")
	case strings.HasPrefix(branch, "issue-"):
		rest = strings.TrimPrefix(branch, "issue-")
	default:
		return 0, false
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
	digits := rest
	if end >= 0 {
		digits = rest[:end]
		switch rest[end] {
		case '-', '/':
		default:
			return 0, false
		}
	}
	if digits == "" {
		return 0, false
	}
	number, err := strconv.Atoi(digits)
	if err != nil || number <= 0 {
		return 0, false
	}
	return number, true
}

func currentWorkBranch(runner CommandRunner) (string, error) {
	output, err := runner.Run("git", "branch", "--show-current")
	if err != nil {
		return "", fmt.Errorf("read current work branch: %w", err)
	}
	branch := strings.TrimSpace(string(output))
	if branch == "" {
		return "", fmt.Errorf("cannot adopt the current branch from a detached HEAD")
	}
	return branch, nil
}

func validateAdoptedWorkBranch(branch string, base string, runner CommandRunner, requireExisting bool) error {
	if err := validateGitBranchPushName(branch); err != nil {
		return fmt.Errorf("invalid adopted work branch: %w", err)
	}
	if branch == strings.TrimSpace(base) {
		return fmt.Errorf("cannot use resolved base branch %q as a work branch", base)
	}
	if !requireExisting {
		return nil
	}
	local, err := gitLocalBranchExists(branch, runner)
	if err != nil {
		return err
	}
	if local {
		return nil
	}
	remote, err := gitRemoteBranchExists(branch, runner)
	if err != nil {
		return err
	}
	if !local && !remote {
		return fmt.Errorf("cannot adopt work branch %q: it does not exist locally or on origin", branch)
	}
	return nil
}

// validateWorkBranchRepository prevents a --repo target from binding a local
// checkout that belongs to a different GitHub repository. Binding current or
// adopted branches does not perform a checkout or push, so the origin check is
// the safety boundary before lifecycle state or labels can be mutated.
func validateWorkBranchRepository(repo RepoRef, runner CommandRunner) error {
	output, err := runner.Run("git", "remote", "get-url", "origin")
	if err != nil {
		return fmt.Errorf("verify local repository before binding work branch: %w", err)
	}
	origin, err := ParseGitHubRemoteRepo(strings.TrimSpace(string(output)))
	if err != nil {
		return fmt.Errorf("verify local repository before binding work branch: %w", err)
	}
	if !sameRepoRef(origin, repo) {
		return fmt.Errorf("cannot bind work branch from local origin %q to target repo %q", origin.FullName(), repo.FullName())
	}
	return nil
}

func explicitBranchSelectionNextStep(repo string, issue int) string {
	return fmt.Sprintf("choose a branch strategy (auto, new, current, or NAME); preview: gira ticket start %d --repo %s --branch auto --dry-run", issue, repo)
}

func blockedWorkStartNextStep(repo string, issue int, preflight *DevStartWorktreePreflight) string {
	if preflight != nil && strings.TrimSpace(preflight.SuggestedWorktree) != "" {
		return fmt.Sprintf("cd %s && gira work start --repo %s --issue %d --dry-run", QuoteShellArg(preflight.SuggestedWorktree), repo, issue)
	}
	return fmt.Sprintf("clean the current worktree, then gira work start --repo %s --issue %d --dry-run", repo, issue)
}

func retryWorkStartNextStep(repo string, issue int) string {
	return fmt.Sprintf("resolve ticket start preflight failures, then gira work start --repo %s --issue %d --dry-run", repo, issue)
}

func partialWorkStartNextStep(repo string, issue int) string {
	return fmt.Sprintf("gira work status --repo %s --issue %d --json", repo, issue)
}

func OpenWorkPR(repo RepoRef, issueNumber int, dryRun bool, draft bool, runner CommandRunner) (WorkPRResult, error) {
	return OpenWorkPRWithOptions(repo, issueNumber, WorkPROptions{DryRun: dryRun, Draft: draft}, runner)
}

func OpenWorkPRWithOptions(repo RepoRef, issueNumber int, options WorkPROptions, runner CommandRunner) (WorkPRResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	dryRun, draft := options.DryRun, options.Draft
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return WorkPRResult{}, err
	}
	initialWorkBranch := recordedWorkBranchForPR(issue)
	base, recordedBase, err := resolveTicketPRBaseDeferred(repo, issue, runner)
	if err != nil {
		return WorkPRResult{}, err
	}
	baseValidated := false
	validateBase := func() error {
		if !recordedBase || baseValidated {
			return nil
		}
		if err := validateRecordedTicketPRBase(repo, issue, runner); err != nil {
			return err
		}
		baseValidated = true
		return nil
	}
	if recordedBase && !strings.EqualFold(strings.TrimSpace(issue.State), "closed") {
		// An open issue cannot reconcile to a completed ticket, so reject an
		// invalid historical base before reading or mutating PR state. Closed
		// tickets defer this check until terminal reconciliation is ruled out.
		if err := validateBase(); err != nil {
			return WorkPRResult{}, err
		}
	}
	status := displayStatus(deriveStatus(issue.Labels).managed)
	targetStatus := "In review"
	if draft {
		targetStatus = "In progress"
	}
	gate, err := loadWorkflowGate(repo)
	if err != nil {
		return WorkPRResult{}, err
	}
	prTitle := options.Title
	customTitle := strings.TrimSpace(prTitle) != ""
	if !customTitle {
		prTitle = fmt.Sprintf("feat: %s", issue.Title)
	}
	prBody := options.Body
	customBody := strings.TrimSpace(prBody) != ""
	if customBody {
		if !hasClosingKeyword(prBody, issueNumber) {
			return WorkPRResult{}, fmt.Errorf("PR body must include a closing reference for issue #%d, such as `Closes #%d`", issueNumber, issueNumber)
		}
	} else {
		prBody = releaseImpactPRBody(issueNumber, issue.Body)
	}
	if strings.ContainsRune(prTitle, '\x00') || strings.ContainsRune(prBody, '\x00') {
		return WorkPRResult{}, fmt.Errorf("PR title and body must not contain NUL bytes")
	}
	result := WorkPRResult{
		Repo:               repo.FullName(),
		Issue:              issueNumber,
		DryRun:             dryRun,
		Draft:              draft,
		Status:             status,
		NextStatus:         targetStatus,
		RecordedBase:       base.BaseBranch,
		RecordedBaseSource: base.BaseSource,
		Blockers:           []string{},
		Title:              prTitle,
		Body:               prBody,
		ClosingBody:        prBody,
		customTitle:        customTitle,
		customBody:         customBody,
	}

	prStatus, err := DevPRStatus(repo, issueNumber, runner)
	if err != nil {
		return result, err
	}
	applyDevPRBindingPolicy(&prStatus, issueNumber, devPRBindingPolicyFromIssue(issue, runner, repo))
	if prStatus.LookupIncomplete {
		result.Blockers = appendUniqueStrings(result.Blockers, "linked_pr_lookup_incomplete")
		return result, fmt.Errorf("linked PR discovery for issue #%d was incomplete; confirm linked PR state and retry", issueNumber)
	}
	if prStatus.PRNumber != 0 {
		if customTitle || customBody {
			result.Warnings = appendUniqueStrings(result.Warnings, "existing_linked_pr_metadata_unchanged")
		}
		result.Title = ""
		result.Body = ""
		result.ClosingBody = releaseImpactPRBody(issueNumber, issue.Body)
		result.customTitle = false
		result.customBody = false
		actualDraft := hasWorkBlocker(prStatus.Blockers, "draft")
		targetStatus = "In review"
		if actualDraft {
			targetStatus = "In progress"
		}
		result.Draft = actualDraft
		result.NextStatus = targetStatus
		result.PRNumber = prStatus.PRNumber
		result.PRURL = prStatus.PRURL
		result.Blockers = prStatus.Blockers
		if dryRun {
			if terminal, terminalErr := classifyWorkPRProviderPair(issue, prStatus); terminalErr != nil {
				result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(terminalErr))
				return result, terminalErr
			} else if terminal == workPRTerminalDone {
				result.Status = "Done"
				result.NextStatus = "Done"
				result.Blockers = []string{}
			} else {
				if err := validateExistingWorkPRBranchIdentity(issue, prStatus, initialWorkBranch); err != nil {
					return result, err
				}
				if err := validateBase(); err != nil {
					return result, err
				}
				applyPRBaseMismatch(&result, base.BaseBranch, prStatus.Binding.BaseRef)
			}
			if result.BaseMismatch {
				result.NextStep = correctPRBaseNextStep(repo, result.PRNumber, result.RecordedBase)
				return result, fmt.Errorf("existing PR base %q does not match recorded ticket base %q", result.ActualBase, result.RecordedBase)
			}
			if gate.declared && result.Status != "Done" {
				if _, err := gate.move(workPRTransitionName(actualDraft), issue.Labels); err != nil {
					result.Blockers = appendUniqueStrings(result.Blockers, workflowBlockerCode(err))
					return result, err
				}
			}
			result.Approval = WorkPRApprovalEvidence(result, "gira work pr")
			return result, nil
		}

		// A dry-run can be stale by the time its apply command runs. Re-read
		// both provider objects immediately before changing the issue label so
		// a merged/closed ticket cannot be moved back to in-review.
		freshIssue, freshPR, err := revalidateWorkPRProviderState(repo, issueNumber, prStatus.PRNumber, runner)
		if err != nil {
			result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(err))
			return result, err
		}
		terminal, terminalErr := classifyWorkPRProviderPair(freshIssue, freshPR)
		if terminalErr != nil {
			result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(terminalErr))
			result.PRNumber = freshPR.PRNumber
			result.PRURL = freshPR.PRURL
			return result, terminalErr
		}
		result.PRNumber = freshPR.PRNumber
		result.PRURL = freshPR.PRURL
		result.Blockers = append([]string(nil), freshPR.Blockers...)
		result.Draft = hasWorkBlocker(freshPR.Blockers, "draft")
		result.ActualBase = freshPR.Binding.BaseRef
		result.BaseMismatch = false
		if terminal == workPRTerminalDone {
			result.Status = "Done"
			result.NextStatus = "Done"
			result.Blockers = []string{}
			if err := setIssueStatus(repo, issueNumber, freshIssue.Labels, "status:done", runner); err != nil {
				return result, err
			}
			return result, nil
		}
		if err := validateExistingWorkPRBranchIdentity(freshIssue, freshPR, initialWorkBranch); err != nil {
			return result, err
		}
		freshBase, err := resolveTicketPRBase(repo, freshIssue, runner)
		if err != nil {
			return result, err
		}
		result.RecordedBaseSource = freshBase.BaseSource
		applyPRBaseMismatch(&result, freshBase.BaseBranch, freshPR.Binding.BaseRef)
		if result.BaseMismatch {
			result.NextStep = correctPRBaseNextStep(repo, result.PRNumber, result.RecordedBase)
			return result, fmt.Errorf("existing PR base %q does not match recorded ticket base %q", result.ActualBase, result.RecordedBase)
		}
		actualDraft = result.Draft
		targetStatus = "In review"
		if actualDraft {
			targetStatus = "In progress"
		}
		result.NextStatus = targetStatus
		if err := setWorkPRStatus(gate, repo, issueNumber, freshIssue.Labels, actualDraft, &result, runner); err != nil {
			return result, err
		}
		result.Status = targetStatus
		return result, nil
	}

	result.Blockers = prStatus.Blockers
	if _, terminalErr := classifyWorkPRProviderPair(issue, prStatus); terminalErr != nil {
		result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(terminalErr))
		return result, terminalErr
	}
	if err := validateBase(); err != nil {
		return result, err
	}
	if err := validateWorkPRPushRemote(repo, runner); err != nil {
		return result, err
	}
	if err := validateRemoteBranchExists("origin", base.BaseBranch, runner); err != nil {
		return result, err
	}
	if gate.declared {
		if _, err := gate.move(workPRTransitionName(draft), issue.Labels); err != nil {
			result.Blockers = appendUniqueStrings(result.Blockers, workflowBlockerCode(err))
			return result, err
		}
	}
	if dryRun {
		push, err := prepareWorkPRBranchPush(repo, issue, issueNumber, base.BaseBranch, dryRun, runner)
		applyWorkPRBranchPushResult(&result, push)
		if err != nil {
			return result, err
		}
		if push.Status == "planned" {
			result.Blockers = appendMissingWorkBlocker(result.Blockers, "branch_push_required")
		}
		result.Approval = WorkPRApprovalEvidence(result, "gira work pr")
		return result, nil
	}

	validateFreshIssueEligibility := func(freshIssue devStartIssue, pr DevPRStatusResult) error {
		if _, terminalErr := classifyWorkPRProviderPair(freshIssue, pr); terminalErr != nil {
			result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(terminalErr))
			return terminalErr
		}
		if gate.declared {
			if _, err := gate.move(workPRTransitionName(draft), freshIssue.Labels); err != nil {
				result.Blockers = appendUniqueStrings(result.Blockers, workflowBlockerCode(err))
				return err
			}
		}
		return nil
	}
	prePushIssue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return result, err
	}
	prePushWorkBranch := recordedWorkBranchForPR(prePushIssue)
	if prePushWorkBranch != initialWorkBranch {
		return result, fmt.Errorf("recorded work branch changed from %q to %q before branch publication; review the ticket and retry", initialWorkBranch, prePushWorkBranch)
	}
	if err := validateFreshIssueEligibility(prePushIssue, prStatus); err != nil {
		return result, err
	}
	prePushBase, err := resolveTicketPRBase(repo, prePushIssue, runner)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(prePushBase.BaseBranch) != strings.TrimSpace(base.BaseBranch) {
		currentOut, err := runner.Run("git", "branch", "--show-current")
		if err != nil {
			return result, fmt.Errorf("read current branch before PR create: %w", err)
		}
		currentBranch := strings.TrimSpace(string(currentOut))
		if currentBranch == "" {
			return result, fmt.Errorf("cannot create PR from detached HEAD; checkout the ticket branch, then run `gira ticket pr --apply`")
		}
		if currentBranch == strings.TrimSpace(base.BaseBranch) || currentBranch == strings.TrimSpace(prePushBase.BaseBranch) {
			return result, fmt.Errorf("refusing to create ticket PR from resolved base branch %s; choose a work branch before opening the PR", currentBranch)
		}
		if err := validateRemoteBranchExists("origin", prePushBase.BaseBranch, runner); err != nil {
			return result, err
		}
	}
	push, err := prepareWorkPRBranchPush(repo, prePushIssue, issueNumber, prePushBase.BaseBranch, dryRun, runner, base.BaseBranch)
	applyWorkPRBranchPushResult(&result, push)
	if err != nil {
		return result, err
	}

	preCreateIssue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return result, err
	}
	if err := validateFreshIssueEligibility(preCreateIssue, prStatus); err != nil {
		return result, err
	}
	preCreateBase, err := resolveTicketPRBase(repo, preCreateIssue, runner)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(push.Branch) == strings.TrimSpace(base.BaseBranch) || strings.TrimSpace(push.Branch) == strings.TrimSpace(preCreateBase.BaseBranch) {
		return result, fmt.Errorf("refusing to create ticket PR from resolved base branch %s; choose a work branch before opening the PR", push.Branch)
	}
	if strings.TrimSpace(preCreateBase.BaseBranch) != strings.TrimSpace(prePushBase.BaseBranch) {
		if err := validateRemoteBranchExists("origin", preCreateBase.BaseBranch, runner); err != nil {
			return result, err
		}
	}
	freshBranchOut, err := runner.Run("git", "branch", "--show-current")
	if err != nil {
		return result, fmt.Errorf("read current branch before PR create: %w", err)
	}
	currentBranch := strings.TrimSpace(string(freshBranchOut))
	if currentBranch == "" {
		return result, fmt.Errorf("cannot create PR from detached HEAD; checkout the ticket branch, then run `gira ticket pr --apply`")
	}
	if currentBranch != strings.TrimSpace(push.Branch) {
		return result, fmt.Errorf("refusing to create ticket PR: current branch %q does not match validated branch %q", currentBranch, push.Branch)
	}
	preCreatePR, err := DevPRStatus(repo, issueNumber, runner)
	if err != nil {
		return result, err
	}
	if preCreatePR.LookupIncomplete {
		result.Blockers = appendUniqueStrings(result.Blockers, "linked_pr_lookup_incomplete")
		return result, fmt.Errorf("linked PR discovery for issue #%d was incomplete; refusing to create a possibly duplicate PR", issueNumber)
	}
	if preCreatePR.PRNumber != 0 {
		result.PRNumber = preCreatePR.PRNumber
		result.PRURL = preCreatePR.PRURL
		result.Blockers = appendUniqueStrings(result.Blockers, "linked_pr_exists")
		return result, fmt.Errorf("linked PR #%d already exists for issue #%d; refusing to create a duplicate PR", preCreatePR.PRNumber, issueNumber)
	}
	// Linked-PR discovery can take time. Revalidate ticket eligibility, the
	// recorded base, and the checkout branch after discovery so a stale dry-run
	// or a concurrent provider change cannot produce an incorrect PR.
	finalIssue, err := fetchDevIssue(repo, issueNumber, runner)

	if err != nil {
		return result, err
	}
	finalWorkBranch := recordedWorkBranchForPR(finalIssue)
	if finalWorkBranch != prePushWorkBranch {
		return result, fmt.Errorf("recorded work branch changed from %q to %q during PR discovery; review the ticket and retry", prePushWorkBranch, finalWorkBranch)
	}
	if finalWorkBranch != "" && strings.TrimSpace(push.Branch) != finalWorkBranch {
		return result, fmt.Errorf("refusing to create ticket PR from branch %q; ticket records work branch %q", strings.TrimSpace(push.Branch), finalWorkBranch)
	}
	if err := validateFreshIssueEligibility(finalIssue, preCreatePR); err != nil {
		return result, err
	}
	finalBase, err := resolveTicketPRBase(repo, finalIssue, runner)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(push.Branch) == strings.TrimSpace(base.BaseBranch) || strings.TrimSpace(push.Branch) == strings.TrimSpace(finalBase.BaseBranch) {
		return result, fmt.Errorf("refusing to create ticket PR from resolved base branch %s; choose a work branch before opening the PR", push.Branch)
	}
	if strings.TrimSpace(finalBase.BaseBranch) != strings.TrimSpace(preCreateBase.BaseBranch) {
		if err := validateRemoteBranchExists("origin", finalBase.BaseBranch, runner); err != nil {
			return result, err
		}
	}
	finalBranchOut, err := runner.Run("git", "branch", "--show-current")
	if err != nil {
		return result, fmt.Errorf("read current branch before PR create: %w", err)
	}
	finalBranch := strings.TrimSpace(string(finalBranchOut))
	if finalBranch == "" {
		return result, fmt.Errorf("cannot create PR from detached HEAD; checkout the ticket branch, then run `gira ticket pr --apply`")
	}
	if finalBranch != strings.TrimSpace(push.Branch) {
		return result, fmt.Errorf("refusing to create ticket PR: current branch %q does not match validated branch %q", finalBranch, push.Branch)
	}
	finalHead, err := localBranchHeadSHA(push.Branch, runner)
	if err != nil {
		return result, err
	}
	if finalHead != push.Commit {
		return result, fmt.Errorf("refusing to create ticket PR: local head changed after branch publication; review commits and retry")
	}
	finalRemoteHead, err := liveRemoteBranchHeadSHA("origin", push.Branch, runner)
	if err != nil {
		return result, err
	}
	if finalRemoteHead == "" || finalRemoteHead != push.Commit {
		return result, fmt.Errorf("refusing to create ticket PR: remote branch %s/%s no longer matches validated commit after discovery; retry", "origin", push.Branch)
	}
	createTitle, createBody := "", ""
	if customTitle {
		createTitle = prTitle
	}
	if customBody {
		createBody = prBody
	}
	createdBase := finalBase
	result.RecordedBase = createdBase.BaseBranch
	result.RecordedBaseSource = createdBase.BaseSource
	opened, err := openDevPRForIssue(repo, issueNumber, finalIssue, DevPRCreateOptions{Draft: draft, Base: createdBase.BaseBranch, Head: push.Branch, Title: createTitle, Body: createBody}, runner)
	if err != nil {
		return result, err
	}
	result.Title = opened.Title
	result.Body = opened.Body
	result.ClosingBody = opened.Body
	result.PRNumber = opened.PRNumber
	result.PRURL = opened.PRURL
	result.ActualBase = opened.Base
	result.Created = true
	result.Blockers = []string{}
	if draft {
		result.Blockers = []string{"draft"}
	}

	// PR creation is also a race boundary: the provider may merge and close
	// the issue before this command gets to its status mutation.
	freshIssue, freshPR, err := revalidateWorkPRProviderState(repo, issueNumber, opened.PRNumber, runner)
	if err != nil {
		result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(err))
		return result, err
	}
	if freshPR.PRNumber != opened.PRNumber {
		return result, fmt.Errorf("created PR #%d but provider revalidation returned PR #%d; refusing to update issue status", opened.PRNumber, freshPR.PRNumber)
	}
	if strings.TrimSpace(freshPR.Binding.HeadRef) != strings.TrimSpace(push.Branch) || strings.TrimSpace(freshPR.HeadSHA) != strings.TrimSpace(push.Commit) {
		return result, fmt.Errorf("refusing to update issue status: PR #%d head %q@%q does not match published branch %q@%q", freshPR.PRNumber, strings.TrimSpace(freshPR.Binding.HeadRef), strings.TrimSpace(freshPR.HeadSHA), strings.TrimSpace(push.Branch), strings.TrimSpace(push.Commit))
	}
	freshWorkBranch := recordedWorkBranchForPR(freshIssue)
	if freshWorkBranch != finalWorkBranch {
		return result, fmt.Errorf("recorded work branch changed from %q to %q after PR creation; refusing to update issue status", finalWorkBranch, freshWorkBranch)
	}
	terminal, terminalErr := classifyWorkPRProviderPair(freshIssue, freshPR)
	if terminalErr != nil {
		result.Blockers = appendUniqueStrings(result.Blockers, workPRTerminalBlocker(terminalErr))
		return result, terminalErr
	}
	result.PRNumber = freshPR.PRNumber
	result.PRURL = freshPR.PRURL
	result.Blockers = append([]string(nil), freshPR.Blockers...)
	result.Draft = hasWorkBlocker(freshPR.Blockers, "draft")
	result.ActualBase = freshPR.Binding.BaseRef
	if terminal == workPRTerminalDone {
		result.Status = "Done"
		result.NextStatus = "Done"
		result.Blockers = []string{}
		if err := setIssueStatus(repo, issueNumber, freshIssue.Labels, "status:done", runner); err != nil {
			return result, err
		}
		return result, nil
	}
	freshBase, err := resolveTicketPRBase(repo, freshIssue, runner)
	if err != nil {
		return result, err
	}
	result.RecordedBaseSource = freshBase.BaseSource
	applyPRBaseMismatch(&result, freshBase.BaseBranch, freshPR.Binding.BaseRef)
	if result.BaseMismatch {
		result.NextStep = correctPRBaseNextStep(repo, result.PRNumber, result.RecordedBase)
		return result, fmt.Errorf("created PR base %q does not match recorded ticket base %q", result.ActualBase, result.RecordedBase)
	}
	actualDraft := result.Draft
	targetStatus = "In review"
	if actualDraft {
		targetStatus = "In progress"
	}
	result.NextStatus = targetStatus
	if err := setWorkPRStatus(gate, repo, issueNumber, freshIssue.Labels, actualDraft, &result, runner); err != nil {
		return result, err
	}
	result.Status = targetStatus
	return result, nil
}

const (
	workPRTerminalNormal = "normal"
	workPRTerminalDone   = "done"
)

type workPRTerminalError struct {
	Code   string
	Detail string
}

func (e *workPRTerminalError) Error() string {
	if strings.TrimSpace(e.Detail) == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

func workPRTerminalBlocker(err error) string {
	var terminalErr *workPRTerminalError
	if errors.As(err, &terminalErr) && terminalErr != nil && strings.TrimSpace(terminalErr.Code) != "" {
		return terminalErr.Code
	}
	return "terminal_state_ambiguous"
}

// classifyWorkPRProviderPair treats issue and PR state as one authoritative
// pairing. A status mutation is safe only for a known-open pair or for the
// convergent merged+closed terminal pair.
func classifyWorkPRProviderPair(issue devStartIssue, pr DevPRStatusResult) (string, error) {
	issueClosed := strings.EqualFold(strings.TrimSpace(issue.State), "closed")
	prState := strings.ToUpper(strings.TrimSpace(pr.State))

	if pr.PRNumber == 0 {
		if issueClosed {
			return "", &workPRTerminalError{Code: "terminal_state_mismatch", Detail: fmt.Sprintf("issue #%d is closed but its linked PR is unavailable", issue.Number)}
		}
		return workPRTerminalNormal, nil
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(pr.Binding.Source)), "ambiguous_") || strings.EqualFold(strings.TrimSpace(pr.Binding.Source), "closed_unmerged_pr") {
		return "", &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR #%d has ambiguous provider pairing", pr.PRNumber)}
	}
	if containsString(pr.Blockers, "pr_binding") && (prState == "MERGED" || prState == "CLOSED") {
		return "", &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR #%d has untrusted terminal binding", pr.PRNumber)}
	}

	switch prState {
	case "MERGED":
		if !pr.Binding.Trusted {
			return "", &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR #%d has no trusted merge binding", pr.PRNumber)}
		}
		if issueClosed {
			return workPRTerminalDone, nil
		}
		return "", &workPRTerminalError{Code: "terminal_state_mismatch", Detail: fmt.Sprintf("linked PR #%d is merged but issue #%d is %s", pr.PRNumber, issue.Number, strings.TrimSpace(issue.State))}
	case "OPEN":
		if issueClosed {
			return "", &workPRTerminalError{Code: "terminal_state_mismatch", Detail: fmt.Sprintf("issue #%d is closed but linked PR #%d is still open", issue.Number, pr.PRNumber)}
		}
		return workPRTerminalNormal, nil
	case "CLOSED":
		return "", &workPRTerminalError{Code: "terminal_state_mismatch", Detail: fmt.Sprintf("linked PR #%d is closed without merge evidence", pr.PRNumber)}
	default:
		return "", &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR #%d has unknown provider state %q", pr.PRNumber, pr.State)}
	}
}

func revalidateWorkPRProviderState(repo RepoRef, issueNumber int, knownPRNumber int, runner CommandRunner) (devStartIssue, DevPRStatusResult, error) {
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return devStartIssue{}, DevPRStatusResult{}, fmt.Errorf("revalidate ticket issue before PR status mutation: %w", err)
	}
	pr, err := DevPRStatusWithMissingPRRetry(repo, issueNumber, runner, 3, 0)
	if err != nil {
		return devStartIssue{}, DevPRStatusResult{}, fmt.Errorf("revalidate linked PR before issue status mutation: %w", err)
	}
	applyDevPRBindingPolicy(&pr, issueNumber, devPRBindingPolicyFromIssue(issue, runner, repo))
	if pr.LookupIncomplete {
		return issue, pr, &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR discovery was incomplete during final provider revalidation for issue #%d", issueNumber)}
	}
	if pr.PRNumber == 0 && knownPRNumber > 0 {
		// A newly-created PR can be absent from the closing-reference search
		// briefly. Read the exact provider object before failing closed rather
		// than treating search-index lag as a terminal mismatch.
		if raw, ok := fetchRESTPull(repo, knownPRNumber, runner); ok && raw.Number == knownPRNumber && hasClosingKeyword(raw.Body, issueNumber) {
			policy := devPRBindingPolicyFromIssue(issue, runner, repo)
			pr = devPRStatusFromRESTPull(repo, issueNumber, raw, policy, runner)
			applyDevPRBindingPolicy(&pr, issueNumber, policy)
		}
	}
	if pr.PRNumber == 0 {
		return issue, pr, &workPRTerminalError{Code: "terminal_state_ambiguous", Detail: fmt.Sprintf("linked PR #%d was not available during final provider revalidation", issueNumber)}
	}
	return issue, pr, nil
}

func recordedWorkBranchForPR(issue devStartIssue) string {
	return strings.TrimSpace(ParseTicketLifecycleState(issue.Body).WorkBranch)
}

func validateExistingWorkPRBranchIdentity(issue devStartIssue, pr DevPRStatusResult, expectedWorkBranch string) error {
	freshWorkBranch := recordedWorkBranchForPR(issue)
	if freshWorkBranch != expectedWorkBranch {
		return fmt.Errorf("recorded work branch changed from %q to %q; refusing to update issue status", expectedWorkBranch, freshWorkBranch)
	}
	if expectedWorkBranch == "" {
		return nil
	}
	headRef := strings.TrimSpace(pr.Binding.HeadRef)
	if headRef == "" {
		return fmt.Errorf("linked PR branch is unavailable; refusing to update issue status without recorded work branch %q match", expectedWorkBranch)
	}
	if headRef != expectedWorkBranch {
		return fmt.Errorf("linked PR branch %q does not match recorded work branch %q; refusing to update issue status", headRef, expectedWorkBranch)
	}
	return nil
}

func applyWorkPRBranchPushResult(result *WorkPRResult, push workPRBranchPush) {
	result.Branch = push.Branch
	result.BranchPush = push.Status
	result.PushRemote = push.Remote
	result.LocalGit = push.LocalGit
	result.Warnings = appendUniqueStrings(result.Warnings, push.Warnings...)
}

func GetWorkStatus(repo RepoRef, issueNumber int, runner CommandRunner) (WorkStatusResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	var issue devStartIssue
	var prStatus DevPRStatusResult
	var issueErr error
	var prErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		issue, issueErr = fetchDevIssue(repo, issueNumber, runner)
	}()
	go func() {
		defer wg.Done()
		prStatus, prErr = DevPRStatus(repo, issueNumber, runner)
	}()
	wg.Wait()
	if issueErr != nil {
		return WorkStatusResult{}, issueErr
	}
	if prErr != nil {
		return WorkStatusResult{}, prErr
	}
	if shouldRetryWorkStatusMissingPR(issue, prStatus) {
		prStatus, prErr = retryDevPRStatusAfterMissing(repo, issueNumber, runner, prStatus, workStatusMissingPRRetryAttempts, workStatusMissingPRRetryDelay, nil)
		if prErr != nil {
			return WorkStatusResult{}, prErr
		}
	}
	policy, err := ResolveRepoOperationPolicy(repo, runner)
	if err != nil {
		return WorkStatusResult{}, fmt.Errorf("resolve operation policy for %s: %w", repo.FullName(), err)
	}
	return workStatusFromIssueAndPRWithReviewEvidenceAndPolicy(repo, issueNumber, issue, prStatus, runner, policy), nil
}

func GetWorkStatusWithPRStatus(repo RepoRef, issueNumber int, prStatus DevPRStatusResult, runner CommandRunner) (WorkStatusResult, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	issue, err := fetchDevIssue(repo, issueNumber, runner)
	if err != nil {
		return WorkStatusResult{}, err
	}
	policy, err := ResolveRepoOperationPolicy(repo, runner)
	if err != nil {
		return WorkStatusResult{}, fmt.Errorf("resolve operation policy for %s: %w", repo.FullName(), err)
	}
	return workStatusFromIssueAndPRWithReviewEvidenceAndPolicy(repo, issueNumber, issue, prStatus, runner, policy), nil
}

func workStatusFromIssueAndPR(repo RepoRef, issueNumber int, issue devStartIssue, prStatus DevPRStatusResult) WorkStatusResult {
	return workStatusFromIssueAndPRWithReviewEvidenceAndPolicy(repo, issueNumber, issue, prStatus, nil, compatibilityManagedRequiredPolicy())
}

func workStatusFromIssueAndPRWithReviewEvidence(repo RepoRef, issueNumber int, issue devStartIssue, prStatus DevPRStatusResult, runner CommandRunner) WorkStatusResult {
	policy := compatibilityManagedRequiredPolicy()
	if runner != nil {
		if resolved, err := ResolveRepoOperationPolicy(repo, runner); err == nil {
			policy = resolved
		}
	}
	return workStatusFromIssueAndPRWithReviewEvidenceAndPolicy(repo, issueNumber, issue, prStatus, runner, policy)
}

func workStatusFromIssueAndPRWithReviewEvidenceAndPolicy(repo RepoRef, issueNumber int, issue devStartIssue, prStatus DevPRStatusResult, runner CommandRunner, operationPolicy ResolvedOperationPolicy) WorkStatusResult {
	applyDevPRBindingPolicy(&prStatus, issueNumber, devPRBindingPolicyFromIssue(issue, nil, repo))
	reviewPolicy := FinishReviewPolicy{Value: FinishReviewPolicyNotEvaluated, Source: "ticket_status_not_finish_eligible"}
	var review *FinishReviewEvidence
	status := displayStatus(deriveStatus(issue.Labels).managed)
	nextAction := nextWorkAction(issue.State, status, prStatus)
	if runner != nil && prStatus.PRNumber > 0 && strings.EqualFold(status, "In review") && (nextAction == "merge_when_policy_allows" || containsString(prStatus.Blockers, "review")) {
		reviewPolicy = resolveFinishReviewPolicy(repo, prStatus, runner)
		evidence := finishReviewEvidence(repo, prStatus, reviewPolicy, runner)
		review = &evidence
	}
	return workStatusFromIssueAndPRWithPreparedReview(repo, issueNumber, issue, prStatus, operationPolicy, reviewPolicy, review)
}

// workStatusFromIssueAndPRWithPreparedReview keeps status shaping identical to
// ticket status while allowing callers that already fetched review evidence to
// avoid repeating a provider read per child.
func workStatusFromIssueAndPRWithPreparedReview(repo RepoRef, issueNumber int, issue devStartIssue, prStatus DevPRStatusResult, operationPolicy ResolvedOperationPolicy, reviewPolicy FinishReviewPolicy, review *FinishReviewEvidence) WorkStatusResult {
	status := displayStatus(deriveStatus(issue.Labels).managed)
	nextAction := nextWorkAction(issue.State, status, prStatus)
	if review != nil && prStatus.PRNumber > 0 && strings.EqualFold(status, "In review") && (nextAction == "merge_when_policy_allows" || containsString(prStatus.Blockers, "review")) {
		if reviewPolicy.Value == FinishReviewPolicyNone || review.Blocker != "" || review.Status == "approved" || review.Status == "independent_recorded" {
			prStatus.Blockers = removeString(prStatus.Blockers, "review")
			nextAction = nextWorkAction(issue.State, status, prStatus)
			if review.Blocker != "" {
				prStatus.Blockers = appendUniqueStrings(prStatus.Blockers, review.Blocker)
				nextAction = nextWorkAction(issue.State, status, prStatus)
			}
		}
	}
	branchPolicy := ticketStatusBranchPolicy(issue, prStatus)
	if branchPolicy.BaseMismatch {
		prStatus.Blockers = appendMissingWorkBlocker(prStatus.Blockers, "pr_base_mismatch")
		nextAction = nextWorkAction(issue.State, status, prStatus)
	}
	if nextAction == "done" {
		status = "Done"
	} else if nextAction == "closed" && (status == "" || status == "null") {
		status = "Closed"
		prStatus.Blockers = nil
	}
	result := WorkStatusResult{
		Command:          "ticket status",
		SchemaVersion:    TicketStatusSchemaVersion,
		Repo:             repo.FullName(),
		Issue:            issueNumber,
		Title:            issue.Title,
		State:            issue.State,
		Status:           status,
		Labels:           append([]string(nil), issue.Labels...),
		Milestone:        issue.Milestone,
		PRNumber:         prStatus.PRNumber,
		PRURL:            prStatus.PRURL,
		PRState:          prStatus.State,
		PRLookupAttempts: prStatus.LookupAttempts,
		Blockers:         prStatus.Blockers,
		NextAction:       nextAction,
		Branch:           ticketStatusBranch(issue, prStatus),
		BranchPolicy:     branchPolicy,
		PullRequest:      ticketStatusPullRequest(prStatus),
		ChecksStatus:     ticketStatusChecksStatus(prStatus),
		Checks:           append([]DevPRCheck(nil), prStatus.Checks...),
		ChecksPolicy:     cloneDevPRChecksPolicy(prStatus.ChecksPolicy),
		ReviewStatus:     ticketStatusReviewStatusWithEvidence(prStatus, review),
		ReviewPolicy:     reviewPolicyPtr(reviewPolicy),
		ReviewEvidence:   review,
		Evidence:         ticketStatusEvidence(prStatus, nextAction),
		Acceptance:       ticketStatusAcceptance(issue.Body),
		ReleaseImpact:    ticketReleaseImpactPtr(ParseTicketReleaseImpact(issue.Body)),
		Telemetry:        ticketStatusTelemetry(issue.Body, issue.Labels),
		Policy:           &operationPolicy,
		TicketReadiness:  ticketStatusReadinessWithPolicy(issue, operationPolicy),
		Warnings:         ticketStatusWarnings(issue, prStatus),
	}
	result.NextStep = workStatusNextStep(result)
	prReadiness := EvaluatePRReadinessFromStatus(result)
	result.PRReadiness = &prReadiness
	return result
}

func ticketReleaseImpactPtr(impact TicketReleaseImpact) *TicketReleaseImpact {
	return &impact
}

func reviewPolicyPtr(policy FinishReviewPolicy) *FinishReviewPolicy { return &policy }

func shouldRetryWorkStatusMissingPR(issue devStartIssue, prStatus DevPRStatusResult) bool {
	return containsString(prStatus.Blockers, "missing_linked_pr") && strings.EqualFold(deriveStatus(issue.Labels).managed, "In review")
}

func ticketStatusBranch(issue devStartIssue, pr DevPRStatusResult) *TicketStatusBranch {
	state := ParseTicketLifecycleState(issue.Body)
	suggestion := formatDevBranch(DefaultDevBranchPattern, issue.Number, issue.Title)
	expected := strings.TrimSpace(state.WorkBranch)
	bindingState := "bound"
	if expected == "" {
		expected = suggestion
		bindingState = "unbound"
	}
	current := "unknown"
	source := "expected_from_issue_title"
	trusted := false
	if pr.Binding.HeadRef != "" {
		current = pr.Binding.HeadRef
		source = pr.Binding.Source
		trusted = pr.Binding.Trusted
	}
	return &TicketStatusBranch{Expected: expected, Suggestion: suggestion, BindingState: bindingState, Current: current, Trusted: trusted, Source: source}
}

func ticketStatusBranchPolicy(issue devStartIssue, pr DevPRStatusResult) *TicketStatusBranchPolicy {
	state := ParseTicketLifecycleState(issue.Body)
	report := &TicketStatusBranchPolicy{
		RecordedBase:       strings.TrimSpace(state.BaseBranch),
		RecordedBaseSource: strings.TrimSpace(state.BaseSource),
		PolicyMode:         strings.TrimSpace(state.BranchPolicyMode),
		StartMode:          strings.TrimSpace(state.StartMode),
		BranchStrategy:     strings.TrimSpace(state.BranchStrategy),
		WorkBranch:         strings.TrimSpace(state.WorkBranch),
		WorkBranchSource:   strings.TrimSpace(state.WorkBranchSource),
		ActualPRBase:       strings.TrimSpace(pr.Binding.BaseRef),
		Diagnostics:        []string{},
	}
	if report.RecordedBase == "" {
		report.Diagnostics = append(report.Diagnostics, "missing_recorded_base")
	}
	if report.PolicyMode == "" {
		report.Diagnostics = append(report.Diagnostics, "missing_branch_policy_mode")
	}
	if report.WorkBranch == "" {
		report.Diagnostics = append(report.Diagnostics, "missing_recorded_work_branch")
	} else if pr.Binding.HeadRef != "" && report.WorkBranch != pr.Binding.HeadRef {
		report.Diagnostics = append(report.Diagnostics, "branch_name_differs_from_suggestion")
	}
	if report.RecordedBase != "" && report.ActualPRBase != "" && report.RecordedBase != report.ActualPRBase {
		report.BaseMismatch = true
		report.Diagnostics = append(report.Diagnostics, "recorded_base_actual_pr_base_mismatch")
	}
	if len(report.Diagnostics) == 0 {
		report.Diagnostics = []string{}
	}
	return report
}

func ticketStatusPullRequest(pr DevPRStatusResult) *TicketStatusPullRequest {
	if pr.PRNumber == 0 {
		return &TicketStatusPullRequest{Available: false, State: "missing", Mergeable: "unknown", ReviewDecision: "unknown", HeadRefName: "unknown", BaseRefName: "unknown"}
	}
	return &TicketStatusPullRequest{
		Available:        true,
		Number:           pr.PRNumber,
		URL:              pr.PRURL,
		State:            valueOrUnknown(pr.State),
		Mergeable:        valueOrUnknown(pr.Mergeable),
		HeadRefName:      valueOrUnknown(pr.Binding.HeadRef),
		BaseRefName:      valueOrUnknown(pr.Binding.BaseRef),
		ReviewDecision:   valueOrUnknown(pr.ReviewDecision),
		IsDraft:          pr.IsDraft,
		HeadSHA:          pr.HeadSHA,
		BaseSHA:          pr.BaseSHA,
		MergeCommitSHA:   pr.MergeCommitSHA,
		ClosingReference: pr.ClosingReference,
	}
}

func ticketStatusChecksStatus(pr DevPRStatusResult) string {
	if len(pr.Checks) == 0 && devPRChecksPolicyAllowsNoChecks(pr.ChecksPolicy) {
		return "not_required"
	}
	if len(pr.Checks) == 0 {
		return "unknown"
	}
	if pr.ChecksUnavailable {
		return "unknown"
	}
	for _, check := range pr.Checks {
		if strings.EqualFold(strings.TrimSpace(check.Conclusion), "skipped") {
			continue
		}
		if strings.TrimSpace(check.State) == "" || strings.EqualFold(strings.TrimSpace(check.State), "unknown") {
			return "unknown"
		}
	}
	if containsString(pr.Blockers, "checks") {
		return "failed"
	}
	if containsString(pr.Blockers, "checks_pending") {
		return "pending"
	}
	return "passed"
}

func ticketStatusReviewStatus(pr DevPRStatusResult) string {
	return ticketStatusReviewStatusWithEvidence(pr, nil)
}

func ticketStatusReviewStatusWithEvidence(pr DevPRStatusResult, review *FinishReviewEvidence) string {
	if pr.PRNumber == 0 {
		return "missing"
	}
	if review != nil && review.Blocker != "" {
		return "blocked"
	}
	if review != nil && review.Status == "not_required" {
		return "not_required"
	}
	if review != nil && review.Status == "approved" {
		return "approved"
	}
	if review != nil && review.Status == "independent_recorded" {
		return "independent_recorded"
	}
	if containsString(pr.Blockers, "review") {
		return "blocked"
	}
	if strings.EqualFold(pr.ReviewDecision, "APPROVED") {
		return "approved"
	}
	if strings.TrimSpace(pr.ReviewDecision) == "" {
		return "unknown"
	}
	return strings.ToLower(pr.ReviewDecision)
}

func ticketStatusEvidence(pr DevPRStatusResult, nextAction string) *TicketStatusEvidence {
	sources := []string{}
	if pr.PRNumber > 0 {
		sources = append(sources, "closing_reference")
	}
	if pr.Binding.Trusted {
		sources = append(sources, "branch_binding")
	}
	if len(pr.Checks) > 0 {
		sources = append(sources, "checks")
	}
	if strings.TrimSpace(pr.ReviewDecision) != "" {
		sources = append(sources, "review_state")
	}
	if len(sources) == 0 {
		sources = append(sources, "none")
	}
	return &TicketStatusEvidence{
		ClosingReference: pr.PRNumber > 0,
		BranchTrusted:    pr.Binding.Trusted,
		FinishReady:      nextAction == "merge_when_policy_allows" || nextAction == "done",
		Sources:          sources,
	}
}

func ticketStatusAcceptance(body string) *TicketStatusAcceptance {
	report := &TicketStatusAcceptance{Status: "missing"}
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "- [") && !strings.HasPrefix(lower, "* [") {
			continue
		}
		if len(lower) < 5 || lower[1] != ' ' || lower[2] != '[' || lower[4] != ']' {
			continue
		}
		marker := lower[3]
		switch marker {
		case 'x':
			report.Total++
			report.Complete++
		case ' ':
			report.Total++
			report.Incomplete++
		}
	}
	if report.Total == 0 {
		return report
	}
	if report.Incomplete > 0 {
		report.Status = "incomplete"
	} else {
		report.Status = "complete"
	}
	return report
}

func ticketStatusTelemetry(body string, labels []string) *TicketStatusTelemetry {
	report := &TicketStatusTelemetry{
		Required: aiDeliveryTelemetryRequired(labels),
		Sources:  []string{},
	}
	lowerBody := strings.ToLower(body)
	if strings.Contains(lowerBody, "ai delivery telemetry") {
		report.Present = true
		report.Sources = append(report.Sources, "issue_body:ai_delivery_telemetry")
	}
	if extractProvenanceBlock(body) != "" {
		report.Present = true
		report.Sources = append(report.Sources, "issue_body:gira_provenance")
	}
	if !report.Present {
		report.Sources = append(report.Sources, "none")
	}
	switch {
	case report.Required && report.Present:
		report.Status = "present"
	case report.Required:
		report.Status = "missing"
		report.Warnings = append(report.Warnings, "missing_ai_delivery_telemetry")
	case report.Present:
		report.Status = "present"
	default:
		report.Status = "not_required"
	}
	return report
}

func aiDeliveryTelemetryRequired(labels []string) bool {
	for _, label := range labels {
		lower := strings.ToLower(strings.TrimSpace(label))
		if lower == "lane:agent" || lower == "lane:hybrid" {
			return true
		}
		if !strings.HasPrefix(lower, "agent:") {
			continue
		}
		switch strings.TrimPrefix(lower, "agent:") {
		case "worker", "codex", "gira", "reviewer":
			return true
		}
	}
	return false
}

func ticketStatusWarnings(issue devStartIssue, pr DevPRStatusResult) []string {
	warnings := []string{}
	if len(managedStatusLabels(issue.Labels)) > 1 {
		warnings = append(warnings, "multiple_status_labels")
	}
	if pr.PRNumber == 0 {
		warnings = append(warnings, "missing_linked_pr")
	}
	if acceptance := ticketStatusAcceptance(issue.Body); acceptance.Status == "missing" {
		warnings = append(warnings, "missing_acceptance_criteria")
	} else if acceptance.Status == "incomplete" {
		warnings = append(warnings, "incomplete_acceptance_criteria")
	}
	warnings = appendUniqueStrings(warnings, ticketReleaseImpactWarnings(issue.Body, issue.Labels)...)
	if telemetry := ticketStatusTelemetry(issue.Body, issue.Labels); len(telemetry.Warnings) > 0 {
		warnings = appendUniqueStrings(warnings, telemetry.Warnings...)
	}
	if containsString(pr.Blockers, "pr_binding") {
		warnings = append(warnings, "untrusted_pr_branch_binding")
	}
	warnings = appendUniqueStrings(warnings, pr.Binding.Warnings...)
	if branchPolicy := ticketStatusBranchPolicy(issue, pr); branchPolicy.BaseMismatch {
		warnings = append(warnings, "recorded_base_actual_pr_base_mismatch")
	}
	if len(warnings) == 0 {
		return []string{}
	}
	return warnings
}

func ticketReleaseImpactWarnings(body string, labels []string) []string {
	impact := ParseTicketReleaseImpact(body)
	if impact.Declared {
		return []string{}
	}
	if containsString(labels, "type:story") {
		return []string{"missing_release_impact"}
	}
	return []string{}
}

func ticketStatusReadiness(issue devStartIssue) *TicketReadinessReport {
	report := EvaluateTicketReadiness(issue.Body, issue.Labels, issue.State)
	return &report
}

func ticketStatusReadinessWithPolicy(issue devStartIssue, policy ResolvedOperationPolicy) *TicketReadinessReport {
	report := EvaluateTicketReadinessWithPolicy(issue.Body, issue.Labels, issue.State, policy)
	return &report
}

func setIssueStatus(repo RepoRef, issueNumber int, labels []string, targetLabel string, runner CommandRunner) error {
	existing := managedStatusLabels(labels)
	if len(existing) == 1 && strings.EqualFold(existing[0], targetLabel) {
		return nil
	}
	return replaceIssueStatusLabel(repo, issueNumber, existing, targetLabel, runner)
}

func workPRTransitionName(draft bool) string {
	if draft {
		return "draft"
	}
	return "review"
}

// workflowBlockerCode extracts the blocker code from a workflow gate error.
func workflowBlockerCode(err error) string {
	code, _, _ := strings.Cut(err.Error(), ":")
	return code
}

// setWorkPRStatus writes the review/draft status. Under a declared workflow the
// move is re-resolved from fresh labels and a missing path blocks the write.
func setWorkPRStatus(gate workflowGate, repo RepoRef, issueNumber int, labels []string, draft bool, result *WorkPRResult, runner CommandRunner) error {
	if !gate.declared {
		return setIssueStatus(repo, issueNumber, labels, statusLabelForDraft(draft), runner)
	}
	move, err := gate.move(workPRTransitionName(draft), labels)
	if err != nil {
		result.Blockers = appendUniqueStrings(result.Blockers, workflowBlockerCode(err))
		return err
	}
	return gate.setStatus(repo, issueNumber, labels, move, runner)
}

func statusLabelForDraft(draft bool) string {
	if draft {
		return "status:in-progress"
	}
	return "status:in-review"
}

func nextWorkAction(issueState string, status string, pr DevPRStatusResult) string {
	if strings.EqualFold(pr.State, "MERGED") {
		if !strings.EqualFold(issueState, "closed") {
			return "converge_completion_state"
		}
		return "done"
	}
	if pr.PRNumber > 0 && hasWorkBlocker(pr.Blockers, "pr_base_mismatch") {
		return "correct_pr_base"
	}
	if strings.EqualFold(issueState, "closed") {
		return "closed"
	}
	if pr.PRNumber == 0 {
		if status == "Blocked" {
			return "resolve_blockers"
		}
		if status == "Ready" {
			return "start_work"
		}
		if status == "In progress" {
			return "open_pr"
		}
		return "start_work"
	}
	for _, blocker := range pr.Blockers {
		switch blocker {
		case "pr_base_mismatch":
			return "correct_pr_base"
		case "draft":
			return "mark_pr_ready"
		case "review", "review_policy_not_configured", "review_policy_invalid", "review_policy_stale_base", "review_required_but_absent", "review_evidence_unavailable", "review_approval_stale", "review_changes_requested", "recorded_review_target_not_allowed", "recorded_review_invalid", "recorded_review_blocked", "recorded_review_stale":
			return "address_review"
		case "checks", "checks_pending":
			return "wait_for_checks"
		}
	}
	return "merge_when_policy_allows"
}

func hasWorkBlocker(blockers []string, target string) bool {
	for _, blocker := range blockers {
		if blocker == target {
			return true
		}
	}
	return false
}

type workPRBranchPush struct {
	Branch   string
	Remote   string
	Status   string
	LocalGit string
	Commit   string
	Warnings []string
}

func prepareWorkPRBranchPush(repo RepoRef, issue devStartIssue, issueNumber int, resolvedBase string, dryRun bool, runner CommandRunner, forbiddenBases ...string) (workPRBranchPush, error) {
	pushTarget, err := resolveWorkPRPushTarget(repo, runner)
	if err != nil {
		return workPRBranchPush{}, err
	}
	state := ParseTicketLifecycleState(issue.Body)
	expectedBranch := strings.TrimSpace(state.WorkBranch)
	if expectedBranch == "" {
		expectedBranch = formatDevBranch(DefaultDevBranchPattern, issue.Number, issue.Title)
	}
	currentOut, err := runner.Run("git", "branch", "--show-current")
	if err != nil {
		return workPRBranchPush{}, fmt.Errorf("read current branch before PR create: %w", err)
	}
	currentBranch := strings.TrimSpace(string(currentOut))
	if currentBranch == "" {
		return workPRBranchPush{}, fmt.Errorf("cannot create PR from detached HEAD; checkout the ticket branch, then run `gira ticket pr --apply`")
	}
	for _, forbidden := range append([]string{resolvedBase}, forbiddenBases...) {
		if currentBranch == strings.TrimSpace(forbidden) {
			return workPRBranchPush{}, fmt.Errorf("refusing to create ticket PR from resolved base branch %s; choose a work branch before opening the PR", currentBranch)
		}
	}
	if recordedWorkBranch := strings.TrimSpace(state.WorkBranch); recordedWorkBranch != "" && currentBranch != recordedWorkBranch {
		return workPRBranchPush{}, fmt.Errorf("current branch %q does not match recorded work branch %q", currentBranch, recordedWorkBranch)
	}
	const remote = "origin"
	if err := validateGitPushTarget(remote, currentBranch); err != nil {
		return workPRBranchPush{}, err
	}
	warnings := []string{}
	if currentBranch != expectedBranch && !strings.HasPrefix(currentBranch, fmt.Sprintf("issue-%d-", issueNumber)) {
		warnings = append(warnings, "branch_name_differs_from_suggestion")
	}
	localGit := fmt.Sprintf("git push --no-follow-tags %s <validated-commit>:refs/heads/<validated-ticket-branch>", remote)
	verifyCurrentBranch := func() error {
		out, err := runner.Run("git", "branch", "--show-current")
		if err != nil {
			return fmt.Errorf("read current branch before PR create: %w", err)
		}
		if branchNow := strings.TrimSpace(string(out)); branchNow != currentBranch {
			return fmt.Errorf("refusing to create ticket PR: current branch %q does not match validated branch %q", branchNow, currentBranch)
		}
		return nil
	}
	trackingRef, err := workPRRemoteTrackingRef(remote, currentBranch, runner)
	if err != nil {
		return workPRBranchPush{}, err
	}
	if symbolic, err := workPRTrackingRefIsSymbolic(trackingRef, runner); err != nil {
		return workPRBranchPush{}, err
	} else if symbolic {
		return workPRBranchPush{}, fmt.Errorf("remote-tracking ref %s is symbolic; refusing to modify it", trackingRef)
	}
	expectedUpstream := strings.TrimPrefix(trackingRef, "refs/remotes/")
	expectedTrackingOld := ""
	trackingOldKnown := false
	localHead := ""
	if upstreamOut, err := runner.Run("git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil {
		upstream := strings.TrimSpace(string(upstreamOut))
		if upstream == expectedUpstream {
			trackingSHA, trackingErr := localUpstreamTrackingSHA(runner)
			if trackingErr != nil {
				return workPRBranchPush{}, trackingErr
			}
			ahead, behind, divergenceErr := workBranchDivergenceFromUpstream(runner)
			if divergenceErr != nil {
				return workPRBranchPush{}, divergenceErr
			}
			liveSHA, liveErr := liveRemoteBranchHeadSHA(remote, currentBranch, runner)
			if liveErr != nil {
				return workPRBranchPush{}, liveErr
			}
			if liveSHA != "" {
				var headErr error
				localHead, headErr = localBranchHeadSHA(currentBranch, runner)
				if headErr != nil {
					return workPRBranchPush{}, headErr
				}
				if liveSHA == localHead {
					skipped := workPRBranchPush{Branch: currentBranch, Remote: remote, Status: "skipped", LocalGit: localGit, Commit: localHead, Warnings: warnings}
					if trackingSHA != liveSHA && !dryRun {
						if err := reconcileWorkPRTrackingRef(trackingRef, localHead, trackingSHA, runner); err != nil {
							return skipped, fmt.Errorf("reconcile remote-tracking ref after ticket branch publication: %w", err)
						}
					}
					if err := verifyCurrentBranch(); err != nil {
						return workPRBranchPush{}, err
					}
					return skipped, nil
				}
			}
			if behind > 0 {
				return workPRBranchPush{}, fmt.Errorf("local branch %s is behind upstream %s; update it before creating a PR", currentBranch, upstream)
			}
			if liveSHA != "" {
				if liveSHA != trackingSHA {
					return workPRBranchPush{}, fmt.Errorf("remote branch %s/%s does not match local tracking ref; fetch and reconcile before creating a PR", remote, currentBranch)
				}
				if ahead == 0 {
					return workPRBranchPush{}, fmt.Errorf("local branch %s does not match live remote %s/%s; fetch and reconcile before creating a PR", currentBranch, remote, currentBranch)
				}
			}
			expectedTrackingOld = trackingSHA
			trackingOldKnown = true
		}
	}
	if localHead == "" {
		var headErr error
		localHead, headErr = localBranchHeadSHA(currentBranch, runner)
		if headErr != nil {
			return workPRBranchPush{}, headErr
		}
	}
	if !trackingOldKnown {
		currentTracking, trackingExists, trackingErr := workPRTrackingRefSHA(trackingRef, runner)
		if trackingErr != nil {
			return workPRBranchPush{}, trackingErr
		}
		if trackingExists {
			expectedTrackingOld = currentTracking
		} else {
			expectedTrackingOld = workPRZeroOID(localHead)
		}
	}
	if err := verifyCurrentBranch(); err != nil {
		return workPRBranchPush{}, err
	}
	if dryRun {
		return workPRBranchPush{Branch: currentBranch, Remote: remote, Status: "planned", LocalGit: localGit, Commit: localHead, Warnings: warnings}, nil
	}
	latestPushTarget, err := resolveWorkPRPushTarget(repo, runner)
	if err != nil {
		return workPRBranchPush{}, err
	}
	if !sameWorkPRPushTarget(pushTarget, latestPushTarget) {
		return workPRBranchPush{}, fmt.Errorf("local repository origin or push URL changed after validation; refusing to push ticket branch")
	}
	branchRef := "refs/heads/" + currentBranch
	// Push the validated raw URLs directly rather than the named remote so a
	// concurrent remote/pushurl configuration edit cannot redirect publication.
	// Git therefore reports the destination URL, not "origin", as the remote
	// argument to pre-push hooks; hooks keyed on the literal remote name need to
	// accept the resolved URL as well.
	pushedURLs := 0
	for _, pushURL := range pushTarget.rawPushURLs {
		if _, err := runner.Run("git", "push", "--no-follow-tags", pushURL, localHead+":"+branchRef); err != nil {
			status := "failed"
			if pushedURLs > 0 {
				status = "applied"
			}
			return workPRBranchPush{Branch: currentBranch, Remote: remote, Status: status, LocalGit: localGit, Commit: localHead, Warnings: warnings}, fmt.Errorf("push ticket branch before PR create failed; inspect local git output and credentials outside Gira logs")
		}
		pushedURLs++
	}
	published := workPRBranchPush{Branch: currentBranch, Remote: remote, Status: "applied", LocalGit: localGit, Commit: localHead, Warnings: warnings}
	pushedHead, err := localBranchHeadSHA(currentBranch, runner)
	if err != nil {
		return published, err
	}
	if pushedHead != localHead {
		return published, fmt.Errorf("local branch %s changed during publication; inspect commits and retry", currentBranch)
	}
	if err := reconcileWorkPRTrackingRef(trackingRef, localHead, expectedTrackingOld, runner); err != nil {
		return published, fmt.Errorf("reconcile remote-tracking ref after ticket branch publication: %w", err)
	}
	if _, err := runner.Run("git", "config", "--replace-all", "branch."+currentBranch+".remote", remote); err != nil {
		return published, fmt.Errorf("configure upstream remote after ticket branch publication: %w", err)
	}
	if _, err := runner.Run("git", "config", "--replace-all", "branch."+currentBranch+".merge", branchRef); err != nil {
		return published, fmt.Errorf("configure upstream merge after ticket branch publication: %w", err)
	}
	return published, nil
}

type workPRFetchRefspec struct {
	source      string
	destination string
}

func workPRRemoteTrackingRef(remote string, branch string, runner CommandRunner) (string, error) {
	output, err := runner.Run("git", "config", "--get-all", "remote."+remote+".fetch")
	if err != nil {
		if code, ok := gitCommandExitStatus(err); ok && code == 1 {
			return "", fmt.Errorf("origin fetch refspec is not configured; cannot map branch %s to a remote-tracking ref", branch)
		}
		return "", fmt.Errorf("inspect remote fetch configuration before PR create: %w", err)
	}
	branchRef := "refs/heads/" + branch
	negative := []string{}
	positive := []workPRFetchRefspec{}
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		spec := strings.TrimSpace(rawLine)
		if spec == "" {
			continue
		}
		if strings.HasPrefix(spec, "^") {
			if pattern := strings.TrimSpace(strings.TrimPrefix(spec, "^")); pattern != "" {
				negative = append(negative, pattern)
			}
			continue
		}
		spec = strings.TrimPrefix(spec, "+")
		sourceRef, destinationRef, ok := strings.Cut(spec, ":")
		if !ok || sourceRef == "" || destinationRef == "" {
			continue
		}
		positive = append(positive, workPRFetchRefspec{source: sourceRef, destination: destinationRef})
	}
	for _, pattern := range negative {
		if _, _, matched := matchWorkPRRefspecPattern(pattern, branchRef); matched {
			return "", fmt.Errorf("origin fetch refspec excludes branch %s; cannot map it to a remote-tracking ref", branch)
		}
	}
	for _, spec := range positive {
		captured, wildcard, matched := matchWorkPRRefspecPattern(spec.source, branchRef)
		if !matched {
			continue
		}
		destination, ok := expandWorkPRRefspecDestination(spec.destination, captured, wildcard)
		if !ok || !workPRSupportedTrackingRef(destination, remote) {
			return "", fmt.Errorf("origin fetch refspec maps branch %s to unsupported destination %q; expected refs/remotes/%s/...", branch, destination, remote)
		}
		return destination, nil
	}
	return "", fmt.Errorf("origin fetch refspec does not map branch %s to a remote-tracking ref", branch)
}

func matchWorkPRRefspecPattern(pattern string, ref string) (string, bool, bool) {
	wildcard := strings.Index(pattern, "*")
	if wildcard < 0 {
		return "", false, pattern == ref
	}
	if strings.Contains(pattern[wildcard+1:], "*") {
		return "", false, false
	}
	prefix := pattern[:wildcard]
	suffix := pattern[wildcard+1:]
	if !strings.HasPrefix(ref, prefix) || !strings.HasSuffix(ref, suffix) || len(ref) < len(prefix)+len(suffix) {
		return "", false, false
	}
	return ref[len(prefix) : len(ref)-len(suffix)], true, true
}

func expandWorkPRRefspecDestination(destination string, captured string, wildcard bool) (string, bool) {
	if !wildcard {
		if strings.Contains(destination, "*") {
			return "", false
		}
		return destination, true
	}
	if strings.Count(destination, "*") != 1 {
		return "", false
	}
	return strings.Replace(destination, "*", captured, 1), true
}

func workPRSupportedTrackingRef(ref string, remote string) bool {
	prefix := "refs/remotes/" + remote + "/"
	if !strings.HasPrefix(ref, prefix) || len(ref) == len(prefix) {
		return false
	}
	tail := strings.TrimPrefix(ref, prefix)
	if tail == "" || strings.HasPrefix(tail, "/") || strings.HasSuffix(tail, "/") || strings.HasSuffix(tail, ".") || strings.Contains(tail, "..") || strings.Contains(tail, "//") || strings.Contains(tail, "@{") || strings.ContainsAny(tail, " ~^:?*[\\") {
		return false
	}
	return true
}

func workPRTrackingRefIsSymbolic(ref string, runner CommandRunner) (bool, error) {
	_, err := runner.Run("git", "symbolic-ref", "--quiet", ref)
	if err == nil {
		return true, nil
	}
	if code, ok := gitCommandExitStatus(err); ok && code == 1 {
		return false, nil
	}
	return false, fmt.Errorf("inspect remote-tracking ref %s: %w", ref, err)
}

func workPRTrackingRefSHA(ref string, runner CommandRunner) (string, bool, error) {
	symbolic, err := workPRTrackingRefIsSymbolic(ref, runner)
	if err != nil {
		return "", false, err
	}
	if symbolic {
		return "", false, fmt.Errorf("remote-tracking ref %s is symbolic; refusing to modify it", ref)
	}
	output, err := runner.Run("git", "rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		if code, ok := gitCommandExitStatus(err); ok && code == 1 {
			return "", false, nil
		}
		return "", false, fmt.Errorf("inspect remote-tracking ref %s: %w", ref, err)
	}
	sha := strings.TrimSpace(string(output))
	if sha == "" {
		return "", false, nil
	}
	return sha, true, nil
}

func workPRZeroOID(reference string) string {
	length := 40
	if len(strings.TrimSpace(reference)) == 64 {
		length = 64
	}
	return strings.Repeat("0", length)
}

func reconcileWorkPRTrackingRef(ref string, newSHA string, expectedOld string, runner CommandRunner) error {
	symbolic, err := workPRTrackingRefIsSymbolic(ref, runner)
	if err != nil {
		return err
	}
	if symbolic {
		return fmt.Errorf("remote-tracking ref %s is symbolic; refusing to update through a symbolic ref", ref)
	}
	if _, err := runner.Run("git", "update-ref", "--no-deref", ref, newSHA, expectedOld); err != nil {
		current, exists, readErr := workPRTrackingRefSHA(ref, runner)
		if readErr == nil && exists && current == newSHA {
			return nil
		}
		return err
	}
	return nil
}

func workBranchDivergenceFromUpstream(runner CommandRunner) (int, int, error) {
	out, err := runner.Run("git", "rev-list", "--left-right", "--count", "HEAD...@{u}")
	if err != nil {
		return 0, 0, fmt.Errorf("verify local branch publication before PR create: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("verify local branch publication before PR create: unexpected git rev-list output")
	}
	ahead, aheadErr := strconv.Atoi(fields[0])
	behind, behindErr := strconv.Atoi(fields[1])
	if aheadErr != nil || behindErr != nil || ahead < 0 || behind < 0 {
		return 0, 0, fmt.Errorf("verify local branch publication before PR create: unexpected git rev-list output")
	}
	return ahead, behind, nil
}

func exactRemoteBranchHeadFromLSRemote(output []byte, branch string) (string, bool) {
	wantRef := "refs/heads/" + branch
	for _, rawLine := range strings.Split(string(output), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		sha, ref, ok := strings.Cut(line, "\t")
		if !ok || sha == "" || ref != wantRef {
			continue
		}
		return sha, true
	}
	return "", false
}

func liveRemoteBranchHeadSHA(remote string, branch string, runner CommandRunner) (string, error) {
	if err := validateGitBranchPushName(branch); err != nil {
		return "", fmt.Errorf("verify live remote branch before PR create: %w", err)
	}
	out, err := runner.Run("git", "ls-remote", "--exit-code", "--heads", remote, "refs/heads/"+branch)
	if err != nil {
		if isGitRemoteBranchAbsentError(err) {
			return "", nil
		}
		return "", fmt.Errorf("verify live remote branch before PR create: %w", err)
	}
	if sha, ok := exactRemoteBranchHeadFromLSRemote(out, branch); ok {
		return sha, nil
	}
	if strings.TrimSpace(string(out)) == "" {
		return "", nil
	}
	return "", fmt.Errorf("verify live remote branch before PR create: remote lookup did not return exact ref refs/heads/%s", branch)
}

func gitCommandExitStatus(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), true
	}
	text := strings.TrimSpace(err.Error())
	const prefix = "exit status "
	if !strings.HasPrefix(text, prefix) {
		return 0, false
	}
	code, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(text, prefix)))
	if convErr != nil {
		return 0, false
	}
	return code, true
}

func isGitRemoteBranchAbsentError(err error) bool {
	code, ok := gitCommandExitStatus(err)
	return ok && code == 2
}

func localBranchHeadSHA(branch string, runner CommandRunner) (string, error) {
	if err := validateGitBranchPushName(branch); err != nil {
		return "", fmt.Errorf("verify local branch head before PR create: %w", err)
	}
	out, err := runner.Run("git", "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("verify local branch head before PR create: %w", err)
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("verify local branch head before PR create: empty head commit")
	}
	return sha, nil
}

func localUpstreamTrackingSHA(runner CommandRunner) (string, error) {
	out, err := runner.Run("git", "rev-parse", "@{u}")
	if err != nil {
		return "", fmt.Errorf("verify local upstream tracking ref before PR create: %w", err)
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("verify local upstream tracking ref before PR create: empty tracking commit")
	}
	return sha, nil
}

type workPRPushTarget struct {
	fetchURL           string
	rawPushURLs        []string
	pushURLs           []string
	positionalPushURLs []string
}

const workPRURLRewriteRulesQuery = `^url\..*\.(insteadof|pushinsteadof)$`

type workPRURLRewriteRule struct {
	base   string
	prefix string
}

func validateWorkPRPushRemote(repo RepoRef, runner CommandRunner) error {
	_, err := resolveWorkPRPushTarget(repo, runner)
	return err
}

func resolveWorkPRPushTarget(repo RepoRef, runner CommandRunner) (workPRPushTarget, error) {
	output, err := runner.Run("git", "remote", "get-url", "origin")
	if err != nil {
		return workPRPushTarget{}, fmt.Errorf("verify local repository origin before pushing ticket branch: %w", err)
	}
	fetchURL := strings.TrimSpace(string(output))
	origin, err := ParseGitHubRemoteRepo(fetchURL)
	if err != nil {
		return workPRPushTarget{}, fmt.Errorf("verify local repository origin before pushing ticket branch: origin must be a GitHub repository URL")
	}
	if !sameRepoRef(origin, repo) {
		return workPRPushTarget{}, fmt.Errorf("cannot push ticket branch from local origin %q to target repo %q", origin.FullName(), repo.FullName())
	}
	pushOutput, err := runner.Run("git", "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: %w", err)
	}
	pushURLs := parseRemoteURLList(pushOutput)
	if len(pushURLs) == 0 {
		return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: origin has no push URL")
	}
	for _, pushURL := range pushURLs {
		pushRepo, err := ParseGitHubRemoteRepo(pushURL)
		if err != nil {
			return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: origin push URL must be a GitHub repository URL")
		}
		if !sameRepoRef(pushRepo, repo) {
			return workPRPushTarget{}, fmt.Errorf("cannot push ticket branch from local origin push URL %q to target repo %q", pushRepo.FullName(), repo.FullName())
		}
	}
	rawPushURLs, err := rawWorkPRPushURLs(runner)
	if err != nil {
		return workPRPushTarget{}, err
	}
	if len(rawPushURLs) != len(pushURLs) {
		return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: configured push URL count does not match resolved push URLs")
	}
	remoteNames, err := configuredWorkPRRemoteNames(runner)
	if err != nil {
		return workPRPushTarget{}, err
	}
	for _, rawPushURL := range rawPushURLs {
		if strings.HasPrefix(rawPushURL, "-") {
			return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: push destination must not start with '-'")
		}
		for _, remoteName := range remoteNames {
			if rawPushURL == remoteName {
				return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: push destination %q matches configured remote name; refusing ambiguous positional push", rawPushURL)
			}
		}
	}
	pushRules, otherRules, err := loadWorkPRURLRewriteRules(runner)
	if err != nil {
		return workPRPushTarget{}, err
	}
	positionalPushURLs := make([]string, 0, len(rawPushURLs))
	for _, rawPushURL := range rawPushURLs {
		effectiveURL := resolveWorkPRPositionalPushURL(rawPushURL, pushRules, otherRules)
		effectiveRepo, err := ParseGitHubRemoteRepo(effectiveURL)
		if err != nil {
			return workPRPushTarget{}, fmt.Errorf("verify local repository push URL before pushing ticket branch: effective push destination must be a GitHub repository URL")
		}
		if !sameRepoRef(effectiveRepo, repo) {
			return workPRPushTarget{}, fmt.Errorf("cannot push ticket branch from effective push URL %q to target repo %q", effectiveRepo.FullName(), repo.FullName())
		}
		positionalPushURLs = append(positionalPushURLs, effectiveURL)
	}
	return workPRPushTarget{fetchURL: fetchURL, rawPushURLs: rawPushURLs, pushURLs: pushURLs, positionalPushURLs: positionalPushURLs}, nil
}

func configuredWorkPRRemoteNames(runner CommandRunner) ([]string, error) {
	output, err := runner.Run("git", "remote")
	if err != nil {
		return nil, fmt.Errorf("verify local repository push URL before pushing ticket branch: list configured remotes: %w", err)
	}
	names := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func rawWorkPRPushURLs(runner CommandRunner) ([]string, error) {
	pushOutput, err := runner.Run("git", "config", "--get-all", "remote.origin.pushurl")
	if err == nil {
		if rawURLs := parseRemoteURLList(pushOutput); len(rawURLs) > 0 {
			return rawURLs, nil
		}
	} else if code, ok := gitCommandExitStatus(err); !ok || code != 1 {
		return nil, fmt.Errorf("verify local repository push URL before pushing ticket branch: %w", err)
	}
	urlOutput, err := runner.Run("git", "config", "--get-all", "remote.origin.url")
	if err != nil {
		return nil, fmt.Errorf("verify local repository origin before pushing ticket branch: %w", err)
	}
	rawURLs := parseRemoteURLList(urlOutput)
	if len(rawURLs) == 0 {
		return nil, fmt.Errorf("verify local repository origin before pushing ticket branch: origin has no configured URL")
	}
	return rawURLs, nil
}

func loadWorkPRURLRewriteRules(runner CommandRunner) ([]workPRURLRewriteRule, []workPRURLRewriteRule, error) {
	output, err := runner.Run("git", "config", "--get-regexp", workPRURLRewriteRulesQuery)
	if err != nil {
		if code, ok := gitCommandExitStatus(err); ok && code == 1 {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("verify local repository push URL before pushing ticket branch: inspect Git URL rewrite configuration: %w", err)
	}
	pushRules := []workPRURLRewriteRule{}
	otherRules := []workPRURLRewriteRule{}
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		separator := strings.IndexAny(line, " \t")
		if separator < 0 {
			continue
		}
		key := line[:separator]
		value := strings.TrimLeft(line[separator+1:], " \t")
		if !strings.HasPrefix(key, "url.") || value == "" {
			continue
		}
		rest := key[len("url."):]
		switch {
		case strings.HasSuffix(rest, ".pushinsteadof"):
			base := rest[:len(rest)-len(".pushinsteadof")]
			if base != "" {
				pushRules = append(pushRules, workPRURLRewriteRule{base: base, prefix: value})
			}
		case strings.HasSuffix(rest, ".insteadof"):
			base := rest[:len(rest)-len(".insteadof")]
			if base != "" {
				otherRules = append(otherRules, workPRURLRewriteRule{base: base, prefix: value})
			}
		}
	}
	return pushRules, otherRules, nil
}

func resolveWorkPRPositionalPushURL(rawURL string, pushRules []workPRURLRewriteRule, otherRules []workPRURLRewriteRule) string {
	if base, prefix, ok := longestWorkPRURLRewriteRule(rawURL, pushRules); ok {
		return base + strings.TrimPrefix(rawURL, prefix)
	}
	if base, prefix, ok := longestWorkPRURLRewriteRule(rawURL, otherRules); ok {
		return base + strings.TrimPrefix(rawURL, prefix)
	}
	return rawURL
}

func longestWorkPRURLRewriteRule(rawURL string, rules []workPRURLRewriteRule) (string, string, bool) {
	bestBase := ""
	bestPrefix := ""
	for _, rule := range rules {
		if rule.prefix == "" || !strings.HasPrefix(rawURL, rule.prefix) {
			continue
		}
		if len(rule.prefix) > len(bestPrefix) {
			bestBase = rule.base
			bestPrefix = rule.prefix
		}
	}
	return bestBase, bestPrefix, bestPrefix != ""
}

func sameWorkPRPushTarget(a workPRPushTarget, b workPRPushTarget) bool {
	if a.fetchURL != b.fetchURL || len(a.pushURLs) != len(b.pushURLs) || len(a.rawPushURLs) != len(b.rawPushURLs) || len(a.positionalPushURLs) != len(b.positionalPushURLs) {
		return false
	}
	for i := range a.pushURLs {
		if a.pushURLs[i] != b.pushURLs[i] || a.rawPushURLs[i] != b.rawPushURLs[i] || a.positionalPushURLs[i] != b.positionalPushURLs[i] {
			return false
		}
	}
	return true
}

func parseRemoteURLList(output []byte) []string {
	var urls []string
	for _, line := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		if value := strings.TrimSpace(line); value != "" {
			urls = append(urls, value)
		}
	}
	return urls
}

func validateGitPushTarget(remote string, branch string) error {
	if err := validateGitRemoteName(remote); err != nil {
		return err
	}
	if err := validateGitBranchPushName(branch); err != nil {
		return err
	}
	return nil
}

func validateGitRemoteName(remote string) error {
	if strings.TrimSpace(remote) != remote || remote == "" {
		return fmt.Errorf("invalid git push remote: expected a configured remote name")
	}
	if strings.HasPrefix(remote, "-") {
		return fmt.Errorf("invalid git push remote: remote names cannot start with '-'")
	}
	for _, r := range remote {
		if r <= 0x20 || r == 0x7f || r == ':' || r == '/' || r == '\\' {
			return fmt.Errorf("invalid git push remote: expected a configured remote name")
		}
	}
	return nil
}

func validateGitBranchPushName(branch string) error {
	if branch == "" {
		return fmt.Errorf("invalid git push branch: expected a local ticket branch")
	}
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid git push branch: branch names cannot start with '-'")
	}
	if strings.Contains(branch, "..") ||
		strings.Contains(branch, "@{") ||
		strings.Contains(branch, "\\") ||
		strings.Contains(branch, ":") ||
		strings.Contains(branch, "//") ||
		strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") ||
		strings.HasSuffix(branch, ".") {
		return fmt.Errorf("invalid git push branch: expected a plain local branch name")
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return fmt.Errorf("invalid git push branch: expected a plain local branch name")
		}
	}
	for _, r := range branch {
		if r <= 0x20 || r == 0x7f || r == '~' || r == '^' || r == '?' || r == '*' || r == '[' {
			return fmt.Errorf("invalid git push branch: expected a plain local branch name")
		}
	}
	return nil
}

func appendMissingWorkBlocker(blockers []string, blocker string) []string {
	if hasWorkBlocker(blockers, blocker) {
		return blockers
	}
	return append(blockers, blocker)
}

func FormatWorkStart(result WorkStartResult) string {
	next := strings.TrimSpace(result.NextStep)
	if next == "" {
		next = fmt.Sprintf("gira work pr --repo %s --issue %d --dry-run", result.Repo, result.Issue)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "work start: issue #%d branch=%s status=%s execution_state=%s started=%t\n", result.Issue, result.Branch, result.NextStatus, result.ExecutionState, result.Started)
	if preflight := result.Preflight; preflight != nil {
		fmt.Fprintf(&b, "worktree preflight: path=%s dirty=%t expected_branch=%s reusable_branch=%t\n", preflight.CurrentWorktree, preflight.Dirty, preflight.ExpectedBranch, preflight.ReusableBranch)
		if preflight.SuggestedWorktree != "" {
			fmt.Fprintf(&b, "suggested worktree: %s\n", preflight.SuggestedWorktree)
		}
	}
	fmt.Fprintf(&b, "next step: %s\n", next)
	return b.String()
}

func FormatWorkPR(result WorkPRResult) string {
	created := "reused"
	if result.Created {
		created = "created"
	}
	url := strings.TrimSpace(result.PRURL)
	if url == "" {
		url = "(planned)"
		created = "planned"
	}
	next := fmt.Sprintf("gira work status --repo %s --issue %d", result.Repo, result.Issue)
	if result.DryRun {
		if result.Approval != nil && (result.HasCustomPRMetadata() || strings.Contains(result.Approval.ApplyCommand, " --title ") || strings.Contains(result.Approval.ApplyCommand, " --body ")) && strings.TrimSpace(result.Approval.ApplyCommand) != "" {
			next = result.Approval.ApplyCommand
		} else {
			next = fmt.Sprintf("gira work pr --repo %s --issue %d --apply", result.Repo, result.Issue)
			if result.Draft {
				next += " --draft"
			}
		}
	}
	if result.Draft && !result.DryRun {
		next = "mark the PR ready, then " + next
	}
	branchPush := ""
	if result.BranchPush != "" && result.BranchPush != "skipped" {
		branchPush = fmt.Sprintf(" branch_push=%s", result.BranchPush)
		if result.LocalGit != "" {
			branchPush += fmt.Sprintf(" local_git=%q", result.LocalGit)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "work pr: issue #%d pr=%s status=%s %s%s\n", result.Issue, url, result.NextStatus, created, branchPush)
	if result.DryRun {
		if strings.TrimSpace(result.Title) != "" {
			fmt.Fprintf(&b, "title: %s\n", result.Title)
		}
		if strings.TrimSpace(result.Body) != "" {
			fmt.Fprintf(&b, "body:\n%s\n", strings.TrimRight(result.Body, "\n"))
		}
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(&b, "warning: %s\n", warning)
	}
	fmt.Fprintf(&b, "next step: %s\n", next)
	return b.String()
}

func FormatWorkStatus(result WorkStatusResult) string {
	blockers := strings.Join(result.Blockers, ",")
	if blockers == "" {
		blockers = "none"
	}
	var b strings.Builder
	fmt.Fprintf(
		&b,
		"work status: issue #%d status=%s pr=%d blockers=%s next=%s\n",
		result.Issue,
		result.Status,
		result.PRNumber,
		blockers,
		result.NextAction,
	)
	if result.TicketReadiness != nil {
		b.WriteString(formatTicketReadinessHuman(*result.TicketReadiness))
	}
	if result.PRReadiness != nil {
		b.WriteString(formatPRReadinessHuman(*result.PRReadiness))
	}
	fmt.Fprintf(&b, "next step: %s\n", workStatusNextStep(result))
	return b.String()
}

func workStartNextStep(repo string, issue int, issueState string, status string, dryRun bool) string {
	if !strings.EqualFold(issueState, "open") {
		return fmt.Sprintf("gira work status --repo %s --issue %d", repo, issue)
	}
	if isMissingWorkStatus(status) {
		return readyStatusNextStep(repo, issue)
	}
	if dryRun && (status == "Ready" || status == "In progress") {
		return fmt.Sprintf("gira work start --repo %s --issue %d --apply", repo, issue)
	}
	if status == "Ready" || status == "In progress" {
		return fmt.Sprintf("gira work pr --repo %s --issue %d --dry-run", repo, issue)
	}
	return fmt.Sprintf("gira work status --repo %s --issue %d", repo, issue)
}

func workStatusNextStep(result WorkStatusResult) string {
	switch result.NextAction {
	case "start_work":
		if hasTicketReadinessBlockedLabel(result.Labels) {
			return "resolve blockers, then set status:ready before starting work"
		}
		if isMissingWorkStatus(result.Status) && !isStatuslessOpenIssue(result.State, result.Labels) {
			return readyStatusNextStep(result.Repo, result.Issue)
		}
		return fmt.Sprintf("gira work start --repo %s --issue %d --dry-run", result.Repo, result.Issue)
	case "open_pr":
		return fmt.Sprintf("gira work pr --repo %s --issue %d --dry-run", result.Repo, result.Issue)
	case "resolve_blockers":
		return "resolve blockers, then set status:ready before starting work"
	case "mark_pr_ready":
		return "mark the PR ready for review"
	case "address_review":
		return "address review blockers"
	case "correct_pr_base":
		if result.PRNumber > 0 && result.BranchPolicy != nil {
			return correctPRBaseNextStepForRepoName(result.Repo, result.PRNumber, result.BranchPolicy.RecordedBase)
		}
		return "correct the linked PR base to the recorded ticket base, then rerun ticket status"
	case "wait_for_checks":
		return WorkStatusWaitForChecksNextStep(result)
	case "merge_when_policy_allows":
		return "merge when policy checks pass"
	case "done":
		return "ticket is done"
	case "converge_completion_state":
		return fmt.Sprintf("gira ticket finish --repo %s --ticket %d --dry-run", result.Repo, result.Issue)
	case "closed":
		return "ticket is closed; inspect GitHub history if more evidence is needed"
	default:
		return fmt.Sprintf("gira status --repo %s", result.Repo)
	}
}

func WorkStatusWaitForChecksNextStep(status WorkStatusResult) string {
	if len(status.Checks) == 0 && status.ChecksPolicy != nil {
		switch status.ChecksPolicy.State {
		case DevPRChecksPolicyRequired:
			return "required checks are configured but none reported; push a commit or fix workflow triggers, then rerun ticket status"
		case DevPRChecksPolicyUnknown:
			if !status.ChecksPolicy.Attested {
				return "verify whether the base branch requires checks; if none are required, rerun ticket finish with --allow-no-checks"
			}
		}
	}
	return "wait for required checks to finish or fix failing checks"
}

func correctPRBaseNextStep(repo RepoRef, prNumber int, base string) string {
	return correctPRBaseNextStepForRepoName(repo.FullName(), prNumber, base)
}

func correctPRBaseNextStepForRepoName(repo string, prNumber int, base string) string {
	if prNumber <= 0 || strings.TrimSpace(repo) == "" || strings.TrimSpace(base) == "" {
		return "correct the linked PR base to the recorded ticket base, then rerun ticket status"
	}
	return fmt.Sprintf("gh pr edit %d --repo %s --base %s", prNumber, QuoteShellArg(repo), QuoteShellArg(base))
}

func readyStatusNextStep(repo string, issue int) string {
	return fmt.Sprintf("gira adopt issues --repo %s --issue %d --label status:ready --dry-run", repo, issue)
}

func isMissingWorkStatus(status string) bool {
	trimmed := strings.TrimSpace(status)
	return trimmed == "" || strings.EqualFold(trimmed, "null")
}
