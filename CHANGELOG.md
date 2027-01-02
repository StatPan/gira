# Changelog

All notable Gira release changes are tracked here.

Gira uses SemVer tags. The bump rule is in `docs/release-distribution.md` ("Version Policy").

## Unreleased

## v4.2.0 - 2027-01-02

Added:

- `gira run start --from-preview FILE` pins `--apply` to the JSON emitted by
  `gira run start --dry-run --json`. Before any run directory, manifest,
  prompt, or process is created, apply re-reads the live PR binding and
  resolved work directory and refuses with `run start preview mismatch` when
  repo, ticket, role, run id, PR, head SHA, base ref, base SHA, or physical
  workdir differs. A matching preview reuses the previewed run id instead of
  generating a new one. Run start now records the absolute physical work
  directory in the manifest and uses it for execution. Linked-PR discovery now
  records when a REST lookup is incomplete (failed timeline or pull requests,
  failed candidate detail), and `run start` fails closed instead of treating
  that as a missing PR, so an outage cannot produce or satisfy a zero-PR
  preview. Ambiguous or untrusted PR bindings are likewise reported as
  unavailable, a positive binding requires head SHA, base ref, and base SHA,
  and timeline cross-references from other repositories are no longer fetched
  as local pull requests. Null, body-less, or otherwise unresolved timeline and
  pull responses count as incomplete, and a pinned apply reads and parses its
  preview file before any live PR lookup and resolves the work directory again
  at pin time, so a blocking or delayed preview source cannot pin a stale
  binding.

- `gira run start --verify-local` adds an opt-in local binding to the preview:
  physical workdir, git HEAD and top-level path, tracked-change digest, all
  applicable `AGENTS.md` path/content/existence upward from the current
  directory and workdir, physical state root and runs path, and prompt digest.
  Apply with a bound preview re-captures this after the final remote lookup and
  before any run directory, manifest, prompt, or process is created; local
  HEAD, file, prompt, or storage path changes (including symlink retargeting)
  fail closed with `run start local binding mismatch` and make no writes or
  exec. Capture opens regular instruction files nonblocking before
  git/storage snapshots, rejects unmerged index entries, binds worktree and
  staged index diffs against the captured commit with explicit
  config-independent diff and Git configuration overrides, submodule ignoring
  disabled, short submodule output, and structured dirty-submodule detection
  including renamed records, and ends with a no-subprocess pass that reads
  HEAD directly from git files, rehashes the index, tracked worktree
  contents, initialized submodule HEADs, and tracked metadata, and
  revalidates storage and workdir identity so commits, submodule HEAD drift,
  or edits during the final git queries cannot return a stale binding. The
  persisted binding digest includes tracked worktree metadata (size, mode,
  mtime and inode change) and initialized submodule HEADs without raw index
  stat-cache bytes, from the same metadata scan used as the consistency
  baseline, so metadata-only changes between preview and apply are rejected;
  final pointer checks re-resolve the original workdir expression so a
  retargeted workdir symlink fails closed. Verified
  allocation/writes, manifest/log openings, prompt verification, and execution
  use no-follow directory handles; the prompt is snapshotted to an unlinked
  descriptor, the verified workdir handle supplies the child's working
  directory and matching `-C` argument, and a Gira supervisor process holds
  the verified result descriptor, acknowledges actual executor start with a
  bounded timeout, and quarantines then verifies an empty reservation by
  identity and size before unlinking so replacements or written results are
  never removed. Verified executors resolve and preflight their executable
  absolutely before allocation, drop inherited `GIT_*` variables, and
  unsupported executor prerequisites fail verified `--exec` before writes.
  Run selection enumerates entries through the pinned runs-directory handle,
  verifies that pathname, retains the verified no-follow selected
  run-directory handle, normalizes selected paths, and rejects path
  replacement or inode reuse; status refresh, completion, receipts, and the
  launcher transition serialize manifest updates with a directory lock. Verified executor manifests record result-file identity and result
  consumers reject replaced paths; collection refuses empty reservations.
  Completion consistently refuses existing result entries, syncs/closes the
  result before publishing, checks the guard content digest before and after
  revalidating the entry and repeats both immediately before manifest rename,
  rechecks its pinned run-directory path after acquiring the lock, persists
  result identity (handle-based on Unix and Windows) and result SHA-256 so
  completed status, receipts, and collection reject replacement files,
  same-inode rewrites, and legacy completions without identity, and on
  rollback removes only an entry matching the created identity, size, and
  digest so edited or replaced content is preserved and reported. A verified
  supervisor seals nonempty results by identity, size, and SHA-256 after
  executor exit so post-exit rewrites cannot become authoritative, and
  refresh checks executor liveness before inspecting results so partial output
  stays running while the executor lives. The `--exec` launcher transition now
  verifies the allocated run-directory path against its held handle, takes the
  run-directory lock, rereads the persisted manifest, refuses already-completed
  runs before starting, recaptures the full local binding so changes made while
  waiting for the lock prevent execution, and publishes the running PID and
  result identity under that lock before releasing executor ownership;
  publication failure kills the process group and aborts an empty reservation.
  Receipt-first completion uses the same locked persist path before posting. Running manifests keep partial result output in running state
  while the launcher PID is alive and record the final digest only after exit;
  legacy lexical state-root symlink manifests reuse the pinned completion
  directory handle during running refresh. Publication verifies the guard
  digest before and after entry revalidation, rollback always verifies
  identity, size, and content digest (preserving appended or rewritten results
  even before guard establishment), and non-Unix transitions use a hidden
  run-directory lock file with exclusive Windows LockFileEx locking. Run
  metadata baseline is captured before the final direct tracked-content scan,
  and run selection retains only the current best verified directory handle
  while propagating descriptor exhaustion.
  Run completion rejects `.`/`..` run IDs, requires manifest directory and
  content agreement, opens regular files nonblocking through no-follow
  handles, atomically replaces the manifest without truncating hard links, and
  accepts verified physical runs paths, current lexical paths, or legacy
  lexical state-root paths whose symlinks still resolve to the selected state
  root. The same capture/compare logic is exposed in `pkg/runbinding` for
  external copy checks. The launcher preserves the original workdir expression
  so revalidation after acquiring the transition lock resolves that expression
  again instead of trusting the already-resolved path. Verified launches mark
  the running manifest so results written without the supervisor seal are
  refused once the executor exits; refresh fills missing result identity and
  digest for legacy completed manifests so receipts and status consumers pin
  the established baseline, and receipt generation persists that refresh under
  the run lock. Ordinary non-verified launches also take a run-directory lock,
  reload the manifest, and refuse runs completed concurrently before starting,
  and status refresh revalidates the selected run-directory handle and path
  after acquiring the lock so a renamed or replaced directory fails closed.
  Result inspection now requires a supervisor seal whenever the bytes actually
  read are nonempty and refuses any size change during inspection, manual
  `run complete` refuses a seal-required verified run instead of publishing a
  manifest its readers reject, running manifests record a platform
  process-instance identity so zombie processes or reused PIDs count as exited
  instead of blocking finalized results, and Windows launchers create a job
  object, assign the suspended executor before resuming it, fail launch if job
  ownership cannot be established, and terminate that job on rollback. Verified
  supervisor seals record the executor exit code so failed execution with
  partial output is never promoted to completed or consumed by collection and
  receipts; live status tolerates output growth until exit while finalized
  output keeps strict size and seal checks; manual completion rejects stale or
  malformed seals before writing and again before publication; collection
  requires completed status; and ordinary manifests are replaced atomically
  instead of truncated.

