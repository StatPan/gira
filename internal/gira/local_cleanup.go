package gira

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type WorkFinishLocalCleanup struct {
	Attempted    bool                       `json:"attempted"`
	Skipped      bool                       `json:"skipped"`
	Reason       string                     `json:"reason,omitempty"`
	TicketBranch string                     `json:"ticket_branch,omitempty"`
	BaseBranch   string                     `json:"base_branch,omitempty"`
	PRHeadSHA    string                     `json:"pr_head_sha,omitempty"`
	Worktree     WorkFinishLocalCleanupStep `json:"worktree"`
	Branch       WorkFinishLocalCleanupStep `json:"branch"`
	Base         WorkFinishLocalCleanupStep `json:"base"`
}

type WorkFinishLocalCleanupStep struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Path    string `json:"path,omitempty"`
	Target  string `json:"target,omitempty"`
	Detail  string `json:"detail,omitempty"`
	FromSHA string `json:"from_sha,omitempty"`
	ToSHA   string `json:"to_sha,omitempty"`
}

type localWorktreeRecord struct {
	Path     string
	Branch   string
	Bare     bool
	Detached bool
	Locked   bool
}

func runLocalCleanup(repo RepoRef, runner CommandRunner, dryRun bool, merged bool, knownPRStatus *DevPRStatusResult, cleanupLocal bool) (*WorkFinishLocalCleanup, []WorkFinishAction) {
	if !cleanupLocal {
		return nil, nil
	}
	cleanup := &WorkFinishLocalCleanup{Attempted: true}
	actions := []WorkFinishAction{}
	skipAll := func(reason string) (*WorkFinishLocalCleanup, []WorkFinishAction) {
		cleanup.Attempted = false
		cleanup.Skipped = true
		cleanup.Reason = reason
		cleanup.Worktree = WorkFinishLocalCleanupStep{Status: "skipped", Reason: reason}
		cleanup.Branch = WorkFinishLocalCleanupStep{Status: "skipped", Reason: reason}
		cleanup.Base = WorkFinishLocalCleanupStep{Status: "skipped", Reason: reason}
		actions = append(actions,
			WorkFinishAction{Action: "local:cleanup_worktree", Status: "skipped", Detail: reason},
			WorkFinishAction{Action: "local:cleanup_branch", Status: "skipped", Detail: reason},
			WorkFinishAction{Action: "local:cleanup_base", Status: "skipped", Detail: reason},
		)
		return cleanup, actions
	}
	if !dryRun && !merged {
		return skipAll("merge_not_verified")
	}
	if knownPRStatus == nil {
		return skipAll("missing_pr_status")
	}
	ticketBranch := strings.TrimSpace(knownPRStatus.Binding.HeadRef)
	baseBranch := strings.TrimSpace(knownPRStatus.Binding.BaseRef)
	prHeadSHA := strings.TrimSpace(knownPRStatus.HeadSHA)
	cleanup.TicketBranch = ticketBranch
	cleanup.BaseBranch = baseBranch
	cleanup.PRHeadSHA = prHeadSHA
	if ticketBranch == "" || baseBranch == "" {
		return skipAll("missing_pr_branch")
	}
	if err := validateGitBranchPushName(ticketBranch); err != nil {
		return skipAll("invalid_ticket_branch")
	}
	if err := validateGitBranchPushName(baseBranch); err != nil {
		return skipAll("invalid_pr_base")
	}
	if ticketBranch == baseBranch {
		return skipAll("ticket_branch_is_base")
	}
	if !IsFullCommitSHA(prHeadSHA) {
		return skipAll("missing_pr_head")
	}
	remoteOut, err := runner.Run("git", "remote", "get-url", "origin")
	if err != nil {
		return skipAll("not_git_checkout")
	}
	currentRepo, err := ParseGitHubRemoteRepo(strings.TrimSpace(string(remoteOut)))
	if err != nil || !strings.EqualFold(currentRepo.FullName(), repo.FullName()) {
		return skipAll("checkout_repo_mismatch")
	}
	graftsOut, graftsErr := runner.Run("git", "rev-parse", "--path-format=absolute", "--git-path", "info/grafts")
	if graftsErr != nil {
		return skipAll("worktree_state_unavailable")
	}
	activeGrafts, graftsReadErr := localActiveLegacyGrafts(trimGitLineOutput(graftsOut))
	if graftsReadErr != nil {
		return skipAll("worktree_state_unavailable")
	}
	if activeGrafts {
		return skipAll("legacy_grafts_present")
	}
	toplevelOut, err := runner.Run("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return skipAll("current_worktree_unavailable")
	}
	currentWorktree := trimGitLineOutput(toplevelOut)
	worktreesOut, err := runner.Run("git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return skipAll("worktree_list_unavailable")
	}
	records := parseLocalWorktreePorcelain(string(worktreesOut))
	if len(records) == 0 {
		return skipAll("worktree_list_unavailable")
	}
	ticketOwners := localWorktreeOwners(records, ticketBranch)
	baseOwners := localWorktreeOwners(records, baseBranch)
	reservedBranches, reserveErr := localWorktreeReservedBranches(runner, records)
	if reserveErr != nil {
		return skipAll("worktree_state_unavailable")
	}

	// Branch preflight determines whether the local ticket branch is safe to
	// delete and whether a clean linked worktree can be removed with it.
	branchStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: ticketBranch}
	branchDeleteEligible := false
	branchTipSHA := ""
	worktreeBlockReason := ""
	if op, reserved := reservedBranches[ticketBranch]; reserved {
		branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "branch_reserved", Target: ticketBranch, Detail: "ticket branch is reserved by active " + op}
		worktreeBlockReason = "branch_reserved"
	} else if symbolic, symErr := localRefIsSymbolic(runner, "refs/heads/"+ticketBranch); symErr != nil {
		branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "symbolic_ref_check_failed", Target: ticketBranch, Detail: symErr.Error()}
		worktreeBlockReason = "branch_lookup_failed"
	} else if symbolic {
		branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "symbolic_ticket_ref", Target: ticketBranch}
		worktreeBlockReason = "symbolic_ticket_ref"
	} else if len(ticketOwners) > 1 {
		branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "multiple_worktrees", Target: ticketBranch}
		worktreeBlockReason = "multiple_worktrees"
	} else if _, err := runner.Run("git", "show-ref", "--verify", "--quiet", "refs/heads/"+ticketBranch); err != nil {
		if localGitExitStatus(err, 1) {
			branchStep.Reason = "local_branch_missing"
		} else {
			branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: err.Error()}
			worktreeBlockReason = "branch_lookup_failed"
		}
	} else if tipOut, tipErr := runner.Run("git", "rev-parse", "refs/heads/"+ticketBranch); tipErr != nil {
		branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: tipErr.Error()}
		worktreeBlockReason = "branch_lookup_failed"
	} else {
		branchTipSHA = strings.TrimSpace(string(tipOut))
		if !IsFullCommitSHA(branchTipSHA) {
			branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: "branch tip is not a full commit SHA"}
			worktreeBlockReason = "branch_lookup_failed"
		} else if _, err := runner.Run("git", "--no-replace-objects", "merge-base", "--is-ancestor", branchTipSHA, prHeadSHA); err != nil {
			if localGitExitStatus(err, 1) {
				branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "unmerged_local_commits", Target: ticketBranch, Detail: fmt.Sprintf("branch tip %s is not contained in merged PR head %s", branchTipSHA, prHeadSHA)}
				worktreeBlockReason = "unmerged_local_commits"
			} else {
				branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "ancestry_check_failed", Target: ticketBranch, Detail: err.Error()}
				worktreeBlockReason = "ancestry_check_failed"
			}
		} else {
			branchDeleteEligible = true
		}
	}

	// Worktree step.
	worktreeStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: ticketBranch}
	if len(ticketOwners) == 0 {
		worktreeStep.Reason = "no_linked_worktree"
	} else if len(ticketOwners) > 1 {
		worktreeStep.Status = "refused"
		worktreeStep.Reason = "multiple_worktrees"
	} else {
		ownerIndex := ticketOwners[0]
		owner := records[ownerIndex]
		worktreeStep.Path = owner.Path
		switch {
		case ownerIndex == 0:
			worktreeStep.Status = "refused"
			worktreeStep.Reason = "primary_worktree"
		case owner.Path == currentWorktree || localSameFilesystemPath(owner.Path, currentWorktree):
			worktreeStep.Status = "refused"
			worktreeStep.Reason = "current_worktree"
		case owner.Locked:
			worktreeStep.Status = "refused"
			worktreeStep.Reason = "locked_worktree"
		case worktreeBlockReason != "":
			worktreeStep.Status = "refused"
			worktreeStep.Reason = worktreeBlockReason
		default:
			statusOut, statusErr := runner.Run("git", "-C", owner.Path, "status", "--porcelain", "--untracked-files=all", "--ignored=matching")
			if statusErr != nil {
				worktreeStep.Status = "failed"
				worktreeStep.Reason = "worktree_status_unavailable"
				worktreeStep.Detail = statusErr.Error()
			} else if reason := localWorktreeCleanlinessReason(string(statusOut)); reason != "" {
				worktreeStep.Status = "refused"
				worktreeStep.Reason = reason
			} else if flagged, flagErr := localWorktreeHiddenIndexFlags(runner, owner.Path); flagErr != nil {
				worktreeStep.Status = "failed"
				worktreeStep.Reason = "worktree_index_unavailable"
				worktreeStep.Detail = flagErr.Error()
			} else if flagged {
				worktreeStep.Status = "refused"
				worktreeStep.Reason = "hidden_index_flags"
			} else if dryRun {
				worktreeStep.Status = "planned"
				worktreeStep.Detail = "remove clean linked worktree " + owner.Path
			} else if refreshed, refreshErr := runner.Run("git", "worktree", "list", "--porcelain", "-z"); refreshErr != nil {
				worktreeStep.Status = "failed"
				worktreeStep.Reason = "worktree_list_unavailable"
				worktreeStep.Detail = refreshErr.Error()
			} else {
				currentRecords := parseLocalWorktreePorcelain(string(refreshed))
				currentOwners := localWorktreeOwners(currentRecords, ticketBranch)
				if len(currentOwners) != 1 || currentRecords[currentOwners[0]].Path != owner.Path {
					worktreeStep.Status = "refused"
					worktreeStep.Reason = "worktree_changed"
				} else if nowReserved, nowErr := localWorktreeReservedBranches(runner, currentRecords); nowErr != nil {
					worktreeStep.Status = "failed"
					worktreeStep.Reason = "worktree_state_unavailable"
					worktreeStep.Detail = nowErr.Error()
				} else if op, reserved := nowReserved[ticketBranch]; reserved {
					worktreeStep.Status = "refused"
					worktreeStep.Reason = "branch_reserved"
					worktreeStep.Detail = "ticket branch is reserved by active " + op
				} else if _, err := runner.Run("git", "worktree", "remove", owner.Path); err != nil {
					worktreeStep.Status = "failed"
					worktreeStep.Reason = "worktree_remove_failed"
					worktreeStep.Detail = err.Error()
				} else {
					worktreeStep.Status = "applied"
					worktreeStep.Detail = "removed clean linked worktree " + owner.Path
				}
			}
		}
	}

	// Branch deletion can proceed only if the branch is not left checked out.
	if branchDeleteEligible {
		if len(ticketOwners) > 0 && worktreeStep.Status != "planned" && worktreeStep.Status != "applied" {
			branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "worktree_not_removed", Target: ticketBranch}
		} else if dryRun {
			branchStep.Status = "planned"
			branchStep.Detail = fmt.Sprintf("delete local branch %s at %s contained in merged PR head %s", ticketBranch, branchTipSHA, prHeadSHA)
		} else if refreshed, refreshErr := runner.Run("git", "worktree", "list", "--porcelain", "-z"); refreshErr != nil {
			branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "worktree_list_unavailable", Target: ticketBranch, Detail: refreshErr.Error()}
		} else {
			currentRecords := parseLocalWorktreePorcelain(string(refreshed))
			if len(localWorktreeOwners(currentRecords, ticketBranch)) > 0 {
				branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "branch_checked_out", Target: ticketBranch}
			} else if nowReserved, nowErr := localWorktreeReservedBranches(runner, currentRecords); nowErr != nil {
				branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "worktree_state_unavailable", Target: ticketBranch, Detail: nowErr.Error()}
			} else if op, reserved := nowReserved[ticketBranch]; reserved {
				branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "branch_reserved", Target: ticketBranch, Detail: "ticket branch is reserved by active " + op}
			} else if symbolic, symErr := localRefIsSymbolic(runner, "refs/heads/"+ticketBranch); symErr != nil {
				branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "symbolic_ref_check_failed", Target: ticketBranch, Detail: symErr.Error()}
			} else if symbolic {
				branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "symbolic_ticket_ref", Target: ticketBranch}
			} else if _, err := runner.Run("git", "update-ref", "--no-deref", "-d", "refs/heads/"+ticketBranch, branchTipSHA); err != nil {
				branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_delete_failed", Target: ticketBranch, Detail: err.Error()}
			} else {
				branchStep = WorkFinishLocalCleanupStep{Status: "applied", Target: ticketBranch, Detail: fmt.Sprintf("deleted local branch %s at %s", ticketBranch, branchTipSHA)}
				if _, cfgErr := runner.Run("git", "config", "--local", "--remove-section", "branch."+ticketBranch); cfgErr != nil && !strings.Contains(cfgErr.Error(), "no such section") {
					branchStep.Detail += "; branch config cleanup failed: " + cfgErr.Error()
				}
			}
		}
	}
	cleanup.Worktree = worktreeStep
	cleanup.Branch = branchStep

	// Base fast-forward step without requiring checkout.
	baseStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: baseBranch}
	baseEligible := false
	if symbolic, symErr := localRefIsSymbolic(runner, "refs/heads/"+baseBranch); symErr != nil {
		baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "symbolic_ref_check_failed", Target: baseBranch, Detail: symErr.Error()}
	} else if symbolic {
		baseStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "symbolic_base_ref", Target: baseBranch}
	} else if _, err := runner.Run("git", "show-ref", "--verify", "--quiet", "refs/heads/"+baseBranch); err != nil {
		if localGitExitStatus(err, 1) {
			baseStep.Reason = "local_base_missing"
		} else {
			baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: err.Error()}
		}
	} else if localBaseOut, localBaseErr := runner.Run("git", "rev-parse", "refs/heads/"+baseBranch); localBaseErr != nil {
		baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: localBaseErr.Error()}
	} else if localBaseSHA := strings.TrimSpace(string(localBaseOut)); !IsFullCommitSHA(localBaseSHA) {
		baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: "local base SHA is not a full commit SHA"}
	} else if len(baseOwners) > 1 {
		baseStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "multiple_base_worktrees", Target: baseBranch}
	} else if op, reserved := reservedBranches[baseBranch]; reserved {
		baseStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "base_reserved", Target: baseBranch, Detail: "base branch is reserved by active " + op}
	} else {
		remoteBaseOut, remoteBaseErr := runner.Run("git", "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/"+baseBranch)
		remoteBaseSHA := parseLSRemoteHeadSHA(string(remoteBaseOut), "refs/heads/"+baseBranch)
		switch {
		case remoteBaseErr != nil || !IsFullCommitSHA(remoteBaseSHA):
			baseStep.Reason = "remote_base_unavailable"
			if remoteBaseErr != nil {
				baseStep.Detail = remoteBaseErr.Error()
			}
		case localBaseSHA == remoteBaseSHA:
			baseStep.Reason = "already_synced"
		default:
			baseStep.FromSHA = localBaseSHA
			baseStep.ToSHA = remoteBaseSHA
			baseEligible = true
		}
		if baseEligible {
			var baseOwner *localWorktreeRecord
			if len(baseOwners) == 1 {
				owner := records[baseOwners[0]]
				baseOwner = &owner
				baseStep.Path = owner.Path
			}
			if dryRun {
				var baseIgnored []string
				if baseOwner != nil {
					statusOut, statusErr := runner.Run("git", "-C", baseOwner.Path, "status", "--porcelain", "-z", "--untracked-files=all", "--ignored=matching")
					if statusErr != nil {
						baseStep.Status = "failed"
						baseStep.Reason = "base_worktree_status_unavailable"
						baseStep.Detail = statusErr.Error()
					} else if dirty, ignored := parseWorktreePorcelainStatusZ(string(statusOut)); dirty {
						baseStep.Status = "refused"
						baseStep.Reason = "base_worktree_dirty"
					} else if flagged, flagErr := localWorktreeHiddenIndexFlags(runner, baseOwner.Path); flagErr != nil {
						baseStep.Status = "failed"
						baseStep.Reason = "base_worktree_index_unavailable"
						baseStep.Detail = flagErr.Error()
					} else if flagged {
						baseStep.Status = "refused"
						baseStep.Reason = "base_worktree_hidden_index_flags"
					} else {
						baseIgnored = ignored
					}
				}
				if baseStep.Status == "skipped" {
					if _, catErr := runner.Run("git", "--no-replace-objects", "cat-file", "-e", remoteBaseSHA+"^{commit}"); catErr != nil {
						baseStep.Status = "planned"
						baseStep.Reason = "remote_fetch_required"
						baseStep.Detail = fmt.Sprintf("remote base %s must be fetched before verifying fast-forward from %s", remoteBaseSHA, localBaseSHA)
					} else if _, err := runner.Run("git", "--no-replace-objects", "merge-base", "--is-ancestor", localBaseSHA, remoteBaseSHA); err != nil {
						if localGitExitStatus(err, 1) {
							baseStep.Status = "refused"
							baseStep.Reason = "non_fast_forward_base"
							baseStep.Detail = fmt.Sprintf("local base %s is not an ancestor of remote base %s", localBaseSHA, remoteBaseSHA)
						} else {
							baseStep.Status = "failed"
							baseStep.Reason = "ancestry_check_failed"
							baseStep.Detail = err.Error()
						}
					} else if baseOwner != nil && len(baseIgnored) > 0 {
						conflict, diffErr := localIgnoredConflict(runner, localBaseSHA, remoteBaseSHA, baseIgnored)
						if diffErr != nil {
							baseStep.Status = "failed"
							baseStep.Reason = "base_worktree_diff_unavailable"
							baseStep.Detail = diffErr.Error()
						} else if conflict {
							baseStep.Status = "refused"
							baseStep.Reason = "base_worktree_ignored_conflict"
						} else {
							baseStep.Status = "planned"
							baseStep.Detail = fmt.Sprintf("fast-forward base %s in checked-out worktree without checkout from %s to %s", baseBranch, localBaseSHA, remoteBaseSHA)
						}
					} else if baseOwner != nil {
						baseStep.Status = "planned"
						baseStep.Detail = fmt.Sprintf("fast-forward base %s in checked-out worktree without checkout from %s to %s", baseBranch, localBaseSHA, remoteBaseSHA)
					} else {
						baseStep.Status = "planned"
						baseStep.Detail = fmt.Sprintf("fast-forward base %s without checkout from %s to %s", baseBranch, localBaseSHA, remoteBaseSHA)
					}
				}
			} else {
				baseStep = applyLocalBaseFastForward(runner, baseBranch, localBaseSHA, remoteBaseSHA, baseOwner, &baseStep)
			}
		}
	}
	cleanup.Base = baseStep

	for _, entry := range []struct {
		action string
		step   WorkFinishLocalCleanupStep
	}{
		{"local:cleanup_worktree", cleanup.Worktree},
		{"local:cleanup_branch", cleanup.Branch},
		{"local:cleanup_base", cleanup.Base},
	} {
		detail := entry.step.Reason
		if entry.step.Detail != "" {
			detail = entry.step.Detail
		}
		actions = append(actions, WorkFinishAction{Action: entry.action, Status: entry.step.Status, Detail: detail})
	}
	return cleanup, actions
}

