# Finish Readiness Contract

`finish-readiness/v2` and `finish-receipt/v2` are the public control-plane
contracts behind `gira ticket finish`.

They exist so humans, agents, adapters, and future MCP tools can decide whether
a GitHub issue-backed ticket can safely finish without trusting an agent
transcript.

## Command Surfaces

Preview finish readiness:

```bash
gira ticket finish TICKET --repo OWNER/REPO --dry-run --json
```

Apply an approved finish:

```bash
gira ticket finish TICKET --repo OWNER/REPO --apply --json
```

When a caller has reviewed one exact PR head, pass its full 40-character SHA
to both the dry-run and apply:

```bash
gira ticket finish TICKET --repo OWNER/REPO --expect-head FULL_SHA --dry-run --json
gira ticket finish TICKET --repo OWNER/REPO --expect-head FULL_SHA --apply --json
```

When the PR base branch has no required checks (or the repository plan does not
offer branch protection), zero reported checks is normal and finish proceeds
without a flag. If the required-check policy itself cannot be verified, finish
fails closed unless the operator explicitly attests the zero-check state:

```bash
gira ticket finish TICKET --repo OWNER/REPO --allow-no-checks --dry-run --json
gira ticket finish TICKET --repo OWNER/REPO --allow-no-checks --apply --json
```

`--allow-no-checks` only applies to zero reported checks under an unverified
policy. It is ignored with a warning when checks are reported, and it never
bypasses configured required checks, failing checks, pending checks, or
unavailable check evidence. Attestation is effective only when the initial
finish intake has zero reported checks and an unknown policy; it is not carried
forward if refreshed evidence changes, and approval commands and next steps
include the flag only when it was effective. The attestation is recorded in
`checks.policy` and the finish receipt.

The expected head is immutable for that invocation. Gira checks it at intake,
after a checks refresh or Draft ready transition, immediately before merge,
and in native merged-state readback. The merge request and rate-limit REST
fallback use that same SHA. Drift or unavailable native reconciliation blocks
issue closure, Jira completion, receipt posting, local sync, and local cleanup. This pins the
PR head; it does not atomically pin the target base branch.

`ticket finish` always expresses terminal merge intent; it is not a ready-only
command. When the linked PR is still Draft, however, one invocation is bounded
to the safe transition it previewed:

1. `--dry-run` previews `pr:ready` and reports all other observed blockers.
2. The matching `--apply` marks the PR ready and stops without merging.
3. The operator must run a new `--dry-run` against the ready PR before a later
   apply may merge or delete the remote branch.

A merge-capable preview emits an `IRREVERSIBLE` warning in human output and in
the JSON/approval warnings, and its approval action set explicitly includes the
merge and remote-branch deletion detail.

The dry-run output includes `work-finish-result/v1`, the embedded
`finish-readiness/v2` report, and `gira-approval-plan/v1` approval evidence.
The apply output includes `work-finish-result/v1` and an embedded
`finish-receipt/v2` when finish evidence is accepted.

## Source Of Truth

Finish readiness is recomputed from GitHub evidence and Gira configuration.

| Evidence | Source |
| --- | --- |
| Ticket state, title, labels, milestone | GitHub issue |
| Branch binding and branch trust | Gira lifecycle block plus Git/PR evidence |
| Pull request state, draft state, base/head refs, mergeability | GitHub PR |
| Closing reference | Linked PR body or GitHub closing reference evidence |
| Checks | GitHub check runs/status rollups; for zero reported checks, classic branch protection and branch rulesets for the PR base branch |
| Review state and policy | GitHub review decision/reviews plus finish-review policy read from the exact current PR base commit |
| Acceptance criteria and telemetry | Ticket body/status report |
| Finish receipt | GitHub issue comment after accepted apply |

Local cache can accelerate reads, but it is not the completion source of truth.

For GitHub Actions check runs on the PR head, Gira uses each job's workflow-run
attempt to exclude proven older attempts of the same run and check context.
Other contexts and commit statuses remain separate. If the job's attempt cannot
be verified, Gira retains the check rather than silently ignoring a failure;
review approval is evaluated independently of check results.

## Versioning and migration

`finish-readiness/v2` and `finish-receipt/v2` supersede v1. In v2:

- Skipped and neutral checks keep their own non-blocking states and are no
  longer counted in `checks.passing`.