Changed:

- `finish_review_policy: recorded_only` requires a current-head recorded GO
  receipt on an allowlisted base branch. A native GitHub approval, even on the
  exact head, no longer satisfies finish in this mode; the existing
  `required_or_recorded_independent` behavior is unchanged. The base gate's
  `policy` must match the configured mode or finish fails closed. This tightens
  only merges that go through `gira ticket finish`; direct web merges never call
  finish and are not closed by this mode.

- `gira doctor` now reports the finish review policy read at the default branch
  head. A recorded policy whose head lacks
  `config/independent-review-gate.v1.json` fails with the gate path and head; a
  repository with no committed policy or with `none` warns; a valid policy
  passes. The `review_policy_invalid` next step from `ticket finish` now names
  the exact validation error instead of a generic repair instruction.

- `gira ticket finish` now verifies that the PR base commit it reads policy
  from is still the current tip of the base branch. A stale base blocks with
  `review_policy_stale_base` and records both the PR base SHA and the current
  tip, for every policy value including `none`. This prevents a pull request
  opened before a gate commit from being judged by the older policy. The check
  runs before the base policy is interpreted and before a draft PR is marked
  ready, and pre-merge revalidation surfaces the fresh blocker and tip instead
  of retaining the earlier successful evidence.

- `gira version --check --repo OWNER/REPO` compares the build commit with the
  Gira source repository's default branch head and exits nonzero when the
  binary is behind or diverged. Finish reads review policy from the PR base
  commit, so a stale binary can report `review_policy_invalid` instead of the
  real blocker; this check makes the reader's freshness observable before
  trusting a verdict.

- `gira run receipt` converts a completed reviewer run result into the
  `gira:independent-review/v1` PR review receipt. It requires the run to record
  the reviewed PR head/base, rechecks that binding against the current PR,
  validates the recorded-review policy read from
  `config/independent-review-gate.v1.json` at the PR base, pins the posted
  review to the reviewed head, and rejects contradictory reviewer verdicts.
  Independence is enforced on distinct reviewer and implementer run identities,
  so the recording GitHub account may be the PR author and main-only
  repositories can allow `main` as the recorded base. Missing or invalid gate
  files fail closed. `gira run complete` stores a result from a reviewer
  executed outside Gira's codex launcher and marks that run completed, refusing
  to overwrite an existing result and using exclusive creation so concurrent
  completions cannot race.
  `request_changes` becomes a `BLOCKED` receipt with an open blocking finding; a
  later approving run with a stable reviewer identity can resolve it with
  `--resolve`.