func applyLocalBaseFastForward(runner CommandRunner, baseBranch string, localBaseSHA string, remoteBaseSHA string, baseOwner *localWorktreeRecord, step *WorkFinishLocalCleanupStep) WorkFinishLocalCleanupStep {
	if _, err := runner.Run("git", "fetch", "--no-write-fetch-head", "--no-tags", "--refmap=", "origin", "refs/heads/"+baseBranch); err != nil {
		step.Status = "failed"
		step.Reason = "fetch_failed"
		step.Detail = err.Error()
		return *step
	}
	remoteCheckOut, remoteCheckErr := runner.Run("git", "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/"+baseBranch)
	remoteCheckSHA := parseLSRemoteHeadSHA(string(remoteCheckOut), "refs/heads/"+baseBranch)
	if remoteCheckErr != nil || !IsFullCommitSHA(remoteCheckSHA) {
		step.Status = "failed"
		step.Reason = "fetch_failed"
		if remoteCheckErr != nil {
			step.Detail = "remote base head unavailable after fetch: " + remoteCheckErr.Error()
		} else {
			step.Detail = "remote base head is not a full commit SHA after fetch"
		}
		return *step
	}
	if remoteCheckSHA != remoteBaseSHA {
		step.Status = "refused"
		step.Reason = "remote_base_changed"
		step.Detail = fmt.Sprintf("remote base is %s after fetch, expected planned %s", remoteCheckSHA, remoteBaseSHA)
		return *step
	}
	fetchedOut, err := runner.Run("git", "--no-replace-objects", "rev-parse", "--verify", remoteBaseSHA+"^{commit}")
	if err != nil {
		step.Status = "failed"
		step.Reason = "fetch_failed"
		step.Detail = err.Error()
		return *step
	}
	fetchedSHA := strings.TrimSpace(string(fetchedOut))
	if !IsFullCommitSHA(fetchedSHA) {
		step.Status = "failed"
		step.Reason = "fetch_failed"
		step.Detail = "fetched base SHA is not a full commit SHA"
		return *step
	}
	if fetchedSHA != remoteBaseSHA {
		step.Status = "refused"
		step.Reason = "remote_base_changed"
		step.Detail = fmt.Sprintf("fetched base %s does not match planned remote base %s", fetchedSHA, remoteBaseSHA)
		return *step
	}
	if _, err := runner.Run("git", "--no-replace-objects", "merge-base", "--is-ancestor", localBaseSHA, fetchedSHA); err != nil {
		if localGitExitStatus(err, 1) {
			step.Status = "refused"
			step.Reason = "non_fast_forward_base"
			step.Detail = fmt.Sprintf("local base %s is not an ancestor of fetched base %s", localBaseSHA, fetchedSHA)
		} else {
			step.Status = "failed"
			step.Reason = "ancestry_check_failed"
			step.Detail = err.Error()
		}
		return *step
	}
	if symbolic, symErr := localRefIsSymbolic(runner, "refs/heads/"+baseBranch); symErr != nil {
		step.Status = "failed"
		step.Reason = "symbolic_ref_check_failed"
		step.Detail = symErr.Error()
		return *step
	} else if symbolic {
		step.Status = "refused"
		step.Reason = "symbolic_base_ref"
		return *step
	}
	refreshed, err := runner.Run("git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		step.Status = "failed"
		step.Reason = "worktree_list_unavailable"
		step.Detail = err.Error()
		return *step
	}
	refreshedRecords := parseLocalWorktreePorcelain(string(refreshed))
	nowOwners := localWorktreeOwners(refreshedRecords, baseBranch)
	if baseOwner != nil {
		if len(nowOwners) != 1 {
			step.Status = "refused"
			step.Reason = "base_worktree_changed"
			return *step
		}
		if refreshedRecords[nowOwners[0]].Path != baseOwner.Path {
			step.Status = "refused"
			step.Reason = "base_worktree_changed"
			return *step
		}
		headOut, headErr := runner.Run("git", "-C", baseOwner.Path, "symbolic-ref", "--quiet", "HEAD")
		if headErr != nil {
			step.Status = "failed"
			step.Reason = "base_worktree_head_unavailable"
			step.Detail = headErr.Error()
			return *step
		}
		if trimGitLineOutput(headOut) != "refs/heads/"+baseBranch {
			step.Status = "refused"
			step.Reason = "base_worktree_changed"
			return *step
		}
		statusOut, statusErr := runner.Run("git", "-C", baseOwner.Path, "status", "--porcelain", "-z", "--untracked-files=all", "--ignored=matching")
		if statusErr != nil {
			step.Status = "failed"
			step.Reason = "base_worktree_status_unavailable"
			step.Detail = statusErr.Error()
			return *step
		}
		dirty, ignored := parseWorktreePorcelainStatusZ(string(statusOut))
		if dirty {
			step.Status = "refused"
			step.Reason = "base_worktree_dirty"
			return *step
		}
		flagged, flagErr := localWorktreeHiddenIndexFlags(runner, baseOwner.Path)
		if flagErr != nil {
			step.Status = "failed"
			step.Reason = "base_worktree_index_unavailable"
			step.Detail = flagErr.Error()
			return *step
		}
		if flagged {
			step.Status = "refused"
			step.Reason = "base_worktree_hidden_index_flags"
			return *step
		}
		if len(ignored) > 0 {
			conflict, diffErr := localIgnoredConflict(runner, localBaseSHA, fetchedSHA, ignored)
			if diffErr != nil {
				step.Status = "failed"
				step.Reason = "base_worktree_diff_unavailable"
				step.Detail = diffErr.Error()
				return *step
			}
			if conflict {
				step.Status = "refused"
				step.Reason = "base_worktree_ignored_conflict"
				return *step
			}
		}
	} else if len(nowOwners) != 0 {
		step.Status = "refused"
		step.Reason = "base_worktree_changed"
		return *step
	}
	nowReserved, reserveErr := localWorktreeReservedBranches(runner, refreshedRecords)
	if reserveErr != nil {
		step.Status = "failed"
		step.Reason = "worktree_state_unavailable"
		step.Detail = reserveErr.Error()
		return *step
	}
	if op, reserved := nowReserved[baseBranch]; reserved {
		step.Status = "refused"
		step.Reason = "base_reserved"
		step.Detail = "base branch is reserved by active " + op
		return *step
	}
	curOut, curErr := runner.Run("git", "rev-parse", "refs/heads/"+baseBranch)
	if curErr != nil {
		step.Status = "failed"
		step.Reason = "base_lookup_failed"
		step.Detail = curErr.Error()
		return *step
	}
	if strings.TrimSpace(string(curOut)) != localBaseSHA {
		step.Status = "refused"
		step.Reason = "base_changed_during_cleanup"
		return *step
	}
	if baseOwner != nil {
		if _, err := runner.Run("git", "--no-replace-objects", "-C", baseOwner.Path, "merge", "--ff-only", fetchedSHA); err != nil {
			step.Status = "failed"
			step.Reason = "fast_forward_failed"
			step.Detail = err.Error()
			return *step
		}
	} else if _, err := runner.Run("git", "update-ref", "--no-deref", "refs/heads/"+baseBranch, fetchedSHA, localBaseSHA); err != nil {
		step.Status = "failed"
		step.Reason = "base_update_failed"
		step.Detail = err.Error()
		return *step
	}
	verifyOut, verifyErr := runner.Run("git", "rev-parse", "refs/heads/"+baseBranch)
	if verifyErr != nil {
		step.Status = "failed"
		step.Reason = "base_verification_failed"
		step.Detail = verifyErr.Error()
		return *step
	}
	if strings.TrimSpace(string(verifyOut)) != fetchedSHA {
		step.Status = "failed"
		step.Reason = "base_verification_failed"
		step.Detail = fmt.Sprintf("base ref is %s after cleanup, expected %s", strings.TrimSpace(string(verifyOut)), fetchedSHA)
		return *step
	}
	step.Status = "applied"
	step.ToSHA = fetchedSHA
	if baseOwner != nil {
		step.Detail = fmt.Sprintf("fast-forwarded base %s in checked-out worktree without checkout to %s", baseBranch, fetchedSHA)
	} else {
		step.Detail = fmt.Sprintf("fast-forwarded base %s without checkout to %s", baseBranch, fetchedSHA)
	}
	return *step
}

