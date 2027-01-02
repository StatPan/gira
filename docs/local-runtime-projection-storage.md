# Local Runtime Projection Storage

This document resolves #786 under the broader #779 API-limit and provider
boundary work. It defines where future local runtime projections, cache
snapshots, and possible SQLite files may live without turning local state into
workflow truth.

API/provider cluster role: supporting storage boundary. Start with
[GitHub API Limit Operating Model](github-api-limits.md) for the current
entry point, then use this document when deciding where cache, projections,
runtime evidence, or future SQLite files may live.

Gira should use existing storage roots. It should not create a new product home,
hidden planning database, or local source of truth for issue completion.

## Decision

Use the existing storage map:

| Root | Default | Purpose | May contain |
| --- | --- | --- | --- |
| Durable config root | `~/.config/gira` | User-owned config and registries. | Global config, repo registry, workspace registry. |
| Runtime state root | `~/.config/gira/state` unless `paths.state_root` overrides it | Private runtime evidence that may not be reconstructible. | Run manifests, prompts, event logs, optional private audit indexes. |
| Gira cache root | `~/.cache/gira` | Disposable acceleration and projections. | Workspace status cache, provider snapshots, rebuildable projection indexes. |
| Repo-local contract | `.gira/config.yaml` | Optional shared repo policy. | Branch policy, labels, template/config contract. |

The shortest rule is:

```text
provider ledger = collaboration truth
runtime_state_root = private evidence that may not be rebuildable
gira_cache_root = rebuildable acceleration
```

## SQLite Placement

SQLite should not be introduced as a default dependency for this slice. If a
future accepted requirement justifies SQLite, place it according to rebuild
semantics:

| SQLite use | Location | Rebuild rule |
| --- | --- | --- |
| Rebuildable provider projection or query index | `gira_cache_root/projections/` | Safe to delete; rebuilt from provider ledgers, repo config, and durable receipts. |
| Rebuildable workspace status index | `gira_cache_root/workspace-status/` or `gira_cache_root/projections/workspaces/` | Safe to delete; rebuilt by fresh workspace reads. |
| Private runtime evidence index | `runtime_state_root/` under a documented subdirectory such as `runs/` or a future `audit/` | Not trusted for provider completion; deletion may lose private prompts, logs, or operator-only evidence. |
| Export-consumer convenience database | Operator-selected export path | Regenerable from export inputs; not read by lifecycle `--apply` commands. |

A SQLite file under `gira_cache_root` is a projection. A SQLite file under
`runtime_state_root` is private runtime evidence or an index over that evidence.
Neither location may become the source of truth for issue status, queue
membership, PR/MR readiness, completion, or merge state.

## Snapshot, Receipt, Projection, Cache

These terms must stay separate because they carry different trust levels.

| Term | Meaning | Trust boundary |
| --- | --- | --- |
| Snapshot | A provider read captured at a known time with source metadata. | Useful for read-only reports until stale; does not authorize mutation. |
| Receipt | Durable explanation of an accepted transition, handoff, supersede, or finish. | Provider-visible Gira receipts are lifecycle evidence. Local private receipts are operator evidence only. |
| Projection | Derived state or index optimized for query speed. | Rebuildable from provider ledgers, config, receipts, and selected private runtime evidence. |
| Cache | Disposable command acceleration. | Safe to delete; never authoritative. |
| Durable runtime state | Private local evidence produced by an explicit runtime. | May be non-rebuildable, but still cannot override provider truth. |

Provider comments remain the preferred location for workflow-significant
receipts because they travel with the provider ledger. Local private runtime
evidence can explain what an agent saw or did, but it cannot silently mark a
ticket done.

## Fresh, Stale, Offline

Local projection consumers should classify reads explicitly.

