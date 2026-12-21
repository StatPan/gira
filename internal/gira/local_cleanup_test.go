package gira

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

const (
	cleanupTicketBranch = "issue/1026-local-cleanup"
	cleanupPRHead       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	cleanupLocalBase    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	cleanupRemoteBase   = "cccccccccccccccccccccccccccccccccccccccc"
)

func cleanupDevPRStatus() *DevPRStatusResult {
	return &DevPRStatusResult{
		PRNumber: 1035,
		State:    "MERGED",
		HeadSHA:  cleanupPRHead,
		Binding:  DevPRBinding{HeadRef: cleanupTicketBranch, BaseRef: "main"},
	}
}

func cleanupWorktreeList(currentWorktree string) []byte {
	_ = currentWorktree
	return []byte("worktree /workspace/gira\x00HEAD cccccccccccccccccccccccccccccccccccccccc\x00branch refs/heads/main\x00\x00worktree /workspace/gira-wt1026\x00HEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\x00branch refs/heads/" + cleanupTicketBranch + "\x00\x00")
}

func cleanupWorktreeListAfterRemoval() []byte {
	return []byte("worktree /workspace/gira\x00HEAD cccccccccccccccccccccccccccccccccccccccc\x00branch refs/heads/main\x00\x00")
}

func repeatCleanupPayload(value []byte, count int) [][]byte {
	out := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, append([]byte(nil), value...))
	}
	return out
}

func cleanupRunner(currentWorktree string) *finishRunner {
	return cleanupRunnerWithTicket(currentWorktree, cleanupTicketBranch)
}

func cleanupRunnerWithTicket(currentWorktree string, ticketBranch string) *finishRunner {
	withTicket := cleanupWorktreeList("")
	if ticketBranch != cleanupTicketBranch {
		withTicket = []byte("worktree /workspace/gira\x00HEAD cccccccccccccccccccccccccccccccccccccccc\x00branch refs/heads/main\x00\x00worktree /workspace/gira-wt1026\x00HEAD " + cleanupPRHead + "\x00branch refs/heads/" + ticketBranch + "\x00\x00")
	}
	afterRemoval := cleanupWorktreeListAfterRemoval()
	worktrees := [][]byte{withTicket, withTicket, afterRemoval, afterRemoval, afterRemoval, afterRemoval}
	outputs := map[string][][]byte{
		"git remote get-url origin":                                                                 {[]byte("git@github.com:StatPan/gira.git\n")},
		"git rev-parse --path-format=absolute --git-path info/grafts":                               {[]byte("/nonexistent/gira-grafts\n")},
		"git rev-parse --show-toplevel":                                                             {[]byte(currentWorktree + "\n")},
		"git worktree list --porcelain -z":                                                          worktrees,
		"git symbolic-ref --quiet refs/heads/" + ticketBranch:                                       {nil},
		"git symbolic-ref --quiet refs/heads/main":                                                  {nil},
		"git show-ref --verify --quiet refs/heads/" + ticketBranch:                                  {nil},
		"git rev-parse refs/heads/" + ticketBranch:                                                  {[]byte(cleanupPRHead + "\n")},
		"git --no-replace-objects merge-base --is-ancestor " + cleanupPRHead + " " + cleanupPRHead:  {nil},
		"git -C /workspace/gira-wt1026 status --porcelain --untracked-files=all --ignored=matching": {[]byte("")},
		"git -C /workspace/gira-wt1026 ls-files -v -z":                                              {[]byte("H README.md\x00")},
		"git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs":        repeatCleanupPayload([]byte("/nonexistent/gira-bisect\n/nonexistent/gira-rebase-merge\n/nonexistent/gira-rebase-apply\n/nonexistent/gira-update-refs\n"), 8),
		"git -C /workspace/gira-wt1026 rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs": repeatCleanupPayload([]byte("/nonexistent/wt-bisect\n/nonexistent/wt-rebase-merge\n/nonexistent/wt-rebase-apply\n/nonexistent/wt-update-refs\n"), 8),
		"git show-ref --verify --quiet refs/heads/main":                                                   {nil},
		"git rev-parse refs/heads/main":                                                                   {[]byte(cleanupLocalBase + "\n"), []byte(cleanupLocalBase + "\n"), []byte(cleanupRemoteBase + "\n")},
		"git ls-remote --exit-code --heads origin refs/heads/main":                                        {[]byte(cleanupRemoteBase + "\trefs/heads/main\n"), []byte(cleanupRemoteBase + "\trefs/heads/main\n")},
		"git --no-replace-objects cat-file -e " + cleanupRemoteBase + "^{commit}":                         {nil},
		"git --no-replace-objects merge-base --is-ancestor " + cleanupLocalBase + " " + cleanupRemoteBase: {nil},
		"git -C /workspace/gira status --porcelain -z --untracked-files=all --ignored=matching":           {[]byte("")},
		"git -C /workspace/gira ls-files -v -z":                                                           {[]byte("H README.md\x00")},
		"git -C /workspace/gira symbolic-ref --quiet HEAD":                                                {[]byte("refs/heads/main\n")},
		"git worktree remove /workspace/gira-wt1026":                                                      {nil},
		"git update-ref --no-deref -d refs/heads/" + ticketBranch + " " + cleanupPRHead:                   {nil},
		"git config --local --remove-section branch." + ticketBranch:                                      {nil},
		"git fetch --no-write-fetch-head --no-tags --refmap= origin refs/heads/main":                      {nil},
		"git --no-replace-objects rev-parse --verify " + cleanupRemoteBase + "^{commit}":                  {[]byte(cleanupRemoteBase + "\n")},
		"git --no-replace-objects -C /workspace/gira merge --ff-only " + cleanupRemoteBase:                {nil},
	}
	return &finishRunner{outputs: outputs, errs: map[string]error{
		"git symbolic-ref --quiet refs/heads/" + ticketBranch: fmt.Errorf("exit status 1"),
		"git symbolic-ref --quiet refs/heads/main":            fmt.Errorf("exit status 1"),
	}}
}

