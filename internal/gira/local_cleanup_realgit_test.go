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

func TestLocalCleanupRealGitIsolatedFetchPreservesDivergedBaseAndSymrefTracking(t *testing.T) {
	root, clone, server, branch, oldHead := newCleanupGitRepo(t)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "local diverge")
	localMain := cleanupGit(t, clone, "rev-parse", "refs/heads/main")
	cleanupGit(t, clone, "config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*")
	cleanupGit(t, clone, "branch", "victim", oldHead)
	cleanupGit(t, clone, "symbolic-ref", "refs/remotes/origin/main", "refs/heads/victim")
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "remote advance")
	_ = root

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(oldHead, branch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "non_fast_forward_base" {
		t.Fatalf("diverged base cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != localMain {
		t.Fatalf("diverged local base changed: got %s want %s", got, localMain)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/victim"); got != oldHead {
		t.Fatalf("unrelated victim branch changed: got %s want %s", got, oldHead)
	}
	if target := cleanupGit(t, clone, "symbolic-ref", "refs/remotes/origin/main"); target != "refs/heads/victim" {
		t.Fatalf("remote-tracking symbolic ref changed: %q", target)
	}
}

func TestLocalCleanupRealGitRefusesHiddenIndexFlags(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		t.Run(flag, func(t *testing.T) {
			root := t.TempDir()
			server := root + "/server"
			clone := root + "/clone"
			cleanupGit(t, root, "init", "-b", "main", server)
			if err := os.WriteFile(server+"/file.txt", []byte("original\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cleanupGit(t, server, "add", "file.txt")
			cleanupGit(t, server, "commit", "-m", "tracked file")
			cleanupGit(t, root, "clone", server, clone)
			head := cleanupGit(t, clone, "rev-parse", "HEAD")
			cleanupGit(t, clone, "branch", cleanupTicketBranch)
			worktree := root + "/wt"
			cleanupGit(t, clone, "worktree", "add", worktree, cleanupTicketBranch)
			cleanupGit(t, worktree, "update-index", flag, "file.txt")
			if err := os.WriteFile(worktree+"/file.txt", []byte("modified-unsaved\n"), 0600); err != nil {
				t.Fatal(err)
			}

			cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, cleanupTicketBranch), true)
			if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "hidden_index_flags" {
				t.Fatalf("hidden flag cleanup = %+v", cleanup)
			}
			if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
				t.Fatalf("hidden flag branch = %+v", cleanup.Branch)
			}
			if content, err := os.ReadFile(worktree + "/file.txt"); err != nil || string(content) != "modified-unsaved\n" {
				t.Fatalf("hidden modified file lost: %q err=%v", content, err)
			}
			if _, err := os.Stat(worktree); err != nil {
				t.Fatalf("hidden flag worktree removed: %v", err)
			}
		})
	}
}

func TestLocalCleanupRealGitRefusesBranchReservedByActiveBisect(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "one")
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "two")
	cleanupGit(t, root, "clone", server, clone)
	head := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "branch", cleanupTicketBranch)
	worktree := root + "/wt-bisect"
	cleanupGit(t, clone, "worktree", "add", worktree, cleanupTicketBranch)
	cleanupGit(t, worktree, "bisect", "start")
	cleanupGit(t, worktree, "bisect", "bad", head)
	cleanupGit(t, worktree, "bisect", "good", "HEAD~1")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "branch_reserved" {
		t.Fatalf("bisect branch cleanup = %+v", cleanup)
	}
	if !cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/"+cleanupTicketBranch) {
		t.Fatalf("branch reserved by active bisect was deleted")
	}
	if _, err := os.Stat(worktree); err != nil {
		t.Fatalf("bisect worktree was removed: %v", err)
	}
}

func TestLocalCleanupRealGitRefusesBaseReservedByActiveBisect(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "one")
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "two")
	cleanupGit(t, root, "clone", server, clone)
	head := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "branch", cleanupTicketBranch)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "remote advance")
	localMain := cleanupGit(t, clone, "rev-parse", "refs/heads/main")
	cleanupGit(t, clone, "bisect", "start")
	cleanupGit(t, clone, "bisect", "bad", head)
	cleanupGit(t, clone, "bisect", "good", "HEAD~1")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_reserved" {
		t.Fatalf("bisect base cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != localMain {
		t.Fatalf("bisect-reserved base changed: got %s want %s", got, localMain)
	}
}