| State | Meaning | Allowed behavior |
| --- | --- | --- |
| Fresh | Provider data was verified within the command's freshness window and matches required policy inputs. | May support planning and, after dry-run approval, a mutating `--apply` path. |
| Stale | Projection or snapshot exists, but freshness has expired or provider state may have changed. | Read-only guidance, warnings, and next-step suggestions. |
| Offline | Provider cannot be contacted or permissions/rate limits prevent verification. | Read-only preview only. Mutating `--apply` paths fail closed or require human inspection after provider access returns. |
| Unknown | Gira cannot classify freshness or provenance. | Treat as unsafe for mutation. |

Every `--apply` path must verify the provider facts it depends on at the point
of mutation. A local projection may reduce the number of candidate provider
objects to inspect, but it cannot replace the final provider read for labels,
issue state, PR/MR state, checks, reviews, branch trust, or closing links.

## Provider Ledger Preservation

GitHub today, and GitLab in the next provider slice, remain the collaboration
ledgers. Local storage should preserve provider identifiers and provenance
metadata rather than flattening everything into one trusted state.

Projection records should carry at least:

- provider kind, such as `github` or `gitlab`;
- repository or project identifier;
- provider object type and provider object ID;
- fetched or derived timestamp;
- source command or contract version;
- provenance level when known: Gira-controlled, reconstructed, external drift,
  or unknown.

See [External Drift And Provenance Policy](external-drift-policy.md) and
[Provider Adapter Boundary](provider-adapter-boundary.md).

## Command Behavior

Use `gira config storage --repo OWNER/REPO` to inspect the resolved roots. That
diagnostic is the user-facing place to explain where Gira stores config, state,
cache, exports, and audit surfaces.

Daily commands may use cache or projections for compact read-only output when
freshness is clear. Deep freshness, rate-limit, and projection diagnostics
belong under ops or config/storage surfaces, not as new daily root commands.

Mutating commands must keep the existing dry-run/apply boundary:

1. `--dry-run` reports what provider facts will be verified and what mutations
   are planned.
2. `--apply` re-verifies the provider facts required by the dry-run plan.
3. If provider freshness fails, `--apply` fails closed instead of trusting a
   local projection.

`gira run start` is the explicit form of this boundary for local runs. A dry run
emitted with `--json` carries the repo, ticket, role, run id, PR, head SHA, base
ref, base SHA, and work directory. Passing that document back with
`--from-preview FILE` on `--apply` compares the fresh live binding and the
resolved physical work directory against it; any difference fails closed with
`run start preview mismatch` before a run directory, manifest, prompt, or
process is created.

### Local binding verification

Remote PR identifiers do not cover the local checkout or private storage
paths. Pass `--verify-local` with the dry run to add a `local_binding` object
(`gira-run-local-binding/v1`) to the preview JSON. It records the resolved
physical work directory, the work directory's git HEAD and top-level path, a
SHA-256 digest of tracked changes relative to HEAD, the resolved path, content
digest, and existence of every applicable `AGENTS.md` found upward from the
current directory and from the work directory (not only the nearest one), the
physical state root and runs directory, and a SHA-256 digest of the generated
prompt. A git work directory with a commit is required; the state root itself
may not exist yet.

