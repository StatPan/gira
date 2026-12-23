# Quick Start

The shortest successful Gira flow is install, authenticate, prepare the
repository contract, create one ticket, open a PR, wait for checks, and finish.
Mutating commands are always previewed with `--dry-run` before `--apply`.

## 1. Prepare The Repository Contract

Do this once per repository, before creating tickets:

```bash
gh auth status
gira version
gira init --repo OWNER/REPO --path . --dry-run
gira adopt repo --repo OWNER/REPO --path . --dry-run
gira adopt repo --repo OWNER/REPO --path . --strategy merge --apply
```

`gira init --dry-run` only plans onboarding. `gira adopt repo --strategy merge
--apply` writes the reviewed repository contract to `.gira/config.yaml`, an
agent contract to `AGENTS.md`, and a `.gitignore` entry for `.gira/audit/` so
Gira's local audit state does not block branch creation. It does not commit
them.

Complete the contract before your first ticket:

1. Open `.gira/config.yaml` and set `finish_review_policy: none` or
   `finish_review_policy: required`. `ticket finish` reads this value from the
   pull request's base commit, so it must be on the base branch before the PR
   opens. See `docs/finish-review-policy.md` in the repository for the full
   policy surface.
2. Commit `.gira/`, `AGENTS.md`, and `.gitignore` and push them to the base
   branch. On a protected branch, land them through a small pull request
   instead of pushing directly.
3. Create the taxonomy tickets need:

```bash
gira ops sync --repo OWNER/REPO --dry-run
gira ops sync --repo OWNER/REPO
```

Ticket branches start from the remote base commit, so a locally committed
contract that was never pushed is not carried into the ticket branch. A missing
contract also leaves `ticket finish` blocked with
`review_policy_not_configured`.

## 2. Create And Start A Ticket

```bash
gira new "Add login retry" \
  --goal "Retry transient auth failures" \
  --scope "CLI auth path only" \
  --acceptance "retries 3 times;does not retry 401;has tests" \
  --start --dry-run

gira new "Add login retry" \
  --goal "Retry transient auth failures" \
  --scope "CLI auth path only" \
  --acceptance "retries 3 times;does not retry 401;has tests" \
  --start --apply
```

`--scope` is what the readiness check looks for: without it the ticket reports
`needs-refinement`. `gira ticket new --help` lists
the structured flags: `--goal`, `--scope`, `--acceptance`, `--notes`, `--type`,
and `--priority`. Use `--body` or `--body-file` for a complete Markdown packet
instead.

`gira new` and `gira t n` are short aliases for `gira ticket new`. With the
default `--branch auto`, Gira creates a suggested issue branch from the
resolved base, binds an existing non-base checkout without renaming or
pushing it, and handles a detached checkout safely. Use
`--branch new|current|NAME` when the branch choice must be explicit. See
[Branch Behavior](/branch-policy) for `--branch auto` and explicit-policy
repositories.

If `ticket new --apply` fails after creating the issue, reuse that ticket with
`gira ticket start TICKET --apply` instead of running `ticket new` again; a
repeated creation prints a duplicate warning but still creates a second issue.

## 3. Open and Check the PR

```bash
gira ticket pr --dry-run
gira ticket pr --apply
gira ticket checks
gira ticket wait --timeout 5m
```

## 4. Finish

```bash
gira ticket finish --dry-run
gira ticket finish --apply
gira ticket status
```

## Existing Issue Or Agent Handoff

For an existing ready issue, preview and apply the same automatic start:

```bash
gira ticket start 42 --dry-run
gira ticket start 42 --apply
```

For an external coding agent, use the bounded single-ticket handoff. Goal,
queue, and PM commands are advanced paths, not prerequisites for this flow:

```bash
gira ticket handoff 42 --repo OWNER/REPO --json
```

See [Ticket Workflow](/ticket-workflow) for the complete lifecycle and
[Readiness And Audit](/readiness-audit) for observation, managed-advisory, and
managed-required operation modes.
