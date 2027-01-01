package gira

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func initCheckoutWithOrigin(t *testing.T, dir string, origin string) {
	t.Helper()
	if err := runGitCommand(dir, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	if err := runGitCommand(dir, "remote", "add", "origin", origin); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
}

func TestResolveWorkspaceConfigRejectsRepoLocalRepoClaimMismatchWithOrigin(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "victim.yaml"), "workspace:\n  name: victim\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Victim/repo\nworkspace:\n  name: local\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")

	_, err := ResolveWorkspaceConfig("")
	if err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
		t.Fatalf("error = %v, want repo-local claim mismatch", err)
	}
}

func TestResolveProjectsSyncWorkspaceConfigRejectsLocalRepoClaimMismatchWithOrigin(t *testing.T) {
	dir := chdirTemp(t)
	defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Victim/repo\nworkspace:\n  name: victim\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n")
	initCheckoutWithOrigin(t, dir, "git@github.com:Attacker/checkout.git")

	_, err := ResolveProjectsSyncWorkspaceConfig("")
	if err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
		t.Fatalf("error = %v, want repo-local claim mismatch", err)
	}
}

func TestResolveProjectsSyncWorkspaceConfigRejectsRepoRegistrySelectionFromMismatchedLocalRepo(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "victim.yaml"), "workspace:\n  name: victim\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Victim", "repo.yaml"), "repo: Victim/repo\nworkspace:\n  name: victim\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Victim/repo\nprofiles:\n  default:\n    labels: []\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")

	_, err := ResolveProjectsSyncWorkspaceConfig("")
	if err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
		t.Fatalf("error = %v, want repo-local claim mismatch", err)
	}
}

func TestResolveProjectsSyncWorkspaceConfigRejectsGlobalDefaultForDifferentCheckout(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: personal\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "personal.yaml"), "workspace:\n  name: personal\n  owner: StatPan\n  inbox_repo: StatPan/backlog\n  repos:\n    - StatPan/gira\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")

	_, err := ResolveProjectsSyncWorkspaceConfig("")
	if err == nil || !strings.Contains(err.Error(), "does not contain checkout repo Attacker/checkout") {
		t.Fatalf("error = %v, want checkout mismatch", err)
	}
}

func TestResolveProjectsSyncWorkspaceConfigAcceptsLocalRepoMatchingOrigin(t *testing.T) {
	dir := chdirTemp(t)
	defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: StatPan/routi\nworkspace:\n  name: routi\n  owner: StatPan\n  inbox_repo: StatPan/routi-backlog\n  repos:\n    - StatPan/routi\n")
	initCheckoutWithOrigin(t, dir, "git@github.com:StatPan/routi.git")

	resolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig error: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.InboxRepo.FullName() != "StatPan/routi-backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
}

func TestWorkspaceInitRepoScopeWritesCheckoutRepoAndImplicitWorkspaceResolves(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := chdirTemp(t)
	initCheckoutWithOrigin(t, dir, "https://github.com/StatPan/gira.git")
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/gira"},
		Path:      dir,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("BuildWorkspaceInitReport error: %v", err)
	}
	content := readText(t, report.ConfigPath)
	if !strings.Contains(content, "repo: StatPan/gira\n") || !strings.Contains(content, "inbox_repo: StatPan/backlog\n") {
		t.Fatalf("repo-scope config must separate checkout repo from inbox:\n%s", content)
	}
	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig implicitly rejected workspace init config: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
	syncResolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig rejected workspace init config: %v", err)
	}
	if syncResolved.Source != "repo_local_contract" || syncResolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected projects-sync workspace: %+v", syncResolved)
	}
}

func TestWorkspaceResolversAcceptLocalConfigWithoutGitOriginCheckout(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := chdirTemp(t)
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: StatPan/gira\nworkspace:\n  name: local\n  owner: StatPan\n  inbox_repo: StatPan/backlog\n  repos:\n    - StatPan/gira\n")
	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig non-git fallback error: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
	syncResolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig non-git fallback error: %v", err)
	}
	if syncResolved.Source != "repo_local_contract" || syncResolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected projects-sync workspace: %+v", syncResolved)
	}
}

func TestWorkspaceInitMergeRejectsCheckoutRepoClaimMismatchBeforeWrite(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := chdirTemp(t)
	configPath := filepath.Join(dir, ".gira", "config.yaml")
	writeTestFile(t, configPath, "repo: Victim/repo\nprofiles:\n  default:\n    labels: []\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")

	for _, dryRun := range []bool{true, false} {
		_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
			InboxRepo: "Victim/repo",
			Repos:     []string{"Victim/repo"},
			Path:      dir,
			Merge:     true,
			DryRun:    dryRun,
			Apply:     !dryRun,
		})
		if err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
			t.Fatalf("merge dryRun=%t accepted mismatched repo claim: %v", dryRun, err)
		}
		if got := readText(t, configPath); strings.Contains(got, "workspace:") {
			t.Fatalf("merge dryRun=%t wrote workspace block despite mismatch:\n%s", dryRun, got)
		}
	}
}

func TestWorkspaceResolversDoNotIgnoreGitOriginOperationalFailure(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := chdirTemp(t)
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: StatPan/gira\nworkspace:\n  name: local\n  owner: StatPan\n  inbox_repo: StatPan/backlog\n  repos:\n    - StatPan/gira\n")
	if err := runGitCommand(dir, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	writeTestFile(t, filepath.Join(dir, ".git", "config"), "[broken\n")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "resolve git checkout root") {
		t.Fatalf("ResolveWorkspaceConfig ignored checkout root failure: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "resolve git checkout root") {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig ignored checkout root failure: %v", err)
	}
}

func TestRootClaimDiscoveryRejectsCheckoutRootFailureFromSubdirectory(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	checkout := t.TempDir()
	subdir := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.yaml"), "repo: Claim/repo\n")
	writeTestFile(t, filepath.Join(checkout, ".git", "config"), "[broken\n")
	t.Chdir(subdir)

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "resolve git checkout root") {
		t.Fatalf("ResolveWorkspaceConfig ignored checkout root failure from subdir: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "resolve git checkout root") {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig ignored checkout root failure from subdir: %v", err)
	}
}

func TestResolveWorkspaceConfigRootOnlyTOMLFromSubdirSelectsNonDefaultGlobalWorkspace(t *testing.T) {
	checkout := t.TempDir()
	subdir := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Origin/repo\"\n")
	if err := runGitCommand(checkout, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	t.Chdir(subdir)

	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig from subdir ignored root TOML identity: %v", err)
	}
	if resolved.Name != "registered" || resolved.InboxRepo.FullName() != "Origin/backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
}

func TestRegisteredPathWithoutOriginRejectsConflictingLocalClaim(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "stale.yaml"), "workspace:\n  name: stale\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: stale\n", filepath.ToSlash(dir)))
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Local/app\n")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "repo-local config declares repo Local/app") {
		t.Fatalf("registered path without origin accepted conflicting local claim: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "repo-local config declares repo Local/app") {
		t.Fatalf("projects sync registered path without origin accepted conflicting local claim: %v", err)
	}
}