- Zero reported checks under a verified no-required-checks policy report
  `checks.status=not_required`, `checks.missing=false`, and `checks.policy`;
  checked-out local cleanup state is included in the receipt when
  `--cleanup-local` is used.

Consumers that pin `schema_version` must move to v2. Rendered issue-comment
receipts remain human-readable and legacy v1 receipt comments remain recognized
by goal finish evidence checks.

## `finish-readiness/v2`

`finish-readiness/v2` answers one question:

```text
Can this ticket safely finish now?
```

Required top-level fields:

| Field | Meaning |
| --- | --- |
| `schema_version` | Always `finish-readiness/v2`. |
| `repository` | Target repository in `OWNER/REPO` form. |
| `issue` | Ticket issue summary. |
| `pull_request` | Linked PR summary and merge/review state. |
| `checks` | Aggregate check status and counts. |
| `review` | Review status and decision. |
| `evidence` | Boolean evidence summary and evidence sources. |
| `label_state` | Current status label state. |
| `acceptance_criteria` | Parsed acceptance state when available. |
| `closing_reference` | Whether a PR closing reference is present. |
| `ready` | True only when finish blockers are clear and completion evidence is sufficient. |
| `blockers` | Stable reason codes preventing finish. |
| `next_action` | Machine-readable next action. |
| `next_step` | Human-oriented next command or remediation. |
| `warnings` | Non-blocking concerns. |
| `head_constraint` | Optional expected/observed head evidence, pin mechanism, verification state, and mismatch reason. |
| `merge_request_status` | Optional merge request and native reconciliation outcome. |

Important nested fields:

| Path | Meaning |
| --- | --- |
| `issue.number` | GitHub issue number. |
| `issue.state` | GitHub issue state. |
| `issue.status` | Gira active status label summary. |
| `pull_request.available` | Whether a linked PR was found. |
| `pull_request.number` | Linked PR number. |
| `pull_request.state` | PR state from GitHub. |
| `pull_request.mergeable` | GitHub mergeability value when available. |
| `pull_request.review_decision` | GitHub review decision when available. |
| `pull_request.is_draft` | Whether the PR is draft. |
| `pull_request.head_ref_name` | PR head branch. |
| `pull_request.base_ref_name` | PR base branch. |
| `pull_request.head_sha` | Exact head commit when GitHub exposes it. |
| `pull_request.base_sha` | Exact current base commit used to resolve finish-review policy and recorded-review bindings. |
| `pull_request.merge_commit_sha` | Exact merge commit for a verified merged PR. |
| `pull_request.closing_reference` | Whether the selected PR closes the ticket. |
| `checks.status` | `passed`, `pending`, `failed`, `not_required`, `missing`, or equivalent normalized status. `not_required` means zero checks were reported and the base branch's required-check policy confirms none are required (or zero checks was explicitly attested with `--allow-no-checks`). |
| `checks.total` | Total check count. |
| `checks.passing` | Passing check count. |
| `checks.pending` | Pending check count. |
| `checks.failing` | Failing check count. |
| `checks.missing` | True when no check evidence is available and checks are not `not_required`. |
| `checks.policy.state` | `no_required_checks`, `required_checks`, or `unknown` when zero checks triggered a base-branch policy lookup. |
| `checks.policy.source` | `branch_protection`, `ruleset`, `branch_protection+ruleset` (both sources impose requirements or both confirm none), or `unavailable`. |
| `checks.policy.required_checks` | Required check names found in branch protection or rulesets. |
| `checks.policy.attested` | True when `--allow-no-checks` accepted zero checks under an unknown policy. |
| `checks.policy.reason` | Stable lookup failure reason when state is `unknown`. |
| `review.status` | Normalized review status. |
| `review.decision` | Raw or normalized review decision. |
| `review.policy.value` | Policy committed at the PR base SHA; local candidate configuration is never authoritative. |
| `review.policy.source` | Exact base SHA and config path used for the policy decision. |
| `review.evidence.source` | Native GitHub approval or a trusted recorder's versioned review receipt. |
| `evidence.closing_reference` | Whether closure evidence exists. |
| `evidence.branch_trusted` | Whether branch binding is trusted. |
| `evidence.finish_ready` | Whether status computation believes finish is ready. |
| `evidence.sources` | Evidence sources used for readiness. |
| `label_state.active_status_labels` | Active `status:*` labels currently present. |