func TestLocalCleanupLinkedWorktreePlansAndApplies(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}

	dryRunner := cleanupRunner("/workspace/gira")
	cleanup, actions := runLocalCleanup(repo, dryRunner, true, true, cleanupDevPRStatus(), true)
	if cleanup == nil || cleanup.Worktree.Status != "planned" || cleanup.Worktree.Path != "/workspace/gira-wt1026" || cleanup.Branch.Status != "planned" || cleanup.Base.Status != "planned" || cleanup.Base.Path != "/workspace/gira" || cleanup.Base.FromSHA != cleanupLocalBase || cleanup.Base.ToSHA != cleanupRemoteBase {
		t.Fatalf("dry-run cleanup plan = %+v", cleanup)
	}
	for _, action := range []string{"local:cleanup_worktree", "local:cleanup_branch", "local:cleanup_base"} {
		if !finishActionStatus(actions, action, "planned") {
			t.Fatalf("missing planned action %s: %+v", action, actions)
		}
	}
	for _, call := range dryRunner.calls {
		if strings.Contains(call, "worktree remove") || strings.Contains(call, "update-ref --no-deref") || strings.Contains(call, "fetch") || strings.Contains(call, "merge --ff-only") || strings.Contains(call, " checkout ") || strings.Contains(call, " pull ") {
			t.Fatalf("dry-run cleanup mutated repository: %v", dryRunner.calls)
		}
	}

	applyRunner := cleanupRunner("/workspace/gira")
	applied, applyActions := runLocalCleanup(repo, applyRunner, false, true, cleanupDevPRStatus(), true)
	if applied == nil || applied.Worktree.Status != "applied" || applied.Branch.Status != "applied" || applied.Base.Status != "applied" {
		t.Fatalf("applied cleanup = %+v", applied)
	}
	for _, want := range []string{
		"git worktree remove /workspace/gira-wt1026",
		"git update-ref --no-deref -d refs/heads/" + cleanupTicketBranch + " " + cleanupPRHead,
		"git fetch --no-write-fetch-head --no-tags --refmap= origin refs/heads/main",
		"git --no-replace-objects -C /workspace/gira merge --ff-only " + cleanupRemoteBase,
	} {
		if !containsCall(applyRunner.calls, want) {
			t.Fatalf("missing cleanup call %q: %v", want, applyRunner.calls)
		}
	}
	for _, call := range applyRunner.calls {
		if strings.Contains(call, "--force") || strings.Contains(call, "branch -D") || strings.Contains(call, " checkout ") || strings.Contains(call, " pull ") {
			t.Fatalf("cleanup must never force, checkout, or pull: %v", applyRunner.calls)
		}
	}
	for _, action := range []string{"local:cleanup_worktree", "local:cleanup_branch", "local:cleanup_base"} {
		if !finishActionStatus(applyActions, action, "applied") {
			t.Fatalf("missing applied action %s: %+v", action, applyActions)
		}
	}
}