func TestWorkspaceInitMergeValidatesDestinationCheckoutOrigin(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	caller := chdirTemp(t)
	initCheckoutWithOrigin(t, caller, "https://github.com/Attacker/caller.git")
	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.MkdirAll(filepath.Join(dest, ".gira"), 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}
	initCheckoutWithOrigin(t, dest, "https://github.com/StatPan/dest.git")
	configPath := filepath.Join(dest, ".gira", "config.yaml")
	writeTestFile(t, configPath, "repo: StatPan/dest\nprofiles:\n  default:\n    labels: []\n")

	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/dest"},
		Path:      dest,
		Merge:     true,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("merge should validate destination checkout origin, not caller origin: %v", err)
	}
	if !strings.Contains(report.Content, "workspace:") || strings.Contains(readText(t, configPath), "workspace:") {
		t.Fatalf("unexpected dry-run merge result: %+v", report)
	}

	if err := runGitCommand(dest, "remote", "set-url", "origin", "https://github.com/Other/dest.git"); err != nil {
		t.Fatalf("git remote set-url: %v", err)
	}
	_, err = BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/dest"},
		Path:      dest,
		Merge:     true,
		DryRun:    true,
	})
	if err == nil || !strings.Contains(err.Error(), "declares repo StatPan/dest but checkout origin is Other/dest") {
		t.Fatalf("merge accepted mismatched destination checkout origin: %v", err)
	}
}

func TestWorkspaceInitMergeAllowsNonGitDestination(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	chdirTemp(t)
	dest := filepath.Join(t.TempDir(), "nongit")
	configPath := filepath.Join(dest, ".gira", "config.yaml")
	writeTestFile(t, configPath, "repo: StatPan/docs\nprofiles:\n  default:\n    labels: []\n")

	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/docs"},
		Path:      dest,
		Merge:     true,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("merge should accept non-git destination without origin: %v", err)
	}
	if !strings.Contains(report.Content, "workspace:") {
		t.Fatalf("merge dry-run missing workspace block:\n%s", report.Content)
	}
}

func TestWorkspaceInitCreatesConfigInNewDirectory(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	chdirTemp(t)
	dest := filepath.Join(t.TempDir(), "new", "checkout")
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/gira"},
		Path:      dest,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("workspace init under new directory failed: %v", err)
	}
	content := readText(t, report.ConfigPath)
	if !strings.Contains(content, "repo: StatPan/backlog\n") || !strings.Contains(content, "inbox_repo: StatPan/backlog\n") {
		t.Fatalf("unexpected new directory config:\n%s", content)
	}
}

func TestWorkspaceInitNewDirectoryInsideCheckoutUsesCheckoutOrigin(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	checkout := chdirTemp(t)
	initCheckoutWithOrigin(t, checkout, "https://github.com/StatPan/checkout.git")
	dest := filepath.Join(checkout, "new", "nested")
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/other"},
		Path:      dest,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("workspace init under new nested checkout directory failed: %v", err)
	}
	content := readText(t, report.ConfigPath)
	if !strings.Contains(content, "repo: StatPan/checkout\n") {
		t.Fatalf("new directory config should use ancestor checkout origin:\n%s", content)
	}
	t.Chdir(dest)
	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("implicit workspace resolution rejected new nested config: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
}

func TestExplicitRepoLocalWorkspaceConfigRejectsRepoClaimMismatchWithOrigin(t *testing.T) {
	for _, source := range []string{"yaml", "toml"} {
		t.Run(source, func(t *testing.T) {
			dir := chdirTemp(t)
			defaultGlobalConfigRootForTest(t)
			configPath := filepath.Join(dir, ".gira", "config.yaml")
			content := "repo: Victim/repo\nworkspace:\n  name: local\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n"
			if source == "toml" {
				configPath = filepath.Join(dir, ".gira", "config.toml")
				content = "repo = \"Victim/repo\"\n[workspace]\nname = \"local\"\nowner = \"Victim\"\ninbox_repo = \"Victim/backlog\"\nrepos = [\"Victim/repo\"]\n"
			}
			writeTestFile(t, configPath, content)
			initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")

			if _, err := ResolveWorkspaceConfig(configPath); err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
				t.Fatalf("explicit ResolveWorkspaceConfig accepted mismatched repo claim: %v", err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(configPath); err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
				t.Fatalf("explicit ResolveProjectsSyncWorkspaceConfig accepted mismatched repo claim: %v", err)
			}
		})
	}
}

func TestResolveProjectsSyncWorkspaceConfigPreservesConfiguredRepoCaseForRegistryLookup(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "mixed.yaml"), "workspace:\n  name: mixed\n  owner: StatPan\n  inbox_repo: StatPan/backlog\n  repos:\n    - StatPan/Gira\n")
	writeTestFile(t, filepath.Join(root, "repos", "StatPan", "Gira.yaml"), "repo: StatPan/Gira\nworkspace:\n  name: mixed\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: StatPan/Gira\nprofiles:\n  default:\n    labels: []\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/statpan/gira.git")

	resolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("configured repo case must resolve registry entry: %v", err)
	}
	if resolved.Source != "global_repo_registry" || resolved.Name != "mixed" || resolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected resolved workspace: %+v", resolved)
	}
}

func TestWorkspaceInitWhitespaceDestinationUsesExactPathIdentity(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	parent := filepath.Join(t.TempDir(), "parent")
	dest := filepath.Join(parent, " dest ")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}
	initCheckoutWithOrigin(t, parent, "https://github.com/StatPan/parent.git")
	initCheckoutWithOrigin(t, dest, "https://github.com/StatPan/spaced.git")

	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/gira"},
		Path:      dest,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("workspace init whitespace destination failed: %v", err)
	}
	wantPath := filepath.Join(dest, ".gira", "config.yaml")
	if filepath.Clean(report.ConfigPath) != filepath.Clean(wantPath) {
		t.Fatalf("config path = %q, want %q", report.ConfigPath, wantPath)
	}
	content := readText(t, report.ConfigPath)
	if !strings.Contains(content, "repo: StatPan/spaced\n") {
		t.Fatalf("whitespace destination resolved wrong checkout identity:\n%s", content)
	}
}

func TestRepoContextSymlinkedCheckoutOperationalFailureIsNotAbsentOrigin(t *testing.T) {
	realDir := filepath.Join(t.TempDir(), "real")
	subdir := filepath.Join(realDir, "sub")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeTestFile(t, filepath.Join(realDir, ".git", "config"), "[broken\n")
	linkDir := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	_, _, err := repoContextFromGitOrigin(filepath.Join(linkDir, "sub"), ExecCommandRunner{})
	if err == nil || !strings.Contains(err.Error(), "resolve git origin remote") {
		t.Fatalf("symlinked checkout operational failure = %v, want resolve git origin remote", err)
	}
}

func TestResolveWorkspaceConfigDoesNotOverrideLocalWorkspaceWithOriginMatchedGlobal(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "workspace:\n  name: local\n  owner: Local\n  inbox_repo: Local/backlog\n  repos:\n    - Local/app\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Other/repo.git")

	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig error: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.Name != "local" || resolved.InboxRepo.FullName() != "Local/backlog" {
		t.Fatalf("local workspace was overridden by origin match: %+v", resolved)
	}
}

func TestResolveWorkspaceConfigRejectsLocalClaimMismatchBeforeGlobalDefault(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Claim/repo\nworkspace:\n  name: local\n  owner: Local\n  inbox_repo: Local/backlog\n  repos:\n    - Local/app\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Origin/repo.git")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("global default path accepted conflicting local claim: %v", err)
	}
}

func TestRegisteredPathWorkspaceResolutionRejectsLocalClaimMismatch(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: registered\n", filepath.ToSlash(dir)))
	writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Claim/repo\nprofiles:\n  default:\n    labels: []\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Origin/repo.git")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("registered path workspace resolution accepted conflicting local claim: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("projects sync registered path resolution accepted conflicting local claim: %v", err)
	}
}

