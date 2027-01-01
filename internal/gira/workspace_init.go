package gira

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type WorkspaceInitInput struct {
	Name          string   `json:"name,omitempty"`
	Owner         string   `json:"owner,omitempty"`
	InboxRepo     string   `json:"inbox_repo"`
	Repos         []string `json:"repos"`
	ProjectOwner  string   `json:"project_owner,omitempty"`
	ProjectTitle  string   `json:"project_title,omitempty"`
	ProjectNumber int      `json:"project_number,omitempty"`
	Scope         string   `json:"scope,omitempty"`
	ConfigRoot    string   `json:"config_root,omitempty"`
	Path          string   `json:"path"`
	Merge         bool     `json:"merge"`
	Overwrite     bool     `json:"overwrite"`
	DryRun        bool     `json:"dry_run"`
	Apply         bool     `json:"apply"`
}

type WorkspaceInitReport struct {
	Command     string           `json:"command"`
	Scope       string           `json:"scope"`
	ConfigRoot  string           `json:"config_root,omitempty"`
	ConfigPath  string           `json:"config_path"`
	DryRun      bool             `json:"dry_run"`
	Applied     bool             `json:"applied"`
	Created     bool             `json:"created"`
	Merged      bool             `json:"merged"`
	Overwritten bool             `json:"overwritten"`
	Skipped     bool             `json:"skipped"`
	Merge       bool             `json:"merge"`
	Workspace   WorkspaceSummary `json:"workspace"`
	Project     ProjectConfig    `json:"project"`
	InboxRepo   string           `json:"inbox_repo"`
	Repos       []string         `json:"repos"`
	Content     string           `json:"content"`
	MergeBlock  string           `json:"merge_block,omitempty"`
	NextStep    string           `json:"next_step"`
}

func ValidateWorkspaceInitRepos(inbox string, repos []string, runner CommandRunner) error {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	seen := map[string]struct{}{}
	targets := append([]string{inbox}, repos...)
	for _, target := range targets {
		ref, err := ParseRepoRef(target)
		if err != nil {
			return fmt.Errorf("repository %q must be in OWNER/REPO format", target)
		}
		key := strings.ToLower(ref.FullName())
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if _, err := runner.Run("gh", "repo", "view", ref.FullName(), "--json", "name"); err != nil {
			return fmt.Errorf("repository %s is not accessible; create it or pass an existing --inbox-repo/--repo: %w", ref.FullName(), err)
		}
	}
	return nil
}