On `--apply`, a preview that carries `local_binding` is always enforced, and
`--verify-local` requires `--from-preview` plus a preview with that binding.
After the final handoff lookup and before a run directory is allocated or any
prompt, manifest, or process is created, Gira captures the current binding and
refuses with `run start local binding mismatch` when the work directory HEAD,
tracked changes, `AGENTS.md` path/content/existence, prompt, physical state
root, or physical runs directory differs. The tracked diff is read from the
repository top level with explicit config-independent options and command
configuration overrides (including `diff.context`, `diff.algorithm`,
`diff.relative`, prefix, and submodule presentation) and ignores inherited
`GIT_*` environment overrides; unmerged index entries fail closed, and tracked
entries carrying assume-unchanged or skip-worktree index flags fail closed
because git diff can hide their edits.
State-root paths are resolved physically before lexical normalization,
including after `~` expansion, so symlink retargeting, a missing component
before `..`, and a state-root or runs retarget are rejected. Existing
components of a resolved target must be directories, so a file component
before `..` cannot be traversed. Instruction files must be regular files; each
is opened nonblocking on Unix, checked for stable identity and content, and
the instruction snapshot is read before the git and storage snapshots and
verified again before the binding is returned. A HEAD, tracked-file, instruction-file, or
storage change made during capture therefore fails instead of being hidden.
The tracked diff is computed against the captured HEAD commit and binds both
worktree changes and staged index changes, so restoring working-tree bytes
after staging does not hide an index change; the persisted binding digest also
includes a direct hash of tracked entry contents, tracked worktree metadata
(size, mode, modification and inode change times, excluding access times), and
initialized submodule HEADs without raw index stat-cache bytes, so a same-size
tracked edit hidden from git by stat-cache settings or a metadata-only change
such as an mtime rewrite is still detected between preview and apply. It explicitly disables submodule ignoring,
forces short submodule output regardless of `diff.submodule`, and fails closed
on dirty submodule working trees whose different contents would otherwise
share the same dirty marker; dirty submodules, including renamed submodule
records, are identified from structured `git status --porcelain=2` metadata
rather than arbitrary patch text. After the final git subprocesses, the
capture rechecks HEAD directly from the git directory files, rehashes the git
index, tracked entries, tracked worktree contents, and initialized submodule
indices without spawning git, and revalidates the physical state root, runs
directory, and workdir identity; instruction files are then rechecked again
after that direct scan, and tracked worktree metadata (size, modification and
inode change times, excluding access times), initialized submodule HEADs, plus
main and initialized submodule index bytes is captured before the final direct
content scan and rehashed after the final instruction scan; the initial
persisted binding metadata comes from the same single scan used for the
persisted digest and is rehashed at the end, so a commit, submodule HEAD move
to another same-tree commit, tracked edit made during the final git queries,
an untracked instruction edit during the direct scan, a metadata-only edit
during the final direct scan or between the persisted metadata and consistency
scans, or a tracked or index-only edit during the last instruction scan cannot
return a stale binding. Final pointer checks re-resolve the original workdir
expression, not only the resolved physical path, so retargeting a workdir
symlink during capture fails closed. The CLI preserves the original workdir
expression through preview validation and passes it to the pre-write capture,
so retargeting a CLI workdir symlink during capture cannot slip past using an
already-resolved physical path.
Uninitialized submodules keep their gitlink entry without failing the binding;
the persisted binding digest includes tracked worktree metadata and
initialized submodule HEADs but excludes raw main and submodule index
stat-cache bytes.
Allocation and manifest paths use
the verified physical runs directory rather than re-resolving the symlink;
storage directories are created and opened component by component without
following symlinks, using search-only directory handles where supported, and
run allocation, prompt/manifest writes, manifest updates, and prompt/log opens
are performed relative to verified directory handles. On Unix, the result
file is created exclusively through the verified handle and a small Gira
supervisor process keeps a descriptor to that result inode open while it
launches the resolved executor. Because executors such as codex open their
output path with `O_NOFOLLOW` and reject multi-link files, the launcher creates
a private single-link output file in a hidden sibling directory of the anchored
run directory and passes that directory handle to the supervisor. The
supervisor verifies the entry is a regular single-link file without blocking on
nonregular replacements, gives the executor its regular pathname, verifies on
exit that the entry still names the originally created single-link file, copies
the bytes into the still-open reserved result inode, and removes the private
output directory. Executors must open and write the supplied path in place;
publishing by atomically renaming a replacement over that path, or replacing it
with a symlink, hard link, or nonregular file, is rejected. If the transfer
fails, the supervisor logs the failure, abandons the reserved result entry by
removing an identity-matching reservation or truncating the held inode so
partial ordinary output cannot be finalized as completed, and returns a
nonzero status; the error log and exit status distinguish transfer failure
from a genuine no-output exit. The launcher retains the private directory and output-file handles and passes
their identities to the supervisor, so replacing the private directory or file
before supervisor startup is rejected and the replacement contents are
preserved; the supervisor retains its own source-file descriptor through
transfer and cleanup so unlinking and recreating the output pathname cannot
reuse the original inode, and verifies the reopened entry is a regular
single-link matching file of the expected size before rereading at most one
byte beyond the expected length. The initial copy is likewise bounded to one
byte beyond the expected size so a growing or continuously appended source
cannot extend the transfer indefinitely. Startup, publication, or post-start
verification abort removes a matching launcher-owned private output directory
and any supervisor-transferred result even if the supervisor was killed before
its own cleanup. Before copying into the reserved result, the supervisor
creates a hidden pending-transfer marker in the run directory; a successful
transfer verifies the byte count, re-reads and rehashes the source entry to
reject truncation or background changes during transfer, syncs the reserved
result to surface writeback errors, verifies the destination entry still
matches the validated source digest, records the reserved result identity and
validated digest in a hidden completion marker that result inspection checks
after commit, and removes the pending marker. A committed completion marker
must contain both identity and a valid digest; an existing truncated or empty
marker is rejected rather than treated as digest-free, and a missing result
with a nonempty committed marker is rejected while a matching empty-digest
marker still permits genuine no-output recovery. A reserved entry that
is zero bytes after a nonempty transfer is rejected rather than finalized as a
genuine empty result: the empty-output cleanup path accepts only the validated
empty digest. Ordinary held-descriptor cleanup likewise requires the validated
empty digest before removing an empty reservation, confirms the entry is
actually absent before clearing its marker, and rejects incompatible marker
evidence before removing a zero-byte reservation, so a committed nonempty
result truncated to zero is reported rather than silently discarded. Removing
the pending
marker is the transfer commit point: a completion marker left alongside a
pending marker after supervisor termination is still treated as incomplete.
A supervisor that successfully abandons a failed transfer removes the
identity-matching partial reservation or truncates the held inode, clears the
completion marker before the pending marker and stops before the pending marker
when completion-marker cleanup fails, and exits nonzero; failed cleanup or an
interrupted transfer after an abrupt supervisor exit leaves the pending marker.
If pending-marker acquisition itself fails, the supervisor abandons only its
reserved result and leaves existing transfer markers intact.
Startup abort
abandons only the reservation and removes transfer markers separately through
the descriptor-checked cleanup using the original pinned marker identities. An
interrupted commit of an empty ordinary output, including one where the empty
reservation is already absent, is recovered by removing only its matching
empty-digest completion marker so external completion can publish a new result
that later status refresh accepts. While the pending
marker remains, result inspection treats the run as non-completed, terminal
refresh or manual locked completion removes only an identity-matching partial
reservation, its seal, and transfer markers, and the run is recorded as exited
without promoting partial bytes to completed; a fallback truncates the held
inode when quarantine removal restores a partial reservation and it cannot be
inspected. If process liveness changes between external completion's initial
refresh and its completion check, completion re-refreshes under the run lock
so terminal transfer reconciliation sees an exited state before accepting an
external result. Ordinary running manifests without a recorded process binding
remain eligible for external completion after both executor and supervisor
liveness bindings are checked. External completion dry-run previews eligibility
without removing a pending marker, partial result, seal, or markers, clears an
obsolete projected reservation identity, and reports the proposed digest for
both interrupted transfers and eligible empty ordinary reservations; dry-run
also refuses a projected state that apply would reject because a stale or
unrecoverable transfer marker would remain;
verified-storage runs reject external completion before any reconciliation;
only an eligible apply performs the cleanup. Verified seal or completion-marker finalization errors
are logged with a nonzero supervisor exit status instead of reporting success.
Two residual filesystem limitations remain: the executor receives an absolute
private output pathname, so renaming the physical runs parent directory before
the executor opens that pathname makes the write fail although the retained
handles still clean up safely; and an external supervisor kill after the
launcher has released its private output handles and before supervisor cleanup
can leave the hidden private output directory behind.
A launcher that does not forward extra descriptors still writes output, and
replacing the run directory or result pathname with a symlink cannot redirect
or replace the result write. The verified workdir is similarly opened through a
directory handle before allocation and passed to the supervisor, which checks
the workdir path still names that directory and uses the descriptor path for
the child's working directory and matching `-C` argument, so swapping the
checkout path after verification cannot redirect execution. The supervisor
acknowledges the actual executor start back to the parent before the run is
reported started, so a failure to launch the executor is returned
synchronously instead of being hidden behind a shell exit; an acknowledgement
timeout kills the supervisor process group. Result cleanup and startup abort
first quarantine the result directory entry by atomic rename, verify the
quarantined entry against the still-open reserved descriptor by identity and
size, and only then unlink the quarantine entry, so a replacement installed
during validation or after startup is not removed. After the executor exits,
the supervisor removes an empty result reservation by the same quarantine
check; for a nonempty result it syncs the reserved descriptor and writes a
hidden result seal containing the result inode identity, size, and SHA-256 in
the run directory. Verified executor manifests mark the running manifest as requiring a
supervisor seal; status refresh, collection, receipts, and completion verify
that seal before accepting a nonempty result once the executor has exited, and
a missing seal fails closed rather than accepting an unsealed same-inode
rewrite. The seal records the executor's exit code, and a nonempty result from
an unsuccessful executor remains sealed for integrity but is never promoted to
completed: refresh records the failed exit and status, and result reads refuse
it rather than consuming a partial verdict. For finalized output, result
inspection requires the seal based on the bytes actually read and refuses any
size change between the pre-read and post-read stat, so a same-inode write into
an empty reservation after the initial stat cannot pass as unsealed output;
while the recorded process is still live, status tolerates output growth and
defers final content inspection until exit. A same-inode rewrite after
supervisor exit and before the first refresh is therefore rejected instead of
becoming the authoritative verdict, and `run complete` refuses to record an
external result for a seal-required verified run instead of publishing a
manifest its readers would reject. Manual completion also rejects a malformed
or leftover supervisor seal before writing and rechecks that condition
immediately before manifest publication, so a stale seal cannot make the
published completion unreadable. Result collection requires completed status,
so partial output from a still-running ordinary executor is not returned. Verified prompt intake reads and checks the prompt digest once, then
serves the executor from a private unlinked snapshot descriptor so rewriting
the prompt inode after verification cannot change stdin. Verified event and
stderr logs are created exclusively and retained as descriptors so pre-existing
or hard-linked log destinations fail closed, and the executor executable is
resolved through `exec.LookPath` to an absolute regular path and validated
during preflight before verified storage is allocated. Verified executor
processes also drop inherited `GIT_*` repository-selection variables.
Platforms whose executor prerequisites are unavailable fail verified `--exec`
preflight closed before any write. The
non-Unix storage fallback uses `os.Root` handle-relative operations, checks
opened directory identity against the inspected component, and rejects
symlinked components; its manifest transition lock uses a hidden
`.gira-run.lock` file with an exclusive Windows `LockFileEx` lock, and other
non-Unix platforms fail closed rather than running unlocked transitions. Replacing a verified storage pathname with a symlink after capture
therefore cannot redirect private writes. An unchanged existing runs symlink
is valid because the binding records its physical target, and a verified run
started through that symlink can be completed through the same state root.