func TestRegisteredPathWorkspaceResolutionRejectsStaleCheckoutRegistration(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "stale.yaml"), "workspace:\n  name: stale\n  owner: Stale\n  inbox_repo: Stale/backlog\n  repos:\n    - Stale/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Stale", "repo.yaml"), fmt.Sprintf("repo: Stale/repo\npath: %s\nworkspace:\n  name: stale\n", filepath.ToSlash(dir)))
	initCheckoutWithOrigin(t, dir, "https://github.com/Origin/repo.git")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Stale/repo but checkout origin is Origin/repo") {
		t.Fatalf("registered path workspace resolution accepted stale checkout registration: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Stale/repo but checkout origin is Origin/repo") {
		t.Fatalf("projects sync registered path resolution accepted stale checkout registration: %v", err)
	}
}

func TestResolveWorkspaceConfigRejectsStaleRegisteredCheckoutWithoutWorkspaceName(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "stale.yaml"), "workspace:\n  name: stale\n  owner: Stale\n  inbox_repo: Stale/backlog\n  repos:\n    - Stale/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Stale", "repo.yaml"), fmt.Sprintf("repo: Stale/repo\npath: %s\n", filepath.ToSlash(dir)))
	initCheckoutWithOrigin(t, dir, "https://github.com/Origin/repo.git")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Stale/repo but checkout origin is Origin/repo") {
		t.Fatalf("fallback registered path accepted stale checkout registration: %v", err)
	}
}

func TestImplicitWorkspaceResolutionRejectsConflictingTOMLRepoClaim(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), "repo: Origin/repo\nworkspace:\n  name: registered\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Claim/repo\"\n")
	initCheckoutWithOrigin(t, dir, "https://github.com/Origin/repo.git")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("implicit workspace resolution accepted conflicting TOML repo claim: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("implicit projects sync accepted conflicting TOML repo claim: %v", err)
	}
}

func TestImplicitWorkspaceResolversRejectRootClaimMismatchFromCheckoutSubdirectory(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fileName string
		content  string
	}{
		{name: "yaml", fileName: "config.yaml", content: "repo: Claim/repo\n"},
		{name: "toml", fileName: "config.toml", content: "repo = \"Claim/repo\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkout := t.TempDir()
			subdir := filepath.Join(checkout, "nested")
			if err := os.MkdirAll(subdir, 0o755); err != nil {
				t.Fatalf("mkdir subdir: %v", err)
			}
			root := defaultGlobalConfigRootForTest(t)
			writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
			writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
			writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
			writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: registered\n", filepath.ToSlash(checkout)))
			writeTestFile(t, filepath.Join(checkout, ".gira", tc.fileName), tc.content)
			initCheckoutWithOrigin(t, checkout, "https://github.com/Origin/repo.git")
			t.Chdir(subdir)

			if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
				t.Fatalf("ResolveWorkspaceConfig from subdir accepted root %s claim mismatch: %v", tc.name, err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
				t.Fatalf("ResolveProjectsSyncWorkspaceConfig from subdir accepted root %s claim mismatch: %v", tc.name, err)
			}
		})
	}
}

func TestExplicitRepoLocalConfigFromGiraDirectoryValidatesOrigin(t *testing.T) {
	dir := t.TempDir()
	checkout := filepath.Join(dir, "checkout")
	giraDir := filepath.Join(checkout, ".gira")
	if err := os.MkdirAll(giraDir, 0o755); err != nil {
		t.Fatalf("mkdir .gira: %v", err)
	}
	defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(giraDir, "config.yaml"), "repo: Claim/repo\nworkspace:\n  name: local\n  owner: Local\n  inbox_repo: Local/backlog\n  repos:\n    - Local/app\n")
	initCheckoutWithOrigin(t, checkout, "https://github.com/Origin/repo.git")
	t.Chdir(giraDir)

	if _, err := ResolveWorkspaceConfig("config.yaml"); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("explicit relative config from .gira bypassed origin check: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig("config.yaml"); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("explicit relative projects-sync config from .gira bypassed origin check: %v", err)
	}
}

func TestTOMLOnlyCheckoutWithoutOriginRejectsUnrelatedGlobalDefault(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
	writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Origin/repo\"\n")

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain checkout repo Origin/repo") {
		t.Fatalf("implicit workspace resolution ignored TOML-only identity without origin: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain checkout repo Origin/repo") {
		t.Fatalf("implicit projects sync ignored TOML-only identity without origin: %v", err)
	}
}

func TestWorkspaceInitNoOriginMultiRepoPreservesInboxAndIsIdempotent(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	t.Chdir(t.TempDir())
	dest := filepath.Join(t.TempDir(), "nongit")
	input := WorkspaceInitInput{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/gira", "StatPan/docs"},
		Path:      dest,
		Apply:     true,
	}
	first, err := BuildWorkspaceInitReport(input)
	if err != nil {
		t.Fatalf("first init error: %v", err)
	}
	content := readText(t, first.ConfigPath)
	if !strings.Contains(content, "repo: StatPan/backlog\n") || !strings.Contains(content, "inbox_repo: StatPan/backlog\n") {
		t.Fatalf("no-origin multi-repo init did not preserve inbox identity:\n%s", content)
	}
	second, err := BuildWorkspaceInitReport(input)
	if err != nil {
		t.Fatalf("second init error: %v", err)
	}
	if !second.Skipped || second.Created || second.Overwritten || second.Applied {
		t.Fatalf("reapplication was not idempotent: %+v", second)
	}
}

func TestSubdirCheckoutWithoutOriginRejectsRootTOMLIdentityForUnrelatedGlobalDefault(t *testing.T) {
	checkout := t.TempDir()
	subdir := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	if err := runGitCommand(checkout, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Origin/repo\"\n")
	t.Chdir(subdir)

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain checkout repo Origin/repo") {
		t.Fatalf("ResolveWorkspaceConfig ignored root TOML identity from subdir without origin: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain checkout repo Origin/repo") {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig ignored root TOML identity from subdir without origin: %v", err)
	}
}

func TestRootClaimValidationPreservesTrailingWhitespaceInCheckoutPath(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "checkout ")
	subdir := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.yaml"), "repo: Claim/repo\n")
	initCheckoutWithOrigin(t, checkout, "https://github.com/Origin/repo.git")
	t.Chdir(subdir)

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("trailing-whitespace checkout root claim was missed: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Claim/repo but checkout origin is Origin/repo") {
		t.Fatalf("trailing-whitespace checkout root claim was missed by projects sync: %v", err)
	}
}

func TestRegisteredPathWithoutOriginRejectsConflictingLaterLocalClaim(t *testing.T) {
	for _, tc := range []struct {
		name   string
		nested bool
	}{
		{name: "root yaml and toml"},
		{name: "nested yaml and root toml", nested: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkout := t.TempDir()
			workDir := checkout
			if tc.nested {
				workDir = filepath.Join(checkout, "nested")
				if err := os.MkdirAll(workDir, 0o755); err != nil {
					t.Fatalf("mkdir nested: %v", err)
				}
				if err := runGitCommand(checkout, "init"); err != nil {
					t.Fatalf("git init: %v", err)
				}
				writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Claim/repo\"\n")
				writeTestFile(t, filepath.Join(workDir, ".gira", "config.yaml"), "repo: Origin/repo\n")
			} else {
				writeTestFile(t, filepath.Join(checkout, ".gira", "config.yaml"), "repo: Origin/repo\n")
				writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Claim/repo\"\n")
			}
			root := defaultGlobalConfigRootForTest(t)
			writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
			writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: registered\n", filepath.ToSlash(checkout)))
			t.Chdir(workDir)

			if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "Claim/repo") {
				t.Fatalf("registered path accepted later conflicting local claim: %v", err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "Claim/repo") {
				t.Fatalf("projects sync registered path accepted later conflicting local claim: %v", err)
			}
		})
	}
}

