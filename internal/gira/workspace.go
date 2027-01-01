package gira

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

type WorkspaceConfigResolved struct {
	Name       string
	Owner      string
	InboxRepo  RepoRef
	Repos      []RepoRef
	Project    ProjectConfig
	Source     string
	ConfigPath string
	Warnings   []string
}

type WorkspaceClient interface {
	FetchInboxTickets(repo RepoRef) ([]PortfolioRawTicket, error)
	FetchStatus(repo RepoRef, now time.Time, staleDays int) (StatusSummary, error)
	CreateInboxTicket(repo RepoRef, title string, body string) (WorkspaceTicketRef, error)
	CreateExecutionIssue(repo RepoRef, ticket PortfolioTicket, inboxRepo RepoRef) (PortfolioLoweredIssue, error)
	UpdateInboxTicketChildIssue(inboxRepo RepoRef, ticket PortfolioTicket, childIssue string) error
}

type WorkspaceQueueStatusClient interface {
	FetchQueueStatuses(repo RepoRef, summary StatusSummary, now time.Time, staleDays int) (WorkspaceQueueStatusSnapshot, error)
}

type WorkspaceQueueStatusSnapshot struct {
	Statuses []WorkStatusResult `json:"statuses"`
	Warnings []string           `json:"warnings,omitempty"`
}

type GHWorkspaceClient struct {
	runner CommandRunner
}

func NewGHWorkspaceClient(runner CommandRunner) GHWorkspaceClient {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	return GHWorkspaceClient{runner: runner}
}

type WorkspaceReport struct {
	Workspace      WorkspaceSummary         `json:"workspace"`
	Source         string                   `json:"source,omitempty"`
	ConfigPath     string                   `json:"config_path,omitempty"`
	Inbox          WorkspaceInbox           `json:"inbox"`
	Repos          []WorkspaceRepo          `json:"repos"`
	FailedRepos    []WorkspaceFailedRepo    `json:"failed_repos,omitempty"`
	DetailFailures []WorkspaceDetailFailure `json:"detail_failures,omitempty"`
	Counts         WorkspaceCounts          `json:"counts"`
	Queues         WorkspaceQueuesReport    `json:"workspace_queues"`
	Backlog        []WorkspaceBacklogItem   `json:"backlog,omitempty"`
	RateLimit      *WorkspaceRateLimit      `json:"rate_limit,omitempty"`
	Cache          WorkspaceStatusCache     `json:"cache,omitempty"`
	Warnings       []string                 `json:"warnings,omitempty"`
	NextSteps      []string                 `json:"next_steps"`
	FetchedAt      string                   `json:"fetched_at"`
}

type WorkspaceFailedRepo struct {
	Repo  string `json:"repo"`
	Error string `json:"error,omitempty"`
}

type WorkspaceDetailFailure struct {
	Repo    string `json:"repo,omitempty"`
	Warning string `json:"warning"`
}

func (r WorkspaceReport) HasPartialRead() bool {
	return len(r.FailedRepos) > 0 || len(r.DetailFailures) > 0
}

type WorkspaceSummary struct {
	Name  string `json:"name"`
	Owner string `json:"owner"`
}

type WorkspaceInbox struct {
	Repo           string `json:"repo"`
	Open           int    `json:"open"`
	NeedsRouting   int    `json:"needs_routing"`
	ExecutionReady int    `json:"execution_ready"`
}

type WorkspaceRepo struct {
	Categories      CategoryCounts `json:"categories"`
	Repo            string         `json:"repo"`
	Open            int            `json:"open"`
	Ready           int            `json:"ready"`
	InProgress      int            `json:"in_progress"`
	Blocked         int            `json:"blocked"`
	Stale           int            `json:"stale"`
	ActiveMilestone string         `json:"active_milestone,omitempty"`
	ProgressPercent int            `json:"progress_percent,omitempty"`
}

type WorkspaceCounts struct {
	Categories CategoryCounts `json:"categories"`
	Backlog    int            `json:"backlog"`
	InboxOpen  int            `json:"inbox_open"`
	RepoOpen   int            `json:"repo_open"`
	Ready      int            `json:"ready"`
	InProgress int            `json:"in_progress"`
	Blocked    int            `json:"blocked"`
	Stale      int            `json:"stale"`
}

type WorkspaceRateLimit struct {
	Limit             int    `json:"limit"`
	Remaining         int    `json:"remaining"`
	ResetAt           string `json:"reset_at,omitempty"`
	GraphQLLimit      int    `json:"graphql_limit,omitempty"`
	GraphQLRemaining  int    `json:"graphql_remaining,omitempty"`
	GraphQLResetAt    string `json:"graphql_reset_at,omitempty"`
	EstimatedRequests int    `json:"estimated_requests"`
	BudgetOK          bool   `json:"budget_ok"`
}