func parseLocalWorktreePorcelain(output string) []localWorktreeRecord {
	records := []localWorktreeRecord{}
	var current localWorktreeRecord
	flush := func() {
		if current.Path != "" {
			records = append(records, current)
		}
		current = localWorktreeRecord{}
	}
	for _, field := range strings.Split(output, "\x00") {
		if field == "" {
			flush()
			continue
		}
		if value, ok := strings.CutPrefix(field, "worktree "); ok {
			if current.Path != "" {
				flush()
			}
			current.Path = value
			continue
		}
		if value, ok := strings.CutPrefix(field, "branch refs/heads/"); ok {
			current.Branch = value
			continue
		}
		switch {
		case field == "bare":
			current.Bare = true
		case field == "detached":
			current.Detached = true
		case field == "locked" || strings.HasPrefix(field, "locked "):
			current.Locked = true
		}
	}
	flush()
	return records
}

func localWorktreeOwners(records []localWorktreeRecord, branch string) []int {
	owners := []int{}
	for index := range records {
		if records[index].Branch == branch {
			owners = append(owners, index)
		}
	}
	return owners
}

func localWorktreeCleanlinessReason(output string) string {
	hasDirty := false
	hasIgnored := false
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "!!") {
			hasIgnored = true
		} else {
			hasDirty = true
		}
	}
	if hasDirty {
		return "dirty_worktree"
	}
	if hasIgnored {
		return "ignored_files_present"
	}
	return ""
}