func TestLocalCleanupRealGitCurrentWorktreePathEndingInNewline(t *testing.T) {
	root, clone, _, branch, head := newCleanupGitRepo(t)
	worktree := root + "/wt\n"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: worktree}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "current_worktree" {
		t.Fatalf("newline current worktree cleanup = %+v", cleanup)
	}
	if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("newline current branch = %+v", cleanup.Branch)
	}
	if _, err := os.Stat(worktree); err != nil {
		t.Fatalf("current newline worktree was removed: %v", err)
	}
	if !cleanupGitOK(t, clone, "show-ref", "--verify", "--quiet", "refs/heads/"+branch) {
		t.Fatalf("current worktree branch was deleted")
	}
	if got := trimGitLineOutput([]byte("/path/with\nnewline\n")); got != "/path/with\nnewline" {
		t.Fatalf("trimGitLineOutput = %q", got)
	}
}

func TestLocalCleanupRealGitBaseBranchNameWithCollidingTag(t *testing.T) {
	_, clone, server, branch, head := newCleanupGitRepo(t)
	cleanupGit(t, clone, "tag", "main")
	worktree := t.TempDir() + "/wt-tag"
	cleanupGit(t, clone, "worktree", "add", worktree, branch)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "remote advance")
	remoteHead := cleanupGit(t, server, "rev-parse", "HEAD")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, branch), true)
	if cleanup == nil || cleanup.Base.Status != "applied" {
		t.Fatalf("tag collision base cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != remoteHead {
		t.Fatalf("base main = %s, want %s", got, remoteHead)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/tags/main"); got != head {
		t.Fatalf("tag main changed: %s", got)
	}
}