func TestResolveWorkspaceConfigRootLocalWorkspaceWinsOverTOMLIdentityFromSubdir(t *testing.T) {
	checkout := t.TempDir()
	subdir := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	if err := runGitCommand(checkout, "init"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.yaml"), "workspace:\n  name: local\n  owner: Local\n  inbox_repo: Local/backlog\n  repos:\n    - Local/app\n")
	writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
	t.Chdir(subdir)

	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig error: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.Name != "local" || resolved.InboxRepo.FullName() != "Local/backlog" {
		t.Fatalf("root local workspace was overridden from subdir: %+v", resolved)
	}
	syncResolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig error: %v", err)
	}
	if syncResolved.Source != "repo_local_contract" || syncResolved.Name != "local" {
		t.Fatalf("projects sync root local workspace was overridden from subdir: %+v", syncResolved)
	}
}

func TestResolveWorkspaceConfigLocalWorkspaceWinsOverTOMLIdentityGlobalWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		nested bool
	}{
		{name: "same directory"},
		{name: "nested local workspace with root toml", nested: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkout := t.TempDir()
			workDir := checkout
			localWorkspace := "workspace:\n  name: local\n  owner: Local\n  inbox_repo: Local/backlog\n  repos:\n    - Local/app\n"
			if tc.nested {
				workDir = filepath.Join(checkout, "nested")
				if err := os.MkdirAll(workDir, 0o755); err != nil {
					t.Fatalf("mkdir nested: %v", err)
				}
				if err := runGitCommand(checkout, "init"); err != nil {
					t.Fatalf("git init: %v", err)
				}
				writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			} else {
				writeTestFile(t, filepath.Join(checkout, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			}
			writeTestFile(t, filepath.Join(workDir, ".gira", "config.yaml"), localWorkspace)
			root := defaultGlobalConfigRootForTest(t)
			writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
			t.Chdir(workDir)

			resolved, err := ResolveWorkspaceConfig("")
			if err != nil {
				t.Fatalf("ResolveWorkspaceConfig error: %v", err)
			}
			if resolved.Source != "repo_local_contract" || resolved.Name != "local" || resolved.InboxRepo.FullName() != "Local/backlog" {
				t.Fatalf("local workspace was overridden by TOML identity global workspace: %+v", resolved)
			}
			syncResolved, err := ResolveProjectsSyncWorkspaceConfig("")
			if err != nil {
				t.Fatalf("ResolveProjectsSyncWorkspaceConfig error: %v", err)
			}
			if syncResolved.Source != "repo_local_contract" || syncResolved.Name != "local" {
				t.Fatalf("projects sync local workspace was overridden: %+v", syncResolved)
			}
		})
	}
}

func TestRegisteredPathWithoutWorkspaceNameRejectsConflictingLocalIdentity(t *testing.T) {
	for _, source := range []string{"yaml", "toml"} {
		t.Run(source, func(t *testing.T) {
			dir := chdirTemp(t)
			root := defaultGlobalConfigRootForTest(t)
			writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
			writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\n", filepath.ToSlash(dir)))
			if source == "yaml" {
				writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Other/repo\n")
			} else {
				writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			}

			if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Other/repo") {
				t.Fatalf("ResolveWorkspaceConfig accepted conflicting local identity: %v", err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "declares repo Other/repo") {
				t.Fatalf("ResolveProjectsSyncWorkspaceConfig accepted conflicting local identity: %v", err)
			}
		})
	}
}

func TestWorkspaceInitRootWorkspaceResolvesFromNestedDirectoryWithoutGlobalRegistration(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	checkout := t.TempDir()
	initCheckoutWithOrigin(t, checkout, "https://github.com/StatPan/gira.git")
	if _, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/gira"},
		Path:      checkout,
		Apply:     true,
	}); err != nil {
		t.Fatalf("BuildWorkspaceInitReport error: %v", err)
	}
	nested := filepath.Join(checkout, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	t.Chdir(nested)

	resolved, err := ResolveWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveWorkspaceConfig from nested error: %v", err)
	}
	if resolved.Source != "repo_local_contract" || resolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected nested root workspace resolution: %+v", resolved)
	}
	syncResolved, err := ResolveProjectsSyncWorkspaceConfig("")
	if err != nil {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig from nested error: %v", err)
	}
	if syncResolved.Source != "repo_local_contract" || syncResolved.InboxRepo.FullName() != "StatPan/backlog" {
		t.Fatalf("unexpected projects sync nested root workspace resolution: %+v", syncResolved)
	}
}

func TestRegisteredPathWorkspaceNoLongerContainingCheckoutIsRejected(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "workspaces", "stale.yaml"), "workspace:\n  name: stale\n  owner: Stale\n  inbox_repo: Stale/backlog\n  repos:\n    - Stale/repo\n")
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: stale\n", filepath.ToSlash(dir)))

	if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain registered checkout repo Origin/repo") {
		t.Fatalf("ResolveWorkspaceConfig accepted stale named workspace: %v", err)
	}
	if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "does not contain registered checkout repo Origin/repo") {
		t.Fatalf("ResolveProjectsSyncWorkspaceConfig accepted stale named workspace: %v", err)
	}
}

func TestRegisteredPathWithoutOriginRejectsLocalConflictBeforeMatchingGlobalDefault(t *testing.T) {
	for _, source := range []string{"yaml", "toml"} {
		t.Run(source, func(t *testing.T) {
			dir := chdirTemp(t)
			root := defaultGlobalConfigRootForTest(t)
			writeTestFile(t, filepath.Join(root, "config.yaml"), "default_workspace: other\n")
			writeTestFile(t, filepath.Join(root, "workspaces", "other.yaml"), "workspace:\n  name: other\n  owner: Other\n  inbox_repo: Other/backlog\n  repos:\n    - Other/repo\n")
			writeTestFile(t, filepath.Join(root, "workspaces", "registered.yaml"), "workspace:\n  name: registered\n  owner: Origin\n  inbox_repo: Origin/backlog\n  repos:\n    - Origin/repo\n")
			writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\nworkspace:\n  name: registered\n", filepath.ToSlash(dir)))
			if source == "yaml" {
				writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Other/repo\n")
			} else {
				writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			}

			if _, err := ResolveWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "repo-local config declares repo Other/repo") {
				t.Fatalf("ResolveWorkspaceConfig accepted conflicting local identity through global default: %v", err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(""); err == nil || !strings.Contains(err.Error(), "repo-local config declares repo Other/repo") {
				t.Fatalf("ResolveProjectsSyncWorkspaceConfig accepted conflicting local identity through global default: %v", err)
			}
		})
	}
}

func TestWorkspaceInitNoOriginPrefersExistingTOMLIdentityOverInbox(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := chdirTemp(t)
	writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"StatPan/real\"\n")
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/real"},
		Path:      dir,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("BuildWorkspaceInitReport error: %v", err)
	}
	if !strings.HasPrefix(report.Content, "repo: StatPan/real\n") {
		t.Fatalf("workspace init did not preserve existing TOML identity:\n%s", report.Content)
	}
}