- Judgment points are inventoried in `docs/judgment-points.md` with their code
  location, pass/fail condition, automatic trigger, and whether they have
  caught a real failure. CI now runs a `gofmt`/`go vet` gate on Go changes, and
  docs deployment smoke-checks that the served page has the expected title.
  Both new gates have negative controls; the static gate found two formatting
  drifts, including one visible only under the CI Go 1.26 toolchain, and now
  pins the go.mod toolchain. The public-command coverage test proves it rejects
  a deliberately missing spec (#1054).

- The generated command reference now covers every public `gira --help`
  command family and its flags, including init, adopt, doctor, workspace
  init/sync/ticket, sprint, run, epic, audit, and the work/dev compatibility
  helpers, with a scope note for compatibility and diagnostic-only commands.
  The operator-skill budget is 3,650 tokens / 14,250 bytes with a
  review-before-raising rule. Stale `workspace group` examples are marked as
  planned, and workspace docs explain repository existence validation and the
  `INBOX_REPO` placeholder (#1052).

Fixed:

- Local runs started with `--exec` now bind the physical run-directory handle
  and identity before taking the transition lock and executor startup, lock and
  reload through that anchor, rebind run paths and executor result arguments to
  the physical directory, and open prompt/log/result handles and publish the
  running manifest through the pinned handle with pre-start, pre-rename path
  and identity revalidation; binding mismatches abort before startup or
  publication. Where descriptor paths are available, ordinary executors run
  through a result-holding supervisor that gives the executor a
  launcher-owned private single-link output file and transfers its bytes into
  the reserved result inode without writing a verified seal, preserving
  ordinary completion classification while executors that reject symlinks and
  hard links accept the output path; the supervisor reports the actual executor
  PID and process identity so direct termination targets the executor. The
  launcher removes the private output directory on abort, startup, or
  publication failure even if the supervisor is killed, and keeps the private
  directory and output-file identities pinned so replacement before supervisor
  startup is rejected while replacement contents are preserved; abort after a
  fast transfer also removes the transferred result, its seal, and transfer
  markers. The supervisor verifies a single-link regular output without
  blocking on FIFO or other nonregular replacements, rejects atomic rename
  publication over the supplied path, retains its source-file descriptor
  through transfer and cleanup so unlink/recreate cannot reuse the original
  inode, verifies a reopened source entry before reading it, bounds both the
  initial copy and reread to the expected size plus one byte, checks copied
  byte count and rehashes the source after transfer to reject truncation or
  background changes, syncs the reserved result, and requires the destination
  digest to match the validated source before sealing or committing; an empty
  destination after transfer is accepted only when the validated source digest
  is the empty digest, so post-copy truncation is reported rather than treated
  as a successful empty result, and a launch acknowledgement failure stops and
  waits for the supervisor process tree before aborting the reservation. The
  private output parent is opened with the platform's search-only directory
  handle flags where available. It marks pending
  transfer in the run directory, records both the validated result identity and
  digest in the completion marker so later inspection rejects same-inode
  modification after transfer, requires a complete identity and valid digest
  for a committed completion marker instead of treating a truncated marker as
  digest-free, and rejects a missing result when a nonempty committed marker
  remains while still allowing genuine empty-digest no-output recovery; it
  treats pending-marker removal as the commit
  point so a completion marker alone is not accepted, propagates verified
  finalization failures as a nonzero supervisor exit status, and abandons a
  partially transferred reservation—including a truncate fallback when
  quarantine restoration leaves the partial entry behind—so incomplete
  ordinary output cannot be finalized as completed; ordinary held-descriptor
  cleanup likewise requires the validated empty digest before removing an empty
  reservation, confirms the result entry is actually absent before clearing a
  transfer marker, and rejects incompatible completion-marker evidence before
  removing a zero-byte reservation, so a committed nonempty result truncated
  to zero is reported instead of silently discarded. A supervisor that fails
  to acquire its pending marker abandons only its reserved result and preserves
  existing transfer markers it did not create. Startup abort abandons the
  reservation without touching transfer markers, then removes markers only
  through the checked path using pinned original marker identities, and an
  interrupted empty-output commit is recovered even when the empty reservation
  is already gone by clearing only the matching empty-digest completion marker
  so external completion can publish a replacement result. Interrupted transfers are
  reconciled as exited with the partial reservation, seal, and markers removed
  rather than accepted as completed; external completion re-refreshes when
  process liveness changes between probes so an interrupted reservation is
  recovered before accepting a result, dry-run previews eligibility without
  removing pending-transfer artifacts and refuses a projected state that apply
  would reject because an unreconciled transfer marker would remain, and
  verified-storage runs reject external completion before any reconciliation;
  ordinary running manifests
  with no recorded process binding remain eligible for external completion
  after both liveness bindings are checked, and dry-run previews clear an
  obsolete reservation identity while projecting the proposed digest for both
  interrupted transfers and eligible empty ordinary reservations. Seal and
  empty-reservation validation and removal use the same descriptors held open
  through removal, and transfer marker cleanup removes the completion marker
  before the pending recovery marker, stops before the pending marker when
  completion-marker cleanup fails, verifies each expected marker identity,
  and repeats manifest validation immediately before each marker removal.
  Supervisor abandonment follows the same completion-first marker cleanup order.
  External completion uses the same checked manifest-bytes and run-directory
  validation before each destructive recovery step and before publishing its
  completion manifest, refuses to publish while any transfer marker remains
  after recovery, and rechecks marker absence after final result verification
  so a marker installed during guard validation cannot escape publication
  validation.
  Manual locked status refresh retains its observation snapshot, validates
  manifest bytes and the selected run path before every destructive
  reconciliation step, and revalidates terminal result evidence before
  publishing so a late result cannot be hidden behind a stale exited manifest.
  The manifest persists the supervisor PID
  and identity so every refresh path keeps the run live while either executor
  or supervisor probe reports live, including a recorded supervisor PID without
  a captured identity, and a live supervisor publishing a seal or
  removing an empty verified reservation during an unfinalized read keeps
  status running rather than failing refresh; it records
  the reserved result identity, removes empty reservations under the run-directory
  lock after no-output exits (or the watcher or manual locked status refresh
  removes an identity-matching zero-byte reservation after abrupt termination,
  while preserving nonempty whitespace output) so external completion remains
  available, and rejects replacement result entries; dry-run external
  completion previews eligible zero-byte reservation cleanup without removing
  the reservation or changing the manifest. Renaming and replacing the
  physical run directory cannot redirect result writes or finalize unrelated
  files on descriptor-path platforms, while platforms without descriptor paths
  retain the pathname fallback and its documented replacement limitation. They
  then start a detached exit watcher bound to the physical manifest path,
  run-directory identity, run ID, repository, ticket, executor PID, process
  identity, launch-time reserved result identity, launch-time seal requirement,
  and supervisor PID and identity. The watcher waits for both executor and
  supervisor exits before refreshing so supervisor finalization completes
  first, then refreshes and persists the exact manifest after the executor
  process exits, so completed runs and zero-tool reviewer runs do not remain
  `running` until a later status, receipt, or finish command, including when
  the runs directory is symlinked at launch. It writes only while that
  directory identity and the reloaded manifest binding still match the launch
  binding and the run remains running, revalidates the bound path, rejects
  manifests whose recorded manifest or result destination no longer resolves
  to the bound directory (including via symlink and parent-directory
  components), rejects manifests whose result identity, seal requirement, or
  supervisor binding was dropped or changed, rejects result entries that no
  longer match the reserved identity, checks the directory entry still
  identifies the inspected inode after reading, rechecks the supervisor seal
  after the result read, revalidates manifest bytes and the bound run directory
  before destructive terminal reconciliation, repeats that validation after
  the transfer liveness probe immediately before each destructive cleanup
  step, validates each marker and seal removal against the descriptor identity
  inspected before validation, as well as before and after terminal result
  revalidation, and revalidates terminal result presence,
  identity, exit state, and digest against the initial inspection evidence
  before publishing; treats indeterminate
  process probes as still running instead of finalizing a live executor (with
  Darwin zero-length lookups confirmed absent through a separate existence
  probe), leaves already completed, replaced, or rebound runs unchanged, and
  does not degrade to PID-only monitoring when process identity is unavailable.
  A watcher spawn failure or unavailable process identity after publication is
  reported on the CLI's stderr without stopping the executor, and watcher
  refresh failures are appended to the run's stderr log (#1082).

- Reviewer runs whose event log exists but records no tool execution now
  refresh and complete as `not_reviewed` instead of `completed`, and
  `gira run receipt` refuses them without changing their verdict or retrying
  automatically. Already completed reviewer manifests are reclassified on the
  next status refresh. Tools, text-only messages, reasoning, and todo-list
  updates are distinguished from real tool activity; external runs without an
  event log retain their existing completion behavior.

- `ticket new --start` preflights the worktree before creating the issue, so a
  dirty checkout fails without a partial ticket, and a start failure after
  creation names the created issue and the `gira ticket start N` recovery.
  `ticket start` refuses to auto-bind a checked-out `issue-N` branch that
  belongs to another ticket; `--branch new` or `--current` remain explicit
  choices. `doctor` passes onboarding readiness when a managed repository has
  closed work but no open issues, while a repository with neither still fails.
  `workspace init` verifies that the inbox and target repositories exist, and
  `adopt repo` uses an explicit `INBOX_REPO` workspace placeholder instead of
  naming a fixed nonexistent repository (#1050).

Added:

- First-run guidance now follows an order that does not stall: the quickstart
  and `gira guide quickstart` land the adopted repository contract (commit,
  push, and `ops sync`) before the first ticket, `gira adopt repo` and
  `gira init` print those onboarding requirements, and `gira ticket new --help`
  documents the supported `--goal`, `--scope`, `--acceptance`, and `--notes`
  flags. `gira ticket new` also warns with the existing issue number when an
  open ticket has the same title, so a retry after a partial failure does not
  silently create a duplicate. `gira adopt repo` also adds `.gira/audit/` to
  `.gitignore`, so its own local audit state no longer leaves the worktree
  dirty and blocks the first `ticket start`. The warning is advisory and never
  blocks creation (#1048).

Fixed:

- `ticket start` now treats an open issue without any status label (for example
  an issue created with `gh issue create`) as ready to start, writes the target
  status label without deleting a nonexistent one, and keeps rejecting pull
  requests and explicit blocked or non-ready statuses across operation
  policies; dry-run apply guidance preserves branch selection and explicit
  base. `ticket transition` resolves the same statusless open issue from a
  valid declared start source and rejects pull requests, and status guidance
  points to `ticket start` instead of an extra adopt step. `ticket transition`
  also accepts space-separated `--to STATUS` arguments (#1030).

Added:

- `ticket pr` and `work pr` accept optional `--title`, `--body`, and
  `--body-file` values and pass the final PR title and body to the single
  `gh pr create` call, avoiding a post-create edit and its failed first CI run.
  Dry-run previews include the full planned title and body, and approval
  commands preserve custom metadata. Custom bodies must retain a closing
  reference such as `Closes #N`; omitting the options keeps the generated
  default PR metadata and status transition (#1029).

## v4.1.0 - 2026-12-21

Changed output formats:

- `finish-readiness/v1` moved to `finish-readiness/v2`: skipped and neutral
  checks keep their own non-blocking states and are excluded from
  `checks.passing`; zero reported checks with a verified no-required-checks
  policy report `checks.status=not_required`, `checks.missing=false`, and
  `checks.policy`. Consumers pinning the v1 `schema_version` must update and
  read `checks.policy` for zero-check decisions.
- `finish-receipt/v1` moved to `finish-receipt/v2`: the receipt mirrors the
  readiness check-count/status and policy changes and includes sanitized
  `local_cleanup` state when `--cleanup-local` is used. Consumers of receipt
  JSON must accept v2; rendered issue-comment receipts remain readable and
  legacy v1 comments stay recognized by goal finish evidence checks.

Added:

- `ticket finish --cleanup-local` opts in to local cleanup after verified merge:
  remove the clean linked ticket worktree, delete the local ticket branch only
  when its tip is contained in the merged PR head, and fast-forward the PR base
  ref without checkout (updating a clean checked-out base worktree or the ref
  directly). Dirty, untracked, ignored, locked, current, primary, or ambiguous
  worktrees or hidden index-flagged files, branches reserved by active
  bisect/rebase (including `--update-refs`), unmerged local commits, symbolic
  refs, and non-fast-forward or dirty/conflicting base worktrees are reported
  and refused without forcing; deletion uses exact-ref compare-and-swap and
  clears stale branch config. Base apply fetches only the planned commit with
  configured ref mappings disabled, re-observes the remote head after fetch,
  and dry-run plans without mutation (marking a remote base fetch as
  provisional). Ancestry and fast-forward operations ignore local replacement
  objects, branch ancestry is proven against the same captured tip SHA used by
  compare-and-swap deletion, active legacy graft files fail closed, paths with
  trailing spaces or newlines and tag/branch name collisions are handled
  safely, and the published finish receipt records cleanup state without local
  paths or raw diagnostics (#1026).
- `ticket finish` now allows PRs with zero reported checks when the PR base
  branch confirms no required checks are configured (both classic protection
  and all ruleset pages validly report none), records the `no_required_checks`
  policy evidence in readiness and the receipt, and adds `--allow-no-checks`
  for manually attesting zero checks when the policy lookup is unverified.
  Requirements from either source take precedence over lookup errors; configured
  required checks, failing, pending, unavailable, or malformed check evidence
  are never bypassed (#1031).
- `ticket checks --detail` shows the job URL, failed step name, and a bounded
  log tail (at most 12 lines / 2 KB, terminal escapes stripped) for each
  failing check; `ticket wait` attaches the same detail automatically on
  failure (#1027).
- Record local ticket finish and transition gate outcomes, with an opt-out.

Fixed:

- `ticket checks` and `ticket wait` now exit `1` on failing or unavailable
  checks and `8` on pending checks (including wait timeout), so they can gate
  scripts; skipped and neutral checks display as `skipped`/`neutral` without
  blocking readiness (#1025).
- `ticket finish --apply` pins the evaluated PR head without requiring an
  explicit SHA, and stops instead of merging a changed or unverifiable head (#1020).
- npm publishing of `@statpan/gira` now uses npm trusted publishing (GitHub
  Actions OIDC) instead of an `NPM_TOKEN` secret, which had expired and left npm
  at 3.1.3. A manual `workflow_dispatch` with `npm_tag` backfills a missed
  release (#1008).

## v4.0.0 - 2026-11-23

Version note (added after release): the major bump was taken for the
self-versioned schema v2 moves in the first breaking item; under the revised
bump rule in `docs/release-distribution.md` those alone are a minor change.
The second breaking item changed the meaning of check counts in
`finish-readiness/v1` and `finish-receipt/v1` without a schema bump, which the
revised rule ranks as major, so v4.0.0 is a major under that rule as well.
npm received v4.0.0 on 2026-12-08 (#1008).

Breaking changes:

- Goal, dispatch and PM JSON reports moved to schema v2. Goal commands:
  `goal-status/v2`, `goal-plan/v2`, `goal-plan-compact/v2`, `goal-next/v2`,
  `goal-handoff/v2`, `goal-dossier/v2` and `goal-finish-readiness/v2`.
  Dispatch packets: `dispatch-packet/v2` and `dispatch-compact/v2`. PM
  reports: `pm-work-graph-report/v2`, `pm-work-graph-compact/v2`,
  `pm-observe-report/v2` and `pm-replan-report/v2`.
  `remaining_autonomous_work` is now `null` until child discovery and status
  are complete. Use the new `known_remaining_autonomous_work` integer for a
  lower bound. Consumers that pin a v1 `schema_version` or require an integer
  must update.
- `ticket checks` and `ticket wait` JSON check lists can now include older
  GitHub Actions runs marked `"superseded": true` with state `passing`. The
  aggregate check counts in `ticket finish` readiness JSON and finish
  receipts include those rows as passing. To count current runs only, read
  the check list from `ticket checks --json` and skip superseded rows.

Changes:

- Added a declared workflow model based on Jira's workflow semantics (see
  `docs/workflow-model.md`). An optional `workflow:` block in
  `.gira/config.yaml` declares statuses with a `to_do`, `in_progress` or
  `done` category, plus transitions with conditions, validators and post
  functions. `gira doctor` validates the block. Repositories without the
  block keep the default workflow unchanged.
- With a declared workflow, `ticket start`, `ticket pr`, `ticket finish` and
  `ticket supersede` resolve each status move against the declared
  transitions and block on a missing path.
  `finish_target` lets `ticket finish` stop at a non-Done status such as a
  release queue, keeping the issue open. The new `gira ticket transition N
  --to STATUS --dry-run|--apply` command moves a ticket along a declared
  transition.
- `status`, `sprint`, `triage` and queue views now aggregate by status
  category, so custom statuses are counted correctly.
- Fixed PR readiness when one head has several separate GitHub Actions
  workflow runs (for example a re-triggered `pull_request` event). `ticket
  checks`, `ticket wait`, `ticket finish` and workflow audit now judge an
  Actions check by the newest run of the same app, workflow, event and job
  name. Older runs stay in the report marked `superseded` (shown as, for
  example, `failure (superseded)` in `--detail`). A newest failing, cancelled
  or pending run still blocks. Checks without full run metadata, or whose
  newest run is ambiguous, keep their own state, so a failed or cancelled one
  still blocks. A later completion time alone no longer clears a cancelled
  check.
- Fixed closing-keyword detection to bound keywords and match exact issue
  references.
- Fixed Goal child batch query nesting and upgraded Goal status/selection,
  planning, finish, dossier, dispatch, and PM observe/replan contracts to v2.
  Reports retain discovered identities when snapshots or operation policy are
  unavailable, expose bounded acquisition failures and completeness flags, and
  set overall remaining work to `null` until discovery and status are complete.
  Goal planning, selection, graph mutation, PM replan, and both finish apply
  paths now stop on incomplete evidence. This reporting change does not repair
  unrelated remote acquisition or policy failures.
- Added `gira ticket finish --expect-head FULL_SHA` to keep a caller-reviewed PR
  head fixed through checks refresh, merge request, REST fallback, and native
  merged-state reconciliation. The finish receipt records the expected and
  observed heads and backend pin; this guards the PR head, not the target base.
- Fixed ticket finish to honor verified current-head native or recorded review
  evidence without clearing unrelated blockers.
- Added an opt-in recorded-independent-review lane for development PRs when
  the immutable PR base enables it. Ticket status and finish now resolve every
  review policy from the exact PR base commit, including legacy `required` and
  `none` settings; a missing or unreadable committed policy blocks instead of
  falling back to local candidate config. Recorded receipts are inspectable
  operator attestations, not authenticated AI identity.

## v3.2.0 - 2026-09-29

- Added opt-in `--detail` to `gira ticket checks` and `gira ticket wait`.
  Text shows up to three recent jobs on one line. JSON keeps the full run,
  attempt, and step detail without changing readiness. `ticket wait --detail`
  prints step changes and a 30-second heartbeat on stderr; stdout stays the
  final report or one JSON object.
- Fixed `ticket status` and `ticket finish` check counts after GitHub Actions
  workflow reruns: superseded jobs from earlier attempts of the same run no
  longer block a successful current attempt. A failed current attempt still
  blocks; unavailable attempt metadata keeps the gate conservative.
- Fixed `gira ticket new` so the documented space form `--release-impact
  user-facing|internal|exempt` consumes its value before title detection,
  matching `--release-impact=<value>`. `gira new` and `gira t n` are now
  aliases for the daily ticket-creation path.
- Added automatic ticket branch selection. `gira ticket start`, `ticket new
  --start`, and `queue take` now accept `--branch auto|new|current|NAME` and
  default to safely creating from the resolved base or binding an existing
  non-base checkout. `--create`, `--current`, and `--adopt` remain compatible
  spellings on `ticket start` and `queue take`.
- Added an explicit operation-mode and delivery-policy contract. Existing
  configured repositories stay managed; unenrolled repositories are
  observation-safe for `status` and `doctor`; managed delivery, review, and
  release readiness enforcement is policy-aware and dry-run-first.
- Tiered command discovery so Assist, Managed Delivery, and Advanced
  Orchestration entry points stay distinct, and simplified essential
  operator docs around aliases, dry-run/apply, automatic branches, and
  operation modes.
- Hardened ticket and Goal safety: PR checks fail closed when unavailable,
  Goal graph apply resumes after partial failure, Goal planning diagnostics
  stay aligned with the default scaffold, `goal status` batches multi-child
  reads, template installation is symlink-safe, registry writes validate
  repository identifiers, worker lease claims serialize across processes, and
  ticket PR apply no longer regresses terminal status after merge.
- Added a release-impact contract for new tickets and linked pull requests.
  User-facing stories now carry their release decision into CI, which requires
  their `CHANGELOG.md` entry in the same PR; internal work and documented
  exemptions remain supported.
- Added an explicit, configurable ticket branch-start strategy: repositories can
  keep legacy automatic branch creation or require an operator to create a
  suggested branch, bind the current branch, or adopt an existing branch.
  Branch names are now advisory rather than globally enforced, while Gira still
  records the selected branch and rejects using the resolved base branch as a
  pull request head.

## v3.1.3 - 2026-08-13

- Fixed ticket PR base selection to honor the target repository's registered
  global repo or workspace branch policy even when Gira runs outside that
  checkout. Gira now records the policy provenance, rejects a missing configured
  remote base before mutating, and reports existing PR base mismatches with an
  explicit non-automatic remediation.

## v3.1.2 - 2026-08-07

- New repo-local workspace contracts created by `gira workspace init --scope
  repo` explicitly set `finish_review_policy: required`; existing merge and
  global contracts remain unchanged.
- Updated the public product direction for the 3.x GitHub-native Go CLI while
  preserving 2.0 materials as historical records.
- Updated the docs toolchain's explicit PostCSS dependency to 8.5.26 (and the
  lockfile NanoID to 3.3.17), reducing known audit findings. Remaining
  Vite/VitePress/esbuild docs development and build advisories have no
  compatible upstream fix yet; see #922.

## v3.1.1 - 2026-08-07

- Fixed `gira ticket start` to report a dirty worktree as an explicit
  `blocked_before_mutation` preflight result instead of an ambiguous failure.
- Fixed Goal child discovery to accept only native GitHub sub-issues or typed
  Gira relationship markers, preventing prose references from becoming work
  graph edges.
- Maintenance: recorded this repository's explicit solo-maintainer finish
  review policy without changing the default policy for new repositories.

## v3.1.0 - 2026-08-02

- Made branch naming advisory while preserving the recorded work-branch binding,
  and block unsafe reuse of stale or squash-merged local ticket branches before
  a ticket status changes. Ticket-start output now shows reuse diagnostics.
- Hardened ticket completion and checks: finish converges GitHub closure before
  optional local sync, safely skips an occupied base worktree, and recognizes a
  cancelled GitHub Actions check as superseded only by a later matching success
  on the same PR head.
- Made ticket creation report verified remote labels rather than requested
  labels after apply, with actionable permission remediation when labels are
  absent.
- Added repository-aware local review profiles for Go and Python projects,
  review-only configuration fragments, and fail-closed configuration guidance
  for ambiguous or invalid local-check configuration.
- Added a repository-configurable required finish-review policy that accepts
  only an approving GitHub review for the current PR head.

## v3.0.0 - 2026-07-22

- Added the V3 Active PM operating system for human and AI operators: typed PM
  intent diagnostics, durable evidence/assumption/decision records, compact
  profile-aware task packets, discovery and learning graphs, outcome-aware
  measurement plans, typed Goal work graphs, fingerprint-guarded replanning,
  persisted acceptance/outcome verdicts, and canonical operator, stakeholder,
  audit, and handoff views.
- Added a model-independent PM harness with shared CLI/MCP contracts, bootstrap
  receipts, conformance fixtures for one human and two AI-host configurations,
  and Doctor checks that keep protocol compliance separate from semantic
  quality.
- Added the local visual portfolio report while preserving GitHub as the source
  of truth and keeping hosted dashboards outside the CLI-first product path.
- Fixed branch reuse so recorded work-branch bindings are honored across
  configured branch strategies, bounded Draft PR finish mutations to the
  declared approval plan, and preserved delivery evidence for merged PRs with
  multiple closing references.
- Compatibility: the V3 schemas and focused MCP tools are additive; existing PM,
  Goal, ticket, and generic `gira_cli` contracts remain valid. Goal-only compile
  now uses the Goal body as intent when explicit intent is absent.
- Rollback: stop using the new PM bootstrap and focused tools, then continue with
  the prior CLI lifecycle. V3 introduces no session database, credential store,
  transcript store, or duplicate canonical report state that requires data
  migration or rollback.
- Known limitations: automatic natural-language-to-IR projection, integrated
  decision option comparison and Goal routing, portfolio-wide automatic
  measurement/replanning, and hosted presentation remain follow-up work. V3
  does not embed an LLM provider or grant implicit authority for external or
  irreversible actions.

## v2.8.0 - 2026-07-14

- Added compact Goal Plan exchange for agent workflows with
  `gira goal plan --compact-json`: the measured dry-run fixture falls from
  4,318 bytes / 1,123 tokens to 1,442 bytes / 426 tokens, while retaining
  proposal summaries, execution decisions, and payload hashes.
- Compact apply now requires the exact dry-run `--expect-plan` fingerprint and
  emits a receipt without repeating proposals; its measured fixture is 610
  bytes / 187 tokens (down from the same v1 baseline), and plan drift stops
  before mutation.

## v2.7.0 - 2026-06-22

- Added passive once-per-version update notices during normal `gira` command
  usage so users and AI agents can learn about a newer release without
  explicitly running `gira update`.
- Rate-limited passive release checks with local state and kept notices on
  stderr only so JSON stdout contracts remain parseable.

## v2.6.0 - 2026-06-22

- Added `gira update --notify-once` / `gira upgrade --notify-once` so agents
  and shell startup flows can receive one local notice per newly available Gira
  release while still relying on advisory, channel-specific upgrade commands.
- Reduced GraphQL budget pressure in frequent read paths by moving status,
  label preflight, adoption label checks, and workflow audit issue/PR scans to
  REST-first fetching with GraphQL-heavy fallbacks kept for compatibility.

## v2.4.1 - 2026-06-12

- Fixed MCP help and server metadata wording so the released MCP surface is
  described as Gira CLI parity plus focused context tools rather than a
  read-only-only server.

## v2.4.0 - 2026-06-12

- Added the `gira_cli` MCP tool so agents can execute the installed Gira CLI
  through explicit argv with the same dry-run/apply semantics, exit code,
  stdout, stderr, and GitHub-backed lifecycle evidence as direct CLI usage.
- Added the `gira_workflow_guide` MCP tool so agents can read the recommended
  conversational MCP + CLI operating loop without treating MCP as a mutation
  surface.
- Documented MCP workflow best practices for local conversational agents,
  explicit CLI dry-run/apply transitions, GitHub evidence, auth diagnostics,
  and future hosted-service boundaries.

## v2.3.0 - 2026-06-11

- Added MCP env-token authentication selection for `gira mcp serve`, preferring
  `GIRA_MCP_GITHUB_TOKEN`, then `GITHUB_TOKEN`, then `GH_TOKEN`, and finally
  local `gh` authentication when no token env var is configured.
- Added `gira mcp doctor --repo OWNER/REPO --json` so operators can inspect the
  active MCP auth mode, token variable presence, GitHub host, and next setup
  action without exposing credential values.
- Documented the MCP authentication interface boundary for local env-token
  usage, `gh` auth fallback, hosted-service OAuth expectations, and
  non-goals such as credential storage or MCP mutation tools.

## v2.2.0 - 2026-06-11

- Added the local read-only MCP server with `gira mcp serve`, exposing stable
  ticket and queue read/handoff tools over the existing Gira CLI JSON
  contracts.
- Defined the CLI/MCP parity boundary so CLI, CLI JSON, and MCP remain access
  paths to one evidence-backed Gira lifecycle rather than separate workflow
  models.
- Documented the mixed CLI/MCP operating flow: use MCP for read/context
  surfaces, CLI `--dry-run` for mutation plans, and CLI `--apply` for approved
  mutations.
- Added hosted MCP service boundary documentation that keeps managed MCP
  read-only by default and preserves GitHub evidence plus Gira receipts as the
  workflow source of truth.
- Added local agent workflow benchmark fixtures for readiness, queue,
  failed-check, review, finish-ready, and human-decision workflow decisions.

## v2.0.0 - 2026-05-29

- Stabilizes Gira as a GitHub-native control plane for AI-assisted software
  work: executable tickets, state-aware PR context, readiness reports, review
  packets, evidence-backed finish, goal mode, workspace queues, and adapter
  approval evidence now form one public product contract.
- Defines the 2.0 stable CLI surface around `ticket`, `goal`, `workspace`,
  `audit`, `stats`, Jira-primary provider diagnostics, command capability
  metadata, and dry-run/apply approval boundaries.
- Keeps hosted dashboards, UI/TUI workflows, GitLab/Forgejo providers, Notion
  integration, broad background sync, full bidirectional Jira sync, and
  Gira-native planning databases outside the 2.0 release boundary.
- Adds release-readiness documentation for the maintainer decision to tag
  `v2.0.0` after final verification and human approval.

## v1.17.0 - 2026-05-24

- Added optional issue-backed feature map commands with the short `gira feat`
  alias so operators and agents can list feature records, check feature map
  health, and inspect whether a work issue is linked to a capability.
- Added the feature map convention docs for GitHub issue-backed capability
  records, keeping GitHub Projects as visibility views and GitHub issues as the
  canonical source of truth.
- Added stable JSON contracts for `feature-map-list/v1`,
  `feature-map-check/v1`, and `feature-map-for/v1`.

## v1.16.0 - 2026-05-19

- Added milestone lifecycle commands for creating, listing, assigning, planning,
  and inspecting repo milestones without dropping to raw GitHub commands.
- Hardened state-aware ticket and PR context resolution so ticket commands can
  infer work from current branches or PRs and return actionable ambiguity
  errors when context is missing or unsafe.
- Added deterministic ticket status JSON fields for labels, milestones, branch
  binding, linked PR state, checks, review state, evidence, acceptance
  criteria, telemetry, warnings, and next actions.
- Added stateless role prompt packets for planner, implementer, and reviewer
  workers, plus reviewer packet contracts with diff references, guidance, and
  verdict schemas.
- Added finish readiness and finish receipt contracts so `ticket finish`
  previews evidence-backed completion, writes concise completion receipts on
  apply, and reports AI Delivery Telemetry warnings for agent-routed work.
- Added `gira audit drift` for workflow convergence audits across issue status,
  linked PRs, checks, evidence, and telemetry while preserving the existing
  `audit workflow` compatibility path.
- Improved action-oriented errors for missing ticket context, ambiguous
  workflow state, unready issues, and missing milestone titles.

## v1.15.0 - 2026-05-18

- Added the reviewer packet workflow with `gira ticket review`, including
  linked PR state, checks, changed files, finish readiness, evidence fields,
  and a rendered reviewer prompt for stateless review workers.
- Hardened reviewer prompts with explicit read-only behavior, actual PR diff
  inspection commands, repository-local agent instruction reminders, Gira
  workflow conventions, tool contract checks, telemetry context, and
  changed-surface test expectations.
- Added workflow convergence auditing with `gira audit workflow`, `status:done`
  normalization, and no-open-work readiness semantics for completed queues.
- Added goal-level operating model and contribution provenance support so
  planning, implementation, and review ownership can be tracked across
  human/AI work.
- Improved ticket and workspace operating UX with `ticket show` guidance,
  retry behavior for linked PR lookup after PR creation, workspace init merge
  support, adopt repo/workspace guidance, adopt issues before/after state
  clarity, project sync skip reasons, and closed epic status guidance.
- Hardened security-sensitive boundaries for generated CLI continuation
  commands, Jira API base URLs, release and site publishing workflows, review
  gate policy checks, ticket finish branch binding, workspace guardrail
  resolution, symlink-safe local writes, and branch push execution.
- Expanded test coverage across ticket lifecycle formatting, workspace routing,
  projects sync, Jira import/export and doctor diagnostics, sprint/release
  review paths, report formatters, config and repo registry paths, and
  deterministic output contracts.
- Improved public positioning and documentation for Gira's issue-to-PR
  agent workflow, business-group multi-repo workflows, release distribution,
  and canonical agent operator guidance.

## v1.12.0 - 2026-05-14

- Added Jira-primary provider workflow support across provider discovery,
  config apply, GitHub mirror issue resolution, ticket view/start by Jira key,
  transition dry-run planning, and Done transition gating on GitHub execution
  evidence.
- Added Jira provider documentation, compatibility diagnostics, and hosted
  control-plane roadmap notes for future provider health checks.
- Added `gira ticket view`, `gira ticket note`, `gira ticket supersede`,
  closure funnel stats, and stateless planner/implementer/reviewer prompt
  rendering for ticket workflows.
- Expanded GitHub issue and PR workflow templates plus canonical agent
  delegation guidance for Gira-oriented human/AI handoffs.
- Improved workflow contract test coverage, `ticket new` label preflight and
  unsupported type guidance, `ticket finish` status label normalization, and
  doctor checks for workflow policy labels and closed issue status drift.

## v1.11.0 - 2026-05-10

- Added rate-limit-aware `workspace status` operation with GitHub API budget
  reporting, bounded multi-repo fetch concurrency, per-repo status caching,
  and repo/limit/active filters.
- Added a generated managed block to the canonical agent operator skill so
  lifecycle command guidance stays in sync with command registry metadata.
- Added shared agent guidance renderers so `gira guide agent`, `gira guide
  skill`, docs-site agent guidance, and `AGENTS.md` managed blocks can reuse
  command registry descriptions without overwriting human-owned instructions.

## v1.10.0 - 2026-05-10

- Rendered the built-in ticket guide command section from the command metadata
  registry to reduce help/docs drift.
- Added a command metadata registry with a generated docs-site command
  reference and drift-prevention tests for core public commands.

## v1.9.0 - 2026-05-10

- Added full-body ticket creation support with `gira ticket new --body`,
  `--body-file PATH`, and `--body-file -` while preserving dry-run previews.

## v1.8.0 - 2026-05-10

- Added `gira workspace repos sync` to discover GitHub user/org repositories
  and update a global workspace execution repo list through dry-run/apply.

## v1.7.0 - 2026-05-10

- Added `gira setup global` to configure global-first operation through one
  dry-run/apply flow, including global defaults, workspace registry, repo
  registry, and global-only versus hybrid repo-local contract modes.
- Clarified global setup guidance so `inbox_repo` is presented as a
  backlog/intake repo, with single-repo inbox fallback called out as a limited
  convenience.

## v1.6.0 - 2026-05-10

- Prefer the OS-user global registry for default workspace config resolution
  when a matching global workspace is available, while preserving explicit
  `--config .gira/config.yaml` as the repo-local contract opt-out.
- Added global registry commands and docs for repo registration,
  repo-local contract migration, and `workspace init --scope global`.

## v1.5.1 - 2026-05-09

- Fixed `gira ticket start` guidance for open issues without `status:ready`, including actionable human and JSON next steps.
- Added a dependency security audit gate for Next.js and React Server DOM advisory floors across docs and npm wrapper build paths.

## v1.5.0 - 2026-05-08

- Added `gira audit readiness` to combine doctor checks, audit ledger health, and a Gira-first next action in one self-audit command.
- Added `gira ticket list`, `gira epic list`, and `gira workspace list` so daily issue, epic, and backlog listing no longer requires dropping to raw `gh`.
- Added multi-repository status summaries with `gira status --all` and owner discovery with `gira status --owner OWNER`.
- Clarified binary-first install guidance across direct installer, npm/bun, PyPI, uv/pipx/pip, and Homebrew channels.
- Raised the Go module baseline to Go 1.26.

## v1.4.6 - 2026-05-08

- Improved workspace project adoption help and follow-up guidance.

## v1.4.5 - 2026-05-08

- Added adoption support for existing workspace Project configuration.

## v1.4.4 - 2026-05-08

- Added `gira cache prune` to preview and remove stale wrapper-managed binary caches.

## v1.4.3 - 2026-05-08

- Added default workspace Project board setup.
- Added numberless workspace ticket routing.
- Clarified the repository execution boundary and launch positioning.

## v1.4.2 - 2026-05-07

- Fixed PyPI wrapper executions so uv and pipx installs propagate their install channel to the native `gira` binary before running `gira upgrade`.

## v1.4.1 - 2026-05-07

- Fixed `gira upgrade` channel auto-detection for uv tool installs whose `gira` executable is exposed through a symlink in the user's bin directory.

## v1.4.0 - 2026-05-07

- Added the public documentation site source and VitePress docs build for the GitHub Pages site.
- Added existing repository adoption with `gira adopt repo`, including observe, merge, and normalize strategies that preserve existing user files.
- Added numberless epic lifecycle commands so epics can be created, started, and closed without manually tracking issue numbers.
- Documented the npm install channel and added uv global tool install guidance with `uv tool install gira-cli`.
- Added `gira upgrade --channel uv` so uv installs receive the correct `uv tool upgrade gira-cli` next step.
- Kept Pages deployment non-blocking while the custom domain and Pages environment are being finalized.

## v1.3.1 - 2026-05-06

- Made `gira doctor` adoption-aware so optional Gira sample bootstrap issues no longer make existing repositories look unhealthy.
- Clarified `gira ops sync` as the canonical metadata sync command while keeping `gira sync` as an alias.
- Extended `gira adopt issues` with `--issues` list/range selection for bulk milestone and label adoption.
- Added `gira adopt issues --normalize-status` to remove active status labels from closed issues during existing-repo cleanup.
- Changed doctor local git readiness so Gira-owned audit ledger changes do not fail readiness when no user worktree changes are present.

## v1.3.0 - 2026-05-06

- Added bootstrap/workspace adoption flow polish: default `.gira/config.yaml`, conflict continuation guidance, and first branch push handling for `gira ticket pr`.
- Added `gira workspace init`, `workspace capability`, and `workspace validate` for personal or repo-bound backlog setup, permission checks, and routing readiness.
- Hardened workspace ticket routing with positional inbox ticket creation, child issue reuse, routed/done inbox status, and child issue evidence in workspace backlog JSON.
- Added `gira adopt issues` to inspect existing repository issues and explicitly apply milestone/label mappings during Gira adoption.
- Added epic support to `gira ticket new --type epic`.
- Added a Jira backend parity acceptance matrix covering backlog, epic, story, task, sprint, release, workflow, priority, owner, and blocker concepts.
- Connected sprint rollover output to ticket lifecycle evidence and prevented `status:done` tickets from being moved during rollover.

## v1.2.0 - 2026-05-06

- Added built-in `gira guide` and `gira docs` help topics for quickstart, ticket flow, agent usage, and Jira concept mapping.
- Added advisory `gira upgrade` and `gira update` aliases to check the latest release and print channel-specific upgrade instructions.
- Improved `gira projects sync` performance by reducing duplicate Project field reads and parallelizing independent Project/repo reads.
- Improved daily CLI performance by parallelizing independent GitHub reads and using the faster issue-list path for status summaries.
- Added `gira ticket finish` to complete the ticket loop with linked PR validation, draft-ready handling, merge blockers, safe merge, local main sync, and convergence reporting.
- Added `gira ticket checks` and `gira ticket wait` so linked PR checks can be inspected and waited on without dropping to raw `gh`.
- Added shorter `gira ticket` daily commands with repo inference, positional ticket numbers, and branch/PR ticket context.
- Added `gira ticket new` for repo-bound structured ticket creation with optional immediate start.

## v1.1.1 - 2026-05-06

- Fixed the npm/bun wrapper so the `gira` command can lazily download the native release binary when a package manager skips the install lifecycle script.

## v1.1.0 - 2026-05-06

- Added `gira workspace ...` for Jira-like personal backlog, inbox tickets, and repo routing before work belongs to one execution repository.
- Added `gira projects sync` as a GitHub Projects v2 visibility bridge for configured workspace issues.
- Added Project field mirroring from Gira labels: `status:*` to `Status`, `priority:*` to `Priority`, `area:*` to `Layer / workstream`, `agent:*` to `Owner / agent`, and milestone due dates to `Target date`.
- Changed closed Project item handling so closed issues stay visible as `Done` by default, with `--archive-closed` as an opt-in cleanup mode.
- Added public-release documentation and an LLM/agent runbook with the safe dry-run -> apply -> PR workflow order.
- Clarified install channels: `install.sh`, PyPI `gira-cli`, and Homebrew are published channels; npm/bun use the `@statpan/gira` wrapper when that channel is published.

## v1.0.0 - 2026-05-05

- Added Jira-style `gira ticket start|pr|status` as the default daily work facade.
- Added `gira ops` as the advanced command namespace for setup, migration, policy, audit, and raw controls.
- Added the release/versioning foundation for `gira version`, tagged release metadata, npm/bun wrapper distribution, and Homebrew tap updates.
- Added the `gira-cli` PyPI wrapper distribution for pip and pipx installs of the Go-built release binary.

## v0.1.0

- Initial preview release target for the CLI-first Gira workflow.
