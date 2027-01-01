# Finish review policy

`finish_review_policy` is a repository contract in `.gira/config.yaml`.
`gira ticket status`, `gira ticket finish`, and `gira merge queue` evaluate it
from the exact commit at the linked PR's current base SHA. A checkout-local or
PR-candidate config can neither authorize finish nor weaken the policy already
committed at that base.
If the PR base SHA, committed config, or policy cannot be read, finish remains
blocked. This exact-base requirement applies to the existing `required` and
`none` modes as well as the recorded-review mode.

**Scope limit:** every finish review policy, including the strict
`recorded_only` mode, is enforced by Gira when a merge goes through
`gira ticket finish` or `gira merge queue --apply`. `gira merge queue --dry-run`
evaluates the same policy and reports the same blockers without merging. A
merge performed directly on GitHub never invokes Gira, so no policy value
closes that path. Repositories that need to close it must enforce a required
status check on the base branch or run their own pre-check script in CI; this
engine cannot substitute for those.

Commands that evaluate `finish_review_policy`:

- `gira ticket finish` enforces the policy before merging and rechecks the
  linked PR immediately before merge dispatch.
- `gira merge queue --dry-run` evaluates queued pull requests and reports
  blockers without merging; `gira merge queue --apply` evaluates each pull
  request against the live base immediately before dispatch, checks that the
  listed and evaluated PR head SHA match, refreshes status checks so a same-head
  rerun failure blocks dispatch, pins the merge to that evaluated head SHA, and
  skips every blocked pull request. Merges use GitHub's immediate REST merge
  endpoint, so a branch that would defer through auto-merge or a native merge
  queue fails instead of landing later without another policy check. For the recorded review policies
  (`required_or_recorded_independent` and `recorded_only`), recorded receipt
  evidence supersedes the generic review-gate `missing_approval` blocker;
  `gira review queue` itself remains the unchanged label-and-routing view.
- `gira ticket status` reports the policy and review evidence for an in-review
  linked pull request.
- `gira review queue` remains the label-and-routing queue and does not merge or
  replace the finish gate.

Before evaluating any policy, finish reads the current tip of the pull
request's base branch and compares it with the PR base commit. If they differ,
finish blocks with `review_policy_stale_base` and records both values in
`base_sha` and `base_tip_sha`. This check runs for every policy value,
including `none`, and it runs before the base policy is interpreted, so an
unreadable or invalid gate at a stale base still reports the stale starting
point rather than asking for a repair of obsolete configuration. It also runs
before `gh pr ready`, so a stale draft pull request is never mutated. The
pre-merge revalidation repeats the check and replaces earlier successful
evidence with the freshly observed blocker and tip, including when the
committed policy can no longer be re-read. Merge or rebase the current
base-branch tip into the pull request and retry.

`gira doctor` reads the same policy at the default branch head and reports the
failure before a pull request exists: a recorded policy whose head lacks
`config/independent-review-gate.v1.json` fails with the gate path and head, a
repository with no committed policy or with `none` warns, and a valid policy
passes. `ticket finish` also names the exact validation error in its
`review_policy_invalid` next step.

Repository CI scripts that re-check stale bases are a second line of defense.
`gira ticket finish` is the primary gate because a direct finish call does not
pass through repository scripts, so those scripts stay as defense in depth and
are not removed.

```yaml
finish_review_policy: required # or: none, required_or_recorded_independent, recorded_only
```

`required` accepts only a native GitHub approving review on the exact current
PR head. `none` remains a deliberate non-blocking choice, but Gira must first
read that choice from the immutable PR base. A missing or unreadable policy
does not inherit a local value. This replaces the earlier local-config fallback
for repositories whose PR base has no readable `.gira/config.yaml` or
`.gira/config.toml`; add a committed policy before relying on finish status.

## Recorded independent review

A repository may opt into `required_or_recorded_independent` when native
approval is not available for its PRs. The opt-in must itself already exist at
the PR base. It is not limited to a development branch: any base branch listed
in the gate policy can accept receipts, so a main-only repository keeps `main`.