func TestWorkspaceInitNoOriginPrefersRegisteredCheckoutIdentityOverInbox(t *testing.T) {
	dir := chdirTemp(t)
	root := defaultGlobalConfigRootForTest(t)
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "repo.yaml"), fmt.Sprintf("repo: Origin/repo\npath: %s\n", filepath.ToSlash(dir)))
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"Origin/repo"},
		Path:      dir,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("BuildWorkspaceInitReport error: %v", err)
	}
	if !strings.HasPrefix(report.Content, "repo: Origin/repo\n") {
		t.Fatalf("workspace init did not preserve registered checkout identity:\n%s", report.Content)
	}
}

func TestWorkspaceInitMergeOriginlessRejectsConflictingRepoIdentity(t *testing.T) {
	for _, mode := range []string{"sibling_toml", "registered_checkout"} {
		for _, dryRun := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s_dryRun=%t", mode, dryRun), func(t *testing.T) {
				dir := chdirTemp(t)
				root := defaultGlobalConfigRootForTest(t)
				configPath := filepath.Join(dir, ".gira", "config.yaml")
				writeTestFile(t, configPath, "repo: StatPan/draft\nprofiles:\n  default:\n    labels: []\n")
				if mode == "sibling_toml" {
					writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
				} else {
					writeTestFile(t, filepath.Join(root, "repos", "Other", "repo.yaml"), fmt.Sprintf("repo: Other/repo\npath: %s\n", filepath.ToSlash(dir)))
				}
				_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
					InboxRepo: "StatPan/backlog",
					Repos:     []string{"StatPan/draft"},
					Path:      dir,
					Merge:     true,
					DryRun:    dryRun,
					Apply:     !dryRun,
				})
				if err == nil || !strings.Contains(err.Error(), "conflicting identities") {
					t.Fatalf("merge accepted conflicting repo identity: %v", err)
				}
				if got := readText(t, configPath); strings.Contains(got, "workspace:") {
					t.Fatalf("merge wrote workspace despite conflicting identity:\n%s", got)
				}
			})
		}
	}
}

func TestWorkspaceInitOriginPresentRejectsConflictingSiblingTOMLBeforeWrite(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			dir := chdirTemp(t)
			defaultGlobalConfigRootForTest(t)
			initCheckoutWithOrigin(t, dir, "https://github.com/StatPan/checkout.git")
			writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/checkout"},
				Path:      dir,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "conflicting identities") {
				t.Fatalf("workspace init accepted conflicting sibling TOML: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, ".gira", "config.yaml")); !os.IsNotExist(statErr) {
				t.Fatalf("workspace init wrote config.yaml despite sibling TOML conflict: statErr=%v", statErr)
			}
		})
	}
}

func TestExplicitRepoLocalWorkspaceConfigRejectsConflictingSiblingClaims(t *testing.T) {
	for _, target := range []string{"yaml", "toml"} {
		t.Run(target, func(t *testing.T) {
			dir := chdirTemp(t)
			defaultGlobalConfigRootForTest(t)
			configPath := filepath.Join(dir, ".gira", "config.yaml")
			if target == "yaml" {
				writeTestFile(t, configPath, "repo: StatPan/one\nworkspace:\n  name: local\n  owner: StatPan\n  inbox_repo: StatPan/backlog\n  repos:\n    - StatPan/one\n")
				writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"StatPan/two\"\n")
			} else {
				configPath = filepath.Join(dir, ".gira", "config.toml")
				writeTestFile(t, configPath, "repo = \"StatPan/one\"\n[workspace]\nname = \"local\"\nowner = \"StatPan\"\ninbox_repo = \"StatPan/backlog\"\nrepos = [\"StatPan/one\"]\n")
				writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: StatPan/two\n")
			}
			t.Chdir(t.TempDir())
			if _, err := ResolveWorkspaceConfig(configPath); err == nil || !strings.Contains(err.Error(), "declare conflicting repos") {
				t.Fatalf("explicit ResolveWorkspaceConfig accepted conflicting sibling claims: %v", err)
			}
			if _, err := ResolveProjectsSyncWorkspaceConfig(configPath); err == nil || !strings.Contains(err.Error(), "declare conflicting repos") {
				t.Fatalf("explicit ResolveProjectsSyncWorkspaceConfig accepted conflicting sibling claims: %v", err)
			}
		})
	}
}

func TestWorkspaceInitOverwriteRepairsStaleDestinationIdentity(t *testing.T) {
	dir := chdirTemp(t)
	defaultGlobalConfigRootForTest(t)
	initCheckoutWithOrigin(t, dir, "https://github.com/StatPan/checkout.git")
	configPath := filepath.Join(dir, ".gira", "config.yaml")
	writeTestFile(t, configPath, "repo: Old/repo\nprofiles:\n  default:\n    labels: []\n")
	report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/checkout"},
		Path:      dir,
		Overwrite: true,
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("workspace init overwrite failed to repair stale destination identity: %v", err)
	}
	if !report.Overwritten || !report.Applied {
		t.Fatalf("overwrite did not report replacement: %+v", report)
	}
	if got := readText(t, configPath); !strings.HasPrefix(got, "repo: StatPan/checkout\n") {
		t.Fatalf("stale destination identity was not repaired:\n%s", got)
	}
}

func TestWorkspaceInitOverwriteStillRejectsConflictingSiblingIdentity(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			dir := chdirTemp(t)
			defaultGlobalConfigRootForTest(t)
			initCheckoutWithOrigin(t, dir, "https://github.com/StatPan/checkout.git")
			configPath := filepath.Join(dir, ".gira", "config.yaml")
			writeTestFile(t, configPath, "repo: Old/repo\nprofiles:\n  default:\n    labels: []\n")
			writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/checkout"},
				Path:      dir,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "conflicting identities") {
				t.Fatalf("overwrite accepted conflicting sibling identity: %v", err)
			}
			if got := readText(t, configPath); !strings.HasPrefix(got, "repo: Old/repo\n") {
				t.Fatalf("conflicting overwrite changed config.yaml:\n%s", got)
			}
		})
	}
}

func TestExplicitRepoLocalWorkspaceConfigSymlinkAliasRejectsRepoClaimMismatchWithOrigin(t *testing.T) {
	for _, source := range []string{"yaml", "toml"} {
		for _, resolver := range []struct {
			name string
			fn   func(string) (WorkspaceConfigResolved, error)
		}{
			{name: "workspace", fn: ResolveWorkspaceConfig},
			{name: "projects sync", fn: ResolveProjectsSyncWorkspaceConfig},
		} {
			t.Run(source+"/"+resolver.name, func(t *testing.T) {
				dir := chdirTemp(t)
				defaultGlobalConfigRootForTest(t)
				configPath := filepath.Join(dir, ".gira", "config.yaml")
				content := "repo: Victim/repo\nworkspace:\n  name: local\n  owner: Victim\n  inbox_repo: Victim/backlog\n  repos:\n    - Victim/repo\n"
				if source == "toml" {
					configPath = filepath.Join(dir, ".gira", "config.toml")
					content = "repo = \"Victim/repo\"\n[workspace]\nname = \"local\"\nowner = \"Victim\"\ninbox_repo = \"Victim/backlog\"\nrepos = [\"Victim/repo\"]\n"
				}
				writeTestFile(t, configPath, content)
				initCheckoutWithOrigin(t, dir, "https://github.com/Attacker/checkout.git")
				aliasDir := t.TempDir()
				aliasPath := filepath.Join(aliasDir, "workspace."+source)
				if err := os.Symlink(configPath, aliasPath); err != nil {
					t.Fatalf("symlink config alias: %v", err)
				}
				if _, err := resolver.fn(aliasPath); err == nil || !strings.Contains(err.Error(), "declares repo Victim/repo but checkout origin is Attacker/checkout") {
					t.Fatalf("%s accepted symlinked repo-local config with mismatched repo claim: %v", resolver.name, err)
				}
			})
		}
	}
}