func parseLSRemoteHeadSHA(output string, ref string) string {
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(rawLine))
		if len(fields) >= 2 && fields[1] == ref && IsFullCommitSHA(fields[0]) {
			return fields[0]
		}
	}
	return ""
}

func localWorktreeHiddenIndexFlags(runner CommandRunner, path string) (bool, error) {
	out, err := runner.Run("git", "-C", path, "ls-files", "-v", "-z")
	if err != nil {
		return false, err
	}
	for _, record := range strings.Split(string(out), "\x00") {
		if record == "" {
			continue
		}
		if len(record) < 2 || record[0] != 'H' {
			return true, nil
		}
	}
	return false, nil
}

func localActiveLegacyGrafts(path string) (bool, error) {
	if path == "" {
		return false, fmt.Errorf("empty legacy grafts path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return true, nil
	}
	return false, nil
}

func parseRebaseUpdateRefs(content string) ([]string, error) {
	branches := []string{}
	for index, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		if branch, ok := strings.CutPrefix(line, "refs/heads/"); ok {
			if branch == "" {
				return nil, fmt.Errorf("empty branch name in rebase update-refs line %d", index+1)
			}
			branches = append(branches, branch)
			continue
		}
		if strings.HasPrefix(line, "refs/") {
			return nil, fmt.Errorf("unsupported ref in rebase update-refs line %d", index+1)
		}
		if IsFullCommitSHA(line) {
			continue
		}
		return nil, fmt.Errorf("malformed rebase update-refs line %d", index+1)
	}
	return branches, nil
}