A repository that wants the recorded receipt to be the only acceptable review
evidence uses `recorded_only` instead. Both recorded modes read the same gate
file, but `required_or_recorded_independent` still accepts a current-head native
approval when no receipt exists, while `recorded_only` never does:

```yaml
finish_review_policy: required_or_recorded_independent # or: recorded_only
branch_policy:
  mode: github-flow
```

The recorded settings are read from `config/independent-review-gate.v1.json` at
the same immutable base commit:

```json
{
  "schema_version": "independent-review-gate/v1",
  "policy": "required_or_recorded_independent",
  "allowed_recorders": ["OWNER"],
  "allowed_base_branches": ["main"]
}
```

The gate's `policy` must match the mode selected by the base config. A gate that
declares the other recorded mode, another policy, or no policy fails closed with
`review_policy_invalid`; the gate can narrow where receipts apply but cannot
change which mode the repository selected.

The gate file is the authority for the recorded allowlists. If the base config
selects recorded mode but the file is missing, malformed, contains duplicate
keys after case folding, tries to disable itself with another policy, or has an
empty allowlist, finish fails closed with `review_policy_invalid`. A
candidate-branch copy of the gate file is never read. `recorded_review` in
`.gira/config.yaml` is optional and never authoritative; the file above
supplies the effective settings.

`recorded_only` accepts only a current-head GO receipt on a base branch listed
in the gate's `allowed_base_branches`. A native approval, even on the exact
head, does not satisfy it; a base branch outside the allowlist reports
`recorded_review_target_not_allowed`. `gira merge queue` follows
`finish_review_policy` as well, so a receipt-less pull request is also blocked
there. Direct web merges never invoke finish, as stated in the scope limit at
the top of this page.

### Switching an existing repository to recorded_only

Change both files in one commit on the base branch:

1. `.gira/config.yaml`: set `finish_review_policy: recorded_only`.
2. `config/independent-review-gate.v1.json`: set `"policy": "recorded_only"`.

The switching pull request is itself judged by its base commit, which still
carries the old mode, so it passes under the old rules and the new mode applies
to the next pull request. Both `gira ticket finish` and `gira merge queue`
follow the new mode once that commit is on the base branch. Splitting the two
edits across commits blocks the pull requests in between: the base then holds a
config and a gate that disagree (`review_policy_invalid`), or a config that
needs a gate the base does not yet have. Do not switch modes while another
review is in flight against the old base; land the transition as its own change
after that work completes.

`allowed_recorders` lists GitHub logins whose submitted PR review may carry the
receipt. Gira trusts the authenticated GitHub `user.login` on that review and
requires the receipt's `recorder` field to match it. Configure the recorder
through repository policy; a proposed change to the allowlist is not active
for the PR changing it.

Submit the receipt as the body of a GitHub `COMMENTED` PR review. The body must
begin with the marker, followed by one JSON object with no extra properties:

```text
<!-- gira:independent-review/v1 -->
{
  "schema_version": "gira-independent-review/v1",
  "repository": "OWNER/REPO",
  "pull_request": 123,
  "head_sha": "<exact 40-character PR head SHA>",
  "base_ref": "main",
  "base_sha": "<exact 40-character PR base SHA>",
  "verdict": "GO",
  "reviewer": {"id": "reviewer-run-2026-10-04", "kind": "ai", "run_ref": "https://example.test/reviewer-run"},
  "implementer": {"id": "implementer-run-2026-10-04", "kind": "ai", "run_ref": "https://example.test/implementer-run"},
  "recorder": "gira-review-bot",
  "independent": true,
  "evidence_refs": ["https://github.com/OWNER/REPO/pull/123"],
  "findings": [],
  "limitations": ["State what the review did not verify."]
}
```