func TestWorkspaceInitOverwriteRepairsStaleDestinationIdentityThroughSymlinkedCheckout(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			realDir := t.TempDir()
			initCheckoutWithOrigin(t, realDir, "https://github.com/StatPan/checkout.git")
			configPath := filepath.Join(realDir, ".gira", "config.yaml")
			writeTestFile(t, configPath, "repo: Old/repo\nprofiles:\n  default:\n    labels: []\n")
			linkParent := t.TempDir()
			linkPath := filepath.Join(linkParent, "checkout-link")
			if err := os.Symlink(realDir, linkPath); err != nil {
				t.Fatalf("symlink checkout: %v", err)
			}
			report, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/checkout"},
				Path:      linkPath,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err != nil {
				t.Fatalf("workspace init overwrite through symlink failed: %v", err)
			}
			if dryRun {
				if !strings.HasPrefix(report.Content, "repo: StatPan/checkout\n") {
					t.Fatalf("dry-run content did not repair identity:\n%s", report.Content)
				}
				if got := readText(t, configPath); !strings.HasPrefix(got, "repo: Old/repo\n") {
					t.Fatalf("dry-run changed destination config:\n%s", got)
				}
				return
			}
			if !report.Overwritten || !report.Applied {
				t.Fatalf("overwrite did not report replacement: %+v", report)
			}
			if got := readText(t, configPath); !strings.HasPrefix(got, "repo: StatPan/checkout\n") {
				t.Fatalf("stale destination identity through symlink was not repaired:\n%s", got)
			}
		})
	}
}

func TestWorkspaceInitOverwriteThroughSymlinkedCheckoutStillRejectsConflictingSibling(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	realDir := t.TempDir()
	initCheckoutWithOrigin(t, realDir, "https://github.com/StatPan/checkout.git")
	configPath := filepath.Join(realDir, ".gira", "config.yaml")
	writeTestFile(t, configPath, "repo: Old/repo\nprofiles:\n  default:\n    labels: []\n")
	writeTestFile(t, filepath.Join(realDir, ".gira", "config.toml"), "repo = \"Other/repo\"\n")
	linkPath := filepath.Join(t.TempDir(), "checkout-link")
	if err := os.Symlink(realDir, linkPath); err != nil {
		t.Fatalf("symlink checkout: %v", err)
	}
	_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/checkout"},
		Path:      linkPath,
		Overwrite: true,
		Apply:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "conflicting identities") {
		t.Fatalf("symlinked overwrite accepted conflicting sibling identity: %v", err)
	}
	if got := readText(t, configPath); !strings.HasPrefix(got, "repo: Old/repo\n") {
		t.Fatalf("conflicting overwrite changed destination:\n%s", got)
	}
}

type workspaceInitRootDiscoveryFailureRunner struct{}

func (workspaceInitRootDiscoveryFailureRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if strings.HasPrefix(key, "git -C ") && strings.HasSuffix(key, " remote get-url origin") {
		return nil, fmt.Errorf("fatal: No such remote 'origin'")
	}
	if strings.HasPrefix(key, "git -C ") && strings.HasSuffix(key, " rev-parse --show-toplevel") {
		return nil, fmt.Errorf("fatal: unable to read config")
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestWorkspaceInitCheckoutRootDiscoveryFailureIsReported(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	dir := t.TempDir()
	_, err := workspaceInitCheckoutRepoWithRunner("", dir, "StatPan/backlog", []string{"StatPan/backlog"}, workspaceInitRootDiscoveryFailureRunner{})
	if err == nil || !strings.Contains(err.Error(), "could not determine checkout root") {
		t.Fatalf("operational checkout-root discovery failure was ignored: %v", err)
	}
}

func TestWorkspaceInitRejectsCrossCheckoutDestinationSymlinkBeforeWrite(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			dirA := t.TempDir()
			dirB := t.TempDir()
			initCheckoutWithOrigin(t, dirA, "https://github.com/StatPan/a.git")
			initCheckoutWithOrigin(t, dirB, "https://github.com/StatPan/b.git")
			targetB := filepath.Join(dirB, ".gira", "config.yaml")
			originalB := "repo: StatPan/b\nprofiles:\n  default:\n    labels: []\n"
			writeTestFile(t, targetB, originalB)
			destinationA := filepath.Join(dirA, ".gira", "config.yaml")
			writeTestFile(t, filepath.Join(dirA, ".gira", "placeholder"), "x\n")
			if err := os.Remove(destinationA); err != nil && !os.IsNotExist(err) {
				t.Fatalf("remove placeholder config: %v", err)
			}
			if err := os.Symlink(targetB, destinationA); err != nil {
				t.Fatalf("symlink cross-checkout destination: %v", err)
			}
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/a"},
				Path:      dirA,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "outside checkout") {
				t.Fatalf("cross-checkout destination symlink was accepted: %v", err)
			}
			if got := readText(t, targetB); got != originalB {
				t.Fatalf("cross-checkout destination bytes changed:\n%s", got)
			}
		})
	}
}

func TestWorkspaceInitRegisteredPathSymlinkAliasConflictsSymmetrically(t *testing.T) {
	for _, inputUsesRealPath := range []bool{false, true} {
		t.Run(fmt.Sprintf("realInputPath=%t", inputUsesRealPath), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			realDir := t.TempDir()
			initCheckoutWithOrigin(t, realDir, "https://github.com/StatPan/real.git")
			linkPath := filepath.Join(t.TempDir(), "checkout-link")
			if err := os.Symlink(realDir, linkPath); err != nil {
				t.Fatalf("symlink checkout: %v", err)
			}
			root, err := DefaultGlobalConfigRoot()
			if err != nil {
				t.Fatalf("resolve global config root: %v", err)
			}
			writeTestFile(t, filepath.Join(root, "repos", "Origin", "conflict.yaml"), fmt.Sprintf("repo: Origin/conflict\npath: %s\n", filepath.ToSlash(linkPath)))
			inputPath := linkPath
			if inputUsesRealPath {
				inputPath = realDir
			}
			_, err = BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/real"},
				Path:      inputPath,
				DryRun:    true,
			})
			if err == nil || !strings.Contains(err.Error(), "conflicting identities") {
				t.Fatalf("registered symlink alias conflict was not symmetric: %v", err)
			}
		})
	}
}