func localWorktreeReservedBranches(runner CommandRunner, records []localWorktreeRecord) (map[string]string, error) {
	reserved := map[string]string{}
	for _, record := range records {
		if record.Bare || record.Path == "" {
			continue
		}
		out, err := runner.Run("git", "-C", record.Path, "rev-parse", "--path-format=absolute", "--git-path", "BISECT_START", "--git-path", "rebase-merge/head-name", "--git-path", "rebase-apply/head-name", "--git-path", "rebase-merge/update-refs")
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
		if len(lines) != 4 {
			return nil, fmt.Errorf("unexpected git-path output for worktree state (%d lines)", len(lines))
		}
		states := []struct {
			operation  string
			path       string
			updateRefs bool
		}{
			{"bisect", strings.TrimSuffix(lines[0], "\r"), false},
			{"rebase", strings.TrimSuffix(lines[1], "\r"), false},
			{"rebase", strings.TrimSuffix(lines[2], "\r"), false},
			{"rebase", strings.TrimSuffix(lines[3], "\r"), true},
		}
		for _, state := range states {
			data, readErr := os.ReadFile(state.path)
			if readErr != nil {
				if errors.Is(readErr, os.ErrNotExist) {
					continue
				}
				return nil, readErr
			}
			if state.updateRefs {
				branches, parseErr := parseRebaseUpdateRefs(string(data))
				if parseErr != nil {
					return nil, parseErr
				}
				for _, branch := range branches {
					if _, exists := reserved[branch]; !exists {
						reserved[branch] = state.operation
					}
				}
				continue
			}
			branch := strings.TrimSpace(string(data))
			branch = strings.TrimPrefix(branch, "refs/heads/")
			if branch == "" || IsFullCommitSHA(branch) {
				continue
			}
			if _, exists := reserved[branch]; !exists {
				reserved[branch] = state.operation
			}
		}
	}
	return reserved, nil
}