type WorkspaceStatusCache struct {
	Enabled    bool   `json:"enabled"`
	Root       string `json:"root,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
	Hits       int    `json:"hits,omitempty"`
	Misses     int    `json:"misses,omitempty"`
	Writes     int    `json:"writes,omitempty"`
	Stale      int    `json:"stale,omitempty"`
}

type WorkspaceBacklogItem struct {
	Source       string   `json:"source"`
	Repo         string   `json:"repo"`
	Number       int      `json:"number"`
	Title        string   `json:"title"`
	State        string   `json:"state"`
	Status       string   `json:"status,omitempty"`
	Priority     string   `json:"priority,omitempty"`
	Milestone    string   `json:"milestone,omitempty"`
	URL          string   `json:"url,omitempty"`
	NeedsRouting bool     `json:"needs_routing,omitempty"`
	ChildIssues  []string `json:"child_issues,omitempty"`
}

type WorkspaceSyncReport struct {
	Workspace WorkspaceSummary          `json:"workspace"`
	Command   string                    `json:"command"`
	DryRun    bool                      `json:"dry_run"`
	Repos     []WorkspaceSyncRepoReport `json:"repos"`
	Counts    WorkspaceSyncCounts       `json:"counts"`
	NextSteps []string                  `json:"next_steps"`
}

type WorkspaceSyncRepoReport struct {
	Repo                  string `json:"repo"`
	Role                  string `json:"role"`
	LabelsCreate          int    `json:"labels_create"`
	LabelsUpdate          int    `json:"labels_update"`
	MilestonesCreate      int    `json:"milestones_create"`
	MilestonesUpdate      int    `json:"milestones_update"`
	BootstrapIssuesCreate int    `json:"bootstrap_issues_create"`
}

type WorkspaceSyncCounts struct {
	Repos                 int `json:"repos"`
	LabelsCreate          int `json:"labels_create"`
	LabelsUpdate          int `json:"labels_update"`
	MilestonesCreate      int `json:"milestones_create"`
	MilestonesUpdate      int `json:"milestones_update"`
	BootstrapIssuesCreate int `json:"bootstrap_issues_create"`
}

type WorkspaceTicketRef struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	URL    string `json:"url"`
}

type WorkspaceTicketNewReport struct {
	Command        string                 `json:"command"`
	Workspace      WorkspaceSummary       `json:"workspace"`
	InboxRepo      string                 `json:"inbox_repo"`
	Title          string                 `json:"title"`
	Created        *WorkspaceTicketRef    `json:"created,omitempty"`
	TargetRepo     string                 `json:"target_repo,omitempty"`
	DryRun         bool                   `json:"dry_run,omitempty"`
	Actions        []WorkspaceRouteAction `json:"actions,omitempty"`
	ExecutionIssue *PortfolioLoweredIssue `json:"execution_issue,omitempty"`
	NextSteps      []string               `json:"next_steps,omitempty"`
}

type WorkspaceTicketRouteReport struct {
	Command    string                 `json:"command"`
	Workspace  WorkspaceSummary       `json:"workspace"`
	InboxRepo  string                 `json:"inbox_repo"`
	Ticket     int                    `json:"ticket"`
	TargetRepo string                 `json:"target_repo"`
	DryRun     bool                   `json:"dry_run"`
	Actions    []WorkspaceRouteAction `json:"actions"`
	Created    *PortfolioLoweredIssue `json:"created,omitempty"`
	NextSteps  []string               `json:"next_steps"`
}

type WorkspaceRouteAction struct {
	Action string `json:"action"`
	Repo   string `json:"repo"`
	Reason string `json:"reason"`
	Issue  int    `json:"issue,omitempty"`
}

type WorkspaceProjectPlanReport struct {
	Workspace WorkspaceSummary    `json:"workspace"`
	Command   string              `json:"command"`
	Repos     []ProjectSyncReport `json:"repos"`
	NextSteps []string            `json:"next_steps"`
}

func ResolveWorkspaceConfig(path string) (WorkspaceConfigResolved, error) {
	if strings.TrimSpace(path) != "" {
		return resolveExplicitWorkspaceConfig(path)
	}
	if err := validateRepoLocalConfigClaims(); err != nil {
		return WorkspaceConfigResolved{}, err
	}
	if resolved, ok, err := resolveWorkspaceConfigFromGlobalRegistry(""); err != nil {
		return WorkspaceConfigResolved{}, err
	} else if ok {
		return resolved, nil
	}
	localPath := DefaultInitConfigPath(".")
	if workspacePath, ok, err := localWorkspaceConfigPath(); err != nil {
		return WorkspaceConfigResolved{}, err
	} else if ok {
		localPath = workspacePath
	}
	resolved, err := resolveWorkspaceConfigFile(localPath, "repo_local_contract")
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	if err := validateRepoLocalConfigClaims(); err != nil {
		return WorkspaceConfigResolved{}, err
	}
	return resolved, nil
}

func ResolveProjectsSyncWorkspaceConfig(path string) (WorkspaceConfigResolved, error) {
	if strings.TrimSpace(path) != "" {
		return resolveExplicitWorkspaceConfig(path)
	}
	if err := validateRepoLocalConfigClaims(); err != nil {
		return WorkspaceConfigResolved{}, err
	}
	root, err := globalConfigRoot("")
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	if ctx, ok, err := repoContextFromGlobalPath(root, "."); err != nil {
		return WorkspaceConfigResolved{}, err
	} else if ok {
		if err := validateRegisteredPathCheckout(ctx); err != nil {
			return WorkspaceConfigResolved{}, err
		}
	}
	var warnings []string
	var localErr error
	localPath := DefaultInitConfigPath(".")
	if _, err := os.Stat(localPath); err == nil {
		resolved, err := resolveWorkspaceConfigFile(localPath, "repo_local_contract")
		if err == nil {
			if err := validateRepoLocalConfigClaims(); err != nil {
				return WorkspaceConfigResolved{}, err
			}
			return resolved, nil
		}
		localErr = err
		warnings = append(warnings, fmt.Sprintf("repo-local workspace config %s was not used: %v", localPath, err))
	} else if os.IsNotExist(err) {
		warnings = append(warnings, fmt.Sprintf("repo-local workspace config %s was not found", localPath))
	} else {
		return WorkspaceConfigResolved{}, fmt.Errorf("inspect repo-local workspace config %q: %w", localPath, err)
	}
	if workspacePath, ok, err := localWorkspaceConfigPath(); err != nil {
		return WorkspaceConfigResolved{}, err
	} else if ok && filepath.Clean(workspacePath) != filepath.Clean(localPath) {
		if resolved, err := resolveWorkspaceConfigFile(workspacePath, "repo_local_contract"); err == nil {
			if err := validateRepoLocalConfigClaims(); err != nil {
				return WorkspaceConfigResolved{}, err
			}
			resolved.Warnings = warnings
			return resolved, nil
		}
	}
	if resolved, ok, err := resolveProjectsSyncWorkspaceFromRepoRegistry(root); err != nil {
		return WorkspaceConfigResolved{}, err
	} else if ok {
		resolved.Warnings = warnings
		return resolved, nil
	}
	warnings = append(warnings, "global repo registry workspace.name was not found for the current checkout")
	if cfg, err := LoadGlobalConfig(root); err == nil && strings.TrimSpace(cfg.DefaultWorkspace) != "" {
		resolved, err := resolveGlobalWorkspaceConfig(root, cfg.DefaultWorkspace)
		if err != nil {
			return resolved, err
		}
		if err := verifyGlobalWorkspaceMatchesCheckout(resolved, root); err != nil {
			return WorkspaceConfigResolved{}, err
		}
		resolved.Warnings = append(warnings, fmt.Sprintf("using global default workspace %q", cfg.DefaultWorkspace))
		return resolved, nil
	} else if err != nil && !os.IsNotExist(err) {
		return WorkspaceConfigResolved{}, err
	}
	if localErr != nil {
		return WorkspaceConfigResolved{}, localErr
	}
	return WorkspaceConfigResolved{}, fmt.Errorf("workspace config unavailable: no repo-local workspace config, global repo registry workspace.name, or global default workspace found")
}

func resolveExplicitWorkspaceConfig(path string) (WorkspaceConfigResolved, error) {
	resolved, err := resolveWorkspaceConfigFile(path, "explicit_config")
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	if isRepoLocalConfigFilePath(path) {
		if err := validateRepoLocalConfigClaimsForPath(path); err != nil {
			return WorkspaceConfigResolved{}, err
		}
	}
	return resolved, nil
}

func isRepoLocalConfigFilePath(path string) bool {
	if isRepoLocalConfigPathShape(path) {
		return true
	}
	return isRepoLocalConfigPathShape(canonicalWorkspaceIdentityPath(path))
}

func isRepoLocalConfigPathShape(path string) bool {
	clean := path
	if abs, err := filepath.Abs(path); err == nil {
		clean = abs
	}
	clean = filepath.Clean(clean)
	if filepath.Base(filepath.Dir(clean)) != ".gira" {
		return false
	}
	switch filepath.Base(clean) {
	case "config.yaml", "config.toml":
		return true
	default:
		return false
	}
}

func canonicalWorkspaceIdentityPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	start := path
	if !filepath.IsAbs(start) {
		wd, err := os.Getwd()
		if err != nil {
			return filepath.Clean(path)
		}
		start = wd + string(filepath.Separator) + start
	}
	if resolved, ok := resolveWorkspaceIdentityPathSymlinks(start, 0); ok {
		return resolved
	}
	return filepath.Clean(path)
}

func resolveWorkspaceIdentityPathSymlinks(path string, depth int) (string, bool) {
	const maxSymlinkDepth = 40
	if depth > maxSymlinkDepth || !filepath.IsAbs(path) {
		return path, false
	}
	volume := filepath.VolumeName(path)
	root := volume + string(filepath.Separator)
	remainder := strings.TrimPrefix(path, volume)
	if !strings.HasPrefix(remainder, string(filepath.Separator)) {
		return path, false
	}
	remainder = strings.TrimLeft(remainder, string(filepath.Separator))
	pending := []string{}
	if remainder != "" {
		pending = strings.Split(remainder, string(filepath.Separator))
	}
	resolved := root
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if resolved != root {
				resolved = filepath.Dir(resolved)
			}
			continue
		}
		candidate := filepath.Join(resolved, part)
		info, err := os.Lstat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				resolved = candidate
				continue
			}
			return path, false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(candidate)
			if err != nil {
				return path, false
			}
			if depth >= maxSymlinkDepth {
				return path, false
			}
			depth++
			targetParts := []string{}
			if filepath.IsAbs(target) {
				targetVolume := filepath.VolumeName(target)
				resolved = targetVolume + string(filepath.Separator)
				target = strings.TrimPrefix(target, targetVolume)
				target = strings.TrimLeft(target, string(filepath.Separator))
			}
			if target != "" {
				targetParts = strings.Split(target, string(filepath.Separator))
			}
			pending = append(targetParts, pending...)
			continue
		}
		resolved = candidate
	}
	return filepath.Clean(resolved), true
}

func resolveWorkspaceConfigFile(path string, source string) (WorkspaceConfigResolved, error) {
	cfg, err := loadWorkspaceConfig(path)
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	workspace := cfg.Workspace
	if strings.TrimSpace(workspace.InboxRepo) == "" && strings.TrimSpace(cfg.Portfolio.Repo) != "" {
		workspace.InboxRepo = cfg.Portfolio.Repo
		workspace.Repos = append([]string{}, cfg.Portfolio.Repos...)
	}
	if strings.TrimSpace(workspace.InboxRepo) == "" {
		return WorkspaceConfigResolved{}, fmt.Errorf("workspace.inbox_repo is required in %s; repo-local configs from gira adopt repo are not workspace-ready. Run gira workspace init --inbox-repo OWNER/backlog --repo OWNER/repo --path . --dry-run, or pass --config to an existing workspace config", path)
	}
	if len(workspace.Repos) == 0 {
		return WorkspaceConfigResolved{}, fmt.Errorf("workspace.repos must include at least one execution repo in %s", path)
	}
	inboxRepo, err := ParseRepoRef(workspace.InboxRepo)
	if err != nil {
		return WorkspaceConfigResolved{}, fmt.Errorf("workspace.inbox_repo must be in OWNER/REPO format")
	}
	repos := make([]RepoRef, 0, len(workspace.Repos))
	seen := map[string]struct{}{}
	for i, value := range workspace.Repos {
		repo, err := ParseRepoRef(value)
		if err != nil {
			return WorkspaceConfigResolved{}, fmt.Errorf("workspace.repos[%d] must be in OWNER/REPO format", i)
		}
		key := strings.ToLower(repo.FullName())
		if _, ok := seen[key]; ok {
			return WorkspaceConfigResolved{}, fmt.Errorf("workspace.repos[%d] duplicates %s", i, repo.FullName())
		}
		seen[key] = struct{}{}
		repos = append(repos, repo)
	}
	name := strings.TrimSpace(workspace.Name)
	if name == "" {
		name = "personal"
	}
	owner := strings.TrimSpace(workspace.Owner)
	if owner == "" {
		owner = inboxRepo.Owner
	}
	return WorkspaceConfigResolved{Name: name, Owner: owner, InboxRepo: inboxRepo, Repos: repos, Project: workspace.Project, Source: source, ConfigPath: path}, nil
}

func resolveWorkspaceConfigFromGlobalRegistry(configRoot string) (WorkspaceConfigResolved, bool, error) {
	root, err := globalConfigRoot(configRoot)
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	ctx, ctxOK, err := repoContextFromGlobalPath(root, ".")
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if ctxOK {
		if err := validateRepoLocalConfigClaims(); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
		if err := validateRegisteredPathCheckout(ctx); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
	}
	if cfg, err := LoadGlobalConfig(root); err == nil && strings.TrimSpace(cfg.DefaultWorkspace) != "" {
		resolved, err := resolveGlobalWorkspaceConfig(root, cfg.DefaultWorkspace)
		if err != nil {
			return resolved, false, err
		}
		if err := verifyGlobalWorkspaceMatchesCheckout(resolved, root); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
		return resolved, true, nil
	}
	if ctxOK && ctx.GlobalRepo != nil && strings.TrimSpace(ctx.GlobalRepo.Workspace.Name) != "" {
		name := ctx.GlobalRepo.Workspace.Name
		resolved, err := resolveGlobalWorkspaceConfig(root, name)
		if err != nil {
			return resolved, false, err
		}
		if !globalWorkspaceContainsRepo(resolved, ctx.Repo) {
			return WorkspaceConfigResolved{}, false, fmt.Errorf("workspace config unavailable: global workspace %q does not contain registered checkout repo %s", name, ctx.Repo.FullName())
		}
		return resolved, true, nil
	}
	if _, ok, err := localWorkspaceConfigPath(); err != nil {
		return WorkspaceConfigResolved{}, false, err
	} else if ok {
		return WorkspaceConfigResolved{}, false, nil
	}
	repo, hasRepo, err := repoContextFromRepoLocalConfigs()
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if hasRepo {
		if err := validateRepoLocalConfigClaims(); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
	} else if ctxOK {
		repo = ctx.Repo
		hasRepo = true
	}
	if !hasRepo {
		return WorkspaceConfigResolved{}, false, nil
	}
	return resolveGlobalWorkspaceContainingRepo(root, repo)
}

func repoLocalConfigCandidatePaths() ([]string, error) {
	bases := []string{"."}
	if output, err := (ExecCommandRunner{}).Run("git", "rev-parse", "--show-toplevel"); err == nil {
		root := strings.TrimRight(string(output), "\r\n")
		if root != "" && root != "." {
			bases = append(bases, root)
		}
	} else if !isGitOriginAbsentError(err, ".") {
		return nil, fmt.Errorf("resolve git checkout root: %w", err)
	}
	return repoLocalConfigCandidatePathsForBases(bases), nil
}

func repoLocalConfigCandidatePathsForBases(bases []string) []string {
	seen := map[string]struct{}{}
	paths := make([]string, 0, len(bases)*2)
	for _, base := range bases {
		for _, path := range []string{DefaultInitConfigPath(base), filepath.Join(base, ".gira", "config.toml")} {
			clean := filepath.Clean(path)
			if _, ok := seen[clean]; ok {
				continue
			}
			seen[clean] = struct{}{}
			paths = append(paths, clean)
		}
	}
	return paths
}

func repoLocalConfigOriginRoot(path string) (string, bool) {
	separator := string(filepath.Separator)
	parts := strings.Split(path, separator)
	last := len(parts) - 1
	for last >= 0 && (parts[last] == "" || parts[last] == ".") {
		last--
	}
	if last < 0 || (parts[last] != "config.yaml" && parts[last] != "config.toml") {
		return "", false
	}
	giraIndex := last - 1
	for giraIndex >= 0 && (parts[giraIndex] == "" || parts[giraIndex] == ".") {
		giraIndex--
	}
	if giraIndex < 0 || parts[giraIndex] != ".gira" {
		return "", false
	}
	root := strings.Join(parts[:giraIndex], separator)
	if root == "" {
		if strings.HasPrefix(path, separator) {
			return separator, true
		}
		return ".", true
	}
	return root, true
}

func repoLocalConfigCandidatePathsForPath(path string) ([]string, error) {
	canonicalPath := canonicalWorkspaceIdentityPath(path)
	if strings.TrimSpace(canonicalPath) == "" {
		return nil, fmt.Errorf("resolve repo-local config path %q: empty path", path)
	}
	roots := []string{}
	rootSeen := map[string]struct{}{}
	addRoot := func(root string) {
		resolved := canonicalWorkspaceIdentityPath(root)
		if strings.TrimSpace(resolved) == "" {
			resolved = root
		}
		clean := filepath.Clean(resolved)
		if _, ok := rootSeen[clean]; ok {
			return
		}
		rootSeen[clean] = struct{}{}
		roots = append(roots, clean)
	}
	if originRoot, ok := repoLocalConfigOriginRoot(path); ok {
		addRoot(originRoot)
	}
	if isRepoLocalConfigPathShape(canonicalPath) {
		addRoot(filepath.Dir(filepath.Dir(filepath.Clean(canonicalPath))))
	}
	if len(roots) == 0 {
		absPath, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve repo-local config path %q: %w", path, err)
		}
		addRoot(filepath.Dir(filepath.Dir(filepath.Clean(absPath))))
	}
	bases := []string{}
	baseSeen := map[string]struct{}{}
	addBase := func(base string) {
		if strings.TrimSpace(base) == "" {
			return
		}
		clean := filepath.Clean(base)
		if _, ok := baseSeen[clean]; ok {
			return
		}
		baseSeen[clean] = struct{}{}
		bases = append(bases, clean)
	}
	for _, root := range roots {
		addBase(root)
		addBase(canonicalWorkspaceIdentityPath(root))
		if output, err := (ExecCommandRunner{}).Run("git", "-C", root, "rev-parse", "--show-toplevel"); err == nil {
			top := strings.TrimRight(string(output), "\r\n")
			if top != "" {
				addBase(top)
				addBase(canonicalWorkspaceIdentityPath(top))
			}
		} else if !isGitOriginAbsentError(err, root) {
			return nil, fmt.Errorf("resolve git checkout root: %w", err)
		}
	}
	return repoLocalConfigCandidatePathsForBases(bases), nil
}

func validateRepoLocalConfigClaimsForPath(path string) error {
	paths, err := repoLocalConfigCandidatePathsForPath(path)
	if err != nil {
		return err
	}
	firstPath := ""
	var firstRepo RepoRef
	for _, candidatePath := range paths {
		if err := validateRepoLocalConfigRepo(candidatePath); err != nil {
			return err
		}
		repo, hasRepo, err := repoContextFromConfig(candidatePath)
		if err != nil {
			return err
		}
		if !hasRepo {
			continue
		}
		if firstPath == "" {
			firstPath = candidatePath
			firstRepo = repo
			continue
		}
		if !sameRepoRef(firstRepo, repo) {
			return fmt.Errorf("repo-local configs declare conflicting repos: %s declares %s and %s declares %s", firstPath, firstRepo.FullName(), candidatePath, repo.FullName())
		}
	}
	return nil
}

func repoContextFromRepoLocalConfigs() (RepoRef, bool, error) {
	paths, err := repoLocalConfigCandidatePaths()
	if err != nil {
		return RepoRef{}, false, err
	}
	for _, path := range paths {
		repo, ok, err := repoContextFromConfig(path)
		if err != nil {
			return RepoRef{}, false, err
		}
		if ok {
			return repo, true, nil
		}
	}
	return RepoRef{}, false, nil
}

func checkoutRepoForWorkspaceSelector(configRoot string) (RepoRef, bool, error) {
	configured, hasConfig, err := repoContextFromRepoLocalConfigs()
	if err != nil {
		return RepoRef{}, false, err
	}
	origin, hasOrigin, err := repoContextFromGitOrigin(".", ExecCommandRunner{})
	if err != nil {
		return RepoRef{}, false, err
	}
	if hasOrigin {
		if hasConfig {
			if !sameRepoRef(configured, origin) {
				return RepoRef{}, false, fmt.Errorf("repo-local config %s declares repo %s but checkout origin is %s", DefaultInitConfigPath("."), configured.FullName(), origin.FullName())
			}
			// Preserve the configured spelling when it matches the origin so
			// case-sensitive registry paths continue to resolve.
			return configured, true, nil
		}
		return origin, true, nil
	}
	if hasConfig {
		return configured, true, nil
	}
	if ctx, ok, err := repoContextFromGlobalPath(configRoot, "."); err != nil {
		return RepoRef{}, false, err
	} else if ok {
		return ctx.Repo, true, nil
	}
	return RepoRef{}, false, nil
}

func validateRepoLocalConfigRepo(path string) error {
	configured, hasConfig, err := repoContextFromConfig(path)
	if err != nil || !hasConfig {
		return err
	}
	checkoutDirs := []string{}
	seen := map[string]struct{}{}
	addCheckoutDir := func(dir string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		resolved := canonicalWorkspaceIdentityPath(dir)
		if strings.TrimSpace(resolved) == "" {
			resolved = dir
		}
		clean := filepath.Clean(resolved)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		checkoutDirs = append(checkoutDirs, clean)
	}
	selectionDir := filepath.Dir(path)
	if filepath.Base(selectionDir) == ".gira" {
		selectionDir = filepath.Dir(selectionDir)
	}
	addCheckoutDir(selectionDir)
	if canonicalPath := canonicalWorkspaceIdentityPath(path); strings.TrimSpace(canonicalPath) != "" {
		addCheckoutDir(filepath.Dir(canonicalPath))
	}
	for _, checkoutDir := range checkoutDirs {
		origin, hasOrigin, err := repoContextFromGitOrigin(checkoutDir, ExecCommandRunner{})
		if err != nil {
			return err
		}
		if hasOrigin && !sameRepoRef(configured, origin) {
			return fmt.Errorf("repo-local config %s declares repo %s but checkout origin is %s; update repo to match the checkout or rerun gira workspace init without --merge in this checkout", path, configured.FullName(), origin.FullName())
		}
	}
	return nil
}

func validateRepoLocalConfigClaims() error {
	paths, err := repoLocalConfigCandidatePaths()
	if err != nil {
		return err
	}
	firstPath := ""
	var firstRepo RepoRef
	for _, path := range paths {
		if err := validateRepoLocalConfigRepo(path); err != nil {
			return err
		}
		repo, hasRepo, err := repoContextFromConfig(path)
		if err != nil {
			return err
		}
		if !hasRepo {
			continue
		}
		if firstPath == "" {
			firstPath = path
			firstRepo = repo
			continue
		}
		if !sameRepoRef(firstRepo, repo) {
			return fmt.Errorf("repo-local configs declare conflicting repos: %s declares %s and %s declares %s", firstPath, firstRepo.FullName(), path, repo.FullName())
		}
	}
	return nil
}

func resolveProjectsSyncWorkspaceFromRepoRegistry(configRoot string) (WorkspaceConfigResolved, bool, error) {
	ctx, ctxOK, err := repoContextFromGlobalPath(configRoot, ".")
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if ctxOK {
		if err := validateRepoLocalConfigClaims(); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
		if err := validateRegisteredPathCheckout(ctx); err != nil {
			return WorkspaceConfigResolved{}, false, err
		}
		if ctx.GlobalRepo != nil && strings.TrimSpace(ctx.GlobalRepo.Workspace.Name) != "" {
			name := ctx.GlobalRepo.Workspace.Name
			resolved, err := resolveGlobalWorkspaceConfig(configRoot, name)
			if err != nil {
				return WorkspaceConfigResolved{}, false, err
			}
			if !globalWorkspaceContainsRepo(resolved, ctx.Repo) {
				return WorkspaceConfigResolved{}, false, fmt.Errorf("workspace config unavailable: global workspace %q does not contain registered checkout repo %s", name, ctx.Repo.FullName())
			}
			resolved.Source = "global_repo_registry"
			return resolved, true, nil
		}
	}
	repo, hasRepo, err := checkoutRepoForWorkspaceSelector(configRoot)
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if !hasRepo {
		return WorkspaceConfigResolved{}, false, nil
	}
	entry, _, ok, err := loadOptionalGlobalRepoRegistryEntry(configRoot, repo)
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if !ok || strings.TrimSpace(entry.Workspace.Name) == "" {
		return WorkspaceConfigResolved{}, false, nil
	}
	resolved, err := resolveGlobalWorkspaceConfig(configRoot, entry.Workspace.Name)
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if !globalWorkspaceContainsRepo(resolved, repo) {
		return WorkspaceConfigResolved{}, false, fmt.Errorf("workspace config unavailable: global workspace %q does not contain registered checkout repo %s", entry.Workspace.Name, repo.FullName())
	}
	resolved.Source = "global_repo_registry"
	return resolved, true, nil
}

func localWorkspaceConfigPath() (string, bool, error) {
	paths, err := repoLocalConfigCandidatePaths()
	if err != nil {
		return "", false, err
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if _, err := resolveWorkspaceConfigFile(path, "repo_local_contract"); err != nil {
			continue
		}
		return path, true, nil
	}
	return "", false, nil
}

func globalWorkspaceContainsRepo(workspace WorkspaceConfigResolved, repo RepoRef) bool {
	return sameRepoRef(workspace.InboxRepo, repo) || workspaceContainsRepo(workspace.Repos, repo)
}

func validateRegisteredPathCheckout(ctx ResolvedRepoContext) error {
	if err := validateRepoLocalConfigClaims(); err != nil {
		return err
	}
	origin, hasOrigin, err := repoContextFromGitOrigin(".", ExecCommandRunner{})
	if err != nil {
		return err
	}
	if hasOrigin {
		if !sameRepoRef(origin, ctx.Repo) {
			return fmt.Errorf("global repo registry path %s declares repo %s but checkout origin is %s", ctx.GlobalRepoPath, ctx.Repo.FullName(), origin.FullName())
		}
		return nil
	}
	paths, err := repoLocalConfigCandidatePaths()
	if err != nil {
		return err
	}
	for _, path := range paths {
		configured, hasConfig, err := repoContextFromConfig(path)
		if err != nil {
			return err
		}
		if hasConfig && !sameRepoRef(configured, ctx.Repo) {
			return fmt.Errorf("global repo registry path %s declares repo %s but repo-local config declares repo %s", ctx.GlobalRepoPath, ctx.Repo.FullName(), configured.FullName())
		}
	}
	return nil
}

func verifyGlobalWorkspaceMatchesCheckout(workspace WorkspaceConfigResolved, configRoot string) error {
	if err := validateRepoLocalConfigClaims(); err != nil {
		return err
	}
	repo, ok, err := repoContextFromGitOrigin(".", ExecCommandRunner{})
	if err != nil {
		return err
	}
	if !ok {
		repo, ok, err = repoContextFromRepoLocalConfigs()
		if err != nil {
			return err
		}
	}
	if !ok {
		if ctx, ctxOK, err := repoContextFromGlobalPath(configRoot, "."); err != nil {
			return err
		} else if ctxOK {
			repo = ctx.Repo
			ok = true
		}
	}
	if !ok {
		return nil
	}
	if sameRepoRef(workspace.InboxRepo, repo) || workspaceContainsRepo(workspace.Repos, repo) {
		return nil
	}
	return fmt.Errorf("workspace config unavailable: global workspace %q does not contain checkout repo %s", workspace.Name, repo.FullName())
}

func resolveGlobalWorkspaceConfig(configRoot string, name string) (WorkspaceConfigResolved, error) {
	entry, err := LoadGlobalWorkspaceRegistryEntry(configRoot, name)
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	path, err := GlobalWorkspaceRegistryPath(configRoot, name)
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	resolved, err := resolveWorkspaceConfigFile(path, "global_workspace")
	if err != nil {
		return WorkspaceConfigResolved{}, err
	}
	resolved.Project = entry.Workspace.Project
	resolved.Source = "global_workspace"
	resolved.ConfigPath = path
	return resolved, nil
}

func resolveGlobalWorkspaceContainingRepo(configRoot string, repo RepoRef) (WorkspaceConfigResolved, bool, error) {
	root, err := GlobalWorkspacesRoot(configRoot)
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return WorkspaceConfigResolved{}, false, nil
		}
		return WorkspaceConfigResolved{}, false, err
	}
	var matches []WorkspaceConfigResolved
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".yaml") {
			return nil
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		resolved, err := resolveGlobalWorkspaceConfig(configRoot, name)
		if err != nil {
			return err
		}
		if sameRepoRef(resolved.InboxRepo, repo) || workspaceContainsRepo(resolved.Repos, repo) {
			matches = append(matches, resolved)
		}
		return nil
	})
	if err != nil {
		return WorkspaceConfigResolved{}, false, err
	}
	if len(matches) > 1 {
		return WorkspaceConfigResolved{}, false, fmt.Errorf("workspace config unavailable: multiple global workspaces contain %s", repo.FullName())
	}
	if len(matches) == 1 {
		return matches[0], true, nil
	}
	return WorkspaceConfigResolved{}, false, nil
}

func loadWorkspaceConfig(path string) (InitConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return InitConfig{}, fmt.Errorf("read workspace config %q: %w", path, err)
	}
	var cfg InitConfig
	switch strings.ToLower(filepath.Ext(path)) {
	case ".toml":
		if err := toml.Unmarshal(content, &cfg); err != nil {
			return InitConfig{}, fmt.Errorf("parse workspace config %q: %w", path, err)
		}
	default:
		if err := yaml.Unmarshal(content, &cfg); err != nil {
			return InitConfig{}, fmt.Errorf("parse workspace config %q: %w", path, err)
		}
	}
	return cfg, nil
}

func (c GHWorkspaceClient) FetchInboxTickets(repo RepoRef) ([]PortfolioRawTicket, error) {
	tickets, err := NewGHPortfolioClient(repo, c.runner).FetchTickets()
	if err != nil {
		return nil, actionableGitHubStatusError(err)
	}
	return tickets, nil
}

func (c GHWorkspaceClient) FetchStatus(repo RepoRef, now time.Time, staleDays int) (StatusSummary, error) {
	summary, err := BuildStatusSummaryWithOptions(NewGHStatusClient(repo, c.runner), now, staleDays, StatusSummaryOptions{IncludePullRequests: false})
	if err != nil {
		return StatusSummary{}, actionableGitHubStatusError(err)
	}
	return summary, nil
}

func (c GHWorkspaceClient) FetchQueueStatuses(repo RepoRef, summary StatusSummary, _ time.Time, _ int) (WorkspaceQueueStatusSnapshot, error) {
	snapshot := WorkspaceQueueStatusSnapshot{}
	for _, issue := range summary.Issues.Open {
		status := workspaceQueueStatusFromIssue(summary.Repo, issue)
		if workspaceQueueStatusIs(status, "in-review") {
			detailed, err := GetWorkStatus(repo, issue.Number, c.runner)
			if err != nil {
				snapshot.Warnings = append(snapshot.Warnings, fmt.Sprintf("workspace queue detail unavailable for %s#%d: %v", repo.FullName(), issue.Number, err))
			} else {
				status = detailed
			}
		}
		snapshot.Statuses = append(snapshot.Statuses, status)
	}
	return snapshot, nil
}

func (c GHWorkspaceClient) FetchRateLimit() (WorkspaceRateLimit, error) {
	var raw struct {
		Resources struct {
			Core struct {
				Limit     int   `json:"limit"`
				Remaining int   `json:"remaining"`
				Reset     int64 `json:"reset"`
			} `json:"core"`
			GraphQL struct {
				Limit     int   `json:"limit"`
				Remaining int   `json:"remaining"`
				Reset     int64 `json:"reset"`
			} `json:"graphql"`
		} `json:"resources"`
		Rate struct {
			Limit     int   `json:"limit"`
			Remaining int   `json:"remaining"`
			Reset     int64 `json:"reset"`
		} `json:"rate"`
	}
	output, err := c.runner.Run("gh", "api", "rate_limit")
	if err != nil {
		return WorkspaceRateLimit{}, actionableGitHubStatusError(err)
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return WorkspaceRateLimit{}, fmt.Errorf("parse gh rate limit JSON: %w", err)
	}
	limit := raw.Resources.Core.Limit
	remaining := raw.Resources.Core.Remaining
	reset := raw.Resources.Core.Reset
	if limit == 0 && raw.Rate.Limit > 0 {
		limit = raw.Rate.Limit
		remaining = raw.Rate.Remaining
		reset = raw.Rate.Reset
	}
	resetAt := ""
	if reset > 0 {
		resetAt = time.Unix(reset, 0).UTC().Format(time.RFC3339)
	}
	graphQLResetAt := ""
	if raw.Resources.GraphQL.Reset > 0 {
		graphQLResetAt = time.Unix(raw.Resources.GraphQL.Reset, 0).UTC().Format(time.RFC3339)
	}
	return WorkspaceRateLimit{
		Limit:            limit,
		Remaining:        remaining,
		ResetAt:          resetAt,
		GraphQLLimit:     raw.Resources.GraphQL.Limit,
		GraphQLRemaining: raw.Resources.GraphQL.Remaining,
		GraphQLResetAt:   graphQLResetAt,
	}, nil
}

func (c GHWorkspaceClient) CreateInboxTicket(repo RepoRef, title string, body string) (WorkspaceTicketRef, error) {
	output, err := c.runner.Run("gh", "issue", "create", "--repo", repo.FullName(), "--title", title, "--body", body, "--label", "type:epic", "--label", "status:ready")
	if err != nil {
		return WorkspaceTicketRef{}, err
	}
	url := strings.TrimSpace(string(output))
	return WorkspaceTicketRef{Repo: repo.FullName(), Number: extractIssueNumber(url), URL: url}, nil
}

func (c GHWorkspaceClient) CreateExecutionIssue(repo RepoRef, ticket PortfolioTicket, inboxRepo RepoRef) (PortfolioLoweredIssue, error) {
	return NewGHPortfolioLowerClient(inboxRepo, c.runner).CreateExecutionIssue(repo, ticket, inboxRepo)
}

func (c GHWorkspaceClient) UpdateInboxTicketChildIssue(inboxRepo RepoRef, ticket PortfolioTicket, childIssue string) error {
	return NewGHPortfolioLowerClient(inboxRepo, c.runner).UpdatePortfolioChildIssues(ticket, []string{childIssue})
}

func BuildWorkspaceStatusReport(config WorkspaceConfigResolved, client WorkspaceClient, now time.Time, staleDays int) (WorkspaceReport, error) {
	return BuildWorkspaceStatusReportWithOptions(config, client, now, staleDays, WorkspaceStatusOptions{})
}

func BuildWorkspaceStatusReportWithOptions(config WorkspaceConfigResolved, client WorkspaceClient, now time.Time, staleDays int, options WorkspaceStatusOptions) (WorkspaceReport, error) {
	repos, err := selectWorkspaceStatusRepos(config.Repos, options)
	if err != nil {
		return WorkspaceReport{}, err
	}
	report := WorkspaceReport{
		Workspace:  WorkspaceSummary{Name: config.Name, Owner: config.Owner},
		Source:     config.Source,
		ConfigPath: config.ConfigPath,
		Inbox:      WorkspaceInbox{Repo: config.InboxRepo.FullName()},
		FetchedAt:  now.UTC().Format(time.RFC3339),
	}
	cache, err := newWorkspaceStatusCache(options, now)
	if err != nil {
		return WorkspaceReport{}, err
	}
	report.Cache = cache.summary()
	if provider, ok := client.(WorkspaceRateLimitClient); ok {
		rateLimit, err := provider.FetchRateLimit()
		if err != nil {
			report.Warnings = append(report.Warnings, err.Error())
		} else {
			rateLimit.EstimatedRequests = estimateWorkspaceStatusRequests(config, repos)
			rateLimit.BudgetOK = rateLimit.Limit == 0 || rateLimit.Remaining >= rateLimit.EstimatedRequests
			report.RateLimit = &rateLimit
		}
	}
	if !workspaceContainsRepo(config.Repos, config.InboxRepo) {
		tickets, err := client.FetchInboxTickets(config.InboxRepo)
		if err != nil {
			repoName := config.InboxRepo.FullName()
			errText := err.Error()
			report.FailedRepos = append(report.FailedRepos, WorkspaceFailedRepo{Repo: repoName, Error: errText})
			report.Warnings = append(report.Warnings, fmt.Sprintf("workspace status unavailable for %s: %s", repoName, errText))
		} else {
			parsed, diagnostics := ParsePortfolioTickets(tickets, config.Repos)
			invalid := portfolioInvalidTickets(diagnostics)
			for _, ticket := range parsed {
				status := workspaceInboxStatus(ticket, invalid)
				item := WorkspaceBacklogItem{Source: "inbox", Repo: config.InboxRepo.FullName(), Number: ticket.Number, Title: ticket.Title, State: ticket.State, Status: status, Priority: ticket.Priority, URL: ticket.URL, NeedsRouting: status == "needs-routing", ChildIssues: append([]string(nil), ticket.ChildIssues...)}
				report.Backlog = append(report.Backlog, item)
				if !strings.EqualFold(ticket.State, "open") {
					continue
				}
				report.Inbox.Open++
				if item.NeedsRouting {
					report.Inbox.NeedsRouting++
				}
				if status == "ready-to-route" {
					report.Inbox.ExecutionReady++
				}
			}
		}
	}
	results := fetchWorkspaceStatusSummaries(repos, client, now, staleDays, options, cache)
	summaries := make([]StatusSummary, 0, len(results))
	for _, result := range results {
		if result.err != nil {
			repoName := result.repo.FullName()
			errText := result.err.Error()
			report.FailedRepos = append(report.FailedRepos, WorkspaceFailedRepo{Repo: repoName, Error: errText})
			report.Warnings = append(report.Warnings, fmt.Sprintf("workspace status unavailable for %s: %s", repoName, errText))
			continue
		}
		summaries = append(summaries, result.summary)
	}
	report.Cache = cache.summary()
	queueStatuses := []WorkStatusResult{}
	queueDetailRequests := 0
	included := make([]StatusSummary, 0, len(summaries))
	for _, summary := range summaries {
		repoView := workspaceRepoFromStatus(summary)
		if options.ActiveOnly && !workspaceRepoIsActive(repoView) {
			continue
		}
		addWorkspaceStatusSummary(&report, summary, repoView)
		included = append(included, summary)
	}
	if options.IncludeQueueDetail {
		if provider, ok := client.(WorkspaceQueueStatusClient); ok {
			for _, summary := range included {
				queueDetailRequests += estimateWorkspaceQueueDetailRequests(summary)
			}
			statuses, warnings, failures := fetchWorkspaceQueueDetailStatuses(provider, included, now, staleDays, options, cache)
			queueStatuses = append(queueStatuses, statuses...)
			report.Warnings = append(report.Warnings, warnings...)
			report.DetailFailures = append(report.DetailFailures, failures...)
		} else {
			for _, summary := range included {
				queueStatuses = append(queueStatuses, workspaceQueueStatusesFromSummary(summary)...)
			}
		}
	} else {
		for _, summary := range included {
			queueStatuses = append(queueStatuses, workspaceQueueStatusesFromSummary(summary)...)
		}
	}
	report.Cache = cache.summary()
	report.Queues = BuildWorkspaceQueues(report.Workspace, queueStatuses)
	if report.RateLimit != nil && queueDetailRequests > 0 {
		report.RateLimit.EstimatedRequests += queueDetailRequests
		report.RateLimit.BudgetOK = report.RateLimit.Limit == 0 || report.RateLimit.Remaining >= report.RateLimit.EstimatedRequests
	}
	if report.RateLimit != nil {
		report.Warnings = append(report.Warnings, workspaceRateLimitWarnings(*report.RateLimit)...)
	}
	sortWorkspaceBacklog(report.Backlog)
	report.Counts.InboxOpen = report.Inbox.Open
	report.Counts.Backlog = len(report.Backlog)
	report.NextSteps = workspaceNextSteps(report, config.ConfigPath)
	return report, nil
}

func workspaceRateLimitWarnings(rateLimit WorkspaceRateLimit) []string {
	warnings := []string{}
	if rateLimit.Limit > 0 && rateLimit.Remaining < rateLimit.EstimatedRequests {
		warnings = append(warnings, fmt.Sprintf("GitHub API budget low (rest core remaining=%d estimated=%d); inspect with gira ops limit", rateLimit.Remaining, rateLimit.EstimatedRequests))
	} else if warning := apiLimitBucketWarning("REST core", APILimitBucket{Limit: rateLimit.Limit, Remaining: rateLimit.Remaining, ResetAt: rateLimit.ResetAt}); warning != "" {
		warnings = append(warnings, warning)
	}
	if warning := apiLimitBucketWarning("GraphQL", APILimitBucket{Limit: rateLimit.GraphQLLimit, Remaining: rateLimit.GraphQLRemaining, ResetAt: rateLimit.GraphQLResetAt}); warning != "" {
		warnings = append(warnings, warning)
	}
	return warnings
}

func BuildWorkspaceSyncReport(config WorkspaceConfigResolved, syncer func(RepoRef, bool, bool) (SyncPlan, error), dryRun bool, bootstrapIssues bool) (WorkspaceSyncReport, error) {
	report := WorkspaceSyncReport{Workspace: WorkspaceSummary{Name: config.Name, Owner: config.Owner}, Command: "workspace sync", DryRun: dryRun}
	repos := append([]RepoRef{config.InboxRepo}, config.Repos...)
	for i, repo := range repos {
		plan, err := syncer(repo, dryRun, bootstrapIssues)
		if err != nil {
			return WorkspaceSyncReport{}, err
		}
		role := "execution"
		if i == 0 {
			role = "inbox"
		}
		row := WorkspaceSyncRepoReport{
			Repo:                  repo.FullName(),
			Role:                  role,
			LabelsCreate:          countLabelActions(plan.Labels, PlanCreate),
			LabelsUpdate:          countLabelActions(plan.Labels, PlanUpdate),
			MilestonesCreate:      countMilestoneActions(plan.Milestones, PlanCreate),
			MilestonesUpdate:      countMilestoneActions(plan.Milestones, PlanUpdate),
			BootstrapIssuesCreate: countBootstrapIssueActions(plan.BootstrapIssues, PlanCreate),
		}
		report.Repos = append(report.Repos, row)
		report.Counts.Repos++
		report.Counts.LabelsCreate += row.LabelsCreate
		report.Counts.LabelsUpdate += row.LabelsUpdate
		report.Counts.MilestonesCreate += row.MilestonesCreate
		report.Counts.MilestonesUpdate += row.MilestonesUpdate
		report.Counts.BootstrapIssuesCreate += row.BootstrapIssuesCreate
	}
	if dryRun {
		report.NextSteps = []string{"review workspace sync plan", "gira workspace sync --apply --config " + workspaceNextStepConfigPath(config.ConfigPath)}
	} else {
		report.NextSteps = []string{"gira workspace status --config " + workspaceNextStepConfigPath(config.ConfigPath)}
	}
	return report, nil
}

func BuildWorkspaceTicketNewReport(config WorkspaceConfigResolved, client WorkspaceClient, title string, body string) (WorkspaceTicketNewReport, error) {
	if strings.TrimSpace(title) == "" {
		return WorkspaceTicketNewReport{}, fmt.Errorf("--title is required")
	}
	if strings.TrimSpace(body) == "" {
		body = renderWorkspaceInboxBody(title)
	}
	created, err := client.CreateInboxTicket(config.InboxRepo, title, body)
	if err != nil {
		return WorkspaceTicketNewReport{}, err
	}
	return WorkspaceTicketNewReport{Command: "workspace ticket new", Workspace: WorkspaceSummary{Name: config.Name, Owner: config.Owner}, InboxRepo: config.InboxRepo.FullName(), Title: title, Created: &created}, nil
}

func BuildWorkspaceTicketNewRouteReport(config WorkspaceConfigResolved, client WorkspaceClient, title string, body string, targetRepo RepoRef, dryRun bool) (WorkspaceTicketNewReport, error) {
	if strings.TrimSpace(title) == "" {
		return WorkspaceTicketNewReport{}, fmt.Errorf("--title is required")
	}
	if !workspaceContainsRepo(config.Repos, targetRepo) {
		return WorkspaceTicketNewReport{}, fmt.Errorf("%s is not in workspace.repos", targetRepo.FullName())
	}
	if strings.TrimSpace(body) == "" {
		body = renderWorkspaceInboxBody(title)
	}
	report := WorkspaceTicketNewReport{
		Command:    "workspace ticket new",
		Workspace:  WorkspaceSummary{Name: config.Name, Owner: config.Owner},
		InboxRepo:  config.InboxRepo.FullName(),
		Title:      title,
		TargetRepo: targetRepo.FullName(),
		DryRun:     dryRun,
		Actions: []WorkspaceRouteAction{
			{Action: "inbox_ticket:create", Repo: config.InboxRepo.FullName(), Reason: "capture workspace ticket before routing"},
			{Action: "execution_issue:create", Repo: targetRepo.FullName(), Reason: "route inbox ticket to execution repo"},
		},
	}
	if dryRun {
		report.NextSteps = []string{fmt.Sprintf("gira workspace ticket new %s --repo %s --apply", QuoteShellArg(title), QuoteShellArg(targetRepo.FullName()))}
		return report, nil
	}
	created, err := client.CreateInboxTicket(config.InboxRepo, title, body)
	if err != nil {
		return WorkspaceTicketNewReport{}, err
	}
	report.Created = &created
	ticket := normalizeWorkspaceRouteTicket(PortfolioTicket{
		Number: created.Number,
		Title:  title,
		State:  "open",
		URL:    created.URL,
		Body:   body,
		Goal:   title,
	}, targetRepo)
	executionIssue, err := client.CreateExecutionIssue(targetRepo, ticket, config.InboxRepo)
	if err != nil {
		return WorkspaceTicketNewReport{}, err
	}
	report.ExecutionIssue = &executionIssue
	childIssue := fmt.Sprintf("%s#%d", targetRepo.FullName(), executionIssue.Number)
	if err := client.UpdateInboxTicketChildIssue(config.InboxRepo, ticket, childIssue); err != nil {
		return WorkspaceTicketNewReport{}, err
	}
	report.Actions = append(report.Actions, WorkspaceRouteAction{Action: "inbox_ticket:update_child_issues", Repo: config.InboxRepo.FullName(), Reason: "link created execution issue"})
	report.NextSteps = []string{fmt.Sprintf("gira ticket start --repo %s --ticket %d --apply", QuoteShellArg(targetRepo.FullName()), executionIssue.Number)}
	return report, nil
}

func BuildWorkspaceTicketRouteReport(config WorkspaceConfigResolved, client WorkspaceClient, ticketNumber int, targetRepo RepoRef, dryRun bool) (WorkspaceTicketRouteReport, error) {
	if ticketNumber <= 0 {
		return WorkspaceTicketRouteReport{}, fmt.Errorf("--ticket is required")
	}
	if !workspaceContainsRepo(config.Repos, targetRepo) {
		return WorkspaceTicketRouteReport{}, fmt.Errorf("%s is not in workspace.repos", targetRepo.FullName())
	}
	tickets, err := client.FetchInboxTickets(config.InboxRepo)
	if err != nil {
		return WorkspaceTicketRouteReport{}, err
	}
	parsed, _ := ParsePortfolioTickets(tickets, append(config.Repos, targetRepo))
	var ticket PortfolioTicket
	found := false
	for _, candidate := range parsed {
		if candidate.Number == ticketNumber {
			ticket = normalizeWorkspaceRouteTicket(candidate, targetRepo)
			found = true
			break
		}
	}
	if !found {
		return WorkspaceTicketRouteReport{}, fmt.Errorf("workspace inbox ticket #%d not found", ticketNumber)
	}
	report := WorkspaceTicketRouteReport{
		Command:    "workspace ticket route",
		Workspace:  WorkspaceSummary{Name: config.Name, Owner: config.Owner},
		InboxRepo:  config.InboxRepo.FullName(),
		Ticket:     ticketNumber,
		TargetRepo: targetRepo.FullName(),
		DryRun:     dryRun,
		Actions:    []WorkspaceRouteAction{{Action: "execution_issue:create", Repo: targetRepo.FullName(), Reason: "route inbox ticket to execution repo"}},
	}
	if existing, ok := childIssueRefs(ticket.ChildIssues)[targetRepo.FullName()]; ok {
		report.Actions = []WorkspaceRouteAction{{Action: "execution_issue:reuse", Repo: targetRepo.FullName(), Issue: existing.Number, Reason: "inbox ticket already links this execution repo"}}
		report.Created = &PortfolioLoweredIssue{Repo: targetRepo.FullName(), Number: existing.Number, URL: fmt.Sprintf("https://github.com/%s/issues/%d", targetRepo.FullName(), existing.Number)}
		report.NextSteps = []string{fmt.Sprintf("gira ticket start --repo %s --ticket %d --dry-run", QuoteShellArg(targetRepo.FullName()), existing.Number)}
		return report, nil
	}
	if dryRun {
		report.NextSteps = []string{fmt.Sprintf("gira workspace ticket route --ticket %d --repo %s --apply", ticketNumber, QuoteShellArg(targetRepo.FullName()))}
		return report, nil
	}
	created, err := client.CreateExecutionIssue(targetRepo, ticket, config.InboxRepo)
	if err != nil {
		return WorkspaceTicketRouteReport{}, err
	}
	report.Created = &created
	childIssue := fmt.Sprintf("%s#%d", targetRepo.FullName(), created.Number)
	if err := client.UpdateInboxTicketChildIssue(config.InboxRepo, ticket, childIssue); err != nil {
		return WorkspaceTicketRouteReport{}, err
	}
	report.Actions = append(report.Actions, WorkspaceRouteAction{Action: "inbox_ticket:update_child_issues", Repo: config.InboxRepo.FullName(), Reason: "link created execution issue"})
	report.NextSteps = []string{fmt.Sprintf("gira ticket start --repo %s --ticket %d --dry-run", QuoteShellArg(targetRepo.FullName()), created.Number)}
	return report, nil
}

func BuildWorkspaceProjectPlanReport(config WorkspaceConfigResolved, builder func(RepoRef) (ProjectSyncReport, error)) (WorkspaceProjectPlanReport, error) {
	report := WorkspaceProjectPlanReport{Workspace: WorkspaceSummary{Name: config.Name, Owner: config.Owner}, Command: "workspace project plan", NextSteps: []string{"GitHub Projects v2 mutation is not part of this slice"}}
	for _, repo := range config.Repos {
		item, err := builder(repo)
		if err != nil {
			return WorkspaceProjectPlanReport{}, err
		}
		report.Repos = append(report.Repos, item)
	}
	return report, nil
}

func FormatWorkspaceReport(report WorkspaceReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "workspace: %s (%s)\n", report.Workspace.Name, report.Workspace.Owner)
	if strings.TrimSpace(report.Source) != "" {
		fmt.Fprintf(&b, "source: %s %s\n", report.Source, report.ConfigPath)
	}
	if report.Cache.Enabled {
		fmt.Fprintf(&b, "cache: ttl=%ds hits=%d misses=%d writes=%d stale=%d root=%s\n", report.Cache.TTLSeconds, report.Cache.Hits, report.Cache.Misses, report.Cache.Writes, report.Cache.Stale, report.Cache.Root)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(&b, "warning: %s\n", warning)
	}
	if len(report.FailedRepos) > 0 {
		b.WriteString("failed repos:\n")
		for _, failed := range report.FailedRepos {
			fmt.Fprintf(&b, "  %s: %s\n", failed.Repo, failed.Error)
		}
	}
	fmt.Fprintf(&b, "inbox:     %s open=%d needs-routing=%d ready-to-route=%d\n", report.Inbox.Repo, report.Inbox.Open, report.Inbox.NeedsRouting, report.Inbox.ExecutionReady)
	b.WriteString("repos:\n")
	for _, repo := range report.Repos {
		fmt.Fprintf(&b, "  %s open=%d ready=%d in-progress=%d blocked=%d stale=%d", repo.Repo, repo.Open, repo.Ready, repo.InProgress, repo.Blocked, repo.Stale)
		if repo.ActiveMilestone != "" {
			fmt.Fprintf(&b, " milestone=%s %d%%", repo.ActiveMilestone, repo.ProgressPercent)
		}
		b.WriteString("\n")
	}
	if report.Queues.SchemaVersion != "" {
		fmt.Fprintf(&b, "queues:   agent-ready=%d review-needed=%d finish-ready=%d blocked=%d failed-check=%d human-decision=%d\n",
			report.Queues.Counts.AgentReady,
			report.Queues.Counts.ReviewNeeded,
			report.Queues.Counts.FinishReady,
			report.Queues.Counts.Blocked,
			report.Queues.Counts.FailedCheck,
			report.Queues.Counts.HumanDecision,
		)
	}
	if len(report.Backlog) > 0 {
		b.WriteString("backlog:\n")
		for _, item := range report.Backlog {
			fmt.Fprintf(&b, "  %s#%d %-15s %s\n", item.Repo, item.Number, item.Status, item.Title)
		}
	}
	if len(report.NextSteps) > 0 {
		fmt.Fprintf(&b, "next step: %s\n", report.NextSteps[0])
	}
	return b.String()
}

func FormatWorkspaceSyncReport(report WorkspaceSyncReport) string {
	var b strings.Builder
	mode := "apply"
	if report.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(&b, "workspace sync: %s\n", mode)
	fmt.Fprintf(&b, "workspace: %s (%s)\n", report.Workspace.Name, report.Workspace.Owner)
	for _, repo := range report.Repos {
		fmt.Fprintf(&b, "  %s %s labels create=%d update=%d milestones create=%d update=%d bootstrap create=%d\n", repo.Role, repo.Repo, repo.LabelsCreate, repo.LabelsUpdate, repo.MilestonesCreate, repo.MilestonesUpdate, repo.BootstrapIssuesCreate)
	}
	if len(report.NextSteps) > 0 {
		fmt.Fprintf(&b, "next step: %s\n", report.NextSteps[0])
	}
	return b.String()
}

func FormatWorkspaceTicketNewReport(report WorkspaceTicketNewReport) string {
	if report.TargetRepo == "" {
		if report.Created == nil {
			return fmt.Sprintf("workspace ticket new: %s\n", report.Title)
		}
		return fmt.Sprintf("workspace ticket new: %s#%d %s\nnext step: gira workspace ticket route --ticket %d --repo OWNER/REPO --dry-run\n", report.Created.Repo, report.Created.Number, report.Title, report.Created.Number)
	}
	var b strings.Builder
	mode := "apply"
	if report.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(&b, "workspace ticket new: %s %s -> %s\n", mode, report.Title, report.TargetRepo)
	if report.Created != nil {
		fmt.Fprintf(&b, "inbox: %s#%d %s\n", report.Created.Repo, report.Created.Number, report.Created.URL)
	}
	if report.ExecutionIssue != nil {
		fmt.Fprintf(&b, "execution: %s#%d %s\n", report.ExecutionIssue.Repo, report.ExecutionIssue.Number, report.ExecutionIssue.URL)
	}
	for _, action := range report.Actions {
		fmt.Fprintf(&b, "  %s %s (%s)\n", action.Action, action.Repo, action.Reason)
	}
	if len(report.NextSteps) > 0 {
		fmt.Fprintf(&b, "next step: %s\n", report.NextSteps[0])
	}
	return b.String()
}

func FormatWorkspaceTicketRouteReport(report WorkspaceTicketRouteReport) string {
	var b strings.Builder
	mode := "apply"
	if report.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(&b, "workspace ticket route: %s inbox#%d -> %s\n", mode, report.Ticket, report.TargetRepo)
	for _, action := range report.Actions {
		issue := ""
		if action.Issue > 0 {
			issue = fmt.Sprintf("#%d ", action.Issue)
		}
		fmt.Fprintf(&b, "  %s %s %s(%s)\n", action.Action, action.Repo, issue, action.Reason)
	}
	if report.Created != nil {
		fmt.Fprintf(&b, "created: %s#%d %s\n", report.TargetRepo, report.Created.Number, report.Created.URL)
	}
	if len(report.NextSteps) > 0 {
		fmt.Fprintf(&b, "next step: %s\n", report.NextSteps[0])
	}
	return b.String()
}

func workspaceInboxStatus(ticket PortfolioTicket, invalid map[int]struct{}) string {
	if strings.EqualFold(ticket.State, "closed") {
		return "done"
	}
	if _, ok := invalid[ticket.Number]; ok {
		return "blocked"
	}
	if len(ticket.ChildIssues) > 0 {
		return "routed"
	}
	if ticket.Routing == "single_repo" || ticket.Routing == "multi_repo" {
		return "ready-to-route"
	}
	return "needs-routing"
}

func workspaceRepoFromStatus(summary StatusSummary) WorkspaceRepo {
	view := WorkspaceRepo{Categories: summary.Counts.Issues.Categories, Repo: summary.Repo, Open: summary.Counts.Issues.Open, Blocked: summary.Counts.Issues.BlockedOpen, Stale: summary.Counts.Issues.StaleOpen}
	for _, issue := range summary.Issues.Open {
		status := deriveStatus(issue.Labels).raw
		switch status {
		case "ready":
			view.Ready++
		case "in-progress":
			view.InProgress++
		}
	}
	for _, milestone := range summary.Milestones {
		if milestone.State == "open" && milestone.TotalIssues > 0 {
			view.ActiveMilestone = milestone.Title
			view.ProgressPercent = milestone.ProgressPercent
			break
		}
	}
	return view
}

func workspaceBacklogFromIssue(repo string, issue IssueStats) WorkspaceBacklogItem {
	status := deriveStatus(issue.Labels).raw
	priority := ""
	for _, label := range issue.Labels {
		if strings.HasPrefix(label, "priority:") {
			priority = label
		}
	}
	milestone := ""
	if issue.Milestone != nil {
		milestone = *issue.Milestone
	}
	return WorkspaceBacklogItem{Source: "repo", Repo: repo, Number: issue.Number, Title: issue.Title, State: issue.State, Status: status, Priority: priority, Milestone: milestone, URL: issue.URL}
}

func workspaceQueueStatuses(client WorkspaceClient, summary StatusSummary, now time.Time, staleDays int) ([]WorkStatusResult, []string) {
	if provider, ok := client.(WorkspaceQueueStatusClient); ok {
		repo, err := ParseRepoRef(summary.Repo)
		if err != nil {
			return workspaceQueueStatusesFromSummary(summary), []string{fmt.Sprintf("workspace queue repo parse failed for %q: %v", summary.Repo, err)}
		}
		snapshot, err := provider.FetchQueueStatuses(repo, summary, now, staleDays)
		if err != nil {
			return workspaceQueueStatusesFromSummary(summary), []string{fmt.Sprintf("workspace queue detail unavailable for %s: %v", summary.Repo, err)}
		}
		return snapshot.Statuses, snapshot.Warnings
	}
	return workspaceQueueStatusesFromSummary(summary), nil
}

func workspaceQueueStatusesFromSummary(summary StatusSummary) []WorkStatusResult {
	statuses := make([]WorkStatusResult, 0, len(summary.Issues.Open))
	for _, issue := range summary.Issues.Open {
		statuses = append(statuses, workspaceQueueStatusFromIssue(summary.Repo, issue))
	}
	return statuses
}

func estimateWorkspaceQueueDetailRequests(summary StatusSummary) int {
	count := 0
	for _, issue := range summary.Issues.Open {
		if workspaceQueueStatusIs(workspaceQueueStatusFromIssue(summary.Repo, issue), "in-review") {
			count += 3
		}
	}
	return count
}

func workspaceQueueStatusFromIssue(repo string, issue IssueStats) WorkStatusResult {
	milestone := ""
	if issue.Milestone != nil {
		milestone = *issue.Milestone
	}
	status := deriveStatus(issue.Labels).raw
	result := WorkStatusResult{
		Command:    "workspace status",
		Repo:       repo,
		Issue:      issue.Number,
		Title:      issue.Title,
		State:      issue.State,
		Status:     status,
		Labels:     append([]string(nil), issue.Labels...),
		Milestone:  milestone,
		NextAction: workspaceQueueSummaryNextAction(status),
	}
	if strings.EqualFold(status, "blocked") {
		result.Blockers = []string{"status_blocked"}
	}
	return result
}

func workspaceQueueSummaryNextAction(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ready":
		return "start_work"
	case "blocked":
		return "inspect_blocker"
	case "in-review":
		return "inspect_review"
	default:
		return "inspect_status"
	}
}

func sortWorkspaceBacklog(items []WorkspaceBacklogItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Source != items[j].Source {
			return items[i].Source < items[j].Source
		}
		if items[i].Repo != items[j].Repo {
			return items[i].Repo < items[j].Repo
		}
		return items[i].Number < items[j].Number
	})
}

func workspaceNextSteps(report WorkspaceReport, configPath string) []string {
	configArg := workspaceNextStepConfigPath(configPath)
	if report.Inbox.NeedsRouting > 0 {
		return []string{"gira workspace backlog --config " + configArg}
	}
	for _, item := range report.Backlog {
		if item.Source == "repo" && item.Status == "ready" {
			return []string{fmt.Sprintf("gira ticket start --repo %s --ticket %d --apply", QuoteShellArg(item.Repo), item.Number)}
		}
	}
	return []string{"gira workspace status --config " + configArg}
}

func workspaceNextStepConfigPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return QuoteShellArg(DefaultInitConfigPath("."))
	}
	return QuoteShellArg(path)
}

func renderWorkspaceInboxBody(title string) string {
	return fmt.Sprintf("## Goal\n%s\n\n## Scope\nTriage this workspace inbox ticket and route it to an execution repo when ready.\n\n## Routing\nunrouted\n\n## Target Repos\n_No response_\n\n## Acceptance Criteria\n- ticket is routed or explicitly deferred\n\n## Child Issues\n_No response_\n", title)
}

func workspaceContainsRepo(repos []RepoRef, want RepoRef) bool {
	for _, repo := range repos {
		if strings.EqualFold(repo.FullName(), want.FullName()) {
			return true
		}
	}
	return false
}

func normalizeWorkspaceRouteTicket(ticket PortfolioTicket, targetRepo RepoRef) PortfolioTicket {
	if strings.TrimSpace(ticket.Goal) == "" {
		ticket.Goal = ticket.Title
	}
	if strings.TrimSpace(ticket.Scope) == "" {
		ticket.Scope = "Route workspace inbox ticket into " + targetRepo.FullName()
	}
	if strings.TrimSpace(ticket.AcceptanceCriteria) == "" {
		ticket.AcceptanceCriteria = "- execution issue is created\n- parent inbox ticket links the child issue"
	}
	ticket.Routing = "single_repo"
	ticket.TargetRepos = []string{targetRepo.FullName()}
	return ticket
}

func appendChildIssueLink(body string, repo string, issue int) string {
	link := fmt.Sprintf("%s#%d", repo, issue)
	if strings.Contains(body, link) {
		return body
	}
	if strings.TrimSpace(body) == "" {
		return "## Child Issues\n" + link + "\n"
	}
	if strings.Contains(strings.ToLower(body), "## child issues") || strings.Contains(strings.ToLower(body), "### child issues") {
		return strings.TrimRight(body, "\n") + "\n- " + link + "\n"
	}
	return strings.TrimRight(body, "\n") + "\n\n## Child Issues\n- " + link + "\n"
}

func WorkspaceTicketNumber(value string) (int, error) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "inbox#"))
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("--ticket must be a positive number or inbox#N")
	}
	return n, nil
}