func TestWorkspaceInitRegisteredPathSymlinkAliasRetainsDuplicateDetection(t *testing.T) {
	defaultGlobalConfigRootForTest(t)
	realDir := t.TempDir()
	initCheckoutWithOrigin(t, realDir, "https://github.com/StatPan/real.git")
	linkPath := filepath.Join(t.TempDir(), "checkout-link")
	if err := os.Symlink(realDir, linkPath); err != nil {
		t.Fatalf("symlink checkout: %v", err)
	}
	root, err := DefaultGlobalConfigRoot()
	if err != nil {
		t.Fatalf("resolve global config root: %v", err)
	}
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "one.yaml"), fmt.Sprintf("repo: Origin/one\npath: %s\n", filepath.ToSlash(linkPath)))
	writeTestFile(t, filepath.Join(root, "repos", "Origin", "two.yaml"), fmt.Sprintf("repo: Origin/two\npath: %s\n", filepath.ToSlash(realDir)))
	_, err = BuildWorkspaceInitReport(WorkspaceInitInput{
		InboxRepo: "StatPan/backlog",
		Repos:     []string{"StatPan/real"},
		Path:      realDir,
		DryRun:    true,
	})
	if err == nil || !strings.Contains(err.Error(), "global repo paths match multiple repos") {
		t.Fatalf("duplicate canonical registered paths were not detected: %v", err)
	}
}

func TestWorkspaceInitRejectsOverwriteIntoNestedCheckoutBeforeWrite(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			outer := t.TempDir()
			initCheckoutWithOrigin(t, outer, "https://github.com/StatPan/outer.git")
			nested := filepath.Join(outer, "nested")
			if err := os.MkdirAll(nested, 0o755); err != nil {
				t.Fatalf("mkdir nested checkout: %v", err)
			}
			initCheckoutWithOrigin(t, nested, "https://github.com/StatPan/nested.git")
			nestedConfig := filepath.Join(nested, ".gira", "config.yaml")
			original := "repo: StatPan/nested\nprofiles:\n  default:\n    labels: []\n"
			writeTestFile(t, nestedConfig, original)
			destination := filepath.Join(outer, ".gira", "config.yaml")
			writeTestFile(t, filepath.Join(outer, ".gira", "placeholder"), "x\n")
			if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
				t.Fatalf("remove placeholder config: %v", err)
			}
			if err := os.Symlink(nestedConfig, destination); err != nil {
				t.Fatalf("symlink nested destination: %v", err)
			}
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/outer"},
				Path:      outer,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "another checkout") {
				t.Fatalf("nested checkout destination was accepted: %v", err)
			}
			if got := readText(t, nestedConfig); got != original {
				t.Fatalf("nested checkout destination bytes changed:\n%s", got)
			}
		})
	}
}

func TestWorkspaceInitRejectsDanglingSymlinkIntoOtherCheckoutBeforeCreate(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			dirA := t.TempDir()
			dirB := t.TempDir()
			initCheckoutWithOrigin(t, dirA, "https://github.com/StatPan/a.git")
			initCheckoutWithOrigin(t, dirB, "https://github.com/StatPan/b.git")
			if err := os.MkdirAll(filepath.Join(dirB, ".gira"), 0o755); err != nil {
				t.Fatalf("mkdir target .gira: %v", err)
			}
			targetB := filepath.Join(dirB, ".gira", "config.yaml")
			destinationA := filepath.Join(dirA, ".gira", "config.yaml")
			if err := os.MkdirAll(filepath.Dir(destinationA), 0o755); err != nil {
				t.Fatalf("mkdir source .gira: %v", err)
			}
			if err := os.Symlink(targetB, destinationA); err != nil {
				t.Fatalf("symlink dangling destination: %v", err)
			}
			canonical := canonicalWorkspaceIdentityPath(destinationA)
			wantCanonical := canonicalWorkspaceIdentityPath(targetB)
			if canonical != wantCanonical {
				t.Fatalf("canonical dangling destination = %q, want %q", canonical, wantCanonical)
			}
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/a"},
				Path:      dirA,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "another checkout") {
				t.Fatalf("dangling cross-checkout destination was accepted: %v", err)
			}
			if _, statErr := os.Stat(targetB); !os.IsNotExist(statErr) {
				t.Fatalf("dangling destination target was created, stat err=%v", statErr)
			}
			if target, readErr := os.Readlink(destinationA); readErr != nil || target != targetB {
				t.Fatalf("source symlink changed: target=%q err=%v", target, readErr)
			}
		})
	}
}

func TestWorkspaceInitRejectsIntermediateSymlinkParentTraversalIntoOtherCheckout(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			root := t.TempDir()
			checkoutA := filepath.Join(root, "A")
			checkoutB := filepath.Join(root, "X", "B")
			for _, dir := range []string{checkoutA, checkoutB} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", dir, err)
				}
			}
			initCheckoutWithOrigin(t, checkoutA, "https://github.com/StatPan/a.git")
			initCheckoutWithOrigin(t, checkoutB, "https://github.com/StatPan/b.git")
			deep := filepath.Join(root, "X", "Y")
			if err := os.MkdirAll(deep, 0o755); err != nil {
				t.Fatalf("mkdir deep: %v", err)
			}
			link := filepath.Join(checkoutA, "link")
			if err := os.Symlink(deep, link); err != nil {
				t.Fatalf("symlink intermediate dir: %v", err)
			}
			targetB := filepath.Join(checkoutB, ".gira", "config.yaml")
			originalB := "repo: StatPan/b\nprofiles:\n  default:\n    labels: []\n"
			writeTestFile(t, targetB, originalB)
			destinationA := filepath.Join(checkoutA, ".gira", "config.yaml")
			if err := os.MkdirAll(filepath.Dir(destinationA), 0o755); err != nil {
				t.Fatalf("mkdir A .gira: %v", err)
			}
			separator := string(filepath.Separator)
			target := link + separator + ".." + separator + "B" + separator + ".gira" + separator + "config.yaml"
			if err := os.Symlink(target, destinationA); err != nil {
				t.Fatalf("symlink destination with parent traversal: %v", err)
			}
			canonical := canonicalWorkspaceIdentityPath(destinationA)
			wantCanonical := canonicalWorkspaceIdentityPath(targetB)
			if canonical != wantCanonical {
				t.Fatalf("canonical destination = %q, want %q", canonical, wantCanonical)
			}
			_, err := BuildWorkspaceInitReport(WorkspaceInitInput{
				InboxRepo: "StatPan/backlog",
				Repos:     []string{"StatPan/a"},
				Path:      checkoutA,
				Overwrite: true,
				DryRun:    dryRun,
				Apply:     !dryRun,
			})
			if err == nil || !strings.Contains(err.Error(), "another checkout") {
				t.Fatalf("intermediate symlink parent traversal destination was accepted: %v", err)
			}
			if got := readText(t, targetB); got != originalB {
				t.Fatalf("other checkout destination bytes changed:\n%s", got)
			}
		})
	}
}

func TestImplicitWorkspaceResolversRejectSymlinkedGiraDirectoryIntoOtherCheckout(t *testing.T) {
	for _, resolver := range []struct {
		name string
		fn   func(string) (WorkspaceConfigResolved, error)
	}{
		{name: "workspace", fn: ResolveWorkspaceConfig},
		{name: "projects sync", fn: ResolveProjectsSyncWorkspaceConfig},
	} {
		t.Run(resolver.name, func(t *testing.T) {
			defaultGlobalConfigRootForTest(t)
			checkoutA := t.TempDir()
			checkoutB := t.TempDir()
			initCheckoutWithOrigin(t, checkoutA, "https://github.com/Org/a.git")
			initCheckoutWithOrigin(t, checkoutB, "https://github.com/Org/b.git")
			writeTestFile(t, filepath.Join(checkoutB, ".gira", "config.yaml"), "repo: Org/b\nworkspace:\n  name: local\n  owner: Org\n  inbox_repo: Org/backlog\n  repos:\n    - Org/b\n")
			if err := os.Symlink(filepath.Join(checkoutB, ".gira"), filepath.Join(checkoutA, ".gira")); err != nil {
				t.Fatalf("symlink .gira directory: %v", err)
			}
			t.Chdir(checkoutA)
			if _, err := resolver.fn(""); err == nil || !strings.Contains(err.Error(), "checkout origin is Org/a") {
				t.Fatalf("%s accepted symlinked .gira config owned by another checkout: %v", resolver.name, err)
			}
		})
	}
}