The reviewer and implementer IDs and run references must be distinct. Identity
is an execution unit, not a GitHub account: the reviewer must run in a
different session or process from the implementer, and that run identity is
what the receipt records. The recording account may be the PR author; finish
does not use the author login to accept or reject a receipt. `GO` cannot
contain an open blocking finding. `BLOCKED` must identify at least one open
blocking finding. Finding IDs are scoped to the trusted recorder and reviewer
identity. An open finding remains active across later PR heads until that same
trusted recorder and reviewer explicitly records it as `resolved` with evidence
references. A later empty `GO` does not erase it. A malformed trusted receipt
remains blocking until the same recorder explicitly lists its GitHub review ID
in `supersedes_review_ids` on a valid receipt.

Only a receipt bound to the current PR head, current base SHA, and current base
branch can satisfy finish. A stale `GO` is historical evidence only. Gira
rechecks the PR and receipt immediately before merge and pins the merge to the
reviewed head SHA. On an allowlisted base branch, Gira checks trusted receipt
history for unresolved malformed receipts and blocking findings before
considering native approval. Either a native approval on the exact current head
or a valid current `GO` can satisfy the policy. Native approval does not erase
an unresolved recorded blocker. On a base branch that is not allowlisted,
recorded receipts cannot satisfy review; a native approval on the exact current
head remains required. Active `CHANGES_REQUESTED` reviews block until the
reviewer changes or dismisses their review.

## Bootstrapping a repository with no committed policy

Policy is read from the pull request base commit, so the pull request that first
adds `.gira/config.yaml` — and, for recorded mode,
`config/independent-review-gate.v1.json` — cannot be judged by the policy it
introduces: its base is the commit before the change. Finish blocks it with
`review_policy_not_configured` (no committed config) or
`review_policy_invalid` (recorded mode selected without the gate file at that
base). Land that first change once through the repository's own review and
merge path as an explicit bootstrap exception, record the exception on its
ticket, and require gira finish for every later pull request. The same applies
to the first gate-file commit in a repository that already selects recorded
mode. Do not weaken the engine or add a bypass flag for this; the exception is
a one-time repository decision, not an engine mode.

"The repository's own review and merge path" is not an exemption from review.
It means the change still needs an independent reviewer outside the
implementing run and green CI on its final head; what it cannot have is a Gira
finish evaluation, because the policy that evaluation reads does not exist at
that pull request's base. Merging without `gira ticket finish` is justified
only for that single introducing change; any later merge that skips the engine
is a bypass.

### Qualifying a bootstrap exception

Before the merge, confirm from the pull request base commit that the policy
really is absent; after the merge, record the same facts on the ticket:

```sh
BASE=<pull request base SHA>
MERGE=<merge commit SHA>
gh api repos/OWNER/REPO/contents/.gira/config.yaml?ref=$BASE           # expect 404
gh api repos/OWNER/REPO/contents/config/independent-review-gate.v1.json?ref=$BASE  # expect 404 in recorded mode
gh api repos/OWNER/REPO/contents/.gira/config.yaml?ref=$MERGE          # expect 200
git log $BASE -- .gira/config.yaml                                     # expect empty
```

Record the base SHA, merge SHA, timestamp, reviewer, and these four results on
the ticket. Then run `gira ticket finish` on the next pull request and confirm
`review_policy.source` names the new base commit; if it does not, stop and fix
the base instead of merging.

### The exception is not reusable

An exception is valid only when the policy files did not exist at the base
commit and never existed earlier on that branch. Removing the policy files and
reintroducing them does not create a new exception; it is a policy regression.
After the introducing merge, every pull request whose base already contains
the policy must pass `gira ticket finish` with a current receipt. A merge that
skips it is a bypass even if it cites "bootstrap", because the engine was able
to evaluate the policy at that base. Repositories that need to audit past
merges can compare each merged pull request's base content with its review
history using the commands above; a merged pull request whose base contained
the policy and whose reviews contain no valid receipt is a bypass candidate.

## Reviewer run receipts

