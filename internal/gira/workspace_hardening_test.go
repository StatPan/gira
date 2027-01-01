package gira

import (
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