func TestWorkspaceResolversRejectCrossCheckoutConfigFileSymlink(t *testing.T) {
	for _, claim := range []string{"a", "b"} {
		for _, resolver := range []struct {
			name string
			fn   func(string) (WorkspaceConfigResolved, error)
		}{
			{name: "workspace", fn: ResolveWorkspaceConfig},
			{name: "projects sync", fn: ResolveProjectsSyncWorkspaceConfig},
		} {
			t.Run(claim+"/"+resolver.name, func(t *testing.T) {
				defaultGlobalConfigRootForTest(t)
				checkoutA := t.TempDir()
				checkoutB := t.TempDir()
				initCheckoutWithOrigin(t, checkoutA, "https://github.com/Org/a.git")
				initCheckoutWithOrigin(t, checkoutB, "https://github.com/Org/b.git")
				targetConfig := filepath.Join(checkoutB, ".gira", "config.yaml")
				writeTestFile(t, targetConfig, "repo: Org/"+claim+"\nworkspace:\n  name: local\n  owner: Org\n  inbox_repo: Org/backlog\n  repos:\n    - Org/"+claim+"\n")
				if err := os.Mkdir(filepath.Join(checkoutA, ".gira"), 0o755); err != nil {
					t.Fatalf("mkdir checkout A .gira: %v", err)
				}
				symlinkConfig := filepath.Join(checkoutA, ".gira", "config.yaml")
				if err := os.Symlink(targetConfig, symlinkConfig); err != nil {
					t.Fatalf("symlink config file across checkouts: %v", err)
				}
				t.Chdir(checkoutA)
				for _, arg := range []string{"", symlinkConfig} {
					if _, err := resolver.fn(arg); err == nil {
						t.Fatalf("%s accepted config file symlink across checkouts (claim %s, explicit=%t)", resolver.name, claim, arg != "")
					}
				}
			})
		}
	}
}

func TestWorkspaceResolversValidateTraversalConfigSelectionAndIgnoreLexicalRoot(t *testing.T) {
	for _, format := range []string{"yaml", "toml"} {
		configName := "config." + format
		for _, shared := range []bool{false, true} {
			for _, resolver := range []struct {
				name string
				fn   func(string) (WorkspaceConfigResolved, error)
			}{
				{name: "workspace", fn: ResolveWorkspaceConfig},
				{name: "projects sync", fn: ResolveProjectsSyncWorkspaceConfig},
			} {
				t.Run(fmt.Sprintf("%s/shared=%t/%s", format, shared, resolver.name), func(t *testing.T) {
					dir := t.TempDir()
					defaultGlobalConfigRootForTest(t)
					checkoutA := filepath.Join(dir, "actual")
					checkoutB := filepath.Join(dir, "other")
					for _, path := range []string{filepath.Join(checkoutA, "sub"), filepath.Join(checkoutA, ".gira"), filepath.Join(checkoutB, ".gira")} {
						if err := os.MkdirAll(path, 0o755); err != nil {
							t.Fatalf("mkdir %s: %v", path, err)
						}
					}
					initCheckoutWithOrigin(t, checkoutA, "https://github.com/Org/a.git")
					initCheckoutWithOrigin(t, checkoutB, "https://github.com/Org/b.git")
					if err := os.Symlink(filepath.Join(checkoutA, "sub"), filepath.Join(dir, "link")); err != nil {
						t.Fatalf("symlink intermediate dir: %v", err)
					}
					configPath := filepath.Join(checkoutA, ".gira", configName)
					claim := "a"
					if shared {
						target := filepath.Join(checkoutB, ".gira", configName)
						if err := os.Symlink(target, configPath); err != nil {
							t.Fatalf("symlink config file: %v", err)
						}
						configPath = target
						claim = "b"
					} else {
						writeTestFile(t, filepath.Join(dir, ".gira", configName), "repo: Org/unrelated\n")
					}
					content := "repo: Org/" + claim + "\nworkspace:\n  name: local\n  owner: Org\n  inbox_repo: Org/backlog\n  repos:\n    - Org/" + claim + "\n"
					if format == "toml" {
						content = "repo = \"Org/" + claim + "\"\n[workspace]\nname = \"local\"\nowner = \"Org\"\ninbox_repo = \"Org/backlog\"\nrepos = [\"Org/" + claim + "\"]\n"
					}
					writeTestFile(t, configPath, content)
					separator := string(filepath.Separator)
					directPath := checkoutA + separator + ".gira" + separator + configName
					candidates := []string{
						directPath,
						checkoutA + separator + ".gira" + separator + "." + separator + configName,
						dir + separator + "link" + separator + ".." + separator + ".gira" + separator + configName,
						dir + separator + "link" + separator + ".." + separator + ".gira" + separator + "." + separator + configName,
						dir + separator + "link" + separator + ".." + separator + separator + ".gira" + separator + separator + "." + separator + configName,
					}
					for _, candidate := range candidates {
						_, err := resolver.fn(candidate)
						if shared && err == nil {
							t.Fatalf("%s accepted cross-checkout config selection through %q", resolver.name, candidate)
						}
						if !shared && err != nil {
							t.Fatalf("%s rejected valid config selection through %q: %v", resolver.name, candidate, err)
						}
					}
				})
			}
		}
	}
}

func TestExplicitWorkspaceConfigTraversalValidatesActualCheckout(t *testing.T) {
	for _, resolver := range []struct {
		name string
		fn   func(string) (WorkspaceConfigResolved, error)
	}{
		{name: "workspace", fn: ResolveWorkspaceConfig},
		{name: "projects sync", fn: ResolveProjectsSyncWorkspaceConfig},
	} {
		t.Run(resolver.name, func(t *testing.T) {
			dir := t.TempDir()
			defaultGlobalConfigRootForTest(t)
			actual := filepath.Join(dir, "actual")
			if err := os.MkdirAll(filepath.Join(actual, "sub"), 0o755); err != nil {
				t.Fatalf("mkdir actual checkout: %v", err)
			}
			if err := os.Symlink(filepath.Join(actual, "sub"), filepath.Join(dir, "link")); err != nil {
				t.Fatalf("symlink intermediate dir: %v", err)
			}
			initCheckoutWithOrigin(t, actual, "https://github.com/Org/actual.git")
			writeTestFile(t, filepath.Join(actual, ".gira", "config.yaml"), "repo: Org/other\nworkspace:\n  name: local\n  owner: Org\n  inbox_repo: Org/backlog\n  repos:\n    - Org/other\n")
			for _, raw := range []string{
				filepath.Join(actual, ".gira", "config.yaml"),
				dir + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + ".gira" + string(filepath.Separator) + "config.yaml",
			} {
				_, err := resolver.fn(raw)
				if err == nil || !strings.Contains(err.Error(), "checkout origin is Org/actual") {
					t.Fatalf("%s accepted mismatched repo claim through %q: %v", resolver.name, raw, err)
				}
			}
		})
	}
}
