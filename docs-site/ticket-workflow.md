# Ticket Workflow

The daily Gira path is one GitHub issue, one work branch, one linked PR, and
one evidence-backed finish. Gira is the workflow UX; `gh` remains the backend.

## Golden Path

Preview every mutation first. The short aliases `gira new` and `gira t n` keep
the same behavior as `gira ticket new`.

```bash
gira new "TITLE" --goal "GOAL" --scope "BOUNDED SCOPE" --acceptance "a;b;c" --start --dry-run
gira new "TITLE" --goal "GOAL" --scope "BOUNDED SCOPE" --acceptance "a;b;c" --start --apply

gira ticket pr --dry-run
gira ticket pr --apply
gira ticket checks
gira ticket wait --timeout 5m
gira ticket finish --dry-run
gira ticket finish --apply
```

Add `--draft` when review must happen before a PR is ready. A finish preview
for a draft PR only marks it ready; run finish dry-run/apply again after that
transition.

Pass the final PR title and body when repository checks validate them on the
first run. Gira sends them to the single PR creation call and previews the full
planned title and body in dry-run:

```bash
gira ticket pr 42 --dry-run --title "ABC-123: final title" --body-file pr-body.md
gira ticket pr 42 --apply --title "ABC-123: final title" --body-file pr-body.md
```

Use `--body "TEXT"` for a short inline body, or `--body-file -` to read stdin.
A custom body must include a closing reference such as `Closes #42`. Without
these options, Gira keeps the default `feat: <ticket title>` title and
generated closing body.

Branch publication pushes directly to the validated destination URL rather
than by a named remote. If your repository uses a `pre-push` hook, Git passes
that destination URL as the hook's first argument instead of `origin`; hooks
that require the literal remote name should accept the resolved URL as well.

When an issue already exists, start it explicitly:

```bash
gira ticket start 42 --dry-run
gira ticket start 42 --apply
```

An open issue with no status label, such as one created with `gh issue create`,
is treated as ready by the default workflow, so this is a one-step start.
Explicit statuses such as `status:blocked` still require their normal workflow
path.

## Branch Behavior

The default branch selection is `auto`:

| Checkout | Automatic result |
| --- | --- |
| Resolved base branch | Create the suggested issue branch from that base. |
| Existing non-base branch | Bind the current branch without checkout, rename, or push. A branch whose `issue-N` prefix belongs to another ticket is refused; use `--branch new` or `--current` explicitly. |
| Detached checkout | Create the suggested issue branch from the recorded/resolved base. |

Use `--branch auto|new|current|NAME` for a deterministic choice. `NAME`
adopts an existing local or origin branch. The compatibility spellings
`--create`, `--current`, and `--adopt BRANCH` remain supported, but cannot be
combined with `--branch`. A repository with `start_mode: explicit` requires a
branch choice and stops before mutation when none is supplied.

See [Branch Behavior](/branch-policy) for base resolution, lifecycle markers,
and PR-base validation.

## Existing Issue Packets

Use full Markdown when the issue packet is already drafted:

```bash
gira ticket new --title "TITLE" --body-file issue.md --dry-run
gira ticket new --title "TITLE" --body-file issue.md --apply
gira ticket list --state open --label status:ready --limit 20
```

Use `gira ticket view` for the operating card. Use `gira ticket handoff --json`
for a worker-neutral single-ticket packet. `gira dispatch goal`, queue, and PM
commands are advanced orchestration; they are not required for ordinary issue
work. The [Agent Operator](/agent-operator-skill) page describes the minimal
handoff path.

## Review And Finish Evidence

