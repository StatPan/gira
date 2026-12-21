package gira

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

type cleanupGitRunner struct {
	dir string
}

func (r cleanupGitRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "git" && strings.Join(args, " ") == "remote get-url origin" {
		return []byte("https://github.com/demo/repo.git\n"), nil
	}
	return ExecCommandRunner{}.Run(name, append([]string{"-C", r.dir}, args...)...)
}

func cleanupGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Demo",
		"GIT_AUTHOR_EMAIL=test@example.org",
		"GIT_COMMITTER_NAME=Demo",
		"GIT_COMMITTER_EMAIL=test@example.org",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func cleanupGitOK(t *testing.T, dir string, args ...string) bool {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	return cmd.Run() == nil
}

func newCleanupGitRepo(t *testing.T) (root, clone, server, branch string, head string) {
	t.Helper()
	root = t.TempDir()
	server = root + "/server"
	clone = root + "/clone"
	branch = cleanupTicketBranch
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "start")
	cleanupGit(t, root, "clone", server, clone)
	head = cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "branch", branch)
	return root, clone, server, branch, head
}

func cleanupStatusFor(head, branch string) *DevPRStatusResult {
	return &DevPRStatusResult{
		PRNumber: 1035,
		State:    "MERGED",
		HeadSHA:  head,
		Binding:  DevPRBinding{HeadRef: branch, BaseRef: "main"},
	}
}

func TestLocalCleanupRealGitFreshRemoteBaseFastForwardAndBranchConfigCleanup(t *testing.T) {
	_, clone, server, branch, head := newCleanupGitRepo(t)
	worktree := t.TempDir() + "/wt-ticket"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)
	cleanupGit(t, clone, "config", "branch."+branch+".remote", "origin")
	cleanupGit(t, clone, "config", "branch."+branch+".merge", "refs/heads/"+branch)
	if err := os.WriteFile(clone+"/.git/info/exclude", []byte("build.log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clone+"/build.log", []byte("artifact"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "merged change")
	remoteHead := cleanupGit(t, server, "rev-parse", "HEAD")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "applied" || cleanup.Branch.Status != "applied" || cleanup.Base.Status != "applied" {
		t.Fatalf("fresh remote base cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != remoteHead {
		t.Fatalf("local main = %s, want remote %s", got, remoteHead)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatalf("ticket worktree still exists: %v", err)
	}
	if cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/"+branch) {
		t.Fatalf("ticket branch still exists")
	}
	if output := cleanupGit(t, clone, "config", "--local", "--get-regexp", `^branch\.`); strings.Contains(output, "branch."+branch+".") {
		t.Fatalf("stale branch config remains: %q", output)
	}
	if _, err := os.Stat(clone + "/build.log"); err != nil {
		t.Fatalf("non-conflicting ignored file was destroyed: %v", err)
	}
}

func TestLocalCleanupRealGitRefusesIgnoredFiles(t *testing.T) {
	_, clone, _, branch, head := newCleanupGitRepo(t)
	worktree := t.TempDir() + "/wt-ignored"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)
	if err := os.WriteFile(clone+"/.git/info/exclude", []byte("secret.txt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(worktree+"/secret.txt", []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "ignored_files_present" {
		t.Fatalf("ignored file cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("ignored file branch = %+v", cleanup.Branch)
	}
	if _, err := os.Stat(worktree + "/secret.txt"); err != nil {
		t.Fatalf("ignored file was destroyed: %v", err)
	}
}

func TestLocalCleanupRealGitRefusesLockedWorktree(t *testing.T) {
	_, clone, _, branch, head := newCleanupGitRepo(t)
	worktree := t.TempDir() + "/wt-locked"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)
	cleanupGit(t, clone, "worktree", "lock", "--reason", "test", worktree)

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "locked_worktree" {
		t.Fatalf("locked worktree cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("locked branch = %+v", cleanup.Branch)
	}
	if _, err := os.Stat(worktree); err != nil {
		t.Fatalf("locked worktree was removed: %v", err)
	}
	if !strings.Contains(cleanupGit(t, clone, "worktree", "list", "--porcelain"), "locked test") {
		t.Fatalf("lock was removed")
	}
}

func TestLocalCleanupRealGitRefusesDuplicateWorktreeOwners(t *testing.T) {
	root, clone, _, branch, head := newCleanupGitRepo(t)
	first := root + "/wt-one"
	second := root + "/wt-two"
	cleanupGit(t, clone, "worktree", "add", first, branch)
	cleanupGit(t, clone, "worktree", "add", "--force", second, branch)

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "multiple_worktrees" {
		t.Fatalf("duplicate worktree cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "multiple_worktrees" {
		t.Fatalf("duplicate branch = %+v", cleanup.Branch)
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("worktree %s was removed: %v", path, err)
		}
	}
	if !cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/"+branch) {
		t.Fatalf("ticket branch was deleted while checked out")
	}
}

func TestLocalCleanupRealGitRefusesSymbolicTicketRefWithoutDeletingBase(t *testing.T) {
	_, clone, _, branch, head := newCleanupGitRepo(t)
	cleanupGit(t, clone, "symbolic-ref", "refs/heads/"+branch, "refs/heads/main")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "skipped" || cleanup.Worktree.Reason != "no_linked_worktree" {
		t.Fatalf("symbolic ref cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "symbolic_ticket_ref" {
		t.Fatalf("symbolic branch = %+v", cleanup.Branch)
	}
	if target := cleanupGit(t, clone, "symbolic-ref", "refs/heads/"+branch); target != "refs/heads/main" {
		t.Fatalf("symbolic ref target = %q", target)
	}
	if !cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/main") {
		t.Fatalf("base branch was deleted through symbolic ref")
	}
}

func TestLocalCleanupRealGitTrailingSpaceWorktreePathRemovesOnlyMatchingWorktree(t *testing.T) {
	root, clone, _, branch, head := newCleanupGitRepo(t)
	other := root + "/wt"
	ticket := root + "/wt "
	cleanupGit(t, clone, "worktree", "add", "-b", "other", other)
	trailingBranch := branch + "-trailing"
	cleanupGit(t, clone, "worktree", "add", "-b", trailingBranch, ticket)

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, trailingBranch), true)
	if cleanup == nil || cleanup.Worktree.Status != "applied" {
		t.Fatalf("trailing-space cleanup = %+v", cleanup)
	}
	if _, err := os.Stat(ticket); !os.IsNotExist(err) {
		t.Fatalf("trailing-space worktree still exists: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("unrelated worktree was removed: %v", err)
	}
	if !cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/other") {
		t.Fatalf("unrelated branch was deleted")
	}
	if cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/"+trailingBranch) {
		t.Fatalf("trailing-space ticket branch still exists")
	}
}