func localSameFilesystemPath(left string, right string) bool {
	if left == "" || right == "" {
		return false
	}
	leftInfo, leftErr := os.Stat(left)
	if leftErr != nil {
		return false
	}
	rightInfo, rightErr := os.Stat(right)
	if rightErr != nil {
		return false
	}
	return os.SameFile(leftInfo, rightInfo)
}

func parseWorktreePorcelainStatusZ(output string) (bool, []string) {
	dirty := false
	ignored := []string{}
	records := strings.Split(output, "\x00")
	for index := 0; index < len(records); index++ {
		record := records[index]
		if record == "" {
			continue
		}
		if len(record) < 4 || record[2] != ' ' {
			dirty = true
			continue
		}
		code := record[:2]
		path := record[3:]
		if code == "!!" {
			ignored = append(ignored, path)
			continue
		}
		dirty = true
		if strings.ContainsAny(code, "RC") {
			index++
		}
	}
	return dirty, ignored
}

func localIgnoredConflict(runner CommandRunner, oldSHA string, newSHA string, ignored []string) (bool, error) {
	diffOut, err := runner.Run("git", "--no-replace-objects", "diff", "--name-only", "-z", oldSHA, newSHA)
	if err != nil {
		return false, err
	}
	changed := []string{}
	for _, path := range strings.Split(string(diffOut), "\x00") {
		if path != "" {
			changed = append(changed, path)
		}
	}
	for _, rawIgnored := range ignored {
		ignoredPath := strings.TrimSuffix(rawIgnored, "/")
		if ignoredPath == "" {
			continue
		}
		for _, changedPath := range changed {
			if changedPath == ignoredPath || strings.HasPrefix(changedPath, ignoredPath+"/") || strings.HasPrefix(ignoredPath, changedPath+"/") {
				return true, nil
			}
		}
	}
	return false, nil
}

