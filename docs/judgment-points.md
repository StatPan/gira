# Judgment Points

A judgment point is executable code that returns pass or fail for a named
question. A completion claim in prose is not a judgment point. This page lists
the judgments Gira already enforces, when they run without a human asking, and
the failures they have actually caught.

Two groups are kept separate on purpose:

- **Recorded catch**: the judgment has failed on real work and the failure was
  fixed or deliberately waived.
- **Guard, no catch yet**: the judgment is executable and has fixtures or
  negative controls, but it has not caught a real defect since it was added.
  It is still useful, but it is not evidence that the product works.

## Recorded Catches

| ID | Judgment | Code (a) | Pass condition (b) | Fail condition (b) | Automatic trigger (c) | Recorded catch (d) |
| --- | --- | --- | --- | --- | --- | --- |
| J2 | A started ticket must not leave a partial issue behind | `internal/gira/ticket_new.go` `preflightTicketNewStartWorktree`; `gira ticket new --start` | Worktree is clean before issue creation | Any `git status --porcelain` output blocks before creation | On demand: `ticket new --start` | First-run QA: a dirty checkout refused the start and created no issue |
| J3 | A ticket start must not silently borrow another ticket's branch | `internal/gira/work.go` `StartWorkWithOptions` cross-ticket guard; `gira ticket start` | In automatic branch selection, the current branch is the base branch or belongs to the same issue | In automatic selection, a checked-out `issue-N-*` branch for another issue is refused unless `--current` or `--branch new`; an explicit `--branch issue-OTHER-*` adoption is a deliberate bypass | On demand: `ticket start` | QA: the cross-ticket branch was refused with no mutation; `--current` then bound it explicitly |
| J4 | A PR is not finish-ready until linkage, checks, and review evidence agree | `internal/gira/pr_readiness.go`; `gira ticket status`, `ticket review`, `ticket checks`, `ticket finish` | No blockers in `pr-readiness/v1` | Missing closing link, draft, base mismatch, pending or failing checks, or required review | On demand: any PR-lifecycle command | This repository's own PR: checks blocked while CI was pending, then the review blocker remained until the independent review finished |
| J7 | Workspace repositories must exist before config is written | `internal/gira/workspace_init.go` `ValidateWorkspaceInitRepos`; `gira workspace init` | Every inbox and execution repo resolves with `gh repo view` | Any inaccessible repo aborts before writing config | On demand: `workspace init` | QA: a missing repository was rejected instead of being written into the workspace contract |
| J10 | Generated docs must match the renderer output | `internal/gira/docs_contract.go`; `gira ticket ...` renderer tests; `sh scripts/check-docs-contract.sh` | Regenerated files are byte-identical to tracked files | Any diff fails the generated-docs check | CI on docs changes; local docs contract | Earlier work, merged separately: adding command metadata failed the exact-match test until the generated reference was refreshed |
| J12 | The operator skill must stay within its context budget | `internal/gira/token_budget_test.go` `TestAgentContextBudgetBaseline` | At most 3,650 tokens and 14,250 bytes | Any excess fails the Go test | CI on Go changes; docs contract on docs changes | Earlier work: the skill exceeded the old 3,545-token cap; committed revisions after the fix measured 3,577 and 3,584 tokens |
| J13 | Every registry command must carry complete adapter metadata | `internal/gira/command_registry_test.go` `TestCommandCapabilitiesCoverAdapterClasses` | Every spec has a tier, docs, capability class, and JSON support | Missing metadata fails the test | CI on Go changes | During the separate command-reference change, `mcp doctor` failed before its JSON support case was added |
| J15 | The Go test suite must pass | `go test ./...` | Exit code 0 | Any failing or uncompilable test | CI on Go changes; every full run | Earlier work: broken edits and stale expectations failed the suite before commit |
| J16 | Go files must be formatted and vet-clean | `scripts/check-go-static.sh` | `gofmt -l` is empty and `go vet ./...` exits 0 under the go.mod toolchain | Any listed file or vet diagnostic | CI on Go changes | Added now: it caught unformatted `internal/gira/agent_prompt_test.go` locally, then CI's Go 1.26 toolchain caught `internal/cli/cli_test.go`; the gate now pins the go.mod toolchain so local and CI agree |