func BuildWorkspaceInitReport(input WorkspaceInitInput) (WorkspaceInitReport, error) {
	if input.DryRun == input.Apply {
		return WorkspaceInitReport{}, fmt.Errorf("exactly one of --dry-run or --apply is required")
	}
	scope, err := normalizeWorkspaceInitScope(input.Scope)
	if err != nil {
		return WorkspaceInitReport{}, err
	}
	if input.Merge && input.Overwrite {
		return WorkspaceInitReport{}, fmt.Errorf("--merge and --overwrite cannot be used together")
	}
	if input.Merge && scope != "repo" {
		return WorkspaceInitReport{}, fmt.Errorf("--merge is only supported with --scope repo")
	}
	if strings.TrimSpace(input.Path) == "" {
		input.Path = "."
	}
	inbox, err := ParseRepoRef(input.InboxRepo)
	if err != nil {
		return WorkspaceInitReport{}, fmt.Errorf("--inbox-repo must be in OWNER/REPO format")
	}
	repos := append([]string{}, input.Repos...)
	if len(repos) == 0 {
		repos = []string{inbox.FullName()}
	}
	seen := map[string]struct{}{}
	normalizedRepos := make([]string, 0, len(repos))
	for i, value := range repos {
		repo, err := ParseRepoRef(value)
		if err != nil {
			return WorkspaceInitReport{}, fmt.Errorf("--repo[%d] must be in OWNER/REPO format", i)
		}
		key := strings.ToLower(repo.FullName())
		if _, ok := seen[key]; ok {
			return WorkspaceInitReport{}, fmt.Errorf("--repo contains duplicate repo %s", repo.FullName())
		}
		seen[key] = struct{}{}
		normalizedRepos = append(normalizedRepos, repo.FullName())
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = inbox.Name
	}
	owner := strings.TrimSpace(input.Owner)
	if owner == "" {
		owner = inbox.Owner
	}
	projectOwner := strings.TrimSpace(input.ProjectOwner)
	if projectOwner == "" {
		projectOwner = owner
	}
	projectTitle := strings.TrimSpace(input.ProjectTitle)
	if projectTitle == "" {
		projectTitle = name
	}
	if input.ProjectNumber < 0 {
		return WorkspaceInitReport{}, fmt.Errorf("--project-number must be >= 0")
	}
	project := ProjectConfig{Owner: projectOwner, Title: projectTitle, Number: input.ProjectNumber}
	configPath := DefaultInitConfigPath(input.Path)
	configRoot := ""
	workspaceBlock := renderWorkspaceInitWorkspaceBlock(name, owner, inbox.FullName(), normalizedRepos, project)
	content := ""
	if !input.Merge {
		if scope == "global" {
			content = renderWorkspaceGlobalConfig(name, owner, inbox.FullName(), normalizedRepos, project)
		} else {
			checkoutRepo, err := workspaceInitCheckoutRepo(input.ConfigRoot, input.Path, inbox.FullName(), normalizedRepos, configPath)
			if err != nil {
				return WorkspaceInitReport{}, err
			}
			content = renderWorkspaceInitConfig(name, owner, inbox.FullName(), checkoutRepo, normalizedRepos, project)
		}
	}
	if scope == "global" {
		root, err := globalConfigRoot(input.ConfigRoot)
		if err != nil {
			return WorkspaceInitReport{}, err
		}
		configRoot = root
		configPath, err = GlobalWorkspaceRegistryPath(root, name)
		if err != nil {
			return WorkspaceInitReport{}, err
		}
	}
	if scope == "repo" {
		if err := workspaceInitValidateDestinationOwner(configPath, input.Path); err != nil {
			return WorkspaceInitReport{}, err
		}
	}
	report := WorkspaceInitReport{
		Command:    "workspace init",
		Scope:      scope,
		ConfigRoot: configRoot,
		ConfigPath: configPath,
		DryRun:     input.DryRun,
		Merge:      input.Merge,
		Workspace:  WorkspaceSummary{Name: name, Owner: owner},
		Project:    project,
		InboxRepo:  inbox.FullName(),
		Repos:      normalizedRepos,
		Content:    content,
		NextStep:   "gira workspace status --config " + QuoteShellArg(configPath),
	}
	if input.Merge {
		report.MergeBlock = workspaceBlock
		existing, err := os.ReadFile(configPath)
		if err != nil {
			if os.IsNotExist(err) {
				return report, fmt.Errorf("%s does not exist; --merge requires an existing repo-local config", configPath)
			}
			return report, err
		}
		merged, err := mergeWorkspaceInitConfig(existing, workspaceBlock)
		if err != nil {
			return report, fmt.Errorf("merge workspace config %q: %w", configPath, err)
		}
		report.Content = merged
		if scope == "repo" {
			if err := validateRepoLocalConfigRepo(configPath); err != nil {
				return report, fmt.Errorf("validate existing repo-local config before merge: %w", err)
			}
			if _, err := workspaceInitCheckoutRepo(input.ConfigRoot, input.Path, inbox.FullName(), normalizedRepos); err != nil {
				return report, err
			}
		}
		if input.DryRun {
			return report, nil
		}
		if err := os.WriteFile(configPath, []byte(merged), 0o644); err != nil {
			return report, err
		}
		resolved, err := ResolveWorkspaceConfig(configPath)
		if err != nil {
			return report, err
		}
		report.Project = resolved.Project
		report.Merged = true
		report.Applied = true
		return report, nil
	}
	if input.DryRun {
		return report, nil
	}
	if existing, err := os.ReadFile(configPath); err == nil {
		if bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace([]byte(content))) {
			report.Skipped = true
			return report, nil
		}
		if !input.Overwrite {
			return report, fmt.Errorf("%s already exists; pass --overwrite to replace it", configPath)
		}
		report.Overwritten = true
	} else if os.IsNotExist(err) {
		report.Created = true
	} else {
		return report, err
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return report, err
	}
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		return report, err
	}
	if scope == "global" {
		entry, err := LoadGlobalWorkspaceRegistryEntry(configRoot, name)
		if err != nil {
			return report, err
		}
		report.Project = entry.Workspace.Project
	} else {
		resolved, err := ResolveWorkspaceConfig(configPath)
		if err != nil {
			return report, err
		}
		report.Project = resolved.Project
	}
	report.Applied = true
	return report, nil
}

func normalizeWorkspaceInitScope(value string) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(value))
	if scope == "" {
		return "repo", nil
	}
	switch scope {
	case "repo", "global":
		return scope, nil
	default:
		return "", fmt.Errorf("--scope must be repo or global")
	}
}