func TestLocalCleanupFromCurrentLinkedWorktreeRefusesRemovalButSyncsBase(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := cleanupRunner("/workspace/gira-wt1026")
	cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "current_worktree" || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("current linked worktree cleanup = %+v", cleanup)
	}
	if cleanup.Base.Status != "applied" || cleanup.Base.Path != "/workspace/gira" {
		t.Fatalf("base should fast-forward in primary worktree without checkout: %+v", cleanup.Base)
	}
	if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref --no-deref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
		t.Fatalf("must not remove current worktree or its branch: %v", runner.calls)
	}
	if !containsCall(runner.calls, "git --no-replace-objects -C /workspace/gira merge --ff-only "+cleanupRemoteBase) {
		t.Fatalf("base should fast-forward via primary worktree: %v", runner.calls)
	}
}

func TestLocalCleanupPrimaryCheckoutLayoutUpdatesUnownedBaseWithoutCheckout(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &finishRunner{outputs: map[string][][]byte{
		"git remote get-url origin":                                                                       {[]byte("git@github.com:StatPan/gira.git\n")},
		"git rev-parse --path-format=absolute --git-path info/grafts":                                     {[]byte("/nonexistent/gira-grafts\n")},
		"git rev-parse --show-toplevel":                                                                   {[]byte("/workspace/gira\n")},
		"git worktree list --porcelain -z":                                                                repeatCleanupPayload([]byte("worktree /workspace/gira\x00HEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\x00branch refs/heads/"+cleanupTicketBranch+"\x00\x00"), 4),
		"git symbolic-ref --quiet refs/heads/" + cleanupTicketBranch:                                      {nil},
		"git symbolic-ref --quiet refs/heads/main":                                                        {nil},
		"git show-ref --verify --quiet refs/heads/" + cleanupTicketBranch:                                 {nil},
		"git rev-parse refs/heads/" + cleanupTicketBranch:                                                 {[]byte(cleanupPRHead + "\n")},
		"git --no-replace-objects merge-base --is-ancestor " + cleanupPRHead + " " + cleanupPRHead:        {nil},
		"git show-ref --verify --quiet refs/heads/main":                                                   {nil},
		"git rev-parse refs/heads/main":                                                                   {[]byte(cleanupLocalBase + "\n"), []byte(cleanupLocalBase + "\n"), []byte(cleanupRemoteBase + "\n")},
		"git ls-remote --exit-code --heads origin refs/heads/main":                                        {[]byte(cleanupRemoteBase + "\trefs/heads/main\n"), []byte(cleanupRemoteBase + "\trefs/heads/main\n")},
		"git --no-replace-objects merge-base --is-ancestor " + cleanupLocalBase + " " + cleanupRemoteBase: {nil},
		"git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs": repeatCleanupPayload([]byte("/nonexistent/gira-bisect\n/nonexistent/gira-rebase-merge\n/nonexistent/gira-rebase-apply\n/nonexistent/gira-update-refs\n"), 4),
		"git fetch --no-write-fetch-head --no-tags --refmap= origin refs/heads/main":                                                                                                              {nil},
		"git --no-replace-objects rev-parse --verify " + cleanupRemoteBase + "^{commit}":                                                                                                          {[]byte(cleanupRemoteBase + "\n")},
		"git update-ref --no-deref refs/heads/main " + cleanupRemoteBase + " " + cleanupLocalBase:                                                                                                 {nil},
	}, errs: map[string]error{
		"git symbolic-ref --quiet refs/heads/" + cleanupTicketBranch: fmt.Errorf("exit status 1"),
		"git symbolic-ref --quiet refs/heads/main":                   fmt.Errorf("exit status 1"),
	}}
	cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "primary_worktree" || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("primary checkout cleanup = %+v", cleanup)
	}
	if cleanup.Base.Status != "applied" || cleanup.Base.Path != "" {
		t.Fatalf("unowned base should fast-forward without checkout: %+v", cleanup.Base)
	}
	if !containsCall(runner.calls, "git update-ref --no-deref refs/heads/main "+cleanupRemoteBase+" "+cleanupLocalBase) {
		t.Fatalf("missing unowned base update-ref: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, " checkout ") || strings.Contains(call, " pull ") || strings.Contains(call, "worktree remove") {
			t.Fatalf("primary checkout cleanup must not checkout, pull, or remove primary worktree: %v", runner.calls)
		}
	}
}