Run completion requires a safe run ID (rejecting `.` and `..`), matches the
manifest directory name, opens files nonblocking through no-follow handles and
requires regular files, and unmarshals the entire manifest so trailing data is
rejected. Run selection opens the physical runs directory and each run directory through
verified no-follow handles, enumerates and reads entries through those pinned
handles, verifies the runs-directory pathname still names the handle, reads
`manifest.json` through the run handle, retains only the current best
candidate's run-directory handle, and propagates descriptor exhaustion instead
of silently skipping candidates. It normalizes
the selected manifest's paths to the selected physical run directory rather
than trusting stored absolute paths. Status refresh, result collection, and
receipt generation keep that handle open and verify the path still names the
pinned directory, and status refresh verifies it again after acquiring the
directory lock, so renaming a run directory or deleting and recreating it at
the same path (even with inode reuse or during lock contention) is rejected;
status refresh rereads the persisted manifest under a directory lock and
checks repo, ticket, and run ID before writing, completion, receipt
persistence, and the launcher transition take the same lock, and collection
refuses an empty result reservation. Ordinary non-verified manifests lock the
run directory path for the launcher transition, and the launcher reloads the
persisted manifest under that lock so a concurrently completed run is refused
instead of overwritten with stale prepared state.
Completion rechecks after acquiring the lock that the held run-directory handle
still matches its physical pathname and that the accepted manifest path still
resolves there. Receipt generation persists a refreshed completion identity and
digest through the locked path before posting a receipt. The `--exec` launcher
transition verifies the allocated run-directory pathname against its held
handle, holds that lock across manifest reload, local-binding recapture,
process start, and running-manifest publication, refuses to start a run already
marked completed, and publishes the running PID and recorded result identity
before releasing executor ownership; ordinary manifest updates replace the
file atomically instead of truncating it, so a failed publication leaves the
prepared manifest readable; publication failure kills the process group and
aborts an empty reservation. On Windows the launcher starts the executor
suspended, assigns it to a job object, and only resumes it after ownership is
established; job creation, assignment, or resume failure aborts the launch
before executor code can run, and rollback terminates the job and immediate
process rather than scanning potentially unrelated descendant PIDs. An existing result entry, including an empty reservation, is
reported consistently by completion dry-run and apply so concurrent completion
cannot displace an active executor's reservation. Verified executor manifests
record the reserved result file's filesystem identity via handle-based identity
on Unix and Windows; completion and completion-refresh manifests persist both
that identity and the result content SHA-256, and status, collection, receipt,
and completion refuse a result pathname whose identity or persisted digest
differs, so replacement regular files or same-inode rewrites cannot be
consumed. Refresh checks executor liveness before inspecting the result, keeps
partial nonempty output in running state while the process lives, and records
the final digest and a missing result identity only after exit. For reviewer
runs, refresh and external completion also inspect an existing `events.jsonl`
and mark the run `not_reviewed` instead of `completed` when it contains no tool
execution item; already completed reviewer manifests are downgraded on the
next refresh, and receipt generation refuses `not_reviewed` runs. A missing
event log does not trigger this downgrade because external completion has no
local tool trace to inspect. The run status next step directs the operator to
start a new reviewer run, without changing the recorded verdict or retrying
automatically. Before taking the `--exec` transition lock, the launcher binds
the physical run directory handle and its launch-time identity, locks and
reloads through that same anchored directory, and opens the prompt, event log,
stderr log, and published manifest through that pinned handle. Run paths and
executor command arguments are rebound to the physical directory so symlink
retargeting cannot redirect result output. Where descriptor path support is
available, the launcher reserves the ordinary executor's result file
exclusively through that pinned directory handle, records its identity in the
manifest, creates the private single-link executor output directory, and
launches the executor through a supervisor that keeps the result descriptor
open for the executor lifetime, transfers the executor's private regular output
file into that reserved result inode, and removes an empty reservation under
the transition lock without writing a verified result seal, preserving ordinary
completion classification while wrapper processes that drop inherited
descriptors cannot break result delivery. Abort, startup failure, and
publication failure remove the launcher-owned private output directory even if
the supervisor is killed, and rejected transfers abandon any partial reserved
result instead of publishing it. The supervisor
reports the actual executor PID and process identity in its startup
acknowledgement, and that executor PID is published and watched instead of the
supervisor PID so direct termination targets the executor. The supervisor PID
and process identity are persisted in the running manifest, and every refresh
path treats the run as live while either the executor or its supervisor process
probe reports live, including a recorded supervisor PID whose process identity
could not be captured, so manual status, receipt, and external completion
cannot mistake verified supervisor seal finalization for a missing seal. While
the supervisor is live, a seal published or an empty verified reservation
removed during an unfinalized result read keeps the run in the running state
rather than failing manual refresh; strict seal equality, entry identity, and
finalization checks apply once the supervisor has exited. Renaming the physical run directory and installing a replacement cannot
redirect result writes; empty reservations are removed by the supervisor under
the run-directory transition lock, or after an abrupt termination by the
watcher or manual locked status refresh only when the entry still matches the
reserved identity and zero size, so external completion remains available
while replacement result entries fail the recorded identity check instead of
being finalized. Dry-run external completion previews an eligible zero-byte
reservation cleanup without removing the reservation or changing the manifest;
only apply performs the cleanup. Platforms without descriptor paths retain
the rebound pathname fallback, where renaming the physical run directory and
installing a replacement during execution can still redirect later
pathname-based result writes. Manifest publication revalidates
the bound path and identity before rename; a binding mismatch aborts before the
executor starts or the manifest is published. After publication the launcher
starts a detached internal exit watcher bound to the physical manifest path,
run-directory identity, run ID, repository, ticket, executor PID, process-instance
identity, launch-time reserved result identity, launch-time seal requirement,
and launch supervisor PID and process identity. It waits for both the executor
and the launch supervisor to exit before refreshing, so supervisor finalization
such as verified seal publication completes first; then it refreshes and
persists the exact manifest without requiring a later status, receipt, or
finish command, so completed and zero-tool reviewer runs leave `running`
promptly and runs directories symlinked at launch still resolve to the bound
physical directory; existing lazy refresh remains available. The watcher writes
only while the directory identity and freshly reloaded run binding still match
the launch binding, including the launch-time reserved result identity, seal
requirement, and supervisor binding, and the run remains running, so it leaves
already completed, externally completed, replaced, or rebound runs untouched.
Before terminal reconciliation removes a partial reservation, seal, or transfer
markers, the watcher revalidates the bound directory path and identity and
requires the persisted manifest bytes to match the originally inspected
manifest, repeats that validation after the transfer inspection's liveness
probe and immediately before each destructive cleanup step, validates seal
removal against the descriptor identity whose contents were validated instead
of reopening the pathname, and checks each expected transfer marker identity
before removing it, so a manifest rebinding or marker replacement during that
probe or cleanup cannot let reconciliation delete a rebound run's reservation
or newer marker. Recovery removes the completion marker before the pending
marker so an interruption between removals leaves the pending recovery marker
instead of a stale completion marker, and stops before the pending marker when
completion-marker cleanup fails; supervisor abandonment follows the same order.
External completion refuses to publish
if any transfer marker remains after recovery. Manual locked status refresh uses the same locked revalidation
before destructive cleanup, retains its result inspection snapshot, verifies
manifest bytes and the selected run path before rename, and revalidates
terminal result evidence before publishing so a late result cannot be hidden
behind a stale exited manifest. External completion uses the same checked
manifest-bytes and run-directory validation before each destructive recovery
step and before publishing its completion manifest, rechecks transfer marker
absence after final result verification so a marker introduced during guard
validation cannot escape publication checks, and empty-reservation
cleanup keeps its inspected descriptor open through removal so inode reuse
cannot redirect deletion. A launch acknowledgement failure stops and
waits for the supervisor process tree before aborting the reserved result.
Immediately before the manifest rename it revalidates the bound path and
identity, rejects a manifest whose recorded manifest or result destination no
longer resolves to the bound run directory, rejects a manifest whose result
identity or seal requirement was dropped or changed, rejects a manifest whose
bytes changed during refresh, and for terminal status revalidates result
presence, identity, exit state, and content digest so a replacement or deletion
between inspection and publication is refused. Result inspection checks the
directory entry still identifies the inspected inode after reading and
rechecks the supervisor seal after the result read; terminal publication
rechecks the manifest bytes again after result validation so a concurrent
terminal manifest cannot be overwritten. An
indeterminate process probe is treated as still running so transient inspection
failures cannot finalize a live executor,
while a Darwin zero-length process lookup reported as EIO counts as exited only
after a separate existence probe confirms the process is gone. A watcher spawn
failure or unavailable process identity after publication is reported on the
start command's stderr without stopping the already-started executor, and
watcher refresh failures after startup are appended to the run's stderr log;
manual `run status` refresh remains the fallback. The launcher
records a platform process-instance identity with the running PID, and liveness
checks compare that identity so a zombie process (including one under an init
that does not reap) or a reused PID is treated as exited instead of blocking
completion indefinitely. On Windows, failed-launch rollback terminates the
whole executor process tree through a job object with a descendant-scan
fallback rather than only the immediate child. Already
completed legacy manifests without identity or digest are also inspected so a
receipt or status transition establishes and persists those ownership fields
instead of allowing repeated receipts to consume different rewritten verdicts. Completion creates the result
exclusively, records its identity and digest, syncs and closes it before
publishing, keeps a guard descriptor open over the same inode, checks the
guard content digest before revalidating the directory entry, repeats both
checks immediately before manifest rename, and on rollback removes only the
result entry that still matches the created descriptor's identity, size, and
content digest (using atomic quarantine on Unix and handle-relative
link-based restoration on the non-Unix fallback); rollback preserves and
reports a same-inode edited or replaced result instead of deleting it. The
manifest is replaced with a newly created file rather than truncating a
potentially hard-linked inode. Completion reuses its pinned physical
run-directory handle for legacy lexical state-root symlink manifests,
including running manifests whose launcher exited without output, so refresh
does not fail by re-traversing the accepted symlink. While a running manifest
still names a live PID, partial nonempty result output keeps the run running
without persisting an early digest; only an exited process marks the result
completed and records its final SHA-256. Before `--exec` starts a verified
executor, the launcher rereads the manifest under the transition lock, refuses
a completed run, and recaptures the full local binding so changes made while
waiting for the lock prevent execution. Completion rollback always verifies
the created result by identity, size, and content digest, including before a
guard descriptor exists, so a concurrent append or same-inode rewrite is
preserved instead of deleted, and publication verifies the guard digest both
before and after path entry revalidation and repeats both immediately before
manifest rename. It accepts only exact
independently constructed path spellings: physical runs paths, current
lexical paths, or a verified legacy lexical state-root spelling whose symlinks
still resolve to the selected physical state root and runs directory, and
rejects symlink-plus-`..` spellings that clean to a canonical path but
resolve elsewhere. A preview without `local_binding` keeps the earlier
remote-binding behavior.

External copy checks can reuse the same logic by importing
`github.com/StatPan/gira/pkg/runbinding` (`Capture`, `Validate`, `Compare`, and
`ResolveTargetPath`) and comparing their isolated copy with the preview's
`local_binding`; set `CompareOptions.IgnorePrompt` when only local copy state
is being compared. Health-style harnesses that only invoke the CLI can run
`gira run start ... --dry-run --verify-local --json` against the isolated copy
to obtain the binding with the same implementation.

## Non-Goals

- no SQLite schema in this slice;
- no migration from current cache files;
- no provider adapter implementation;
- no hosted control plane;
- no local database as source of truth;
- no offline mutation mode.