func TestLocalCleanupRealGitRefusesBaseWorktreeWithHiddenIndexFlags(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	if err := os.WriteFile(server+"/file.txt", []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupGit(t, server, "add", "file.txt")
	cleanupGit(t, server, "commit", "-m", "tracked file")
	cleanupGit(t, root, "clone", server, clone)
	head := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "branch", cleanupTicketBranch)
	cleanupGit(t, clone, "update-index", "--assume-unchanged", "file.txt")
	if err := os.WriteFile(clone+"/file.txt", []byte("local-hidden-change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(server+"/file.txt", []byte("remote-update\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupGit(t, server, "add", "file.txt")
	cleanupGit(t, server, "commit", "-m", "update tracked file")

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(head, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_hidden_index_flags" {
		t.Fatalf("hidden base index cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != head {
		t.Fatalf("base advanced despite hidden index flags: %s", got)
	}
	if content, err := os.ReadFile(clone + "/file.txt"); err != nil || string(content) != "local-hidden-change\n" {
		t.Fatalf("hidden base file changed: %q err=%v", content, err)
	}
}

type cleanupOnFetchRunner struct {
	dir     string
	onFetch func()
}

func (r cleanupOnFetchRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "git" && len(args) > 0 && args[0] == "fetch" && r.onFetch != nil {
		callback := r.onFetch
		r.onFetch = nil
		callback()
	}
	return cleanupGitRunner{dir: r.dir}.Run(name, args...)
}

func TestLocalCleanupRealGitDetectsRemoteBaseReplacementDuringFetch(t *testing.T) {
	_, clone, server, branch, oldHead := newCleanupGitRepo(t)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "planned remote base")
	remotePlan := cleanupGit(t, server, "rev-parse", "HEAD")
	cleanupGit(t, clone, "fetch", "--no-write-fetch-head", "--no-tags", "--refmap=", "origin", "refs/heads/main")
	if !cleanupGitOK(t, clone, "cat-file", "-e", remotePlan+"^{commit}") {
		t.Fatalf("planned remote commit was not available locally before cleanup")
	}
	var replacement string
	runner := cleanupOnFetchRunner{dir: clone, onFetch: func() {
		cleanupGit(t, server, "reset", "--hard", oldHead)
		cleanupGit(t, server, "commit", "--allow-empty", "-m", "replacement remote base")
		replacement = cleanupGit(t, server, "rev-parse", "HEAD")
	}}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, runner, false, true, cleanupStatusFor(oldHead, branch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "remote_base_changed" {
		t.Fatalf("remote replacement cleanup = %+v", cleanup)
	}
	if replacement == remotePlan {
		t.Fatalf("replacement commit unexpectedly equals planned commit")
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != oldHead {
		t.Fatalf("local base changed to %s despite remote replacement", got)
	}
	if got := cleanupGit(t, server, "rev-parse", "refs/heads/main"); got != replacement {
		t.Fatalf("server replacement setup failed: %s", got)
	}
}

func cleanupGitWithEnv(t *testing.T, dir string, extraEnv []string, args ...string) {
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
	cmd.Env = append(cmd.Env, extraEnv...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func TestLocalCleanupRealGitRefusesBranchReservedByUpdateRefsRebase(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "base")
	cleanupGit(t, root, "clone", server, clone)
	cleanupGit(t, clone, "checkout", "-b", cleanupTicketBranch)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "ticket")
	ticketHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "checkout", "-b", "stacked")
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "stacked")
	cleanupGitWithEnv(t, clone, []string{"GIT_SEQUENCE_EDITOR=sed -i '1s/^pick/edit/'"}, "rebase", "-i", "--update-refs", "main")
	updateRefs, err := os.ReadFile(clone + "/.git/rebase-merge/update-refs")
	if err != nil || !strings.Contains(string(updateRefs), "refs/heads/"+cleanupTicketBranch) {
		t.Fatalf("update-refs state = %q err=%v", updateRefs, err)
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(ticketHead, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "branch_reserved" {
		t.Fatalf("update-refs reservation cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/"+cleanupTicketBranch); got != ticketHead {
		t.Fatalf("reserved ticket branch changed: %s", got)
	}
}

func TestLocalCleanupRealGitIgnoresReplaceObjectsForBranchAncestry(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "base")
	cleanupGit(t, root, "clone", server, clone)
	cleanupGit(t, clone, "checkout", "-b", cleanupTicketBranch)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "unmerged ticket")
	ticketHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "checkout", "main")
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "pr head")
	prHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "replace", "--graft", prHead, ticketHead)
	if !cleanupGitOK(t, clone, "merge-base", "--is-ancestor", ticketHead, prHead) {
		t.Fatalf("replacement graft did not make containment appear true")
	}
	if cleanupGitOK(t, clone, "--no-replace-objects", "merge-base", "--is-ancestor", ticketHead, prHead) {
		t.Fatalf("replacement graft unexpectedly affected real ancestry")
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(prHead, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "unmerged_local_commits" {
		t.Fatalf("replacement branch ancestry cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/"+cleanupTicketBranch); got != ticketHead {
		t.Fatalf("unmerged ticket branch changed or deleted: %s", got)
	}
}

func TestLocalCleanupRealGitIgnoresReplaceObjectsForBaseAncestry(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "base")
	cleanupGit(t, root, "clone", server, clone)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "local main")
	localMain := cleanupGit(t, clone, "rev-parse", "refs/heads/main")
	cleanupGit(t, clone, "branch", cleanupTicketBranch)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "remote main")
	remoteMain := cleanupGit(t, server, "rev-parse", "refs/heads/main")
	cleanupGit(t, clone, "fetch", "--no-write-fetch-head", "--no-tags", "--refmap=", "origin", "refs/heads/main")
	cleanupGit(t, clone, "replace", "--graft", remoteMain, localMain)
	if !cleanupGitOK(t, clone, "merge-base", "--is-ancestor", localMain, remoteMain) {
		t.Fatalf("replacement graft did not make base containment appear true")
	}
	if cleanupGitOK(t, clone, "--no-replace-objects", "merge-base", "--is-ancestor", localMain, remoteMain) {
		t.Fatalf("replacement graft unexpectedly affected real base ancestry")
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(localMain, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Base.Status != "refused" || cleanup.Base.Reason != "non_fast_forward_base" {
		t.Fatalf("replacement base ancestry cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/main"); got != localMain {
		t.Fatalf("base changed despite real non-fast-forward: %s", got)
	}
}

type cleanupBranchFlipRunner struct {
	dir       string
	branchRef string
	switchTo  string
	restoreTo string
	flipped   bool
}

func cleanupUpdateRefQuiet(dir string, ref string, sha string) error {
	cmd := exec.Command("git", "-C", dir, "update-ref", ref, sha)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	return cmd.Run()
}

func (r *cleanupBranchFlipRunner) Run(name string, args ...string) ([]byte, error) {
	if !r.flipped && name == "git" && len(args) >= 2 && args[0] == "--no-replace-objects" && args[1] == "merge-base" {
		r.flipped = true
		if err := cleanupUpdateRefQuiet(r.dir, r.branchRef, r.switchTo); err != nil {
			return nil, err
		}
		output, err := cleanupGitRunner{dir: r.dir}.Run(name, args...)
		if restoreErr := cleanupUpdateRefQuiet(r.dir, r.branchRef, r.restoreTo); restoreErr != nil {
			return nil, restoreErr
		}
		return output, err
	}
	return cleanupGitRunner{dir: r.dir}.Run(name, args...)
}

func TestLocalCleanupRealGitAncestryProofUsesCapturedBranchTip(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "base")
	cleanupGit(t, root, "clone", server, clone)
	cleanupGit(t, clone, "checkout", "-b", cleanupTicketBranch)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "unmerged ticket")
	ticketHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "checkout", "main")
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "pr head")
	prHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	if cleanupGitOK(t, clone, "merge-base", "--is-ancestor", ticketHead, prHead) {
		t.Fatalf("test setup has ticket tip contained in PR head")
	}
	runner := &cleanupBranchFlipRunner{dir: clone, branchRef: "refs/heads/" + cleanupTicketBranch, switchTo: prHead, restoreTo: ticketHead}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, runner, false, true, cleanupStatusFor(prHead, cleanupTicketBranch), true)
	if cleanup == nil || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "unmerged_local_commits" {
		t.Fatalf("captured-tip ancestry cleanup = %+v", cleanup)
	}
	if !runner.flipped {
		t.Fatalf("test runner did not simulate branch ref flip")
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/"+cleanupTicketBranch); got != ticketHead {
		t.Fatalf("unmerged ticket branch changed or deleted: %s", got)
	}
}