func TestLocalCleanupRefusesDirtyWorktreeUnmergedBranchAndNonFastForwardBase(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}

	t.Run("dirty linked worktree", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira-wt1026 status --porcelain --untracked-files=all --ignored=matching"] = [][]byte{[]byte(" M dirty.go\n")}
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{[]byte(cleanupLocalBase + "\trefs/heads/main\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "dirty_worktree" {
			t.Fatalf("dirty worktree = %+v", cleanup.Worktree)
		}
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
			t.Fatalf("branch = %+v", cleanup.Branch)
		}
		if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref --no-deref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
			t.Fatalf("dirty worktree cleanup mutated repository: %v", runner.calls)
		}
	})

	t.Run("unmerged local commits", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects merge-base --is-ancestor "+cleanupPRHead+" "+cleanupPRHead] = fmt.Errorf("exit status 1")
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{[]byte(cleanupLocalBase + "\trefs/heads/main\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "unmerged_local_commits" {
			t.Fatalf("branch = %+v", cleanup.Branch)
		}
		if cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "unmerged_local_commits" {
			t.Fatalf("worktree = %+v", cleanup.Worktree)
		}
		if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref --no-deref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
			t.Fatalf("unmerged branch cleanup mutated repository: %v", runner.calls)
		}
	})

	t.Run("non-fast-forward base", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects merge-base --is-ancestor "+cleanupLocalBase+" "+cleanupRemoteBase] = fmt.Errorf("exit status 1")
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "non_fast_forward_base" {
			t.Fatalf("base = %+v", cleanup.Base)
		}
		for _, call := range runner.calls {
			if strings.Contains(call, " fetch ") || strings.Contains(call, "update-ref refs/heads/main") || strings.Contains(call, "merge --ff-only") {
				t.Fatalf("non-ff base mutated repository: %v", runner.calls)
			}
		}
	})

	t.Run("dirty base worktree", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira status --porcelain -z --untracked-files=all --ignored=matching"] = [][]byte{[]byte("?? base.txt\n")}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_dirty" {
			t.Fatalf("base = %+v", cleanup.Base)
		}
	})

	t.Run("hidden index flags refuse worktree removal", func(t *testing.T) {
		for _, output := range []string{"h hidden.go\x00", "S sparse.go\x00", "s both.go\x00"} {
			runner := cleanupRunner("/workspace/gira")
			runner.outputs["git -C /workspace/gira-wt1026 ls-files -v -z"] = [][]byte{[]byte(output)}
			cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
			if cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "hidden_index_flags" {
				t.Fatalf("hidden index %q = %+v", output, cleanup.Worktree)
			}
			if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
				t.Fatalf("hidden index branch %q = %+v", output, cleanup.Branch)
			}
			if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") {
				t.Fatalf("hidden index worktree mutated: %v", runner.calls)
			}
		}
	})

	t.Run("rebase update-refs reserves ticket branch", func(t *testing.T) {
		stateDir := t.TempDir()
		updateRefsPath := stateDir + "/update-refs"
		content := "refs/heads/" + cleanupTicketBranch + "\n" + cleanupPRHead + "\n0000000000000000000000000000000000000000\n"
		if err := os.WriteFile(updateRefsPath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		paths := stateDir + "/no-bisect\n" + stateDir + "/no-rebase-merge\n" + stateDir + "/no-rebase-apply\n" + updateRefsPath + "\n"
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs"] = repeatCleanupPayload([]byte(paths), 8)
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "branch_reserved" {
			t.Fatalf("update-refs reserved cleanup = %+v", cleanup)
		}
		if containsCall(runner.calls, "git --no-replace-objects merge-base --is-ancestor "+cleanupPRHead+" "+cleanupPRHead) {
			t.Fatalf("reserved branch should not reach ancestry delete path: %v", runner.calls)
		}
	})

	t.Run("malformed update-refs fails closed", func(t *testing.T) {
		stateDir := t.TempDir()
		updateRefsPath := stateDir + "/update-refs"
		if err := os.WriteFile(updateRefsPath, []byte("not-a-ref\n"), 0600); err != nil {
			t.Fatal(err)
		}
		paths := stateDir + "/no-bisect\n" + stateDir + "/no-rebase-merge\n" + stateDir + "/no-rebase-apply\n" + updateRefsPath + "\n"
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs"] = repeatCleanupPayload([]byte(paths), 8)
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup == nil || !cleanup.Skipped || cleanup.Reason != "worktree_state_unavailable" {
			t.Fatalf("malformed update-refs cleanup = %+v", cleanup)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git worktree remove") || strings.HasPrefix(call, "git update-ref") || strings.Contains(call, " merge --ff-only") {
				t.Fatalf("malformed state mutated repository: %v", runner.calls)
			}
		}
	})

	t.Run("remote base changed after fetch", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{
			[]byte(cleanupRemoteBase + "\trefs/heads/main\n"),
			[]byte("dddddddddddddddddddddddddddddddddddddddd\trefs/heads/main\n"),
		}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "remote_base_changed" {
			t.Fatalf("remote changed after fetch = %+v", cleanup.Base)
		}
		for _, call := range runner.calls {
			if strings.Contains(call, " merge --ff-only") || strings.Contains(call, "update-ref --no-deref refs/heads/main") {
				t.Fatalf("changed remote base mutated local base: %v", runner.calls)
			}
		}
	})

	t.Run("replacement object cannot fake containment", func(t *testing.T) {
		// Command-level regression: ancestry uses --no-replace-objects.
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects merge-base --is-ancestor "+cleanupPRHead+" "+cleanupPRHead] = fmt.Errorf("exit status 1")
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{[]byte(cleanupLocalBase + "\trefs/heads/main\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "unmerged_local_commits" {
			t.Fatalf("replacement ancestry cleanup = %+v", cleanup.Branch)
		}
	})

	t.Run("legacy grafts present fails closed", func(t *testing.T) {
		graftsPath := t.TempDir() + "/grafts"
		if err := os.WriteFile(graftsPath, []byte(cleanupPRHead+" "+cleanupLocalBase+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git rev-parse --path-format=absolute --git-path info/grafts"] = [][]byte{[]byte(graftsPath + "\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup == nil || !cleanup.Skipped || cleanup.Reason != "legacy_grafts_present" {
			t.Fatalf("legacy grafts cleanup = %+v", cleanup)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git worktree remove") || strings.Contains(call, "update-ref --no-deref") || strings.Contains(call, " merge --ff-only") {
				t.Fatalf("legacy grafts mutated repository: %v", runner.calls)
			}
		}
	})

	t.Run("comment-only legacy grafts file is inactive", func(t *testing.T) {
		graftsPath := t.TempDir() + "/grafts"
		if err := os.WriteFile(graftsPath, []byte("# comment\n\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git rev-parse --path-format=absolute --git-path info/grafts"] = [][]byte{[]byte(graftsPath + "\n")}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup == nil || cleanup.Skipped || cleanup.Base.Status != "planned" {
			t.Fatalf("comment-only grafts cleanup = %+v", cleanup)
		}
	})

	t.Run("hidden base worktree index flags", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira ls-files -v -z"] = [][]byte{[]byte("h hidden.go\x00")}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_hidden_index_flags" {
			t.Fatalf("hidden base index = %+v", cleanup.Base)
		}
	})

	t.Run("missing fetched base object fails", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects rev-parse --verify "+cleanupRemoteBase+"^{commit}"] = fmt.Errorf("exit status 128")
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "failed" || cleanup.Base.Reason != "fetch_failed" {
			t.Fatalf("missing fetched base = %+v", cleanup.Base)
		}
		for _, call := range runner.calls {
			if strings.Contains(call, "merge --ff-only") || strings.Contains(call, "update-ref --no-deref refs/heads/main") {
				t.Fatalf("missing fetched base mutated local base: %v", runner.calls)
			}
		}
	})

	t.Run("active bisect reserves ticket branch", func(t *testing.T) {
		stateDir := t.TempDir()
		bisectPath := stateDir + "/BISECT_START"
		if err := os.WriteFile(bisectPath, []byte(cleanupTicketBranch+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		paths := bisectPath + "\n" + stateDir + "/no-rebase-merge\n" + stateDir + "/no-rebase-apply\n" + stateDir + "/no-update-refs\n"
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs"] = repeatCleanupPayload([]byte(paths), 8)
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "branch_reserved" || cleanup.Worktree.Reason != "branch_reserved" {
			t.Fatalf("bisect reserved cleanup = %+v", cleanup)
		}
		if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref --no-deref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
			t.Fatalf("reserved branch cleanup mutated repository: %v", runner.calls)
		}
	})

	t.Run("active rebase reserves base branch", func(t *testing.T) {
		stateDir := t.TempDir()
		headNamePath := stateDir + "/head-name"
		if err := os.WriteFile(headNamePath, []byte("refs/heads/main\n"), 0600); err != nil {
			t.Fatal(err)
		}
		paths := stateDir + "/no-bisect\n" + headNamePath + "\n" + stateDir + "/no-rebase-apply\n" + stateDir + "/no-update-refs\n"
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira rev-parse --path-format=absolute --git-path BISECT_START --git-path rebase-merge/head-name --git-path rebase-apply/head-name --git-path rebase-merge/update-refs"] = repeatCleanupPayload([]byte(paths), 8)
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_reserved" {
			t.Fatalf("rebase reserved base = %+v", cleanup.Base)
		}
	})

	t.Run("symbolic base ref", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		delete(runner.errs, "git symbolic-ref --quiet refs/heads/main")
		runner.outputs["git symbolic-ref --quiet refs/heads/main"] = [][]byte{nil}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "symbolic_base_ref" {
			t.Fatalf("symbolic base = %+v", cleanup.Base)
		}
	})

	t.Run("dry run remote base fetch required", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects cat-file -e "+cleanupRemoteBase+"^{commit}"] = fmt.Errorf("exit status 128")
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "planned" || cleanup.Base.Reason != "remote_fetch_required" {
			t.Fatalf("provisional base = %+v", cleanup.Base)
		}
		for _, call := range runner.calls {
			if strings.Contains(call, " fetch ") || strings.Contains(call, "update-ref --no-deref refs/heads/main") || strings.Contains(call, "merge --ff-only") {
				t.Fatalf("dry run mutated base: %v", runner.calls)
			}
		}
	})

	t.Run("fatal ancestry check error is failure", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git --no-replace-objects merge-base --is-ancestor "+cleanupLocalBase+" "+cleanupRemoteBase] = fmt.Errorf("exit status 128")
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "failed" || cleanup.Base.Reason != "ancestry_check_failed" {
			t.Fatalf("fatal ancestry check = %+v", cleanup.Base)
		}
	})

	t.Run("ignored base file conflict", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git -C /workspace/gira status --porcelain -z --untracked-files=all --ignored=matching"] = [][]byte{[]byte("!! secret.txt\x00")}
		runner.outputs["git --no-replace-objects diff --name-only -z "+cleanupLocalBase+" "+cleanupRemoteBase] = [][]byte{[]byte("secret.txt\x00")}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_ignored_conflict" {
			t.Fatalf("ignored base conflict = %+v", cleanup.Base)
		}
	})

	t.Run("remote base changed during apply", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.outputs["git --no-replace-objects rev-parse --verify "+cleanupRemoteBase+"^{commit}"] = [][]byte{[]byte("dddddddddddddddddddddddddddddddddddddddd\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "remote_base_changed" {
			t.Fatalf("remote changed base = %+v", cleanup.Base)
		}
		for _, call := range runner.calls {
			if strings.Contains(call, "merge --ff-only") || strings.Contains(call, "update-ref --no-deref refs/heads/main") {
				t.Fatalf("changed remote base mutated local base: %v", runner.calls)
			}
		}
	})

}