func trimGitLineOutput(output []byte) string {
	value := string(output)
	if strings.HasSuffix(value, "\r\n") {
		return value[:len(value)-2]
	}
	if strings.HasSuffix(value, "\n") {
		return value[:len(value)-1]
	}
	return value
}

func localGitExitStatus(err error, status int) bool {
	if err == nil {
		return false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode() == status
	}
	return strings.TrimSpace(err.Error()) == fmt.Sprintf("exit status %d", status)
}

func localRefIsSymbolic(runner CommandRunner, ref string) (bool, error) {
	if _, err := runner.Run("git", "symbolic-ref", "--quiet", ref); err != nil {
		if localGitExitStatus(err, 1) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func sanitizedLocalCleanupReceipt(cleanup *WorkFinishLocalCleanup) *WorkFinishLocalCleanup {
	if cleanup == nil {
		return nil
	}
	copyValue := *cleanup
	for _, step := range []*WorkFinishLocalCleanupStep{&copyValue.Worktree, &copyValue.Branch, &copyValue.Base} {
		step.Path = ""
		step.Detail = ""
	}
	return &copyValue
}

func renderLocalCleanupReceipt(cleanup *WorkFinishLocalCleanup) string {
	if cleanup == nil {
		return ""
	}
	if cleanup.Skipped {
		return "- Local cleanup: skipped reason=" + valueOrUnknown(cleanup.Reason) + "\n"
	}
	step := func(label string, value WorkFinishLocalCleanupStep) string {
		text := label + "=" + valueOrUnknown(value.Status)
		if value.Reason != "" {
			text += " reason=" + value.Reason
		}
		if value.Target != "" {
			text += " target=" + value.Target
		}
		if value.FromSHA != "" || value.ToSHA != "" {
			text += " from=" + valueOrUnknown(value.FromSHA) + " to=" + valueOrUnknown(value.ToSHA)
		}
		return text
	}
	return "- Local cleanup: " + strings.Join([]string{
		step("worktree", cleanup.Worktree),
		step("branch", cleanup.Branch),
		step("base", cleanup.Base),
	}, "; ") + "\n"
}