## Blocker Codes

The blocker list is intentionally compact and stable.

| Blocker | Meaning |
| --- | --- |
| `missing_linked_pr` | No linked PR was found. |
| `checks` | One or more checks failed, check evidence is unavailable, zero checks were reported with required checks configured, or zero checks could not be verified. |
| `checks_pending` | One or more checks are still running or queued. |
| `draft` | The linked PR is still a draft. |
| `review` | Review state blocks finish. |
| `review_policy_not_configured` | The exact PR base has no readable explicit finish-review policy. |
| `review_policy_invalid` | The committed policy or its source cannot be validated. |
| `review_evidence_unavailable` | Required base/head or review evidence could not be read completely. |
| `review_changes_requested` | At least one reviewer has an active `CHANGES_REQUESTED` review. |
| `recorded_review_stale` | A receipt exists, but it does not bind to the current PR head and base. |
| `recorded_review_invalid` | A trusted recorder submitted a malformed or unresolved receipt. |
| `recorded_review_blocked` | A trusted receipt contains an unresolved blocking finding. |
| `pr_binding` | Multiple plausible closing PRs are ambiguous, or the only candidate is closed without merge evidence. |
| `final_status_unavailable` | Gira could not compute the final ticket status. |

Additional blockers may be added when they are evidence-backed and actionable.
Do not add labels for these blockers; they are computed state, not GitHub
taxonomy.

## Readiness Rule

`ready=true` requires:

- a linked PR is available;
- closing-reference evidence is present;
- checks are not failing or pending;
- draft status does not block finish;
- review status does not block finish;
- an explicit review policy is readable from the exact current PR base commit;
- branch and PR evidence satisfy policy;
- no explicit finish blockers remain.

Already-finished tickets may be reported ready when GitHub evidence already
proves convergence.

## Zero Reported Checks

Checks are judged from the PR head. When zero checks are reported, finish reads
both the PR base branch's classic branch protection (`required_status_checks`)
and all pages of applicable repository rulesets (`required_status_checks` rules).
Both sources are always consulted; a requirement found in either source wins
over an error or malformed response from the other:

- Confirmed none (both sources validly report no required status checks: an
  unprotected branch with the explicit "Branch not protected" 404, a plan
  without branch protection 403 upgrade response, or valid empty protection and
  ruleset required-check lists): remove the `checks` blocker, report
  `checks.status=not_required`, and record
  `checks.policy.state=no_required_checks`.
- Required checks configured but none reported: keep the `checks` blocker and
  report `checks.policy.state=required_checks` with the combined required names
  from both sources; next step says to push a commit or fix workflow triggers.
  `--allow-no-checks` cannot bypass this.
- Lookup uncertain when neither source reports a requirement (network/5xx/other
  permission error including a generic 404, invalid or null/missing structural
  fields, invalid rule parameters, or a missing base ref): fail closed with
  `checks.policy.state=unknown` and a stable reason. A malformed or failed
  response is never treated as "none required". `--allow-no-checks` may attest
  the zero-check state in this case only, for that finish intake.

Failing, pending, or unavailable check evidence always blocks, regardless of
`--allow-no-checks`. Incomplete check-run or combined-status payloads and a
missing `statusCheckRollup` field are treated as unavailable check evidence,
not as zero checks. The finished receipt records the resolved policy and
`attested=true` when an unknown policy was explicitly attested.

When several PRs contain a closing reference, Gira resolves them conservatively:

1. one merged PR wins over closed-unmerged or open candidates;
2. otherwise, one open PR with a trusted branch binding wins;
3. multiple merged or multiple trusted-open candidates fail closed with
   `pr_binding`;
4. a closed-unmerged PR never counts as merged delivery evidence.

Finish preserves the selected PR number across merge and final status
resolution. Before writing a successful receipt, Gira fetches that exact PR and
requires its merged state, closing relationship, head SHA, and merge commit SHA.
`finish --apply` pins the selected PR's full head SHA internally, independent
of review policy. If the head cannot be verified or changes during the
invocation, Gira refuses to merge rather than selecting a new head. GitHub CLI
and REST merge requests both carry the pin. Use `--expect-head` only when a
caller needs to enforce an exact head observed before this invocation; a
separate `--dry-run` by itself does not bind a later invocation. The
recorded-review lane also rechecks the base binding and current receipt
immediately before merge. GitHub's merge API does
not expose a corresponding base-SHA precondition, so Gira retains its existing
base checks without claiming that the base is atomic.