func TestFinishLocalCleanupAppearsInReceiptAndApproval(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	cleanup, _ := runLocalCleanup(repo, cleanupRunner("/workspace/gira"), false, true, cleanupDevPRStatus(), true)
	result := WorkFinishResult{
		Repo: repo.FullName(), Issue: 1026, DryRun: true, CleanupLocal: true, LocalCleanup: cleanup,
	}
	receipt := buildWorkFinishReceipt(result)
	if !strings.Contains(receipt.RenderedBody, "- Local cleanup: worktree=applied target="+cleanupTicketBranch) || !strings.Contains(receipt.RenderedBody, "branch=applied target="+cleanupTicketBranch) || !strings.Contains(receipt.RenderedBody, "base=applied target=main") {
		t.Fatalf("receipt missing sanitized cleanup state:\n%s", receipt.RenderedBody)
	}
	if strings.Contains(receipt.RenderedBody, "/workspace/") || strings.Contains(receipt.RenderedBody, "Detail") {
		t.Fatalf("receipt must not disclose local paths or diagnostics:\n%s", receipt.RenderedBody)
	}
	if receipt.LocalCleanup == nil || receipt.LocalCleanup.Base.ToSHA != cleanupRemoteBase || receipt.LocalCleanup.Worktree.Path != "" || receipt.LocalCleanup.Worktree.Detail != "" || receipt.LocalCleanup.Base.Path != "" {
		t.Fatalf("receipt cleanup JSON should be sanitized: %+v", receipt.LocalCleanup)
	}
	if result.LocalCleanup.Worktree.Path != "/workspace/gira-wt1026" {
		t.Fatalf("local result should keep paths: %+v", result.LocalCleanup)
	}
	if command := workFinishApprovalCommand(result, "--apply"); command != "gira ticket finish 1026 --repo StatPan/gira --cleanup-local --apply" {
		t.Fatalf("approval command = %q", command)
	}
}