func workspaceInitValidateDestinationOwner(configPath string, inputPath string) error {
	canonicalInput := canonicalWorkspaceIdentityPath(inputPath)
	canonicalDestination := canonicalWorkspaceIdentityPath(configPath)
	inputProbe, err := nearestExistingCheckoutPath(canonicalInput)
	if err != nil {
		return err
	}
	inputRoot, hasInputRoot, err := workspaceInitGitTopLevel(inputProbe)
	if err != nil {
		return fmt.Errorf("workspace init could not determine configured path checkout root: %w", err)
	}
	destinationParent, err := nearestExistingWorkspaceDirectory(filepath.Dir(canonicalDestination))
	if err != nil {
		return err
	}
	destinationRoot, hasDestinationRoot, err := workspaceInitGitTopLevel(destinationParent)
	if err != nil {
		return fmt.Errorf("workspace init could not determine destination checkout root: %w", err)
	}
	if hasInputRoot {
		if !hasDestinationRoot || destinationRoot != inputRoot {
			actualRoot := destinationRoot
			if actualRoot == "" {
				actualRoot = "no checkout"
			}
			return fmt.Errorf("workspace init destination %q resolves to %q (checkout %q) outside checkout %q; refusing to write another checkout's config", configPath, canonicalDestination, actualRoot, inputRoot)
		}
		if !workspaceInitPathWithinRoot(canonicalDestination, inputRoot) {
			return fmt.Errorf("workspace init destination %q resolves to %q outside checkout %q; refusing to write another checkout's config", configPath, canonicalDestination, inputRoot)
		}
		return nil
	}
	if hasDestinationRoot {
		return fmt.Errorf("workspace init destination %q resolves to %q inside checkout %q outside configured path %q; refusing to write another checkout's config", configPath, canonicalDestination, destinationRoot, canonicalInput)
	}
	if !workspaceInitPathWithinRoot(canonicalDestination, canonicalInput) {
		return fmt.Errorf("workspace init destination %q resolves outside configured path %q; refusing to follow a cross-checkout symlink", configPath, canonicalInput)
	}
	return nil
}

func workspaceInitGitTopLevel(probe string) (string, bool, error) {
	if strings.TrimSpace(probe) == "" {
		return "", false, nil
	}
	out, err := (ExecCommandRunner{}).Run("git", "-C", probe, "rev-parse", "--show-toplevel")
	if err != nil {
		if isGitOriginAbsentError(err, probe) {
			return "", false, nil
		}
		return "", false, err
	}
	top := strings.TrimRight(string(out), "\r\n")
	if strings.TrimSpace(top) == "" {
		return "", false, nil
	}
	return canonicalWorkspaceIdentityPath(top), true, nil
}