## Local Cleanup

`--cleanup-local` is an explicit opt-in for local repository cleanup after a
verified merge (and is planned in `--dry-run`). It is independent of
`--sync-local`; when both are supplied, `--cleanup-local` owns base sync and
the old checkout-based sync is skipped. Cleanup runs only after the PR is
verified merged and never forces:

- **Worktree**: remove the ticket branch's linked worktree only when the
  branch has exactly one owner, it is not the current or primary worktree (path
  or filesystem identity), it is not locked, and explicit `git status
  --porcelain --untracked-files=all --ignored=matching` is clean and no index
  entry has hidden assume-unchanged/skip-worktree flags (`git ls-files -v -z`).
  Dirty/untracked (`dirty_worktree`), ignored (`ignored_files_present`),
  hidden-flag (`hidden_index_flags`), locked (`locked_worktree`),
  duplicate-owner (`multiple_worktrees`), and changed (`worktree_changed`)
  states are refused. Worktree paths are parsed from NUL-delimited `git
  worktree list --porcelain -z` output without trimming spaces or embedded
  newlines (only the Git output record terminator is removed), and ownership
  is rechecked immediately before removal.
- **Branch**: delete the local PR head branch only when its non-symbolic ref
  tip is an ancestor of the merged PR head (`git merge-base --is-ancestor`),
  no worktree holds it, and no worktree reserves it through an active
  bisect/rebase state (`BISECT_START`, `rebase-merge/head-name`,
  `rebase-apply/head-name`, and refs listed in `rebase-merge/update-refs`).
  Unparsable reservation state fails closed. Unmerged local commits are refused
  (`unmerged_local_commits`) without removing the worktree; reserved branches
  are refused (`branch_reserved`); symbolic refs are refused before mutation;
  ancestry is proven against the captured branch tip SHA (the same immutable
  SHA used by compare-and-swap deletion) with `--no-replace-objects` so local
  replacement grafts cannot fake containment; an active legacy graft file makes
  cleanup fail closed (`legacy_grafts_present`) before any mutation;
  deletion rechecks ownership and reservation and uses a non-dereferencing
  compare-and-swap `git update-ref --no-deref -d` bounded to the planned tip.
  Stale `branch.<name>` config is removed after deletion.
- **Base**: fast-forward the PR base branch to the remote base without
  checkout. A clean worktree that has the base checked out is fast-forwarded in
  place (`git -C PATH merge --ff-only`) after comparing the full symbolic HEAD
  (`refs/heads/<base>`) so tag/branch name collisions do not false-refuse; an
  unowned local base ref is updated directly with a compare-and-swap `git
  update-ref --no-deref` after the old ref is verified. Apply fetches with
  `--no-write-fetch-head --no-tags --refmap=` into no local refs, re-observes
  the remote base head and refuses if it differs from the planned SHA
  (`remote_base_changed`), verifies the planned remote commit object is
  available, rechecks ancestry, ref state, worktree ownership, symbolic HEAD,
  hidden index flags, cleanliness, ignored file conflicts, and active
  bisect/rebase reservation immediately before mutation, and verifies the
  resulting ref. Ancestry, diff, and checked-out fast-forward operations use
  `--no-replace-objects` so local replacement grafts cannot fake containment.
  Non-fast-forward divergence
  (`non_fast_forward_base`), dirty base worktrees (`base_worktree_dirty`),
  hidden index flags (`base_worktree_hidden_index_flags`), ignored files that
  an incoming change would overwrite (`base_worktree_ignored_conflict`),
  reserved base branches (`base_reserved`), remote/timing changes
  (`remote_base_changed`, `base_changed_during_cleanup`,
  `base_worktree_changed`), and symbolic refs are refused; nothing local is
  updated. Dry-run does not fetch; when the remote base object is unavailable
  locally it reports `planned` with reason `remote_fetch_required` as a
  provisional plan.

Each step reports `planned`, `applied`, `skipped`, `refused`, or `failed` in
`local_cleanup` (actions `local:cleanup_worktree`, `local:cleanup_branch`,
`local:cleanup_base`) and in the finish receipt's `- Local cleanup:` line. The
finish receipt's cleanup record is sanitized: local paths and raw Git
diagnostics stay in the local command result and are omitted from the
published receipt. The approval plan and dry-run next step preserve
`--cleanup-local`.