func TestLocalCleanupRealGitRefusesLegacyGrafts(t *testing.T) {
	root := t.TempDir()
	server := root + "/server"
	clone := root + "/clone"
	cleanupGit(t, root, "init", "-b", "main", server)
	cleanupGit(t, server, "commit", "--allow-empty", "-m", "base")
	cleanupGit(t, root, "clone", server, clone)
	cleanupGit(t, clone, "checkout", "-b", cleanupTicketBranch)
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "unmerged ticket")
	ticketHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	cleanupGit(t, clone, "checkout", "main")
	cleanupGit(t, clone, "commit", "--allow-empty", "-m", "pr head")
	prHead := cleanupGit(t, clone, "rev-parse", "HEAD")
	if cleanupGitOK(t, clone, "merge-base", "--is-ancestor", ticketHead, prHead) {
		t.Fatalf("test setup has ticket tip contained in PR head")
	}
	if err := os.MkdirAll(clone+"/.git/info", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clone+"/.git/info/grafts", []byte(prHead+" "+ticketHead+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !cleanupGitOK(t, clone, "--no-replace-objects", "merge-base", "--is-ancestor", ticketHead, prHead) {
		t.Skip("installed Git does not honor legacy grafts")
	}

	cleanup, _ := runLocalCleanup(RepoRef{Owner: "demo", Name: "repo"}, cleanupGitRunner{dir: clone}, false, true, cleanupStatusFor(prHead, cleanupTicketBranch), true)
	if cleanup == nil || !cleanup.Skipped || cleanup.Reason != "legacy_grafts_present" {
		t.Fatalf("legacy grafts cleanup = %+v", cleanup)
	}
	if got := cleanupGit(t, clone, "rev-parse", "refs/heads/"+cleanupTicketBranch); got != ticketHead {
		t.Fatalf("legacy-grafted ticket branch changed or deleted: %s", got)
	}
}
