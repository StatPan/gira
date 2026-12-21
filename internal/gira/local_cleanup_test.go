package gira

import (
	"fmt"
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
	if currentWorktree == "/workspace/gira-wt1026" {
		return []byte("worktree /workspace/gira\nHEAD cccccccccccccccccccccccccccccccccccccccc\nbranch refs/heads/main\n\nworktree /workspace/gira-wt1026\nHEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nbranch refs/heads/" + cleanupTicketBranch + "\n\n")
	}
	return []byte("worktree /workspace/gira\nHEAD cccccccccccccccccccccccccccccccccccccccc\nbranch refs/heads/main\n\nworktree /workspace/gira-wt1026\nHEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nbranch refs/heads/" + cleanupTicketBranch + "\n\n")
}

func cleanupRunner(currentWorktree string) *finishRunner {
	outputs := map[string][][]byte{
		"git remote get-url origin":                                                            {[]byte("git@github.com:StatPan/gira.git\n")},
		"git rev-parse --show-toplevel":                                                        {[]byte(currentWorktree + "\n")},
		"git worktree list --porcelain":                                                        {cleanupWorktreeList(currentWorktree)},
		"git show-ref --verify --quiet refs/heads/" + cleanupTicketBranch:                      {nil},
		"git rev-parse refs/heads/" + cleanupTicketBranch:                                      {[]byte(cleanupPRHead + "\n")},
		"git merge-base --is-ancestor refs/heads/" + cleanupTicketBranch + " " + cleanupPRHead: {nil},
		"git -C /workspace/gira-wt1026 status --porcelain":                                     {[]byte("")},
		"git show-ref --verify --quiet refs/heads/main":                                        {nil},
		"git rev-parse refs/heads/main":                                                        {[]byte(cleanupLocalBase + "\n")},
		"git ls-remote --exit-code --heads origin refs/heads/main":                             {[]byte(cleanupRemoteBase + "\trefs/heads/main\n")},
		"git merge-base --is-ancestor " + cleanupLocalBase + " " + cleanupRemoteBase:           {nil, nil},
		"git -C /workspace/gira status --porcelain":                                            {[]byte("")},
		"git worktree remove /workspace/gira-wt1026":                                           {nil},
		"git update-ref -d refs/heads/" + cleanupTicketBranch + " " + cleanupPRHead:            {nil},
		"git fetch origin main":                                                                {nil},
		"git rev-parse --verify FETCH_HEAD^{commit}":                                           {[]byte(cleanupRemoteBase + "\n")},
		"git -C /workspace/gira merge --ff-only " + cleanupRemoteBase:                          {nil},
	}
	return &finishRunner{outputs: outputs, errs: map[string]error{}}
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
		if strings.Contains(call, "worktree remove") || strings.Contains(call, "update-ref") || strings.Contains(call, "fetch") || strings.Contains(call, "merge --ff-only") || strings.Contains(call, " checkout ") || strings.Contains(call, " pull ") {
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
		"git update-ref -d refs/heads/" + cleanupTicketBranch + " " + cleanupPRHead,
		"git fetch origin main",
		"git -C /workspace/gira merge --ff-only " + cleanupRemoteBase,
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
	if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
		t.Fatalf("must not remove current worktree or its branch: %v", runner.calls)
	}
	if !containsCall(runner.calls, "git -C /workspace/gira merge --ff-only "+cleanupRemoteBase) {
		t.Fatalf("base should fast-forward via primary worktree: %v", runner.calls)
	}
}

