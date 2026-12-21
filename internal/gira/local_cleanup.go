package gira

import (
	"fmt"
	"path/filepath"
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
	finish := func() (*WorkFinishLocalCleanup, []WorkFinishAction) {
		return cleanup, actions
	}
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
		return finish()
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
	toplevelOut, err := runner.Run("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return skipAll("current_worktree_unavailable")
	}
	currentWorktree := filepath.Clean(strings.TrimSpace(string(toplevelOut)))
	worktreesOut, err := runner.Run("git", "worktree", "list", "--porcelain")
	if err != nil {
		return skipAll("worktree_list_unavailable")
	}
	records := parseLocalWorktreePorcelain(string(worktreesOut))
	if len(records) == 0 {
		return skipAll("worktree_list_unavailable")
	}
	var ticketWorktree *localWorktreeRecord
	ticketWorktreeIndex := -1
	var baseWorktree *localWorktreeRecord
	for index := range records {
		if records[index].Branch == ticketBranch {
			ticketWorktree = &records[index]
			ticketWorktreeIndex = index
		}
		if records[index].Branch == baseBranch {
			baseWorktree = &records[index]
		}
	}

	// Branch preflight determines whether the local ticket branch is safe to
	// delete and whether a clean linked worktree can be removed with it.
	branchStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: ticketBranch}
	branchTipSHA := ""
	worktreeBlockReason := ""
	if _, err := runner.Run("git", "show-ref", "--verify", "--quiet", "refs/heads/"+ticketBranch); err != nil {
		if localGitExitStatus(err, 1) {
			branchStep.Reason = "local_branch_missing"
		} else {
			branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: err.Error()}
			worktreeBlockReason = "branch_lookup_failed"
		}
	} else {
		tipOut, tipErr := runner.Run("git", "rev-parse", "refs/heads/"+ticketBranch)
		if tipErr != nil {
			branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: tipErr.Error()}
			worktreeBlockReason = "branch_lookup_failed"
		} else {
			branchTipSHA = strings.TrimSpace(string(tipOut))
			if !IsFullCommitSHA(branchTipSHA) {
				branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "branch_lookup_failed", Target: ticketBranch, Detail: "branch tip is not a full commit SHA"}
				worktreeBlockReason = "branch_lookup_failed"
			} else if _, err := runner.Run("git", "merge-base", "--is-ancestor", "refs/heads/"+ticketBranch, prHeadSHA); err != nil {
				if localGitExitStatus(err, 1) {
					branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "unmerged_local_commits", Target: ticketBranch, Detail: fmt.Sprintf("branch tip %s is not contained in merged PR head %s", branchTipSHA, prHeadSHA)}
					worktreeBlockReason = "unmerged_local_commits"
				} else {
					branchStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "ancestry_check_failed", Target: ticketBranch, Detail: err.Error()}
					worktreeBlockReason = "ancestry_check_failed"
				}
			} else {
				branchStep.Reason = "branch_contained_in_pr_head"
			}
		}
	}

	// Worktree step.
	worktreeStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: ticketBranch}
	if ticketWorktree == nil {
		worktreeStep.Reason = "no_linked_worktree"
	} else {
		worktreePath := filepath.Clean(ticketWorktree.Path)
		worktreeStep.Path = worktreePath
		switch {
		case ticketWorktreeIndex == 0:
			worktreeStep.Status = "refused"
			worktreeStep.Reason = "primary_worktree"
		case worktreePath == currentWorktree:
			worktreeStep.Status = "refused"
			worktreeStep.Reason = "current_worktree"
		case worktreeBlockReason != "":
			worktreeStep.Status = "refused"
			worktreeStep.Reason = worktreeBlockReason
		default:
			statusOut, statusErr := runner.Run("git", "-C", worktreePath, "status", "--porcelain")
			if statusErr != nil {
				worktreeStep.Status = "failed"
				worktreeStep.Reason = "worktree_status_unavailable"
				worktreeStep.Detail = statusErr.Error()
			} else if strings.TrimSpace(string(statusOut)) != "" {
				worktreeStep.Status = "refused"
				worktreeStep.Reason = "dirty_worktree"
			} else if dryRun {
				worktreeStep.Status = "planned"
				worktreeStep.Detail = "remove clean linked worktree " + worktreePath
			} else {
				if _, err := runner.Run("git", "worktree", "remove", worktreePath); err != nil {
					worktreeStep.Status = "failed"
					worktreeStep.Reason = "worktree_remove_failed"
					worktreeStep.Detail = err.Error()
				} else {
					worktreeStep.Status = "applied"
					worktreeStep.Detail = "removed clean linked worktree " + worktreePath
				}
			}
		}
	}

	// Branch deletion can proceed only if the branch is not left checked out.
	if branchStep.Status == "" || (branchStep.Status == "skipped" && branchStep.Reason == "branch_contained_in_pr_head") {
		if ticketWorktree != nil && worktreeStep.Status != "planned" && worktreeStep.Status != "applied" {
			branchStep = WorkFinishLocalCleanupStep{Status: "refused", Reason: "worktree_not_removed", Target: ticketBranch}
		} else if dryRun {
			branchStep.Status = "planned"
			branchStep.Detail = fmt.Sprintf("delete local branch %s at %s contained in merged PR head %s", ticketBranch, branchTipSHA, prHeadSHA)
		} else {
			if _, err := runner.Run("git", "update-ref", "-d", "refs/heads/"+ticketBranch, branchTipSHA); err != nil {
				branchStep.Status = "failed"
				branchStep.Reason = "branch_delete_failed"
				branchStep.Detail = err.Error()
			} else {
				branchStep.Status = "applied"
				branchStep.Detail = fmt.Sprintf("deleted local branch %s at %s", ticketBranch, branchTipSHA)
			}
		}
	}
	if branchStep.Status == "skipped" && branchStep.Reason == "branch_contained_in_pr_head" {
		branchStep.Detail = "branch contained in merged PR head but no deletion was planned"
	}
	cleanup.Worktree = worktreeStep
	cleanup.Branch = branchStep

	// Base fast-forward step without requiring checkout.
	baseStep := WorkFinishLocalCleanupStep{Status: "skipped", Target: baseBranch}
	if _, err := runner.Run("git", "show-ref", "--verify", "--quiet", "refs/heads/"+baseBranch); err != nil {
		if localGitExitStatus(err, 1) {
			baseStep.Reason = "local_base_missing"
		} else {
			baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: err.Error()}
		}
	} else {
		localBaseOut, localBaseErr := runner.Run("git", "rev-parse", "refs/heads/"+baseBranch)
		localBaseSHA := strings.TrimSpace(string(localBaseOut))
		remoteBaseOut, remoteBaseErr := runner.Run("git", "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/"+baseBranch)
		remoteBaseSHA := parseLSRemoteHeadSHA(string(remoteBaseOut), "refs/heads/"+baseBranch)
		switch {
		case localBaseErr != nil:
			baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: localBaseErr.Error()}
		case !IsFullCommitSHA(localBaseSHA):
			baseStep = WorkFinishLocalCleanupStep{Status: "failed", Reason: "base_lookup_failed", Target: baseBranch, Detail: "local base SHA is not a full commit SHA"}
		case remoteBaseErr != nil || !IsFullCommitSHA(remoteBaseSHA):
			baseStep.Reason = "remote_base_unavailable"
			if remoteBaseErr != nil {
				baseStep.Detail = remoteBaseErr.Error()
			}
		case localBaseSHA == remoteBaseSHA:
			baseStep.Reason = "already_synced"
		case true:
			baseStep.FromSHA = localBaseSHA
			baseStep.ToSHA = remoteBaseSHA
			if _, err := runner.Run("git", "merge-base", "--is-ancestor", localBaseSHA, remoteBaseSHA); err != nil {
				if localGitExitStatus(err, 1) {
					baseStep.Status = "refused"
					baseStep.Reason = "non_fast_forward_base"
					baseStep.Detail = fmt.Sprintf("local base %s is not an ancestor of remote base %s", localBaseSHA, remoteBaseSHA)
				} else {
					baseStep.Status = "failed"
					baseStep.Reason = "ancestry_check_failed"
					baseStep.Detail = err.Error()
				}
			} else {
				blockReason := ""
				if baseWorktree != nil {
					baseStep.Path = filepath.Clean(baseWorktree.Path)
					statusOut, statusErr := runner.Run("git", "-C", baseStep.Path, "status", "--porcelain")
					if statusErr != nil {
						baseStep.Status = "failed"
						baseStep.Reason = "base_worktree_status_unavailable"
						baseStep.Detail = statusErr.Error()
						blockReason = baseStep.Reason
					} else if strings.TrimSpace(string(statusOut)) != "" {
						baseStep.Status = "refused"
						baseStep.Reason = "base_worktree_dirty"
					}
				}
				if baseStep.Status == "skipped" && blockReason == "" {
					if dryRun {
						baseStep.Status = "planned"
						if baseWorktree != nil {
							baseStep.Detail = fmt.Sprintf("fast-forward base %s in %s without checkout from %s to %s", baseBranch, baseStep.Path, localBaseSHA, remoteBaseSHA)
						} else {
							baseStep.Detail = fmt.Sprintf("fast-forward base %s without checkout from %s to %s", baseBranch, localBaseSHA, remoteBaseSHA)
						}
					} else {
						applyBaseStep := &baseStep
						if _, fetchErr := runner.Run("git", "fetch", "origin", baseBranch); fetchErr != nil {
							applyBaseStep.Status = "failed"
							applyBaseStep.Reason = "fetch_failed"
							applyBaseStep.Detail = fetchErr.Error()
						} else if fetchedOut, revErr := runner.Run("git", "rev-parse", "--verify", "FETCH_HEAD^{commit}"); revErr != nil {
							applyBaseStep.Status = "failed"
							applyBaseStep.Reason = "fetch_failed"
							applyBaseStep.Detail = revErr.Error()
						} else if fetchedSHA := strings.TrimSpace(string(fetchedOut)); !IsFullCommitSHA(fetchedSHA) {
							applyBaseStep.Status = "failed"
							applyBaseStep.Reason = "fetch_failed"
							applyBaseStep.Detail = "fetched base SHA is not a full commit SHA"
						} else if fetchedSHA == localBaseSHA {
							applyBaseStep.Status = "skipped"
							applyBaseStep.Reason = "already_synced"
						} else if _, err := runner.Run("git", "merge-base", "--is-ancestor", localBaseSHA, fetchedSHA); err != nil {
							if localGitExitStatus(err, 1) {
								applyBaseStep.Status = "refused"
								applyBaseStep.Reason = "non_fast_forward_base"
								applyBaseStep.Detail = fmt.Sprintf("local base %s is not an ancestor of fetched base %s", localBaseSHA, fetchedSHA)
							} else {
								applyBaseStep.Status = "failed"
								applyBaseStep.Reason = "ancestry_check_failed"
								applyBaseStep.Detail = err.Error()
							}
						} else if baseWorktree != nil {
							if _, err := runner.Run("git", "-C", baseStep.Path, "merge", "--ff-only", fetchedSHA); err != nil {
								applyBaseStep.Status = "failed"
								applyBaseStep.Reason = "fast_forward_failed"
								applyBaseStep.Detail = err.Error()
							} else {
								applyBaseStep.Status = "applied"
								applyBaseStep.ToSHA = fetchedSHA
								applyBaseStep.Detail = fmt.Sprintf("fast-forwarded base %s in %s without checkout to %s", baseBranch, baseStep.Path, fetchedSHA)
							}
						} else {
							if _, err := runner.Run("git", "update-ref", "refs/heads/"+baseBranch, fetchedSHA, localBaseSHA); err != nil {
								applyBaseStep.Status = "failed"
								applyBaseStep.Reason = "base_update_failed"
								applyBaseStep.Detail = err.Error()
							} else {
								applyBaseStep.Status = "applied"
								applyBaseStep.ToSHA = fetchedSHA
								applyBaseStep.Detail = fmt.Sprintf("fast-forwarded base %s without checkout to %s", baseBranch, fetchedSHA)
							}
						}
					}
				}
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
	return finish()
}

func parseLocalWorktreePorcelain(output string) []localWorktreeRecord {
	records := []localWorktreeRecord{}
	var current localWorktreeRecord
	flush := func() {
		if current.Path != "" {
			current.Path = strings.TrimSpace(current.Path)
			records = append(records, current)
		}
		current = localWorktreeRecord{}
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		if value, ok := strings.CutPrefix(line, "worktree "); ok {
			if current.Path != "" {
				flush()
			}
			current.Path = strings.TrimSpace(value)
			continue
		}
		if value, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			current.Branch = strings.TrimSpace(value)
			continue
		}
		switch line {
		case "bare":
			current.Bare = true
		case "detached":
			current.Detached = true
		case "locked":
			current.Locked = true
		}
	}
	flush()
	return records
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

func localGitExitStatus(err error, status int) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), fmt.Sprintf("exit status %d", status))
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
		if value.Path != "" {
			text += " path=" + value.Path
		}
		if value.Target != "" {
			text += " target=" + value.Target
		}
		if value.FromSHA != "" || value.ToSHA != "" {
			text += " from=" + valueOrUnknown(value.FromSHA) + " to=" + valueOrUnknown(value.ToSHA)
		}
		if value.Detail != "" {
			text += " detail=" + value.Detail
		}
		return text
	}
	return "- Local cleanup: " + strings.Join([]string{
		step("worktree", cleanup.Worktree),
		step("branch", cleanup.Branch),
		step("base", cleanup.Base),
	}, "; ") + "\n"
}