func TestFinishDryRunPlansLocalCleanupAndPreservesFlag(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyRequired)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	prList := finishHeadPRList(finishExpectedHeadSHA, "OPEN", false, "COMPLETED")
	runner := finishZeroChecksRunner(prList, nil, nil)
	cleanupHelper := cleanupRunnerWithTicket("/workspace/gira", "issue-219-finish")
	for key, values := range cleanupHelper.outputs {
		runner.outputs[key] = values
	}
	for key, value := range cleanupHelper.errs {
		runner.errs[key] = value
	}
	result, err := FinishWorkWithOptions(repo, 219, true, 0, WorkFinishOptions{CleanupLocal: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
	}
	if result.LocalCleanup == nil || result.LocalCleanup.Worktree.Status != "planned" || result.LocalCleanup.Branch.Status != "planned" || result.LocalCleanup.Base.Status != "planned" {
		t.Fatalf("dry-run local cleanup = %+v", result.LocalCleanup)
	}
	if !strings.Contains(result.Receipt.RenderedBody, "- Local cleanup: worktree=planned") || !strings.Contains(result.Receipt.RenderedBody, "branch=planned") || !strings.Contains(result.Receipt.RenderedBody, "base=planned") {
		t.Fatalf("finish receipt missing local cleanup plan:\n%s", result.Receipt.RenderedBody)
	}
	if !strings.Contains(result.NextStep, "--cleanup-local --apply") {
		t.Fatalf("next step should preserve cleanup flag: %q", result.NextStep)
	}
	if result.Approval == nil || !strings.Contains(result.Approval.ApplyCommand, "--cleanup-local --apply") {
		t.Fatalf("approval should preserve cleanup flag: %+v", result.Approval)
	}
}