func TestLocalCleanupPrimaryCheckoutLayoutUpdatesUnownedBaseWithoutCheckout(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &finishRunner{outputs: map[string][][]byte{
		"git remote get-url origin":                                                            {[]byte("git@github.com:StatPan/gira.git\n")},
		"git rev-parse --show-toplevel":                                                        {[]byte("/workspace/gira\n")},
		"git worktree list --porcelain":                                                        {[]byte("worktree /workspace/gira\nHEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nbranch refs/heads/" + cleanupTicketBranch + "\n\n")},
		"git show-ref --verify --quiet refs/heads/" + cleanupTicketBranch:                      {nil},
		"git rev-parse refs/heads/" + cleanupTicketBranch:                                      {[]byte(cleanupPRHead + "\n")},
		"git merge-base --is-ancestor refs/heads/" + cleanupTicketBranch + " " + cleanupPRHead: {nil},
		"git show-ref --verify --quiet refs/heads/main":                                        {nil},
		"git rev-parse refs/heads/main":                                                        {[]byte(cleanupLocalBase + "\n")},
		"git ls-remote --exit-code --heads origin refs/heads/main":                             {[]byte(cleanupRemoteBase + "\trefs/heads/main\n")},
		"git merge-base --is-ancestor " + cleanupLocalBase + " " + cleanupRemoteBase:           {nil, nil},
		"git fetch origin main":                                                                {nil},
		"git rev-parse --verify FETCH_HEAD^{commit}":                                           {[]byte(cleanupRemoteBase + "\n")},
		"git update-ref refs/heads/main " + cleanupRemoteBase + " " + cleanupLocalBase:         {nil},
	}, errs: map[string]error{}}
	cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
	if cleanup == nil || cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "primary_worktree" || cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
		t.Fatalf("primary checkout cleanup = %+v", cleanup)
	}
	if cleanup.Base.Status != "applied" || cleanup.Base.Path != "" {
		t.Fatalf("unowned base should fast-forward without checkout: %+v", cleanup.Base)
	}
	if !containsCall(runner.calls, "git update-ref refs/heads/main "+cleanupRemoteBase+" "+cleanupLocalBase) {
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
		runner.outputs["git -C /workspace/gira-wt1026 status --porcelain"] = [][]byte{[]byte(" M dirty.go\n")}
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{[]byte(cleanupLocalBase + "\trefs/heads/main\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "dirty_worktree" {
			t.Fatalf("dirty worktree = %+v", cleanup.Worktree)
		}
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "worktree_not_removed" {
			t.Fatalf("branch = %+v", cleanup.Branch)
		}
		if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
			t.Fatalf("dirty worktree cleanup mutated repository: %v", runner.calls)
		}
	})

	t.Run("unmerged local commits", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git merge-base --is-ancestor refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead] = fmt.Errorf("exit status 1")
		runner.outputs["git ls-remote --exit-code --heads origin refs/heads/main"] = [][]byte{[]byte(cleanupLocalBase + "\trefs/heads/main\n")}
		cleanup, _ := runLocalCleanup(repo, runner, false, true, cleanupDevPRStatus(), true)
		if cleanup.Branch.Status != "refused" || cleanup.Branch.Reason != "unmerged_local_commits" {
			t.Fatalf("branch = %+v", cleanup.Branch)
		}
		if cleanup.Worktree.Status != "refused" || cleanup.Worktree.Reason != "unmerged_local_commits" {
			t.Fatalf("worktree = %+v", cleanup.Worktree)
		}
		if containsCall(runner.calls, "git worktree remove /workspace/gira-wt1026") || containsCall(runner.calls, "git update-ref -d refs/heads/"+cleanupTicketBranch+" "+cleanupPRHead) {
			t.Fatalf("unmerged branch cleanup mutated repository: %v", runner.calls)
		}
	})

	t.Run("non-fast-forward base", func(t *testing.T) {
		runner := cleanupRunner("/workspace/gira")
		runner.errs["git merge-base --is-ancestor "+cleanupLocalBase+" "+cleanupRemoteBase] = fmt.Errorf("exit status 1")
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
		runner.outputs["git -C /workspace/gira status --porcelain"] = [][]byte{[]byte("?? base.txt\n")}
		cleanup, _ := runLocalCleanup(repo, runner, true, true, cleanupDevPRStatus(), true)
		if cleanup.Base.Status != "refused" || cleanup.Base.Reason != "base_worktree_dirty" {
			t.Fatalf("base = %+v", cleanup.Base)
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
	if !strings.Contains(receipt.RenderedBody, "- Local cleanup: worktree=applied path=/workspace/gira-wt1026") || !strings.Contains(receipt.RenderedBody, "branch=applied") || !strings.Contains(receipt.RenderedBody, "base=applied") {
		t.Fatalf("receipt missing cleanup state:\n%s", receipt.RenderedBody)
	}
	if receipt.LocalCleanup == nil || receipt.LocalCleanup.Base.ToSHA != cleanupRemoteBase {
		t.Fatalf("receipt cleanup JSON = %+v", receipt.LocalCleanup)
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
	for key, values := range cleanupRunner("/workspace/gira").outputs {
		runner.outputs[key] = values
	}
	// The PR fixture's head branch differs from the cleanup fixture branch.
	runner.outputs["git worktree list --porcelain"] = [][]byte{[]byte("worktree /workspace/gira\nHEAD cccccccccccccccccccccccccccccccccccccccc\nbranch refs/heads/main\n\nworktree /workspace/gira-wt1026\nHEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nbranch refs/heads/issue-219-finish\n\n")}
	runner.outputs["git show-ref --verify --quiet refs/heads/issue-219-finish"] = [][]byte{nil}
	runner.outputs["git rev-parse refs/heads/issue-219-finish"] = [][]byte{[]byte(finishExpectedHeadSHA + "\n")}
	runner.outputs["git merge-base --is-ancestor refs/heads/issue-219-finish "+finishExpectedHeadSHA] = [][]byte{nil}
	runner.outputs["git update-ref -d refs/heads/issue-219-finish "+finishExpectedHeadSHA] = [][]byte{nil}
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
	for key, values := range cleanupRunner("/workspace/gira").outputs {
		runner.outputs[key] = values
	}
	runner.outputs["git worktree list --porcelain"] = [][]byte{[]byte("worktree /workspace/gira\nHEAD cccccccccccccccccccccccccccccccccccccccc\nbranch refs/heads/main\n\nworktree /workspace/gira-wt1026\nHEAD aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nbranch refs/heads/issue-219-finish\n\n")}
	runner.outputs["git show-ref --verify --quiet refs/heads/issue-219-finish"] = [][]byte{nil}
	runner.outputs["git rev-parse refs/heads/issue-219-finish"] = [][]byte{[]byte(finishExpectedHeadSHA + "\n")}
	runner.outputs["git merge-base --is-ancestor refs/heads/issue-219-finish "+finishExpectedHeadSHA] = [][]byte{nil}
	runner.outputs["git update-ref -d refs/heads/issue-219-finish "+finishExpectedHeadSHA] = [][]byte{nil}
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
	if !strings.Contains(result.Receipt.RenderedBody, "- Local cleanup: worktree=applied path=/workspace/gira-wt1026") || !strings.Contains(result.Receipt.RenderedBody, "base=applied") {
		t.Fatalf("receipt missing applied cleanup state:\n%s", result.Receipt.RenderedBody)
	}
	mergeIndex := -1
	cleanupMutationIndex := -1
	for index, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr merge 220 ") && mergeIndex == -1 {
			mergeIndex = index
		}
		if cleanupMutationIndex == -1 && (strings.HasPrefix(call, "git worktree remove ") || strings.HasPrefix(call, "git update-ref -d ") || call == "git fetch origin main") {
			cleanupMutationIndex = index
		}
	}
	if mergeIndex == -1 || cleanupMutationIndex == -1 || cleanupMutationIndex < mergeIndex {
		t.Fatalf("local cleanup must run after verified merge dispatch (merge=%d cleanup=%d): %v", mergeIndex, cleanupMutationIndex, runner.calls)
	}
}