func TestLocalCleanupRealGitDetectsUntrackedWhenConfigHidesThem(t *testing.T) {
	_, clone, _, branch, head := newCleanupGitRepo(t)
	worktree := t.TempDir() + "/wt-untracked"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)
	cleanupGit(t, clone, "config", "status.showUntrackedFiles", "no")
	if err := os.WriteFile(worktree+"/new.txt", []byte("unsaved"), 0600); err != nil {
		t.Fatal(err)
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "dirty_worktree" {
		t.Fatalf("hidden untracked cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("hidden untracked branch = %+v", cleanup.Branch)
	}
	if _, err := os.Stat(worktree + "/new.txt"); err != nil {
		t.Fatalf("untracked file was destroyed: %v", err)
	}
}

func TestLocalCleanupRealGitRefusesBaseFastForwardThatWouldOverwriteIgnoredFile(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	if err := os.WriteFile(server+"/.gitignore", []byte("secret.txt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupGit(t, server, "add", ".gitignore")
	cleanupGit(t, server, "commit", "-m", "ignore secret")
	cleanupGit(t, root, "clone", server, clone)
	oldHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "branch", cleanupTicketBranch)
	if err := os.WriteFile(clone+"/secret.txt", []byte("local-keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(server+"/secret.txt", []byte("remote-tracked"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupGit(t, server, "add", "-f", "secret.txt")
	cleanupGit(t, server, "commit", "-m", "track secret")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(oldHead, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_ignored_conflict" {
		t.Fatalf("ignored base conflict cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != oldHead {
		t.Fatalf("base advanced despite ignored conflict: %s", got)
	}
	if content, err := os.ReadFile(clone + "/secret.txt"); err != nil || string(content) != "local-keep" {
		t.Fatalf("ignored base file changed: %q err=%v", content, err)
	}
}