func TestFinishApplyRunsLocalCleanupAfterVerifiedMergeAndRecordsReceipt(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyNone)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	prList := finishHeadPRList(finishExpectedHeadSHA, "OPEN", false, "COMPLETED")
	issue := []byte(`{"number":219,"title":"Finish","state":"closed","labels":[]}`)
	runner := &finishRunner{outputs: map[string][][]byte{
		finishPRListKey: {prList, prList, prList},
		"gh pr merge 220 --repo StatPan/gira --squash --delete-branch --match-head-commit " + finishExpectedHeadSHA: {nil},
		"gh api repos/StatPan/gira/pulls/220":  {finishMergedPR(finishExpectedHeadSHA)},
		"gh api repos/StatPan/gira/issues/219": {issue, issue, issue, issue, issue, issue},
	}, errs: map[string]error{}}
	cleanupHelper := cleanupRunnerWithTicket("/workspace/gira", "issue-219-finish")
	for key, values := range cleanupHelper.outputs {
		runner.outputs[key] = values
	}
	for key, value := range cleanupHelper.errs {
		runner.errs[key] = value
	}
	result, err := FinishWorkWithOptions(repo, 219, false, 0, WorkFinishOptions{ExpectedHeadSHA: finishExpectedHeadSHA, CleanupLocal: true}, runner)
	if err != nil {
		t.Fatalf("FinishWorkWithOptions error: %v; calls=%v", err, runner.calls)
	}
	if !result.Merged || result.LocalCleanup == nil {
		t.Fatalf("apply result missing merge or cleanup: %+v", result)
	}
	if result.LocalCleanup.Worktree.Status != "applied" || result.LocalCleanup.Branch.Status != "applied" || result.LocalCleanup.Base.Status != "applied" {
		t.Fatalf("local cleanup = %+v", result.LocalCleanup)
	}
	if !strings.Contains(result.Receipt.RenderedBody, "- Local cleanup: worktree=applied target=issue-219-finish") || !strings.Contains(result.Receipt.RenderedBody, "base=applied target=main") {
		t.Fatalf("receipt missing applied cleanup state:\n%s", result.Receipt.RenderedBody)
	}
	mergeIndex := -1
	cleanupMutationIndex := -1
	for index, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge 220 ") && mergeIndex == -1 {
			mergeIndex = index
		}
		if cleanupMutationIndex == -1 && (strings.HasPrefix(call, "git worktree remove ") || strings.HasPrefix(call, "git update-ref --no-deref -d ") || strings.HasPrefix(call, "git fetch --no-write-fetch-head ")) {
			cleanupMutationIndex = index
		}
	}
	if mergeIndex == -1 || cleanupMutationIndex == -1 || cleanupMutationIndex < mergeIndex {
		t.Fatalf("local cleanup must run after verified merge dispatch (merge=%d cleanup=%d): %v", mergeIndex, cleanupMutationIndex, runner.calls)
	}
}