## Guards Without A Recorded Catch Yet

These are executable, but they have no real failure history. Each entry states
what would count as a catch and what evidence is kept until then.

| ID | Judgment | Code (a) | Pass condition (b) | Fail condition (b) | Automatic trigger (c) | Evidence until a catch (d) |
| --- | --- | --- | --- | --- | --- | --- |
| J1 | A ticket is ready for handoff | `internal/gira/ticket_readiness.go` `EvaluateTicketReadinessWithPolicy`; `gira ticket status --json` | `readiness=ready`, no error findings | `needs-refinement`, error findings, or closed/unknown state | On demand at handoff entry | Readiness fixtures for missing goal, scope, acceptance, labels, doctor impact, and evidence; live first-run QA findings |
| J5 | Finish must be bound to the reviewed head | `internal/gira/ticket_finish.go` `buildWorkFinishReadiness`, `--expect-head`; `gira ticket finish` | `finish-readiness/v2.ready=true`, blockers empty, observed head equals the pinned head before and after merge | Any blocker, readiness false, or head drift blocks the merge | On demand: `ticket finish --dry-run` and `--apply` | The pinned head was verified before and after merge; no head-drift catch has occurred yet |
| J6 | A repository is ready to operate | `internal/gira/doctor.go` `BuildDoctorReport`, `doctorReady`; `gira doctor` | No check has status `fail` | Any enforced or environment check fails | On demand: `doctor` | Live QA replay on a managed repo returned READY after the closed-work rule was corrected; fixtures cover each check |
| J8 | A release is ready to ship | `internal/gira/review_gate.go` `BuildReleaseReadiness`; `gira release readiness` | No blocking PRs, and no blocker or must-fix issues under managed policy | Any blocking PR, blocker issue, or must-fix issue | Manual before release | Command output attached to the release record; release packaging smokes run in CI. It is not in CI because it judges live main state, not the pull request under test |
| J9 | Lifecycle state must be internally consistent | `internal/gira/operational_contract.go` `ValidateWorkStatusContract`; `scripts/check-operational-contract.sh` | No contract findings | Inconsistent checks, PR numbers, next actions, or finish evidence | CI on Go changes via `go test ./...` | Contract fixtures reject impossible state combinations |
| J11 | Docs links, analytics, and the site build must be valid | `scripts/check-docs-links.mjs`, `scripts/check-docs-analytics.mjs`, `scripts/build-docs-site.sh` | No broken internal links, exactly one guarded loader per page when enabled and zero when disabled, build exit 0 | Any broken link, loader-count violation, or build failure | CI on docs changes | Link and analytics fixtures; production loader was verified once by hand |
| J14 | Every public `gira --help` command must be indexed | `internal/gira/command_registry_test.go` `publicCommandCoverageError` | Every public root command has a spec or recorded alias and the expected tier | Missing spec, wrong tier, or missing alias | CI on Go changes | The defect class was measured before the gate (17 public commands missing); `TestPublicCommandCoverageRejectsMissingSpec` proves the gate fails on a missing spec |
| J17 | The deployed docs site must be reachable with the expected title | `scripts/check-docs-deploy-smoke.sh`; docs deploy workflow | The final response contains `<title>Gira</title>` within the retry window; worst case about 175 seconds with the configured 12 attempts, 10-second request timeout, and 5-second delay | Missing page, wrong title, unreachable origin, or no success before retries end | Automatically after every docs deployment | Negative controls prove the checker rejects a bad page and a missing page; no production failure yet. It verifies reachability and title, not that the bytes are from the newest deployment |
| J18 | Release artifacts must install and report the expected version | `.github/workflows/release.yml` install, npm, PyPI, checksum, and cache smokes | Installed binary reports the release version and exact commit; checksum mismatch is rejected | Any version/commit mismatch, accepted corrupt archive, or cache plan mismatch | Release build workflow | Workflow logs. No publishing failure has been caught since these checks were added |
| J19 | Known vulnerable dependency ranges must be rejected | `scripts/check-security-deps.mjs` | No configured vulnerable range intersects a manifest | Any intersecting range or unevaluable range | Docs build when Node manifests change; npm tests | The check currently covers Node manifests only; Go modules rely on `go test`/`go vet` and review. It has no recorded catch |
| J20 | A user-facing release impact must carry a changelog entry | `scripts/check-release-notes-contract.sh` | No release-impact marker, or a valid marker whose user-facing change includes `CHANGELOG.md`, or an exempt marker with a reason | Invalid impact, missing changelog entry, or missing exempt reason | Every pull request | Workflow logs; no recorded pull-request failure yet |
| J21 | The local review gate must not report ready when its profile is missing or a check fails | `internal/gira/quality_gate.go` `RunQualityGateAt`; `gira review gate --local-exec` | Every configured local check exits 0 | Missing profile, failed check, or default no-local-execution mode | On demand, or a caller invokes `--local-exec` | Profile and failure fixtures exist; no recorded production catch. The default gate deliberately returns not ready rather than execute code |
| J22 | Scripts and cross-compiled targets must be syntactically valid | `.github/workflows/release.yml` shell and Node syntax checks, cross-compile step | Every checked script and target exits 0 | Any syntax error or compile failure | CI on script or Go changes | Workflow logs; no recorded catch for the syntax steps yet |
| J23 | A reviewer run receipt must bind to the current PR and a distinct reviewer execution | `internal/gira/review_receipt.go` `BuildReviewReceiptReport`; `internal/gira/run_review_activity.go`; `gira run complete`; `gira run receipt`; `gira run status`; `internal/gira/finish_review_policy.go` gate loading | Completed reviewer run with recorded tool activity when an event log exists; run-recorded head/base equal the current PR; base config in recorded mode; `config/independent-review-gate.v1.json` readable at the PR base with the recorder and base branch allowlisted; trusted PR binding; distinct reviewer and implementer run identities (the GitHub account may be the PR author); posted review pinned to the reviewed head; valid GO/BLOCKED shape | Missing result, incomplete run, reviewer run whose existing event log has zero tool executions (`not_reviewed`), missing or mismatched run binding, missing or invalid base gate file (including duplicate JSON keys), non-recorded policy, recorder or base not allowlisted, ambiguous PR binding, identical reviewer and implementer run, completion overwrite or cross-root write, contradictory verdict or override, pinned-commit mismatch, or malformed receipt | On demand; `--apply` posts one COMMENTED review pinned to the head | Tests cover author-recorded receipts, zero-tool reviewer reclassification and receipt refusal, gate-file precedence and fail-closed cases including duplicate/escaped keys, main-base acceptance, stale head, allowlist rejection, conflicting verdicts, pinned-commit mismatch, single-winner concurrent completion, existing-result preservation, cross-root path rejection, and finding resolution; live receipt-less block observation is recorded on the enabling ticket |
| J24 | Finish must not judge review policy from a stale base commit | `internal/gira/finish_review_policy.go` `finishReviewBaseFreshness`, `readBaseTipSHA`, and `finishReviewEvidence`; `gira ticket finish` | The PR base commit equals the current tip of its base branch before any policy is evaluated, before a draft PR is marked ready, and again before merge dispatch | Base tip differs (`review_policy_stale_base`) or is unreadable (`review_evidence_unavailable`) | Every `ticket finish` and pre-merge revalidation | Tests cover stale-base blocking under recorded and `none` policies, stale bases with invalid policy metadata, stale draft PRs with no mutation, both SHAs in evidence, fresh pre-merge evidence replacing earlier success, and no merge or mutation; live stale-base observation is recorded on the enabling ticket |
| J25 | Doctor must surface a finish review policy that would reject merges | `internal/gira/doctor.go` `finishReviewPolicyDoctorCheck`; `gira doctor` | The policy at the default branch head parses, and a recorded policy has its gate file at that head | Missing gate file (`fail`), unreadable policy (`fail`), malformed committed policy (policy finding; `warn` only when managed delivery is advisory), no committed policy or `none` (`warn`) | Every `gira doctor` run and repository diagnostics | Tests cover recorded policy without a gate file at the default-branch head, missing config, a committed `required` policy, a `none` policy warning, provider read errors, malformed committed policy classification, and the check's presence in every `BuildDoctorReport` branch |
| J26 | Recorded-only mode must reject native-only approval | `internal/gira/finish_review_policy.go` `recordedIndependentReviewEvidence`; `gira ticket finish`; `gira run receipt` | With `recorded_only`, an allowlisted base and a current-head recorded GO receipt are both required; the base gate policy matches the configured mode | A native approval without a receipt, a stale receipt, a non-allowlisted base (`recorded_review_target_not_allowed`), or a gate mode mismatch (`review_policy_invalid`) | Every recorded-mode finish evaluation and receipt command | Tests cover native-only rejection, current receipt acceptance, stale receipt rejection, non-allowlisted base rejection, gate mode mismatch, matching gate acceptance, and unchanged permissive-mode behavior |