## `finish-receipt/v2`

`finish-receipt/v2` is durable audit evidence written after an accepted finish.
It is rendered as a GitHub issue comment and embedded in the apply JSON result.

Required fields:

| Field | Meaning |
| --- | --- |
| `schema_version` | Always `finish-receipt/v2`. |
| `finished_at` | UTC completion timestamp. |
| `repository` | Target repository. |
| `issue` | Ticket issue summary at finish time. |
| `pull_request` | Linked PR summary and merged state. |
| `pull_request.number` | Exact PR selected and verified by finish. |
| `pull_request.head_sha` | Verified delivered head commit. |
| `pull_request.merge_commit_sha` | Verified GitHub merge commit. |
| `pull_request.closing_reference` | Verified closing relationship to the ticket. |
| `head_constraint` | Expected and observed PR head SHAs, pin mechanism, state, and mismatch reason when head pinning is used. |
| `merge_request_status` | Accepted, ambiguous-but-native-verified, rejected, not-requested, or already-merged request outcome. |
| `checks_summary` | Check aggregate at finish time. |
| `review_summary` | Review aggregate at finish time. |
| `evidence_summary` | Evidence used to accept finish. |
| `telemetry_summary` | AI delivery telemetry summary when available. |
| `label_changes` | Status normalization changes applied by finish. |
| `final_state` | Final issue status and next action. |
| `warnings` | Non-blocking warnings carried into the receipt. |
| `target` | Receipt target, currently the issue. |
| `rendered_body` | Markdown body posted to GitHub. |

Receipt comments should stay concise. They explain why finish was accepted;
they are not a full agent transcript.

## Approval Boundary

`ticket finish --dry-run --json` emits `gira-approval-plan/v1`. An adapter or
operator may approve only the matching apply command described by that dry-run
evidence.

The approval does not authorize:

- a different repo;
- a different ticket;
- additional flags not present in the approved argv;
- raw `gh` merge or issue-close commands;
- bypassing failed checks, pending checks, draft state, or review blockers.
- `--allow-no-checks` when any check is reported, when required checks are configured, or when check evidence is unavailable.
- actions that appear only after an intermediate mutation; Draft-to-ready and
  ready-to-merge require separate preview/apply cycles.

## Current Gap Assessment

No immediate schema-breaking gap is required for the next implementation slice.

Candidate future improvements should be filed as separate tickets if accepted:

- expose unresolved review-thread counts when GitHub evidence is available;
- split `review` blockers into more precise reason codes;
- include branch-policy mismatch details directly in `finish-readiness/v2`;
- make receipt idempotency explicit for repeated finish attempts.

These are follow-ups, not prerequisites for treating the current contracts as
public workflow-control surfaces.

## Related Fixture Suite

The accepted local fixture suite lives under
`internal/gira/testdata/agent_workflow_benchmark/` and protects finish,
readiness, review, queue, and handoff workflow decisions without becoming a
model leaderboard or code-generation benchmark.

## Local gate outcomes

Ticket finish and transition readiness evaluations append a local JSONL record,
including dry runs. `schema_version` is `gate-outcome/v1`; fields are `ts`
(UTC RFC3339), `version`, `command`, `mode` (`dry-run` or `apply`), `repo`,
`ticket`, `pr`, `head_sha`, `decision`, `blockers` (readiness blocker codes),
`actor` (the local `USER`, or `unknown`), `execution` (`none` for dry-run
or an apply with no mutation; otherwise `applied`, `merged`, or `failed`),
and `merged` (boolean). The
optional `error_kind` is a fixed category, never raw error text. `decision` is
the gate verdict, `ready` or `blocked`, independently of execution. PR and
head may be unavailable. Failures before readiness evaluation are not recorded.

Files are stored as `<owner>_<repo>.jsonl` under `GIRA_OUTCOME_DIR`, or
`$XDG_STATE_HOME/gira/outcomes/`, or `~/.local/state/gira/outcomes/`, in that
order. This is separate from the repository audit ledger. Set
`GIRA_GATE_OUTCOMES=off` to disable recording. Write failures emit a warning
on stderr without changing command output or exit status. No data is uploaded.