func nearestExistingWorkspaceDirectory(path string) (string, error) {
	current := filepath.Clean(path)
	for {
		info, err := os.Stat(current)
		if err == nil {
			if !info.IsDir() {
				return "", fmt.Errorf("workspace init destination parent %q is not a directory", current)
			}
			return current, nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("workspace init could not inspect destination parent %q: %w", current, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", nil
		}
		current = parent
	}
}

func workspaceInitPathWithinRoot(path string, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func workspaceInitCheckoutRepo(configRoot string, path string, inboxRepo string, repos []string, excludeConfigPaths ...string) (string, error) {
	return workspaceInitCheckoutRepoWithRunner(configRoot, path, inboxRepo, repos, ExecCommandRunner{}, excludeConfigPaths...)
}

func workspaceInitCheckoutRepoWithRunner(configRoot string, path string, inboxRepo string, repos []string, runner CommandRunner, excludeConfigPaths ...string) (string, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	probe, err := nearestExistingCheckoutPath(path)
	if err != nil {
		return "", err
	}
	excluded := map[string]struct{}{}
	addExcluded := func(candidate string) {
		if strings.TrimSpace(candidate) == "" {
			return
		}
		if abs, err := filepath.Abs(candidate); err == nil {
			clean := filepath.Clean(abs)
			excluded[clean] = struct{}{}
			excluded[canonicalWorkspaceIdentityPath(clean)] = struct{}{}
		}
	}
	for _, excludePath := range excludeConfigPaths {
		addExcluded(excludePath)
	}
	matched := map[string]RepoRef{}
	record := func(repo RepoRef) {
		matched[strings.ToLower(repo.FullName())] = repo
	}
	if probe != "" {
		origin, ok, err := repoContextFromGitOrigin(probe, runner)
		if err != nil {
			return "", fmt.Errorf("workspace init could not determine checkout repository: %w", err)
		}
		if ok {
			record(origin)
		}
	}
	bases := []string{}
	baseSeen := map[string]struct{}{}
	addBase := func(candidate string) {
		if strings.TrimSpace(candidate) == "" {
			return
		}
		for _, variant := range []string{filepath.Clean(candidate), canonicalWorkspaceIdentityPath(candidate)} {
			if strings.TrimSpace(variant) == "" {
				continue
			}
			clean := filepath.Clean(variant)
			if _, ok := baseSeen[clean]; ok {
				continue
			}
			baseSeen[clean] = struct{}{}
			bases = append(bases, clean)
		}
	}
	addBase(path)
	addBase(probe)
	if probe != "" {
		if out, err := runner.Run("git", "-C", probe, "rev-parse", "--show-toplevel"); err == nil {
			if top := strings.TrimRight(string(out), "\r\n"); top != "" {
				addBase(top)
			}
		} else if !isGitOriginAbsentError(err, probe) {
			return "", fmt.Errorf("workspace init could not determine checkout root: %w", err)
		}
	}
	for _, base := range bases {
		for _, configPath := range []string{filepath.Join(base, ".gira", "config.toml"), filepath.Join(base, ".gira", "config.yaml")} {
			if len(excluded) > 0 {
				if abs, err := filepath.Abs(configPath); err == nil {
					clean := filepath.Clean(abs)
					_, skipRaw := excluded[clean]
					_, skipCanonical := excluded[canonicalWorkspaceIdentityPath(clean)]
					if skipRaw || skipCanonical {
						continue
					}
				}
			}
			repo, ok, err := repoContextFromConfig(configPath)
			if err != nil {
				return "", fmt.Errorf("workspace init could not read existing checkout repository: %w", err)
			}
			if ok {
				record(repo)
			}
		}
	}
	if root, err := globalConfigRoot(configRoot); err == nil {
		probePaths := []string{}
		probeSeen := map[string]struct{}{}
		for _, probePath := range []string{path, probe, canonicalWorkspaceIdentityPath(path), canonicalWorkspaceIdentityPath(probe)} {
			if strings.TrimSpace(probePath) == "" {
				continue
			}
			clean := filepath.Clean(probePath)
			if _, ok := probeSeen[clean]; ok {
				continue
			}
			probeSeen[clean] = struct{}{}
			probePaths = append(probePaths, clean)
		}
		for _, probePath := range probePaths {
			ctx, ok, err := repoContextFromGlobalPath(root, probePath)
			if err != nil {
				return "", fmt.Errorf("workspace init could not determine registered checkout repository: %w", err)
			}
			if ok {
				record(ctx.Repo)
			}
		}
	}
	if len(matched) > 1 {
		names := make([]string, 0, len(matched))
		for _, repo := range matched {
			names = append(names, repo.FullName())
		}
		sort.Strings(names)
		return "", fmt.Errorf("workspace init could not determine checkout repository: conflicting identities %s", strings.Join(names, ", "))
	}
	for _, repo := range matched {
		return repo.FullName(), nil
	}
	if strings.TrimSpace(inboxRepo) != "" {
		return inboxRepo, nil
	}
	if len(repos) > 0 {
		return repos[0], nil
	}
	return "", fmt.Errorf("workspace init requires at least one repository")
}

func nearestExistingCheckoutPath(path string) (string, error) {
	current := path
	if strings.TrimSpace(current) == "" {
		current = "."
	}
	current = filepath.Clean(current)
	for {
		info, err := os.Stat(current)
		if err == nil {
			if !info.IsDir() {
				return "", fmt.Errorf("workspace init path %q must be a directory", current)
			}
			return current, nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("workspace init could not inspect checkout path %q: %w", current, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", nil
		}
		current = parent
	}
}

func renderWorkspaceInitConfig(name string, owner string, inboxRepo string, checkoutRepo string, repos []string, project ProjectConfig) string {
	var b strings.Builder
	fmt.Fprintf(&b, "repo: %s\n", checkoutRepo)
	b.WriteString("finish_review_policy: required\n\n")
	b.WriteString(renderWorkspaceInitWorkspaceBlock(name, owner, inboxRepo, repos, project))
	b.WriteString("\nprofiles:\n")
	b.WriteString("  default:\n")
	b.WriteString("    labels: [\"type:epic\", \"type:story\", \"type:task\", \"type:bug\", \"status:ready\", \"status:in-progress\", \"status:done\"]\n")
	b.WriteString("    milestones: [\"MVP\", \"Beta\", \"v1\"]\n")
	b.WriteString("    issue_templates: [\"epic\", \"story\", \"task\", \"bug\"]\n")
	b.WriteString("    review_policy:\n")
	b.WriteString("      required_approvals: 0\n")
	b.WriteString("      require_code_owners: false\n")
	return b.String()
}

func renderWorkspaceInitWorkspaceBlock(name string, owner string, inboxRepo string, repos []string, project ProjectConfig) string {
	var b strings.Builder
	b.WriteString("workspace:\n")
	fmt.Fprintf(&b, "  name: %s\n", yamlQuotedString(name))
	fmt.Fprintf(&b, "  owner: %s\n", owner)
	fmt.Fprintf(&b, "  inbox_repo: %s\n", inboxRepo)
	b.WriteString("  repos:\n")
	for _, repo := range repos {
		fmt.Fprintf(&b, "    - %s\n", repo)
	}
	b.WriteString("  project:\n")
	fmt.Fprintf(&b, "    owner: %s\n", project.Owner)
	fmt.Fprintf(&b, "    title: %s\n", yamlQuotedString(project.Title))
	if project.Number > 0 {
		fmt.Fprintf(&b, "    number: %d\n", project.Number)
	}
	return b.String()
}

func renderWorkspaceGlobalConfig(name string, owner string, inboxRepo string, repos []string, project ProjectConfig) string {
	var b strings.Builder
	b.WriteString(renderWorkspaceInitWorkspaceBlock(name, owner, inboxRepo, repos, project))
	return b.String()
}

func mergeWorkspaceInitConfig(existing []byte, workspaceBlock string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(existing, &doc); err != nil {
		return "", err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("existing config must be a YAML mapping")
	}
	for i := 0; i+1 < len(doc.Content[0].Content); i += 2 {
		key := doc.Content[0].Content[i]
		if key.Value == "workspace" {
			return "", fmt.Errorf("existing config already has workspace fields; use --overwrite only when replacement is intended")
		}
	}
	return insertWorkspaceBlock(existing, workspaceBlock), nil
}

func insertWorkspaceBlock(existing []byte, workspaceBlock string) string {
	lines := strings.Split(strings.TrimRight(string(existing), "\n"), "\n")
	insertAt := len(lines)
	for i, line := range lines {
		if strings.HasPrefix(line, "profiles:") || strings.HasPrefix(line, "portfolio:") {
			insertAt = i
			break
		}
	}
	block := strings.Split(strings.TrimRight(workspaceBlock, "\n"), "\n")
	merged := make([]string, 0, len(lines)+len(block)+2)
	merged = append(merged, lines[:insertAt]...)
	if len(merged) > 0 && strings.TrimSpace(merged[len(merged)-1]) != "" {
		merged = append(merged, "")
	}
	merged = append(merged, block...)
	if insertAt < len(lines) && strings.TrimSpace(lines[insertAt]) != "" {
		merged = append(merged, "")
	}
	merged = append(merged, lines[insertAt:]...)
	return strings.Join(merged, "\n") + "\n"
}

func yamlQuotedString(value string) string {
	return strconv.Quote(value)
}

func FormatWorkspaceInitReport(report WorkspaceInitReport) string {
	mode := "dry-run"
	if report.Applied {
		mode = "applied"
	} else if report.Skipped {
		mode = "skipped"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "workspace init: %s %s %s\n", mode, report.Scope, report.ConfigPath)
	fmt.Fprintf(&b, "workspace: %s (%s)\n", report.Workspace.Name, report.Workspace.Owner)
	if report.Project.Number > 0 {
		fmt.Fprintf(&b, "project: %s/%s #%d\n", report.Project.Owner, report.Project.Title, report.Project.Number)
	} else {
		fmt.Fprintf(&b, "project: %s/%s\n", report.Project.Owner, report.Project.Title)
	}
	fmt.Fprintf(&b, "inbox: %s\n", report.InboxRepo)
	fmt.Fprintf(&b, "repos: %s\n", strings.Join(report.Repos, ","))
	if report.Merge && report.MergeBlock != "" {
		b.WriteString("workspace block:\n")
		b.WriteString(strings.TrimRight(report.MergeBlock, "\n"))
		b.WriteString("\n")
	}
	if report.DryRun {
		b.WriteString("config:\n")
		b.WriteString(strings.TrimRight(report.Content, "\n"))
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}