## What Cannot Be A Judgment

These are real decisions, but they do not have a deterministic pass/fail rule.
They must leave a different kind of evidence.

| Question | Why code cannot decide it | Evidence to keep instead |
| --- | --- | --- |
| Is this the right product change? | Value, scope, and priority are preferences, not properties of the diff | Issue goal, scope, acceptance criteria, independent reviewer verdict, and a link to the user-visible result |
| Is each CLI leaf flag documented? | Help is family-level today, flags are registered inside handlers, and static parsing produces false positives for shared flag sets | Generated command reference exact-match check, the surface audit snapshot in the issue, and reviewer inspection. A future shared flag manifest would make this codable |
| Is an external service healthy? | GitHub, Pages, and Cloudflare availability is outside the process | Retries, workflow logs, and the post-deploy smoke check |
| Is a change secure or free of intent-level abuse? | Version-range checks cannot judge design intent | Dependabot, `scripts/check-security-deps.mjs`, secret hygiene rules, and human/reviewer approval |
| Is the change merged and the issue closed? | This is provider state, but it is checked by `ticket finish` and the post-merge status readback | Finish receipt, merge commit, issue state, and main workflow result |

## Where The Judgment Runs

| Trigger | Judgments |
| --- | --- |
| Every pull request | J20 |
| Pull request CI (Go changes) | J9, J12, J13, J14, J15, J16, J22 |
| Pull request CI (docs changes) | J10, J11, J12 |
| Pull request CI (script changes) | Script syntax checks (J22) and the static/deploy-smoke gate tests; J16 and J22 when Go also changes |
| Main push and weekly schedule | Full Go suite, build matrix, release packaging smokes (J18) |
| Docs deployment | J10, J11, J12, then J17 after deployment |
| Ticket and PR commands | J2, J3, J4, J5, J24, J26 |
| Reviewer receipt commands | J23 |
| Repository setup commands | J7, J25 |
| Manual release step | J8 |

## Reading A Result

A judgment result is read from its command output or JSON field, not from a
summary sentence. Examples:

```bash
gira ticket status --json          # readiness, findings, next_action
gira ticket finish --dry-run       # ready, blockers, head constraint
gira doctor --json                 # ready, checks[].status
gira release readiness --json      # ready, blocking_prs, open_blocker_issues
sh scripts/check-go-static.sh .    # exit status 0 or 1
sh scripts/check-docs-contract.sh .# exit status 0 or 1
```

A change is not complete because someone says it is complete. It is complete
when the applicable judgments above return pass, and the remaining decisions
have the evidence named in the last table.