`gira run receipt` turns a completed `run start --role reviewer` result into
this receipt format. It reads the selected run manifest and `result.md`, requires
the run status to be `completed` and the role to be `reviewer`, and requires the
run to carry the PR number, head SHA, base ref, and base SHA that the reviewer
started against. Those values are recorded by `run start` from the linked PR and
must still match the current PR; otherwise the command refuses and asks for a
new reviewer run. This prevents an approval of an older head from certifying
newer commits.

The command maps `recommended_action: approve` to `GO` and `request_changes` to
`BLOCKED` with one open blocking finding. `reviewer.id` is `--reviewer-id` when
given and the run ID otherwise; `gira-run:RUN_ID` is always the run reference, so
the execution stays identifiable even when a stable reviewer identity is used.
`--dry-run` prints the receipt and posts nothing; `--apply` posts one `COMMENTED`
PR review pinned to the reviewed head SHA and verifies the returned commit
binding.

A reviewer run executed outside Gira's codex launcher (for example by a
subagent) becomes complete with `gira run complete --id RUN_ID --result-file
PATH --apply`. It stores the reviewer output as `result.md` and marks the
manifest `completed`; it never invents a verdict. It refuses to write when the
run already has a recorded result, when the manifest still represents a live
launcher, or when the manifest's paths point outside the selected state root.
Creation is exclusive, so concurrent completions cannot overwrite one another.

The command reads the committed base policy and gate file and refuses when the
repository is not in recorded-review mode, when the authenticated recorder is
not in the gate's `allowed_recorders`, or when the base branch is not in the
gate's `allowed_base_branches`. The recorder may be the PR author; only an
ambiguous or untrusted linked-PR binding is refused. It requires
`--implementer-id` and `--implementer-run-ref` so the implementer execution is
inspectable and distinct from the reviewer run rather than inferred.

A reviewer run whose event log exists but records no tool execution item is
marked `not_reviewed` rather than `completed`, including when an existing
completed manifest is refreshed. Text messages, reasoning items, and todo-list
updates do not count as tool execution. `gira run receipt` refuses a
`not_reviewed` run without reading provider state or posting a receipt, and
`gira run complete` preserves the result while refusing to overwrite a
`not_reviewed` run. A reviewer run without an event log keeps its current
external-completion behavior because there is no local evidence of zero tool
activity. Before taking the transition lock and starting the executor, the
launcher pins the physical run directory, locks and reloads through it, rebinds
run paths and executor arguments to it, and publishes through it with
pre-start and pre-rename path and identity revalidation. After a local executor
exits, a detached exit watcher persists this refresh for the physical manifest,
run-directory identity, and repository/ticket binding captured before startup
when the manifest is still running under the original process binding, so the
run does not remain `running` until someone asks for status while already
completed, replaced, or rebound runs stay untouched; the watcher also
revalidates unchanged manifest bytes before rename, indeterminate liveness
probes keep waiting, and a watcher spawn failure or unavailable process identity
after publication is reported without stopping the executor. The status change
is observational: Gira does not alter the verdict, retry automatically, or
promote the run.

The result may contain a fenced JSON document, a whole-document JSON object, or a
key-value verdict. Conflicting verdicts are rejected. `--verdict` may confirm a
verdict when the result has none, but it cannot contradict the reviewer result.
An open blocking finding from a later review is not cleared by a new `GO`; pass
`--resolve FINDING_ID` on a later approving run with the same `--reviewer-id` to
record an evidenced resolution. Without `--reviewer-id`, each run is a separate
reviewer identity and its findings cannot be resolved this way.

All of this still records an attestation: the run ID and result are inspectable,
but they do not cryptographically prove that a separate model or person produced
the result.

This receipt is an operator-recorded attestation, not an authenticated AI
identity or proof that a particular model ran. `independent: true`, reviewer
and implementer IDs, run references, evidence links, and limitations make the
claim inspectable; they do not cryptographically prove the claimed separation.
The generic `gira ticket self-review` check note is not a receipt and never
satisfies this policy. Goal-status snapshots do not include review bodies, so
they report recorded-review evidence as unavailable instead of treating it as
passing; use `gira ticket status` or `gira ticket finish --dry-run` for the
full receipt check.