- Keep the PR body linked with `Closes #N`, `Fixes #N`, or `Resolves #N`.
- Run `gira ticket review --diff-summary` before requesting review.
- Run `gira ticket self-review --diff-summary --dry-run` before posting a self-review note.
- Use `gira ticket checks` and `gira ticket wait` to distinguish pending from failed checks. Add `--detail` to see the Actions run, attempt, and current or failed step; failing checks also print the job URL, failed step name, and a bounded tail of that step's log (at most 12 lines and 2 KB, terminal escapes stripped); `ticket wait` adds this detail automatically when checks fail. Wait progress stays on stderr and does not change readiness. Skipped and neutral checks stay non-blocking and display as `skipped`/`neutral`. Both commands exit `1` when checks are failing or check evidence is unavailable, `8` when checks are still pending (including wait timeout), and `0` otherwise; exit `0` does not imply a linked PR or merge readiness. Completed reports keep the same JSON object shape on every exit code (`--json`; argument and context errors exit `2` before output).
- Run `gira ticket finish --dry-run` before `--apply`; finish validates the linked PR, checks, review, base, labels, closing reference, and acceptance evidence.
- `ticket finish --cleanup-local` opts in to local cleanup after a verified
  merge. It plans in `--dry-run` and applies only after merge: removes the
  clean linked ticket worktree, deletes the local ticket branch only when its
  tip is contained in the merged PR head and no worktree holds it, and
  fast-forwards the PR base ref without checkout where possible (a clean
  checked-out base worktree is fast-forwarded in place after fetching and
  verifying the planned remote base; the fetch disables configured ref mappings
  and writes no refs, and the remote head is re-observed after fetch so a
  replacement is refused as `remote_base_changed`; an unowned base ref is
  updated directly with compare-and-swap). Dirty/untracked/ignored or hidden
  index-flagged worktrees, locked, current, primary, or multiply-owned
  worktrees, branches reserved by active bisect/rebase (including
  `--update-refs`), unmerged local commits, symbolic refs, and non-fast-forward,
  dirty, changed, hidden-index-flagged, or ignored-file-conflicting base
  worktrees are refused or reported without forcing; ancestry and merge checks
  ignore local replacement objects, branch ancestry is proven against the
  exact tip SHA being deleted, active legacy grafts fail closed, and stale
  branch config is removed after branch deletion. The published receipt omits
  local paths and raw Git
  diagnostics. The current worktree cannot be removed while finish runs inside
  it (reported as `current_worktree`); run cleanup from the primary checkout to
  remove the linked ticket worktree and branch.
- When a PR reports zero checks, finish reads the PR base branch's classic branch protection and all pages of applicable rulesets. Both sources are always checked; a required check found in either source takes precedence over an error in the other. If both validly confirm no required status checks (including an unprotected branch or a plan without branch protection), zero checks is a normal `not_required` state and does not block finish; the confirmed policy is recorded in `checks.policy`, the finish receipt, and a `checks:policy` action. If required checks are configured but none reported, finish blocks with a message to push a commit or fix workflow triggers. If the policy lookup itself is uncertain or returns a malformed response, finish fails closed; after manually confirming that the PR needs no checks, rerun with `--allow-no-checks`. That attestation only covers zero reported checks under an unverified policy at that intake — it never bypasses configured required checks, failing, pending, or unavailable checks.

Pass `--expect-head FULL_SHA` when finish must stay bound to a specific
caller-reviewed PR head. Gira checks that full SHA at intake, after a checks
refresh or Draft ready transition, immediately before merge, and in native
merged-state readback. The merge request and REST fallback use the same head
SHA; a mismatch blocks issue closure, Jira completion, and local sync. The pin
guards the PR head and does not make the target base atomic.

The detailed readiness schemas and reports are in [Readiness And Audit](/readiness-audit).
The generated [Command Reference](/command-reference) contains every flag,
alias, example, and JSON contract. It is exhaustive reference, not the daily
entry point.

## Operation Policy

Operation policy changes enforcement without changing the evidence shape:

| Mode | Meaning |
| --- | --- |
| `observation` | Report neutral provider facts; Gira labels, closing links, and approval conventions are advisory and do not block. |
| `managed` + `delivery_policy: advisory` | Report managed-delivery gaps as warnings with policy provenance. |
| `managed` + `delivery_policy: required` | Enforce managed-delivery requirements and fail closed on unknown policy/provider state. |

See [Readiness And Audit](/readiness-audit) for finding classes and
[Troubleshooting](/troubleshooting) for context failures.

## Agent Rules

- Start from a GitHub issue and keep one feature branch per issue.
- Prefer Gira lifecycle commands over raw `gh` when Gira provides the operation.
- Keep changes bounded to the issue and preserve unrelated work.
- Treat project-only items as intake until a repository issue exists.
