# Command Reference

This page is generated from Gira's command metadata registry. Update `internal/gira/command_registry.go` first, then refresh this page.

The index covers the public command surface shown by `gira --help`. Compatibility shortcuts and internal diagnostic helpers can accept additional flags; run `gira <command> --help` for the installed binary.

## `adopt issues`

List unmapped issues and apply explicit milestone or label mappings.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira adopt issues --repo OWNER/REPO (--issue N|--issues 1,2,3|--state open|all) [--milestone TITLE] [--label LABEL] --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number to map; repeatable.
- `--issues`: Issue numbers or ranges to map, for example 1,2,3 or 1-12.
- `--milestone`: Milestone title to assign to selected issues.
- `--label`: Label to add to selected issues; repeatable or comma-separated.
- `--state`: Issues to inspect: open or all. Default: open.
- `--normalize-status`: Remove active status labels from closed selected issues.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply selected explicit mappings.
- `--json`: Emit stable JSON output.

Documented in: `README.md`, `docs/adoption-migration-playbook.md`, `docs-site/quickstart.md`

## `adopt repo`

Detect existing repository state and apply a minimal Gira contract.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira adopt repo --repo OWNER/REPO --path . --strategy observe|merge|normalize --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--path`: Local git workspace path. Default: .
- `--strategy`: Repo adoption strategy: observe, merge, or normalize.
- `--yes`: Apply the recommended repo adoption strategy.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply the selected adoption strategy.
- `--json`: Emit stable JSON output.

Documented in: `README.md`, `docs/adoption-migration-playbook.md`, `docs-site/quickstart.md`

## `audit drift`

Inspect issue and PR workflow convergence, checks, evidence, and telemetry drift.

Discovery tier: `supporting`.

Usage:

```bash
gira audit drift --repo OWNER/REPO [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--json`: Emit stable JSON summary.

Documented in: `docs/external-drift-policy.md`, `docs-site/readiness-audit.md`

## `audit readiness`

Inspect repo readiness, audit health, and the next Gira step.

Discovery tier: `supporting`.

Usage:

```bash
gira audit readiness --repo OWNER/REPO [--path .gira/audit/*.jsonl] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--path`: Glob path to audit JSONL files.
- `--json`: Emit stable JSON summary.

Documented in: `docs-site/readiness-audit.md`, `docs/dogfood.md`

## `audit verify`

Validate audit JSONL schema and hash-chain integrity.

Discovery tier: `supporting`.

Usage:

```bash
gira audit verify --repo OWNER/REPO --path .gira/audit/*.jsonl [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--path`: Glob path to audit JSONL files.
- `--json`: Emit stable JSON summary.

Documented in: `docs-site/readiness-audit.md`, `docs/dogfood.md`

## `audit workflow`

Inspect issue and PR workflow convergence and provenance drift.

Discovery tier: `supporting`.

Usage:

```bash
gira audit workflow --repo OWNER/REPO [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--json`: Emit stable JSON summary.

Documented in: `docs-site/readiness-audit.md`, `docs/dogfood.md`

## `cache prune`

Remove stale wrapper-managed native binary cache directories.

Discovery tier: `supporting`.

Usage:

```bash
gira cache prune --dry-run|--apply [--root PATH] [--json]
```

Flags:

- `--root`: Cache root. Default: GIRA_PYPI_CACHE_DIR or ~/.cache/gira-cli.
- `--dry-run`: Preview stale version directories without deleting.
- `--apply`: Delete stale version directories.
- `--json`: Emit stable JSON output.

Documented in: `README.md`, `docs-site/install.md`

## `completion`

Generate shell completion scripts and cache-first dynamic candidates.

Discovery tier: `supporting`.

Usage:

```bash
gira completion bash|zsh|fish; gira completion candidates repo|ticket|label|milestone
```

Since: `v2.1.0`

Flags:

- `bash`: Print Bash completion script.
- `zsh`: Print Zsh completion script.
- `fish`: Print Fish completion script.
- `candidates`: Print local dynamic candidates from the repo registry and workspace status cache.

Examples:

- Install Bash completion locally

```bash
gira completion bash > ~/.local/share/bash-completion/completions/gira
```

- Preview Fish completion

```bash
gira completion fish
```

- Inspect cached label candidates

```bash
gira completion candidates label --repo OWNER/REPO --prefix status
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `config storage`

Show local storage roots, durability, privacy, and rebuild boundaries.

Discovery tier: `assist`.

Usage:

```bash
gira config storage [--repo OWNER/REPO] [--config-root PATH] [--json]
```

Since: `v2.3.0`

Flags:

- `--repo`: Target repo used to include selected repo registry and repo-local contract paths.
- `--config-root`: Override global config root for diagnostics.
- `--json`: Emit stable config-storage-report/v1 JSON.

Examples:

- Inspect local storage boundaries

```bash
gira config storage --repo OWNER/app --json
```

Documented in: `docs/global-config-registry.md`, `docs/state-model.md`, `docs-site/global-config.md`, `docs-site/command-reference.md`

## `dev pr open`

Open a linked PR for an issue branch.

Discovery tier: `compatibility`.

Usage:

```bash
gira dev pr open --repo OWNER/REPO --issue N [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `dev pr status`

Show linked PR status for an issue.

Discovery tier: `compatibility`.

Usage:

```bash
gira dev pr status --repo OWNER/REPO --issue N [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `dev start`

Create or bind an issue branch with developer workflow helpers.

Discovery tier: `compatibility`.

Usage:

```bash
gira dev start --repo OWNER/REPO --issue N [--dry-run] [--json] [--force] [--branch-pattern PATTERN]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--dry-run`: Preview without mutation.
- `--force`: Recreate the branch even when it exists.
- `--branch-pattern`: Branch name pattern. Default: issue-%d-%s.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `dispatch goal`

Build an official dispatch packet from a goal issue, goal handoff, and next safe child ticket worker handoff.

Discovery tier: `advanced_orchestration`.

Workflow role: `canonical_goal_agent_entry_point`.

Usage:

```bash
gira dispatch goal [GOAL] [--repo OWNER/REPO] [--role implementer] [--profile default] [--json|--compact-json|--prompt]
```

Since: `v2.4.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--json`: Emit stable dispatch-packet/v2 JSON.
- `--compact-json`: Emit compact dispatch-compact/v2 JSON without full issue bodies or role packets.
- `--prompt`: Emit a compact prompt for direct LLM handoff.
- `--context-budget`: Maximum compact context size in characters. Default: 12000.

Examples:

- Build a goal dispatch packet for an implementer

```bash
gira dispatch goal --repo OWNER/backlog --role implementer --json
```

- Build a compact LLM handoff prompt

```bash
gira dispatch goal --repo OWNER/backlog --prompt --context-budget 8000
```

Documented in: `docs/dispatch-operating-model.md`, `docs/dispatch-reflection.md`, `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `doctor`

Diagnose install, auth, repo, drift, workflow policy, and local git readiness.

Discovery tier: `supporting`.

Usage:

```bash
gira doctor [--repo OWNER/REPO] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format. Inferred from gh when omitted.
- `--json`: Emit stable JSON report for automation.

Documented in: `README.md`, `docs-site/troubleshooting.md`

## `epic finish`

Close an epic through Gira when all child issues are closed.

Discovery tier: `supporting`.

Usage:

```bash
gira epic finish --dry-run|--apply [--repo OWNER/REPO] [--ticket N] [--title TEXT] [--slug SLUG] [--milestone TITLE] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Epic issue number.
- `--issue`: Compatibility alias for --ticket.
- `--title`: Match an open epic title by substring.
- `--slug`: Match an open epic title slug.
- `--milestone`: Match an open epic milestone title.
- `--dry-run`: Preview without mutation.
- `--apply`: Close the epic and normalize status labels.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`

## `epic list`

List repo epics backed by type:epic GitHub issues.

Discovery tier: `supporting`.

Usage:

```bash
gira epic list [--repo OWNER/REPO] [--state open|closed|all] [--label LABEL] [--assignee LOGIN] [--milestone TITLE] [--limit N] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state`: Epic state filter: open, closed, or all.
- `--label`: Additional epic label filter.
- `--assignee`: Epic assignee login.
- `--milestone`: Match an open epic milestone title.
- `--limit`: Epic list item limit.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`

## `epic status`

Resolve an epic without requiring its number and show child readiness.

Discovery tier: `supporting`.

Usage:

```bash
gira epic status [--repo OWNER/REPO] [--ticket N] [--title TEXT] [--slug SLUG] [--milestone TITLE] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Epic issue number.
- `--issue`: Compatibility alias for --ticket.
- `--title`: Match an open epic title by substring.
- `--slug`: Match an open epic title slug.
- `--milestone`: Match an open epic milestone title.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`

## `feature check`

Validate optional feature map records and work links without mutating GitHub.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira feat check`.

Usage:

```bash
gira feature check [--repo OWNER/REPO] [--limit N] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--limit`: Max issues to inspect. Default: 1000.
- `--json`: Emit stable feature-map-check/v1 JSON.

Examples:

- Check feature map health

```bash
gira feat check --repo OWNER/backlog
```

Documented in: `docs/feature-map.md`, `docs-site/feature-map.md`, `docs-site/command-reference.md`

## `feature for`

Show which feature or capability a work issue is linked to.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira feat for`.

Usage:

```bash
gira feature for ISSUE [--repo OWNER/REPO] [--limit N] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Work issue number. Can also be numeric positional.
- `--limit`: Max issues to inspect. Default: 1000.
- `--json`: Emit stable feature-map-for/v1 JSON.

Examples:

- Inspect one work issue

```bash
gira feat for 123 --repo OWNER/app
```

Documented in: `docs/feature-map.md`, `docs-site/feature-map.md`, `docs-site/command-reference.md`

## `feature list`

List optional issue-backed feature or capability records.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira feat list`.

Usage:

```bash
gira feature list [--repo OWNER/REPO] [--limit N] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--limit`: Max issues to inspect. Default: 1000.
- `--json`: Emit stable feature-map-list/v1 JSON.

Examples:

- List feature records

```bash
gira feat list --repo OWNER/backlog
```

Documented in: `docs/feature-map.md`, `docs-site/feature-map.md`, `docs-site/command-reference.md`

## `goal finish`

Preview goal finish readiness, then post receipts and close ready goals or preserve human-review handoffs.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira goal finish [GOAL] --dry-run|--apply [--repo OWNER/REPO] [--terminal done|human_review|blocked|superseded|abandoned] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--dry-run`: Preview readiness and receipt without mutation.
- `--apply`: Apply an explicit done close or human_review handoff mutation.
- `--terminal`: Explicit terminal recommendation override for apply: done, human_review, blocked, superseded, or abandoned.
- `--json`: Emit stable goal-finish-readiness/v2 JSON.

Examples:

- Preview goal finish evidence

```bash
gira goal finish 521 --repo OWNER/app --dry-run --json
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `goal graph`

Compile PM intent and discovery state into a typed, verifiable Goal work graph.

Discovery tier: `advanced_orchestration`.

Workflow role: `typed_work_graph_planning_engine`.

Usage:

```bash
gira goal graph [GOAL] [--dry-run|--apply --expect-plan ID] [--repo OWNER/REPO] [--json|--compact-json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--goal`: Goal issue number; positional is supported.
- `--dry-run`: Preview fingerprinted lowering without mutation.
- `--apply`: Lower create/supersede actions and post an idempotent receipt.
- `--expect-plan`: Required approved dry-run pm-work-graph fingerprint for apply.
- `--json`: Emit full pm-work-graph-report/v2.
- `--compact-json`: Emit body-free pm-work-graph-compact/v2.

Examples:

- Compile a typed work graph

```bash
gira goal graph 521 --repo OWNER/app --compact-json
```

- Preview lowering

```bash
gira goal graph 521 --repo OWNER/app --dry-run --compact-json
```

- Apply an unchanged plan

```bash
gira goal graph 521 --repo OWNER/app --apply --expect-plan pwg-... --compact-json
```

Documented in: `docs/goal-operating-model.md`, `docs/pm-operating-policy.md`, `docs-site/command-reference.md`

## `goal handoff`

Build a goal-level LLM handoff that includes goal context and the next safe child ticket worker packet.

Discovery tier: `advanced_orchestration`.

Workflow role: `advanced_goal_context_builder`.

Usage:

```bash
gira goal handoff [GOAL] [--repo OWNER/REPO] [--role implementer] [--profile default] [--json]
```

Since: `v2.4.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--json`: Emit stable goal-handoff/v2 JSON with worker-handoff/v1 embedded when a child is selected.

Examples:

- Build an implementer handoff for the next goal child

```bash
gira goal handoff 521 --repo OWNER/app --role implementer --json
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `goal new`

Create a Goal Mode issue with objective, scope, autonomy, quality, stop, and child-ticket planning sections.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira goal new "Title" --dry-run|--apply [--repo OWNER/REPO] [--objective TEXT] [--scope TEXT] [--json]
```

Since: `v2.4.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--title`: Goal title. Can also be positional.
- `--objective`: Durable goal outcome. Defaults to the title.
- `--direction`: Strategic guidance, priorities, and tradeoffs.
- `--scope`: Included work, target repos, milestones, and explicit non-goals.
- `--autonomy`: Agent lane and permission policy.
- `--decomposition`: Semicolon-separated child planning notes.
- `--quality-bar`: Semicolon-separated verification, review, docs, or release evidence requirements.
- `--stop-condition`: Semicolon-separated conditions that require human input.
- `--type`: Goal issue type label: epic or goal. Default: epic.
- `--priority`: Priority label: p0, p1, p2, or p3.
- `--label`: Additional existing repo label. Repeatable or comma-separated.
- `--body`: Full goal issue body. Overrides structured fields.
- `--body-file`: Read full goal issue body from a file or - for stdin.
- `--milestone`: Milestone title.
- `--dry-run`: Preview issue payload and labels without mutation.
- `--apply`: Create the goal issue.
- `--json`: Emit stable goal-new-report/v1 JSON.

Examples:

- Preview a new goal

```bash
gira goal new "Ship Goal Mode" --repo OWNER/app --objective "Make goal tracking executable" --scope "CLI goal commands" --decomposition "Add goal new;Update docs" --dry-run --json
```

- Create a reviewed goal issue

```bash
gira goal new "Ship Goal Mode" --repo OWNER/app --body-file goal.md --apply
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `goal next`

Select the next safe child ticket for a goal or explain why work must stop.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira goal next [GOAL] [--repo OWNER/REPO] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--json`: Emit stable goal-next/v2 JSON.

Examples:

- Choose the next goal child

```bash
gira goal next 521 --repo OWNER/app --json
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `goal plan`

Propose or create same-repo or target-repo child ticket packets from a goal issue.

Discovery tier: `advanced_orchestration`.

Workflow role: `goal_plan_bullet_planning_engine`.

Usage:

```bash
gira goal plan [GOAL] --dry-run|--apply [--repo OWNER/REPO] [--json|--compact-json] [--expect-plan ID]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--dry-run`: Preview proposed child tickets, including target_repo, without mutation.
- `--apply`: Create reviewed child tickets in their target repos from the proposed plan.
- `--compact-json`: Emit compact goal-plan-compact/v2 JSON; compact apply requires --expect-plan from dry-run.
- `--expect-plan`: Required dry-run plan ID for --compact-json --apply.
- `--json`: Emit stable goal-plan/v2 JSON.

Examples:

- Preview child ticket plan

```bash
gira goal plan 521 --repo OWNER/app --dry-run --json
```

- Create planned child tickets

```bash
gira goal plan 521 --repo OWNER/app --apply --json
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `goal report`

Build a visible report for one goal from stable Goal Mode state. Alias: gira goal dossier.

Discovery tier: `advanced_orchestration`.

Compatibility aliases: `gira goal dossier`.

Usage:

```bash
gira goal report [GOAL] [--repo OWNER/REPO] [--view operator|human|ai|stakeholder|audit] [--json|--html --output PATH]
```

Since: `v2.1.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--view`: Derived PM view: operator, human, ai, stakeholder, or audit. Default: operator.
- `--json`: Emit stable goal-dossier/v2 JSON.
- `--html`: Write a static local HTML report.
- `--output`: Output path for --html.

Examples:

- Export a bounded AI PM hydration view

```bash
gira goal report 521 --repo OWNER/app --view ai --json
```

- Write a local goal report page

```bash
gira goal report 521 --repo OWNER/app --html --output out/gira/goal-521.html
```

Documented in: `docs/goal-operating-model.md`, `docs-site/goal-mode.md`, `docs-site/command-reference.md`

## `goal status`

Summarize a goal issue, child ticket graph, blockers, and next safe action.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira goal status [GOAL] [--repo OWNER/REPO] [--json]
```

Since: `v1.17.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--goal`: Goal issue number. Can also be numeric positional; inferred when omitted.
- `--json`: Emit stable goal-status/v2 JSON.

Examples:

- Inspect goal graph status

```bash
gira goal status 521 --repo OWNER/app --json
```

Documented in: `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `guide`

Show built-in quickstart, ticket, stats, agent, and capability guides.

Discovery tier: `assist`.

Compatibility aliases: `gira docs`.

Usage:

```bash
gira guide [quickstart|ticket|stats|jira|agent|skill|concepts|capabilities]
```

Documented in: `README.md`, `docs-site/quickstart.md`, `docs-site/agent-operator-skill.md`

## `init`

Run one-command onboarding checks and emit a fail-closed next-step plan.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira init --repo OWNER/REPO [--path .] [--config PATH] [--dry-run] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--path`: Local git workspace path to validate. Default: .
- `--config`: Optional init profile schema path.
- `--dry-run`: Emit the plan only; init is planning-only in this slice.
- `--json`: Emit stable JSON report for automation.

Documented in: `README.md`, `docs-site/quickstart.md`, `docs-site/global-config.md`

## `jira doctor`

Diagnose Jira-primary provider compatibility without mutating Jira or GitHub.

Discovery tier: `assist`.

Usage:

```bash
gira jira doctor --repo OWNER/REPO [--project KEY] [--api-base URL] [--sample-key JIRA-123] [--config-root PATH] [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--project`: Override the configured Jira project key for diagnostics.
- `--api-base`: Override the configured Jira API base URL.
- `--sample-key`: Representative Jira issue key for transition and required-field diagnostics.
- `--config-root`: Override the global Gira config root.
- `--json`: Emit stable JSON.

Examples:

- Diagnose a configured Jira-primary repo

```bash
gira jira doctor --repo OWNER/app --sample-key ABC-123
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `jira export`

Export GitHub issue state into Jira-friendly JSON and CSV artifacts.

Discovery tier: `supporting`.

Usage:

```bash
gira jira export --repo OWNER/REPO --output PATH [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--output`: Output directory for export artifacts.
- `--json`: Emit stable JSON.

Examples:

- Export GitHub issue state

```bash
gira jira export --repo OWNER/app --output out/jira
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `jira import`

Import Jira CSV/JSON or read-only Jira API issues into GitHub issues.

Discovery tier: `supporting`.

Usage:

```bash
gira jira import --repo OWNER/REPO --source PATH --dry-run|--apply [--json]
gira jira import --repo OWNER/REPO --api-base URL --project KEY --dry-run|--apply [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--source`: CSV or JSON import source path.
- `--api-base`: Jira API base URL for read-only API import.
- `--project`: Jira project key for read-only API import.
- `--dry-run`: Preview issue creates without mutation.
- `--apply`: Create GitHub issues for non-duplicate Jira items.
- `--json`: Emit stable JSON.

Examples:

- Preview a Jira CSV import

```bash
gira jira import --repo OWNER/app --source jira.csv --dry-run
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `jira init`

Discover a Jira project and write reviewed non-secret provider config.

Discovery tier: `supporting`.

Usage:

```bash
gira jira init --repo OWNER/REPO --api-base URL --project KEY --dry-run|--apply [--config-root PATH] [--overwrite] [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--api-base`: Jira site base URL, such as https://example.atlassian.net.
- `--project`: Jira project key to discover.
- `--config-root`: Override the global Gira config root.
- `--overwrite`: Replace an existing providers.jira block after review.
- `--dry-run`: Preview provider discovery and config payload without writing files.
- `--apply`: Write the reviewed non-secret provider config.
- `--json`: Emit stable JSON.

Examples:

- Preview Jira provider setup

```bash
gira jira init --repo OWNER/app --api-base https://example.atlassian.net --project ABC --dry-run
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `jira mirror`

Create or reuse a GitHub mirror issue for one Jira key.

Discovery tier: `supporting`.

Usage:

```bash
gira jira mirror JIRA-123 --repo OWNER/REPO --dry-run|--apply [--api-base URL] [--config-root PATH] [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--api-base`: Override the configured Jira API base URL.
- `--config-root`: Override the global Gira config root.
- `--dry-run`: Preview mirror issue creation or reuse.
- `--apply`: Create the GitHub mirror issue when missing.
- `--json`: Emit stable JSON.

Examples:

- Preview one Jira mirror

```bash
gira jira mirror ABC-123 --repo OWNER/app --dry-run
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `jira transition`

Plan one Jira status transition without mutation.

Discovery tier: `supporting`.

Usage:

```bash
gira jira transition JIRA-123 --repo OWNER/REPO --to ready|in_progress|review|done --dry-run [--api-base URL] [--config-root PATH] [--json]
```

Since: `v1.13.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--to`: Target Gira status mapped through providers.jira.status_map.
- `--api-base`: Override the configured Jira API base URL.
- `--config-root`: Override the global Gira config root.
- `--dry-run`: Required; transition planning is read-only.
- `--json`: Emit stable JSON.

Examples:

- Inspect whether Done is reachable

```bash
gira jira transition ABC-123 --repo OWNER/app --to done --dry-run
```

Documented in: `README.md`, `docs/jira-primary-provider.md`, `docs-site/jira-primary-provider.md`

## `mcp doctor`

Diagnose local MCP GitHub authentication without mutation.

Discovery tier: `supporting`.

Usage:

```bash
gira mcp doctor [--repo OWNER/REPO] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--json`: Emit stable JSON output.

Documented in: `docs/mcp-authentication-interface.md`, `docs-site/command-reference.md`

## `mcp serve`

Start the stdio JSON-RPC MCP server exposing Gira CLI parity and context tools.

Discovery tier: `supporting`.

Usage:

```bash
gira mcp serve
```

Documented in: `docs/mcp-read-only-surface.md`, `docs/mcp-agent-workflow-best-practices.md`, `docs-site/command-reference.md`

## `milestone assign`

Bulk attach selected tickets to a milestone through dry-run/apply.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira milestone assign MILESTONE --tickets 1,2,3 [--repo OWNER/REPO] --dry-run|--apply [--json]
```

Since: `v1.16.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--tickets`: Comma-separated ticket numbers.
- `--dry-run`: Preview assignment.
- `--apply`: Assign selected tickets.
- `--json`: Emit stable JSON.

Examples:

- Preview bulk assignment

```bash
gira milestone assign "2.0 Alpha" --tickets 12,13 --dry-run
```

Documented in: `docs-site/sprint-release.md`, `docs-site/ticket-workflow.md`

## `milestone list`

List GitHub milestones with Gira progress fields.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira milestone list [--repo OWNER/REPO] [--state open|closed|all] [--json]
```

Since: `v1.16.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state`: Milestone state: open, closed, or all. Default: open.
- `--json`: Emit stable JSON.

Examples:

- List open milestones

```bash
gira milestone list --state open
```

Documented in: `docs-site/sprint-release.md`, `docs-site/ticket-workflow.md`

## `milestone new`

Preview and create a GitHub milestone as a first-class Gira work batch.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira milestone new "TITLE" [--repo OWNER/REPO] [--description TEXT] [--due-on YYYY-MM-DD] --dry-run|--apply [--json]
```

Since: `v1.16.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--description`: Milestone description.
- `--due-on`: Milestone due date or timestamp.
- `--dry-run`: Preview milestone creation.
- `--apply`: Create the milestone.
- `--json`: Emit stable JSON.

Examples:

- Preview a milestone

```bash
gira milestone new "2.0 Alpha - State-Aware Ticket Runtime" --dry-run
```

Documented in: `docs-site/sprint-release.md`, `docs-site/ticket-workflow.md`

## `milestone plan`

Select candidate tickets by labels and assign them to a milestone.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira milestone plan MILESTONE [--repo OWNER/REPO] [--label LABEL] [--state open|closed|all] [--limit N] --dry-run|--apply [--json]
```

Since: `v1.16.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--label`: Candidate label filter. Defaults to status:ready.
- `--state`: Ticket state: open, closed, or all. Default: open.
- `--limit`: Maximum candidate tickets. Default: 20.
- `--dry-run`: Preview assignment plan.
- `--apply`: Assign selected tickets.
- `--json`: Emit stable JSON.

Examples:

- Plan from ready tickets

```bash
gira milestone plan "2.0 Alpha" --label status:ready --dry-run
```

Documented in: `docs-site/sprint-release.md`, `docs-site/ticket-workflow.md`

## `milestone status`

Summarize child ticket state for one milestone work batch.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira milestone status MILESTONE [--repo OWNER/REPO] [--json]
```

Since: `v1.16.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--json`: Emit stable JSON.

Examples:

- Inspect a milestone

```bash
gira milestone status "2.0 Alpha - State-Aware Ticket Runtime"
```

Documented in: `docs-site/sprint-release.md`, `docs-site/ticket-workflow.md`

## `ops limit`

Show GitHub REST, GraphQL, search, secondary-limit, and workflow budget diagnostics.

Discovery tier: `supporting`.

Usage:

```bash
gira ops limit [--repo OWNER/REPO] [--workflow NAME] [--json]
```

Since: `v2.6.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--workflow`: Estimate safe remaining runs for a static workflow cost profile.
- `--json`: Emit stable api-limit-report/v1 JSON.

Examples:

- Inspect current GitHub API budget

```bash
gira ops limit --repo OWNER/app
```

- Estimate remaining ticket lifecycle runs

```bash
gira ops limit --repo OWNER/app --workflow ticket-lifecycle
```

- Emit machine-readable budget diagnostics

```bash
gira ops limit --repo OWNER/app --json
```

Documented in: `docs/github-api-limits.md`, `docs/workflow-cost-profiles.md`, `docs/command-surface-boundary.md`, `docs-site/api-limits.md`, `docs-site/cost-profiles.md`, `docs-site/command-surface.md`, `docs-site/command-reference.md`

## `ops sync`

Sync Gira labels, milestones, and optionally bootstrap issues through gh.

Discovery tier: `supporting`.

Compatibility aliases: `gira sync`.

Usage:

```bash
gira ops sync --repo OWNER/REPO [--dry-run] [--bootstrap-issues] [--policy-mode adopt|merge|enforce]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--dry-run`: Plan sync without creating or updating GitHub metadata.
- `--bootstrap-issues`: Enable creation of default Gira bootstrap issues.
- `--policy-mode`: Metadata policy mode: adopt, merge, or enforce.

Documented in: `README.md`, `docs-site/quickstart.md`, `docs/global-config-registry.md`

## `pm accept`

Validate and persist source-linked delivery acceptance and product outcome validation.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm accept --repo OWNER/REPO --ticket N --from-file RESULT.json --dry-run|--apply [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--ticket`: Issue receiving the acceptance result and learning transition.
- `--from-file`: pm-acceptance-result/v1 JSON path, or - for stdin.
- `--dry-run`: Validate evidence mappings and transitions without persistence.
- `--apply`: Persist the verdict and typed ledger transition idempotently.
- `--json`: Emit stable pm-acceptance-report/v1 JSON.

Examples:

- Validate a PM verdict

```bash
gira pm accept --repo OWNER/app --ticket 123 --from-file acceptance.json --dry-run --json
```

- Persist verdict and learning transition

```bash
gira pm accept --repo OWNER/app --ticket 123 --from-file acceptance.json --apply
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm bootstrap`

Hydrate a bounded, resumable PM protocol session from canonical Goal state.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm bootstrap --repo OWNER/REPO --ticket N [--role human|ai] [--authority CAPABILITY] [--context-budget N] [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--ticket`: Goal issue holding canonical PM state.
- `--role`: Caller role: human or ai. Default: human.
- `--authority`: Explicit capability evidence; repeatable.
- `--context-budget`: Maximum bootstrap characters. Default: 6000.
- `--json`: Emit stable pm-bootstrap/v1 JSON.

Examples:

- Resume an AI PM session without thread memory

```bash
gira pm bootstrap --repo OWNER/app --ticket 123 --role ai --authority issue:read --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/v3-pm-harness-release-readiness.md`, `docs-site/command-reference.md`

## `pm compile`

Compile product intent into deterministic pm-ir/v1 and actionable diagnostics.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm compile [--intent TEXT|--from-file PATH|-] [--repo OWNER/REPO] [--goal N] [--json]
```

Since: `v3.0.0`

Flags:

- `--intent`: Raw product/development intent.
- `--from-file`: Read raw intent from file, or '-' for stdin.
- `--repo`: Optional target GitHub repo in OWNER/REPO format; required with --goal.
- `--goal`: Optional GitHub Goal issue supplying explicit PM context.
- `--json`: Emit the full stable pm-compile-report/v1 with pm-ir/v1 embedded.

Examples:

- Compile local intent into compact diagnostics

```bash
gira pm compile --from-file request.md
```

- Include explicit Goal context and emit full IR

```bash
gira pm compile --repo OWNER/app --goal 123 --from-file request.md --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm conformance`

Evaluate PM protocol compliance separately from semantic answer quality.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm conformance [--from-file RUN.json|-] [--json]
```

Since: `v3.0.0`

Flags:

- `--from-file`: One pm-conformance-run/v1 object or array; built-in human and AI fixtures are the default.
- `--json`: Emit stable pm-conformance-report/v1 JSON.

Examples:

- Run built-in human and two-host AI conformance

```bash
gira pm conformance --json
```

- Evaluate a recorded host run

```bash
gira pm conformance --from-file host-run.json --json
```

Documented in: `docs/v3-pm-harness-release-readiness.md`, `docs-site/command-reference.md`

## `pm context`

Hydrate compact current PM state from typed and legacy GitHub issue evidence.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm context --repo OWNER/REPO --ticket N [--context-budget N] [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: GitHub issue holding the PM ledger.
- `--context-budget`: Maximum compact context size in characters. Default: 6000.
- `--json`: Emit full stable pm-context/v1 JSON.

Examples:

- Hydrate bounded current PM state

```bash
gira pm context --repo OWNER/app --ticket 123
```

- Inspect full typed history

```bash
gira pm context --repo OWNER/app --ticket 123 --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm discovery`

Trace product outcomes through opportunities, hypotheses, experiments, learning, and decisions.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm discovery --repo OWNER/REPO --ticket N [--context-budget N] [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: GitHub issue holding the PM ledger.
- `--context-budget`: Maximum compact context size in characters. Default: 6000.
- `--json`: Emit full stable pm-discovery-graph/v1 JSON.

Examples:

- Inspect a bounded opportunity-to-outcome graph

```bash
gira pm discovery --repo OWNER/app --ticket 123
```

- Inspect the complete trace and diagnostics

```bash
gira pm discovery --repo OWNER/app --ticket 123 --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm measure`

Validate outcome measurement plans and evidence without mutation.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm measure --repo OWNER/REPO --ticket N [--context-budget N] [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--ticket`: Issue holding outcome and measurement records.
- `--context-budget`: Maximum compact context size. Default: 6000.
- `--json`: Emit full pm-measurement-report/v1 JSON.

Examples:

- Validate current outcome evidence

```bash
gira pm measure --repo OWNER/app --ticket 123
```

- Inspect full measurement provenance

```bash
gira pm measure --repo OWNER/app --ticket 123 --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm observe`

Diagnose product-state changes and order bounded PM actions without mutation.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm observe --repo OWNER/REPO --ticket N [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--ticket`: Goal issue holding typed PM and work graph state.
- `--json`: Emit full pm-observe-report/v2 JSON with source reports.

Examples:

- Inspect the next bounded PM actions

```bash
gira pm observe --repo OWNER/app --ticket 123
```

- Inspect source diagnoses and recommendation change

```bash
gira pm observe --repo OWNER/app --ticket 123 --json
```

Documented in: `docs/pm-operating-policy.md`, `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `pm qa`

Render a PM acceptance QA prompt from task-local PM state and PR evidence.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm qa --repo OWNER/REPO --ticket N [--pr N] [--diff-summary] [--include-diff] [--json]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Ticket number.
- `--issue`: Compatibility alias for --ticket.
- `--pr`: Explicit PR number.
- `--diff-summary`: Include changed files and diff stat.
- `--include-diff`: Include full diff when used with --diff-summary.
- `--json`: Emit stable gira-pm-qa/v1 JSON with prompt embedded.

Examples:

- Render PM acceptance QA for a ticket PR

```bash
gira pm qa --repo OWNER/app --ticket 123 --diff-summary
```

Documented in: `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm record`

Append an idempotent typed record to a GitHub-native PM ledger.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm record --repo OWNER/REPO --ticket N --id ID --kind KIND [--text TEXT|--from-file PATH|-] [--source REF] [--link RELATION=ID] --dry-run|--apply [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: GitHub issue holding the PM ledger.
- `--id`: Stable append-safe record ID.
- `--kind`: Ledger kind, including outcome, opportunity, hypothesis, risk, experiment, and measurement.
- `--text`: Record claim or statement.
- `--from-file`: Read record text from file, or '-' for stdin.
- `--source`: Inspectable source reference; repeatable.
- `--actor-kind`: human, ai, system, or integration. Default: human.
- `--status`: Optional kind-specific lifecycle status.
- `--supersedes`: Prior record ID superseded by this record.
- `--link`: Discovery relation=target record ID; repeatable.
- `--goal-ref`: Linked Goal reference; repeatable.
- `--task-profile`: Linked PM task profile; repeatable.
- `--risk-type`: value, usability, feasibility, or viability.
- `--evidence-strength`: anecdotal, qualitative, quantitative, or replicated.
- `--confidence`: low, medium, or high; kept separate from evidence strength.
- `--falsification-test`: Test that can falsify a hypothesis.
- `--test-waiver`: Why a formal falsification test is disproportionate.
- `--experiment-state`: planned, running, success, failure, inconclusive, or invalid.
- `--conclusion`: validated, invalidated, inconclusive, or no_build learning.
- `--outcome-state`: proposed, observing, achieved, not_achieved, or unknown.
- `--signal`: Measurement signal name.
- `--signal-kind`: leading, lagging, delivery, health, or guardrail.
- `--evidence-type`: quantitative, qualitative, or limitation.
- `--baseline`: Baseline value or observation.
- `--baseline-definition`: Baseline population and calculation definition.
- `--target`: Target value or qualitative condition.
- `--target-direction`: increase, decrease, maintain, threshold, or qualitative.
- `--observation-window`: Bounded observation window.
- `--data-source`: Inspectable measurement source.
- `--source-status`: available or unavailable.
- `--owner`: Measurement decision owner.
- `--decision-rule`: Action rule for observed evidence.
- `--evaluation`: met, not_met, inconclusive, unavailable, stable, or regressed.
- `--post-change-definition`: Post-change population and calculation definition.
- `--qualitative-method`: Qualitative evidence method.
- `--qualitative-sample`: Qualitative sample or context.
- `--qualitative-limits`: Qualitative evidence limitations.
- `--evidence-limitation`: Why outcome evidence is unavailable.
- `--follow-up-ref`: Task resolving an evidence limitation.
- `--at`: RFC3339 record time; defaults to current time.
- `--dry-run`: Preview validation and append action without mutation.
- `--apply`: Append the typed issue comment after validation.
- `--json`: Emit stable pm-record-report/v1 JSON.

Examples:

- Preview an evidence record

```bash
gira pm record --repo OWNER/app --ticket 123 --id evidence.setup.1 --kind evidence --text 'Five setup failures' --source log:run-5 --dry-run
```

- Append an accepted decision

```bash
gira pm record --repo OWNER/app --ticket 123 --id decision.output.1 --kind decision --status accepted --from-file decision.md --source issue:OWNER/app#123 --apply
```

Documented in: `docs/pm-operating-policy.md`, `docs/pm-skill.md`, `docs-site/command-reference.md`

## `pm replan`

Preview or apply fingerprinted, capability-aware Goal graph mutations.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm replan --repo OWNER/REPO --ticket N --dry-run|--apply [--expect-plan ID] [--override ACTION --rationale TEXT] [--json]
```

Since: `v3.0.0`

Flags:

- `--repo`: Target GitHub repo.
- `--ticket`: Goal issue holding typed PM and work graph state.
- `--dry-run`: Preview every graph mutation and residual authority action.
- `--apply`: Apply only safe mutations from an unchanged plan.
- `--expect-plan`: Approved pmr-* dry-run fingerprint required by apply.
- `--override`: Explicit human override, including unblock:#N.
- `--rationale`: Durable product rationale required with an override.
- `--json`: Emit stable pm-replan-report/v2 JSON.

Examples:

- Preview evidence-triggered mutations

```bash
gira pm replan --repo OWNER/app --ticket 123 --dry-run --json
```

- Apply an unchanged replan

```bash
gira pm replan --repo OWNER/app --ticket 123 --apply --expect-plan pmr-...
```

Documented in: `docs/pm-operating-policy.md`, `docs/goal-operating-model.md`, `docs-site/command-reference.md`

## `pm spec`

Render a compact profile-aware PM packet.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira pm spec [--profile PROFILE] [INPUT] [--json]
```

Since: `v2.5.0`

Flags:

- `--title`: Task title; defaults to the first non-empty intent line.
- `--repo`: Optional target GitHub repo in OWNER/REPO format.
- `--intent`: Raw product/development intent.
- `--from-file`: Read raw intent from file, or '-' for stdin.
- `--profile`: discovery, decision, experiment, delivery, rollout, measurement, documentation, or legacy. Default: delivery.
- `--context-ref`: Stable parent premise or policy reference; repeatable.
- `--worker-mode`: Suggested worker mode override; defaults by profile.
- `--json`: Emit stable gira-pm-task-packet/v2 JSON; legacy profile emits v1.

Examples:

- Render a compact delivery packet

```bash
gira pm spec --profile delivery --context-ref issue:OWNER/app#100 --repo OWNER/app --from-file request.md > pm-task.md
```

- Render the legacy universal packet

```bash
gira pm spec --profile legacy --repo OWNER/app --from-file - > pm-task.md
```

- Create a ticket from a rendered packet

```bash
gira ticket new --repo OWNER/app --title "TITLE" --body-file pm-task.md --type task --dry-run
```

Documented in: `docs/pm-skill.md`, `docs-site/command-reference.md`

## `projects sync`

Mirror configured repo issues into the existing workspace GitHub Project.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira projects sync --dry-run|--apply [--config .gira/config.yaml] [--archive-closed] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--archive-closed`: Archive Project items whose backing issues are closed.
- `--dry-run`: Preview Project item and status changes.
- `--apply`: Apply Project item and status changes.
- `--json`: Emit stable JSON output.

Documented in: `README.md`, `docs/project-sync-capability-gating.md`, `docs-site/global-config.md`

## `queue handoff`

Select or inspect an agent-ready workspace queue item and embed the worker-handoff/v1 payload.

Discovery tier: `advanced_orchestration`.

Workflow role: `advanced_workspace_selector`.

Usage:

```bash
gira queue handoff [--config .gira/config.yaml] [--repo OWNER/REPO] [--ticket N] [--role implementer] [--profile default] [--compact] [--json]
```

Since: `v2.1.0`

Flags:

- `--config`: Explicit workspace config path. Defaults to global registry, then .gira/config.yaml.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache for this duration. Default: 5m.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--repo`: Narrow selection to one execution repo, or select the explicit ticket repo.
- `--ticket`: Explicit ticket number. Without it, handoff uses queue next selection.
- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--compact`: Print compact text output.
- `--json`: Emit stable queue-handoff/v1 JSON with worker-handoff/v1 embedded.

Examples:

- Build a handoff packet for the next LLM-ready item

```bash
gira queue handoff --json
```

Documented in: `docs/workspace.md`, `docs/agent-handoff-queue.md`, `docs-site/agent-handoff-queue.md`, `docs-site/command-reference.md`

## `queue list`

List workspace queue items derived from workspace-queues/v1.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira queue list [--config .gira/config.yaml] [--repo OWNER/REPO] [--queue ready|review|finish|blocked|failed|human] [--limit N] [--compact] [--json]
```

Since: `v2.1.0`

Flags:

- `--config`: Explicit workspace config path. Defaults to global registry, then .gira/config.yaml.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache for this duration. Default: 5m.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--repo`: Narrow queue items to one or more execution repos.
- `--queue`: Filter by queue alias: ready, review, finish, blocked, failed, or human.
- `--limit`: Maximum queue items to print. Default: all.
- `--compact`: Print compact text output.
- `--json`: Emit stable queue-list/v1 JSON.

Examples:

- List agent-ready work

```bash
gira queue list --queue ready --json
```

Documented in: `docs/workspace.md`, `docs/agent-handoff-queue.md`, `docs-site/agent-handoff-queue.md`, `docs-site/command-reference.md`

## `queue next`

Select the first agent-ready workspace queue item and print handoff and run-start commands.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira queue next [--config .gira/config.yaml] [--repo OWNER/REPO] [--role implementer] [--profile default] [--compact] [--json]
```

Since: `v2.1.0`

Flags:

- `--config`: Explicit workspace config path. Defaults to global registry, then .gira/config.yaml.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache for this duration. Default: 5m.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--repo`: Narrow selection to one or more execution repos.
- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--compact`: Print compact text output.
- `--json`: Emit stable queue-next/v1 JSON.

Examples:

- Select the next LLM-ready item

```bash
gira queue next --json
```

Documented in: `docs/workspace.md`, `docs/agent-handoff-queue.md`, `docs-site/agent-handoff-queue.md`, `docs-site/command-reference.md`

## `queue take`

Take a safe queue item and start its ticket.

Discovery tier: `advanced_orchestration`.

Usage:

```bash
gira queue take [--config .gira/config.yaml] [--repo OWNER/REPO] [--ticket N] [--role implementer] [--profile default] [--branch auto|new|current|NAME] [--create|--current|--adopt BRANCH] [--compact] --dry-run|--apply [--json]
```

Since: `v2.1.0`

Flags:

- `--config`: Explicit workspace config path. Defaults to global registry, then .gira/config.yaml.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache for this duration. Default: 5m.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--repo`: Narrow selection to one execution repo, or select the explicit ticket repo.
- `--ticket`: Explicit ticket number. Without it, take uses queue next selection.
- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--branch`: Branch selection passed to ticket start: auto, new, current, or an existing branch.
- `--create`: Compatibility spelling for --branch new.
- `--current`: Compatibility spelling for --branch current.
- `--adopt`: Compatibility spelling for --branch NAME.
- `--compact`: Print compact text output.
- `--dry-run`: Preview selection, worker handoff, and ticket start without mutation.
- `--apply`: Start only a handoff-safe and worker-ready queue item.
- `--json`: Emit stable queue-take/v1 JSON with worker-handoff/v1 and work-start-result/v1 embedded.

Examples:

- Preview taking the next safe queue item

```bash
gira queue take --dry-run --json
```

Documented in: `docs/workspace.md`, `docs/agent-handoff-queue.md`, `docs-site/agent-handoff-queue.md`, `docs-site/command-reference.md`

## `release readiness`

Report release readiness across approvals, checks, blockers, and must-fix labels.

Discovery tier: `assist`.

Usage:

```bash
gira release readiness --repo OWNER/REPO [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--json`: Emit stable JSON summary.

Documented in: `README.md`, `docs/v2-release-readiness.md`, `docs-site/sprint-release.md`

## `repo migrate`

Import repo-local contract metadata into the global registry.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira repo migrate [--repo OWNER/REPO] [--path PATH] --dry-run|--apply [--config-root PATH] [--overwrite] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--path`: Local checkout path to validate and record.
- `--config-root`: Override global config root.
- `--overwrite`: Replace a conflicting existing registry entry.
- `--dry-run`: Preview without writing files.
- `--apply`: Write the registry entry.
- `--json`: Emit stable JSON output.

Documented in: `docs/global-config-registry.md`, `docs-site/global-config.md`

## `repo register`

Register a GitHub repository and optional checkout path in the global registry.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira repo register OWNER/REPO [--path PATH] --dry-run|--apply [--config-root PATH] [--overwrite] [--json]
```

Flags:

- `--path`: Local checkout path to validate and record.
- `--config-root`: Override global config root.
- `--overwrite`: Replace a conflicting existing registry entry.
- `--dry-run`: Preview without writing files.
- `--apply`: Write the registry entry.
- `--json`: Emit stable JSON output.

Documented in: `docs/global-config-registry.md`, `docs-site/global-config.md`

## `report backlog-health`

Build a backlog health report from open issue status, age, labels, and planning evidence.

Discovery tier: `assist`.

Usage:

```bash
gira report backlog-health [--repo OWNER/REPO] [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable project-report/v1alpha1 JSON.
- `--md`: Emit Markdown report.
- `--csv`: Emit CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render backlog health

```bash
gira report backlog-health --repo OWNER/app
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report changelog`

Build a changelog document from the same milestone and merged PR evidence as release notes.

Discovery tier: `assist`.

Usage:

```bash
gira report changelog --repo OWNER/REPO --milestone TITLE [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--milestone`: Release milestone title to include.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable release-notes-report/v1alpha1 JSON.
- `--md`: Emit Markdown changelog.
- `--csv`: Emit changelog CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render changelog markdown

```bash
gira report changelog --repo OWNER/app --milestone v2.1.0 --format md
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report delivery-status`

Build a delivery status report from milestone progress, blockers, and PR readiness evidence.

Discovery tier: `assist`.

Usage:

```bash
gira report delivery-status [--repo OWNER/REPO] [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable project-report/v1alpha1 JSON.
- `--md`: Emit Markdown report.
- `--csv`: Emit CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render delivery status

```bash
gira report delivery-status --repo OWNER/app --format md
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report milestone`

Build a milestone progress report from GitHub milestone and issue evidence.

Discovery tier: `assist`.

Usage:

```bash
gira report milestone --repo OWNER/REPO --milestone TITLE [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--milestone`: Milestone title to inspect.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable project-report/v1alpha1 JSON.
- `--md`: Emit Markdown report.
- `--csv`: Emit CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render milestone progress

```bash
gira report milestone --repo OWNER/app --milestone v2.1.0 --format md
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report portfolio`

Render a self-contained local HTML overview of milestone progress, dated gates, and blocked or review-waiting queues.

Discovery tier: `assist`.

Usage:

```bash
gira report portfolio [--repo OWNER/REPO ...] [--milestone TITLE ...] [--since YYYY-MM-DD] [--until YYYY-MM-DD] --output PATH
```

Since: `v2.6.0`

Flags:

- `--repo`: Repository filter; repeat to include multiple repositories.
- `--milestone`: Exact milestone-title filter; repeat to include multiple milestones.
- `--since`: Inclusive timeline and queue window start in YYYY-MM-DD.
- `--until`: Inclusive timeline and queue window end in YYYY-MM-DD.
- `--output`: Required local HTML output path; generation never publishes, serves, or opens it.

Examples:

- Render a bounded local portfolio view

```bash
gira report portfolio --repo OWNER/app --milestone v2.1.0 --since 2026-07-01 --until 2026-09-30 --output out/portfolio.html
```

Documented in: `README.md`, `docs/visual-portfolio-report.md`, `docs-site/command-reference.md`

## `report qa-checklist`

Build a QA checklist report from issue labels, open PR checks, review state, and closure-link evidence.

Discovery tier: `assist`.

Usage:

```bash
gira report qa-checklist [--repo OWNER/REPO] [--milestone TITLE] [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--milestone`: Optional milestone title to scope issue checks.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable project-report/v1alpha1 JSON.
- `--md`: Emit Markdown report.
- `--csv`: Emit CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render milestone QA checklist

```bash
gira report qa-checklist --repo OWNER/app --milestone v2.1.0 --format md
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report release-notes`

Build human-readable release notes from milestone issues and merged PR closing evidence.

Discovery tier: `assist`.

Usage:

```bash
gira report release-notes --repo OWNER/REPO --milestone TITLE [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--milestone`: Release milestone title to include.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable release-notes-report/v1alpha1 JSON.
- `--md`: Emit Markdown release notes.
- `--csv`: Emit release item CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render release notes markdown

```bash
gira report release-notes --repo OWNER/app --milestone v2.1.0 --format md
```

- Write a release notes bundle

```bash
gira report release-notes --repo OWNER/app --milestone v2.1.0 --format bundle --output out/release-notes
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report schedule`

Build a schedule-oriented execution report sorted by date and week bucket.

Discovery tier: `assist`.

Usage:

```bash
gira report schedule [--repo OWNER/REPO] [--state open|closed|all] [--by week] [--scenario current|one-month] [--format text|json|csv] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state`: Issue state filter: open, closed, or all. Default: open.
- `--by`: Schedule grouping. Currently supports week.
- `--scenario`: Planning scenario: current or one-month.
- `--format`: Output format: text, json, or csv.
- `--output`: Output path for csv.
- `--json`: Emit stable execution-report/v1alpha1 JSON.
- `--csv`: Emit execution rows as CSV.

Examples:

- Render weekly schedule rows for Sheets

```bash
gira report schedule --repo OWNER/app --by week --format csv
```

- Compare a compressed one-month planning scenario

```bash
gira report schedule --repo OWNER/app --scenario one-month --format json
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report wbs`

Build structural or execution-focused WBS reports from GitHub epics, issues, milestones, and roadmap dates.

Discovery tier: `assist`.

Usage:

```bash
gira report wbs [--repo OWNER/REPO] [--state open|closed|all] [--mode structural|execution] [--scenario current|one-month] [--format text|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state`: Issue state filter: open, closed, or all. Default: open.
- `--mode`: Report model: structural preserves hierarchy-first WBS; execution emits actionable planning rows.
- `--scenario`: Planning scenario for execution mode: current or one-month.
- `--format`: Output format: text, json, csv, html, or bundle.
- `--output`: Output path for csv/html, or output root for bundle.
- `--json`: Emit stable wbs-report/v1alpha1 JSON.
- `--csv`: Emit WBS CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render a terminal WBS summary

```bash
gira report wbs --repo OWNER/app
```

- Render execution WBS rows for Sheets

```bash
gira report wbs --repo OWNER/app --mode execution --format csv
```

- Write a shareable WBS report bundle

```bash
gira report wbs --repo OWNER/app --format bundle --output out/wbs
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `report weekly`

Build a weekly PM cockpit report with deterministic KPIs and top exceptions.

Discovery tier: `assist`.

Usage:

```bash
gira report weekly [--repo OWNER/REPO] [--format text|md|json|csv|html|bundle] [--output PATH]
```

Since: `v2.5.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--format`: Output format: text, md, json, csv, html, or bundle.
- `--output`: Output path for md/csv/html, or output root for bundle.
- `--json`: Emit stable weekly-report/v1alpha1 JSON.
- `--md`: Emit Markdown report.
- `--csv`: Emit CSV rows.
- `--html`: Emit a static local HTML report.

Examples:

- Render weekly PM cockpit markdown

```bash
gira report weekly --repo OWNER/app --format md
```

- Write a weekly report bundle

```bash
gira report weekly --repo OWNER/app --format bundle --output out/weekly
```

Documented in: `README.md`, `docs-site/command-reference.md`

## `run collect`

Print the selected local run result file.

Discovery tier: `supporting`.

Usage:

```bash
gira run collect --latest|--id RUN_ID [--ticket N] [--repo OWNER/REPO] [--state-root PATH] [--json]
```

Flags:

- `--latest`: Select the newest matching local run.
- `--id`: Select a run id.
- `--ticket`: Filter by ticket number.
- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state-root`: Override private local Gira state root.
- `--json`: Emit stable JSON output.

Documented in: `docs/local-runtime-projection-storage.md`, `docs-site/command-reference.md`

## `run complete`

Store an externally executed run result and mark the run completed or not reviewed.

Discovery tier: `supporting`.

Usage:

```bash
gira run complete --id RUN_ID --result-file PATH|- [--ticket N] [--repo OWNER/REPO] [--state-root PATH] --dry-run|--apply [--json]
```

Flags:

- `--id`: Local run id to complete.
- `--result-file`: Read the completed run result from file, or - for stdin.
- `--ticket`: Filter by ticket number. Inferred from the selected run when omitted.
- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state-root`: Override private local Gira state root.
- `--dry-run`: Preview without writing the result or manifest.
- `--apply`: Write the result and mark the run completed.
- `--json`: Emit stable run-complete-report JSON.

Documented in: `docs/finish-review-policy.md`, `docs/local-runtime-projection-storage.md`, `docs-site/command-reference.md`

## `run receipt`

Convert a completed reviewer run result into a COMMENTED independent-review receipt.

Discovery tier: `supporting`.

Usage:

```bash
gira run receipt --id RUN_ID [--ticket N] [--repo OWNER/REPO] [--reviewer-id ID] --implementer-id ID --implementer-run-ref REF [--resolve FINDING_ID] --dry-run|--apply [--json]
```

Flags:

- `--id`: Reviewer run id whose result.md becomes the receipt.
- `--ticket`: Ticket number. Inferred from the selected run when omitted.
- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state-root`: Override private local Gira state root.
- `--reviewer-id`: Stable reviewer identity used for finding continuity. Defaults to the run id.
- `--implementer-id`: Implementer identity recorded in the receipt.
- `--implementer-kind`: Implementer kind: ai or human. Default: ai.
- `--implementer-run-ref`: Implementer run reference recorded in the receipt.
- `--verdict`: Confirm approve or request_changes when the reviewer result has no verdict; cannot contradict it.
- `--evidence-ref`: Inspectable https evidence reference. Repeatable.
- `--limitation`: Explicit review limitation. Repeatable.
- `--resolve`: Resolve an existing open finding from the same reviewer identity. Repeatable.
- `--dry-run`: Preview the receipt without posting it.
- `--apply`: Post the receipt as a COMMENTED PR review pinned to the reviewed head.
- `--json`: Emit stable review-receipt-report JSON.

Documented in: `docs/finish-review-policy.md`, `docs/local-runtime-projection-storage.md`, `docs-site/command-reference.md`

## `run start`

Store a ticket handoff prompt and prepared Codex command in private local state.

Discovery tier: `supporting`.

Usage:

```bash
gira run start [TICKET] --dry-run|--apply [--repo OWNER/REPO] [--role implementer] [--profile default] [--context TEXT|--context-file PATH|-] [--name NAME] [--state-root PATH] [--workdir PATH] [--from-preview FILE] [--verify-local] [--exec] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Ticket number. Can also be numeric positional.
- `--issue`: Compatibility alias for --ticket on start.
- `--role`: Ticket handoff role: planner, implementer, or reviewer.
- `--profile`: Ticket handoff profile: default or python.
- `--context`: Small operator note to include in the private run prompt.
- `--context-file`: Read a small operator note from file, or - for stdin.
- `--name`: Optional human-readable local run name.
- `--id`: Optional custom run id.
- `--state-root`: Override private local Gira state root.
- `--workdir`: Codex working directory. Default: current directory.
- `--from-preview`: Pin apply to the JSON emitted by run start --dry-run --json; refuse before writing or executing when any binding differs.
- `--verify-local`: Record local workdir HEAD, tracked changes, AGENTS.md, prompt, and state storage paths in a dry-run preview and verify them again after the final lookup before any write or execution.
- `--exec`: Start Codex in the background after writing the manifest.
- `--dry-run`: Preview without writing local run files.
- `--apply`: Write private local run files.
- `--json`: Emit stable JSON output.

Documented in: `docs/local-runtime-projection-storage.md`, `docs-site/command-reference.md`

## `run status`

Show the selected local run manifest.

Discovery tier: `supporting`.

Usage:

```bash
gira run status --latest|--id RUN_ID [--ticket N] [--repo OWNER/REPO] [--state-root PATH] [--json]
```

Flags:

- `--latest`: Select the newest matching local run.
- `--id`: Select a run id.
- `--ticket`: Filter by ticket number.
- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state-root`: Override private local Gira state root.
- `--json`: Emit stable JSON output.

Documented in: `docs/local-runtime-projection-storage.md`, `docs-site/command-reference.md`

## `setup global`

Create or update the OS-user global config, workspace registry, and repo registry.

Discovery tier: `supporting`.

Usage:

```bash
gira setup global [--repo OWNER/REPO] [--path .] [--workspace NAME] [--inbox-repo OWNER/REPO] [--mode global-only|hybrid] --dry-run|--apply
```

Since: `v1.7.0`

Flags:

- `--repo`: Initial execution repo.
- `--path`: Local checkout path to validate and record. Default: .
- `--config-root`: Override global config root.
- `--workspace`: Global workspace name. Default: personal.
- `--owner`: Workspace or default owner.
- `--inbox-repo`: Backlog/intake repo for unassigned work.
- `--project-owner`: GitHub Projects v2 owner.
- `--project-title`: GitHub Projects v2 title.
- `--project-number`: GitHub Projects v2 number for disambiguation.
- `--mode`: Use global-only or hybrid repo-local contract mode.
- `--agent`: Default coding agent name.
- `--assignee`: Default assignee login.
- `--agent-label`: Preferred agent label. Repeatable or comma-separated.
- `--overwrite`: Replace existing setup files with different content.
- `--dry-run`: Preview without writing files.
- `--apply`: Write setup files.
- `--json`: Emit stable JSON output.

Examples:

- Preview global-first setup

```bash
gira setup global --repo OWNER/app --path . --workspace personal --inbox-repo OWNER/backlog --mode global-only --dry-run
```

Documented in: `README.md`, `docs/global-config-registry.md`, `docs-site/global-config.md`, `docs/workspace.md`

## `sprint close`

Close a sprint, record completed issues, and choose spillover disposition.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira sprint close --repo OWNER/REPO --iteration ID --completed 1,2 --spillover-disposition carry|drop --rollover-reason TEXT --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--iteration`: Sprint iteration identifier.
- `--completed`: Comma-separated issue numbers completed in the sprint.
- `--spillover-disposition`: Carry or drop incomplete work.
- `--rollover-reason`: Durable reason for carried or dropped work.
- `--dry-run`: Preview without mutation.
- `--apply`: Close the sprint iteration.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/sprint-release.md`, `docs-site/command-reference.md`

## `sprint plan`

Plan a sprint iteration assignment from explicit issue numbers and capacity.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira sprint plan --repo OWNER/REPO --iteration ID --capacity N --issues 1,2,3 --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--iteration`: Sprint iteration identifier.
- `--capacity`: Sprint capacity in issues or points.
- `--issues`: Comma-separated issue numbers.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply the sprint assignment.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/sprint-release.md`, `docs-site/command-reference.md`

## `sprint rollover`

Roll incomplete sprint work into a follow-up milestone.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira sprint rollover --repo OWNER/REPO [--to MILESTONE] --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--to`: Target milestone for rolled-over work.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply the rollover.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/sprint-release.md`, `docs-site/command-reference.md`

## `sprint start`

Start a planned sprint iteration and mark it active.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira sprint start --repo OWNER/REPO --iteration ID --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--iteration`: Sprint iteration identifier.
- `--dry-run`: Preview without mutation.
- `--apply`: Start the sprint iteration.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/sprint-release.md`, `docs-site/command-reference.md`

## `stats pulse`

Show a read-only recent workflow pulse for one GitHub repo.

Discovery tier: `assist`.

Usage:

```bash
gira stats pulse [OWNER/REPO] [--repo OWNER/REPO] [--since 7d] [--limit 100] [--json]
```

Since: `v2.2.0`

Flags:

- `--repo`: Target GitHub repo. May also be positional.
- `--since`: Reporting window such as 7d or YYYY-MM-DD. Default: 7d.
- `--limit`: Max GitHub rows per query. Default: 100.
- `--json`: Emit stable pulse-report/v1alpha1 JSON.

Examples:

- Render the recent repo pulse

```bash
gira stats pulse --repo OWNER/app --since 7d
```

Documented in: `docs/task-momentum-loop.md`, `docs/closure-funnel-stats.md`, `docs-site/task-momentum-loop.md`, `docs-site/closure-funnel-stats.md`

## `stats repo`

Show a read-only Closure Funnel report for one GitHub repo.

Discovery tier: `assist`.

Usage:

```bash
gira stats repo [OWNER/REPO] [--repo OWNER/REPO] [--since 90d] [--stale-days 14] [--limit 100] [--json]
```

Since: `v1.12.0`

Flags:

- `--repo`: Target GitHub repo. May also be positional.
- `--since`: Reporting window such as 90d or YYYY-MM-DD. Default: 90d.
- `--stale-days`: Count open issues and PRs stale after this many days. Default: 14.
- `--limit`: Max GitHub rows per query. Default: 100.
- `--json`: Emit stable JSON for automation.

Examples:

- Render the default repo report

```bash
gira stats repo --repo OWNER/app --since 90d
```

Documented in: `README.md`, `docs/closure-funnel-stats.md`, `docs-site/closure-funnel-stats.md`

## `stats workspace`

Planned multi-repo Closure Funnel rollup for a configured workspace.

Discovery tier: `assist`.

Usage:

```bash
gira stats workspace [--since 90d]
```

Since: `planned`

Flags:

- `--since`: Reporting window such as 90d or YYYY-MM-DD.

Examples:

- Planned workspace rollup

```bash
gira stats workspace --since 90d
```

Documented in: `docs/closure-funnel-stats.md`, `docs-site/closure-funnel-stats.md`

## `status`

Show a compact read-only status summary from GitHub issues and milestones.

Discovery tier: `assist`.

Usage:

```bash
gira status [--repo OWNER/REPO] [--json] [--stale-days N]
```

Flags:

- `--repo`: Target GitHub repo. Defaults to .gira config or git origin.
- `--all`: Summarize all execution repos from workspace config.
- `--owner`: Discover repositories owned by a user or organization.
- `--config`: Workspace config path for --all.
- `--limit`: Maximum repositories to inspect for --owner.
- `--include-archived`: Include archived repositories in --owner discovery.
- `--json`: Emit stable JSON for automation.
- `--stale-days`: Days since update before open issues count as stale.

Documented in: `README.md`, `docs-site/quickstart.md`, `docs-site/command-reference.md`

## `ticket checks`

Show linked PR checks, review blockers, and next action.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket checks [TICKET] [--repo OWNER/REPO] [--detail] [--json]
```

Since: `v1.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Ticket number. Can also be numeric positional.
- `--issue`: Compatibility alias for --ticket.
- `--detail`: Show the Actions run, attempt, and current or failed step.
- `--json`: Emit stable JSON output.

Examples:

- Inspect PR readiness

```bash
gira ticket checks
```

- Inspect the current CI step

```bash
gira ticket checks --detail
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket finish`

Merge when allowed; draft needs preview; zero checks OK if none required; cleanup opt-in.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket finish [TICKET] --dry-run|--apply [--repo OWNER/REPO] [--wait 0s] [--expect-head FULL_SHA] [--sync-local] [--cleanup-local] [--allow-no-checks]
```

Since: `v1.0.0`

Flags:

- `--wait`: Wait up to this duration for pending checks before evaluating finish gates.
- `--expect-head`: Require this full 40-character PR head SHA through refresh, merge, and native reconciliation; this pins the head, not the base.
- `--sync-local`: Opt in to syncing the local PR base branch after finish.
- `--cleanup-local`: Opt in to post-merge local cleanup: remove the clean linked ticket worktree, delete the merged ticket branch, and fast-forward the base ref without checkout. Refuses dirty, unmerged, or non-fast-forward states without forcing.
- `--allow-no-checks`: Attest zero reported checks when required-check policy is unverified. Never bypasses required, failing, pending, or unavailable checks.
- `--dry-run`: Preview finish gates and planned mutations without applying them.
- `--apply`: Apply the ready transition or merge only after the current finish gates pass.
- `--json`: Emit the structured finish result and machine-readable receipt.

Examples:

- Preview finish

```bash
gira ticket finish --dry-run
```

- Bind finish to a reviewed PR head

```bash
gira ticket finish 42 --expect-head 0123456789abcdef0123456789abcdef01234567 --dry-run
```

- Finish a PR with zero checks when required-check policy is unverified

```bash
gira ticket finish 42 --allow-no-checks --dry-run
```

- Plan local worktree, branch, and base cleanup after finish

```bash
gira ticket finish 42 --cleanup-local --dry-run
```

Documented in: `README.md`, `docs/finish-readiness-contract.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket handoff`

Compile a worker-neutral handoff packet from ticket context.

Discovery tier: `managed_delivery`.

Workflow role: `canonical_single_issue_agent_entry_point`.

Usage:

```bash
gira ticket handoff [TICKET] [planner|implementer|reviewer] [--role planner|implementer|reviewer] [--profile default|python] [--repo OWNER/REPO] [--json]
```

Since: `v1.17.0`

Flags:

- `--role`: Handoff role: planner, implementer, or reviewer. Default: implementer.
- `--profile`: Handoff profile: default or python. Default: default.
- `--json`: Emit stable worker-handoff/v1 JSON.

Examples:

- Compile an implementer handoff packet for the current branch ticket

```bash
gira ticket handoff --json
```

- Compile a reviewer handoff packet for the current branch ticket

```bash
gira ticket handoff reviewer --json
```

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`, `docs/dogfood.md`

## `ticket list`

List tickets with state, label, assignee, and milestone filters.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket list [--repo OWNER/REPO] [--state open|closed|all] [--label LABEL] [--assignee LOGIN] [--milestone TITLE] [--limit N] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--state`: Ticket state filter: open, closed, or all.
- `--label`: Label filter. Repeatable or comma-separated.
- `--assignee`: Assignee login.
- `--milestone`: Milestone title.
- `--limit`: Maximum tickets to list.
- `--json`: Emit stable JSON output.

Documented in: `README.md`, `docs-site/ticket-workflow.md`

## `ticket new`

Create a repo-bound executable GitHub issue.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira new`, `gira t new`, `gira t n`.

Usage:

```bash
gira ticket new "Title" --dry-run|--apply [--goal TEXT] [--scope TEXT] [--acceptance ITEMS] [--notes TEXT] [--body[-file] PATH] [--release-impact MODE] [--start] [--branch MODE]
```

Since: `v1.0.0`

Flags:

- `--goal`: Structured issue goal.
- `--scope`: Bounded issue scope; readiness reports needs-refinement without it.
- `--acceptance`: Semicolon-separated acceptance criteria.
- `--notes`: Additional operator notes.
- `--type`: Ticket type: epic, story, task, bug, spike, or chore.
- `--priority`: Priority: p0, p1, p2, or p3.
- `--parent`: Native GitHub parent issue for the created ticket.
- `--label`: Additional repo label that must already exist.
- `--body`: Full issue body.
- `--body-file`: Read full issue body from file or stdin with -.
- `--release-impact`: Release impact: user-facing, internal, or exempt.
- `--release-impact-reason`: Reason required for exempt.
- `--start`: Start the created ticket after apply.
- `--branch`: Branch selection for --start: auto, new, current, or an existing local/origin branch.

Examples:

- Preview structured ticket

```bash
gira ticket new "TITLE" --goal "GOAL" --scope "SCOPE" --acceptance "a;b;c" --dry-run
```

- Preview full Markdown packet

```bash
gira ticket new --title "TITLE" --body-file issue.md --dry-run
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket note`

Post a structured context note to the issue, linked PR, or both.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket note [TICKET] "BODY" --dry-run|--apply [--repo OWNER/REPO] [--kind progress|blocker|decision|handoff|summary|check] [--target auto|issue|pr|both]
```

Since: `v1.12.0`

Flags:

- `--kind`: Template kind for the note. Default: progress.
- `--target`: Comment target: auto, issue, pr, or both. Default: auto.
- `--body`: Explicit note body.
- `--body-file`: Read note body from file or stdin with -.
- `--dry-run`: Preview target resolution and rendered note without posting.
- `--apply`: Post the rendered note.

Examples:

- Preview a progress note

```bash
gira ticket note "Implemented parser path" --dry-run
```

- Post a blocker to both issue and PR

```bash
gira ticket note --kind blocker --target both --body-file note.md --apply
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket parent`

Show, set, or clear a native GitHub sub-issue parent, including cross-repository parents without adding a separate link command family.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket parent TICKET [--set PARENT|OWNER/REPO#N|--clear] [--dry-run|--apply] [--repo OWNER/REPO] [--json]
```

Since: `v1.17.0`

Flags:

- `--set`: Set the native GitHub parent issue (N or OWNER/REPO#N).
- `--clear`: Clear the native GitHub parent issue.
- `--dry-run`: Preview the parent mutation.
- `--apply`: Apply the parent mutation.

Examples:

- Preview parent link

```bash
gira ticket parent 42 --set 10 --dry-run
```

- Preview cross-repository parent link

```bash
gira ticket parent 42 --set StatPan/backlog#10 --dry-run
```

- Show current parent

```bash
gira ticket parent 42
```

Documented in: `README.md`, `docs/command-surface-boundary.md`

## `ticket pr`

Create or validate a linked PR with required issue closing text.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket pr [TICKET] --dry-run|--apply [--repo OWNER/REPO] [--draft] [--title TITLE] [--body TEXT|--body-file PATH|-]
```

Since: `v1.0.0`

Flags:

- `--draft`: Create the PR as a draft.
- `--title`: Final PR title. Default: feat: TICKET_TITLE.
- `--body`: Final PR body. Mutually exclusive with --body-file.
- `--body-file`: Read final PR body from file or stdin with -.
- `--dry-run`: Preview PR creation or validation, including final title and body.
- `--apply`: Create or validate the linked PR and move the ticket status.
- `--json`: Emit stable JSON output.

Examples:

- Open a draft PR

```bash
gira ticket pr --apply --draft
```

- Preview final title and body before creating

```bash
gira ticket pr 42 --dry-run --title "ABC-123: final title" --body-file pr-body.md
```

- Create with final title and body in one call

```bash
gira ticket pr 42 --apply --title "ABC-123: final title" --body-file pr-body.md
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket prompt`

Render a stateless planner, implementer, or reviewer prompt from ticket context.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket prompt [TICKET] [planner|implementer|reviewer] [--role planner|implementer|reviewer] [--profile default|python] [--repo OWNER/REPO] [--pr N] [--json]
```

Since: `v1.14.0`

Flags:

- `--role`: Prompt role: planner, implementer, or reviewer.
- `--profile`: Prompt profile: default or python. Default: default.
- `--pr`: Optional PR number for reviewer prompt context.
- `--json`: Emit stable JSON including the rendered prompt.

Examples:

- Render an implementation worker prompt for the current branch ticket

```bash
gira ticket prompt implementer --profile python
```

- Render a reviewer prompt with an explicit PR override

```bash
gira ticket prompt reviewer --pr 77
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket review`

Render a reviewer packet from current ticket and linked PR state.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket review [TICKET] [--repo OWNER/REPO] [--pr N] [--diff-summary] [--include-diff] [--json|--html --output PATH]
```

Since: `v1.15.0`

Flags:

- `--pr`: Optional PR number override for reviewer packet context.
- `--diff-summary`: Include changed files, diff stat, hunk headers, acceptance mapping candidates, and risk hints.
- `--include-diff`: Include the full PR diff. Output can be long and must be requested explicitly.
- `--json`: Emit stable JSON including issue, PR, evidence, repo guidance, verdict schema, and prompt fields.
- `--html`: Write a static local HTML review packet.
- `--output`: Output path for --html.

Examples:

- Render reviewer packet for current branch ticket

```bash
gira ticket review --diff-summary
```

- Render reviewer packet with an explicit PR override

```bash
gira ticket review --ticket 42 --pr 77 --json
```

- Write a local review packet page

```bash
gira ticket review 42 --repo OWNER/app --diff-summary --html --output out/gira/review-42.html
```

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`, `docs/dogfood.md`

## `ticket self-review`

Post a self-review check note for the current branch ticket and linked PR.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket self-review [TICKET] [--repo OWNER/REPO] [--pr N] [--diff-summary] --dry-run|--apply [--json]
```

Since: `v1.18.0`

Flags:

- `--pr`: Optional PR number override for self-review context.
- `--diff-summary`: Include compact PR diff summary in the check note. Default: true.
- `--dry-run`: Preview the self-review PR note without posting.
- `--apply`: Post the self-review check note to the linked PR.
- `--json`: Emit stable ticket-self-review-report/v1 JSON.

Examples:

- Preview current branch self-review note

```bash
gira ticket self-review --diff-summary --dry-run
```

- Post current branch self-review note

```bash
gira ticket self-review --diff-summary --apply
```

Documented in: `docs-site/ticket-workflow.md`, `docs-site/command-reference.md`, `docs/dogfood.md`

## `ticket start`

Start a ready issue with branch selection.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira start`.

Usage:

```bash
gira ticket start [TICKET] --dry-run|--apply [--repo OWNER/REPO] [--base BRANCH] [--branch auto|new|current|NAME] [--create|--current|--adopt BRANCH]
```

Since: `v1.0.0`

Flags:

- `--base`: Explicit lifecycle base branch override recorded on the ticket.
- `--branch`: Select auto, new, current, or an existing local/origin branch. Without it, the repository auto policy is used.
- `--create`: Create the policy-suggested work branch.
- `--current`: Bind the current branch without checkout or push.
- `--adopt`: Bind an existing local or origin branch without checkout or push.
- `--json`: Emit the stable ticket-status/v1 JSON contract with issue, branch, PR, checks, review, evidence, blockers, warnings, and next action.

Examples:

- Start with the automatic branch policy

```bash
gira ticket start 42 --apply
```

- Bind a named existing branch

```bash
gira ticket start 42 --branch team/work --apply
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket status`

Report ticket status, linked PR blockers, and next action.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket status [TICKET] [--repo OWNER/REPO] [--json|--html --output PATH]
```

Since: `v1.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Ticket number. Can also be numeric positional.
- `--issue`: Compatibility alias for --ticket.
- `--json`: Emit the stable ticket-status/v1 JSON contract with issue, branch, PR, checks, review, evidence, blockers, warnings, and next action.
- `--html`: Write a static local HTML report from ticket-status/v1.
- `--output`: Output path for --html.

Examples:

- Inspect current branch ticket

```bash
gira ticket status
```

- Export a ticket status page

```bash
gira ticket status 42 --repo OWNER/app --html --output out/gira/ticket-42.html
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket supersede`

Close a ticket as superseded and create a linked replacement ticket.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket supersede [TICKET] --replacement-title TITLE --body-file PATH|- --dry-run|--apply [--repo OWNER/REPO] [--close-draft-pr]
```

Since: `v1.12.0`

Flags:

- `--replacement-title`: Title for the replacement issue.
- `--body`: Replacement issue body.
- `--body-file`: Read replacement issue body from file or stdin with -.
- `--label`: Additional replacement issue label.
- `--milestone`: Override replacement issue milestone.
- `--close-draft-pr`: Close a linked draft PR when superseding.
- `--dry-run`: Preview all planned mutations.
- `--apply`: Create the replacement, cross-link notes, status update, and close the original.

Examples:

- Preview a replacement ticket

```bash
gira ticket supersede 64 --replacement-title "Define release gate" --body-file replacement.md --dry-run
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket transition`

Move a ticket to a status through a declared workflow transition.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket transition [TICKET] --to STATUS --dry-run|--apply [--repo OWNER/REPO] [--json]
```

Since: `v3.1.0`

Flags:

- `--to`: Target workflow status name.
- `--dry-run`: Preview the status, close, or reopen actions.
- `--apply`: Set the status label and close (completed) or reopen as the category requires.

Examples:

- Mark a released ticket done

```bash
gira ticket transition 42 --to done --dry-run
```

Documented in: `docs/workflow-model.md`

## `ticket view`

Show a Gira operating card for the ticket, linked PR, blockers, and next action. Alias: gira ticket show.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira ticket show`.

Usage:

```bash
gira ticket view|show [TICKET] [--repo OWNER/REPO] [--json]
```

Since: `v1.12.0`

Examples:

- Inspect current branch ticket context

```bash
gira ticket view
```

- Inspect an explicit ticket with the show alias

```bash
gira ticket show 42 --repo OWNER/app
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `ticket wait`

Wait for pending linked PR checks without merging.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira ticket wait [TICKET] [--repo OWNER/REPO] [--timeout 5m] [--interval 5s] [--detail] [--json]
```

Since: `v1.0.0`

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--ticket`: Ticket number. Can also be numeric positional.
- `--issue`: Compatibility alias for --ticket.
- `--timeout`: Pending-check wait timeout. Default: 5m.
- `--interval`: Pending-check poll interval. Default: 5s.
- `--detail`: Show the Actions run, attempt, and current or failed step.
- `--json`: Emit stable JSON output.

Examples:

- Wait for CI

```bash
gira ticket wait --timeout 5m
```

- Watch CI step changes

```bash
gira ticket wait --detail --timeout 5m
```

Documented in: `README.md`, `docs-site/ticket-workflow.md`, `docs/dogfood.md`

## `upgrade`

Check the latest release and print safe upgrade instructions for the installed channel.

Discovery tier: `supporting`.

Compatibility aliases: `gira update`.

Usage:

```bash
gira upgrade [--channel auto|install.sh|uv|pipx|pip|homebrew|npm|bun|go|unknown] [--notify-once] [--json]
```

Flags:

- `--channel`: Installed channel to use for the next-step command.
- `--notify-once`: Emit a local once-per-version update notice when a newer release exists.
- `--json`: Emit stable JSON upgrade info.

Documented in: `README.md`, `docs-site/install.md`

## `version`

Show the Gira build version and optionally compare it with the repository head.

Discovery tier: `supporting`.

Usage:

```bash
gira version [--check] [--repo OWNER/REPO] [--json]
```

Flags:

- `--check`: Compare the build commit with the repository default branch head and exit nonzero when the build is stale.
- `--repo`: Gira source repo to compare against for --check. Defaults to StatPan/gira.
- `--json`: Emit stable JSON version or version-check info.

Documented in: `README.md`, `docs-site/install.md`

## `work pr`

Validate or create a linked PR with Closes #N and update review status.

Discovery tier: `compatibility`.

Usage:

```bash
gira work pr --repo OWNER/REPO --issue N --dry-run|--apply [--draft] [--title TITLE] [--body TEXT|--body-file PATH|-] [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--draft`: Create or keep the PR as draft.
- `--title`: Final PR title.
- `--body`: Final PR body.
- `--body-file`: Read the final PR body from file, or - for stdin.
- `--dry-run`: Preview without mutation.
- `--apply`: Create or update the linked PR.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `work start`

Verify a ready issue, then create or explicitly bind its branch and move to in-progress.

Discovery tier: `compatibility`.

Usage:

```bash
gira work start --repo OWNER/REPO --issue N --branch auto|new|current|NAME --dry-run|--apply [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--branch`: Branch selection: auto, new, current, or NAME.
- `--create`: Create the policy-suggested work branch.
- `--current`: Bind the current work branch.
- `--adopt`: Bind an existing local or origin work branch.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply branch and status changes.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `work status`

Report issue status, linked PR blockers, and next action.

Discovery tier: `compatibility`.

Usage:

```bash
gira work status --repo OWNER/REPO --issue N [--json]
```

Flags:

- `--repo`: Target GitHub repo in OWNER/REPO format.
- `--issue`: Issue number.
- `--json`: Emit stable JSON output.

Documented in: `docs-site/ticket-workflow.md`, `docs/cli-mcp-workflow-parity.md`

## `workspace backlog`

List inbox tickets and repo issues together. Alias: workspace list.

Discovery tier: `managed_delivery`.

Compatibility aliases: `gira workspace list`.

Usage:

```bash
gira workspace backlog [--config .gira/config.yaml] [--repo OWNER/REPO] [--limit N] [--queue-detail] [--cache-ttl 5m] [--refresh] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--repo`: Narrow to execution repos.
- `--limit`: Maximum execution repos to inspect.
- `--active-only`: Show only repositories with open work or an active milestone.
- `--queue-detail`: Fetch per-ticket queue detail in parallel and cache it under the status cache TTL.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace capability`

Check inbox and execution repo read/write permissions.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace capability [--config .gira/config.yaml] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace init`

Create a workspace contract for personal or repo-bound backlog use.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace init --inbox-repo OWNER/REPO [--repo OWNER/REPO] [--scope repo|global] [--merge] --dry-run|--apply [--path .] [--config-root PATH] [--json]
```

Flags:

- `--inbox-repo`: Backlog/intake repo in OWNER/REPO format.
- `--repo`: Initial execution repo.
- `--scope`: Workspace config scope: repo or global.
- `--name`: Workspace name.
- `--owner`: Workspace owner.
- `--project-owner`: GitHub Projects v2 owner.
- `--project-title`: GitHub Projects v2 title.
- `--project-number`: GitHub Projects v2 number.
- `--merge`: Merge workspace fields into an existing repo-local config.
- `--overwrite`: Replace existing workspace files with different content.
- `--path`: Local checkout path for repo-scoped config. Default: .
- `--config-root`: Override global config root.
- `--dry-run`: Preview without mutation.
- `--apply`: Write the workspace contract.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`, `docs-site/global-config.md`

## `workspace project adopt`

Register an existing profile or organization GitHub Project in workspace.project.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace project adopt --owner OWNER (--title TITLE | --number N) --dry-run|--apply [--config .gira/config.yaml] [--json]
```

Flags:

- `--owner`: GitHub Project owner.
- `--title`: GitHub Project title.
- `--number`: GitHub Project number.
- `--config`: Explicit workspace config path.
- `--dry-run`: Plan Project adoption without mutation.
- `--apply`: Apply Project adoption.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace project plan`

Inspect repository Project visibility without mutation.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace project plan [--config .gira/config.yaml] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace repos sync`

Discover GitHub owner/org repos and update a global workspace execution repo allowlist.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace repos sync [--owner OWNER] [--workspace NAME] --dry-run|--apply [--include-archived]
```

Since: `v1.8.0`

Flags:

- `--owner`: GitHub user or organization. Defaults to workspace.owner.
- `--workspace`: Global workspace name. Defaults to global config default_workspace.
- `--include-archived`: Include archived repositories.

Examples:

- Preview owner repo sync

```bash
gira workspace repos sync --owner OWNER --workspace personal --dry-run
```

Documented in: `docs/global-config-registry.md`, `docs-site/global-config.md`, `docs/workspace.md`

## `workspace status`

Show inbox and execution repo state from a workspace config or global workspace registry.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace status [--config .gira/config.yaml] [--repo OWNER/REPO] [--limit N] [--active-only] [--queue-detail] [--cache-ttl 5m] [--refresh] [--json]
```

Since: `v1.0.0`

Flags:

- `--config`: Explicit workspace config path. Defaults to global registry, then .gira/config.yaml.
- `--cache-root`: Override the workspace status cache root.
- `--cache-ttl`: Reuse recent per-repo status cache for this duration. Default: 5m.
- `--max-concurrency`: Bound concurrent repo status fetches. Default: 8.
- `--refresh`: Ignore cached status and fetch fresh data.
- `--repo`: Narrow status to one or more execution repos.
- `--limit`: Inspect only the first N selected execution repos.
- `--active-only`: Show only execution repos with open work or an active milestone.
- `--queue-detail`: Fetch per-ticket queue detail in parallel and cache it under the status cache TTL.
- `--json`: Emit stable JSON.

Examples:

- Read the default workspace

```bash
gira workspace status
```

- Inspect a bounded subset

```bash
gira workspace status --limit 10 --active-only
```

Documented in: `README.md`, `docs/workspace.md`, `docs-site/global-config.md`

## `workspace sync`

Sync Gira metadata across inbox and execution repos.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace sync --dry-run|--apply [--config .gira/config.yaml] [--bootstrap-issues] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--bootstrap-issues`: Enable creation of default Gira bootstrap issues.
- `--dry-run`: Plan sync without creating or updating GitHub metadata.
- `--apply`: Apply the sync.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace ticket new`

Create a repo-agnostic inbox ticket and optionally route it to a repo.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace ticket new "Title" [--title TITLE] [--body TEXT|--body-file PATH|-] [--repo OWNER/REPO --dry-run|--apply] [--config .gira/config.yaml] [--json]
```

Flags:

- `--title`: Ticket title. Can also be a positional title.
- `--body`: Ticket body text.
- `--body-file`: Read the ticket body from file, or - for stdin.
- `--repo`: Target execution repo for routing.
- `--dry-run`: Preview without mutation.
- `--apply`: Create the inbox ticket and apply routing.
- `--config`: Explicit workspace config path.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace ticket route`

Route an inbox ticket to an execution repository.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace ticket route --ticket N --repo OWNER/REPO --dry-run|--apply [--config .gira/config.yaml] [--json]
```

Flags:

- `--ticket`: Inbox ticket number.
- `--repo`: Target execution repo in OWNER/REPO format.
- `--dry-run`: Preview without mutation.
- `--apply`: Apply routing.
- `--config`: Explicit workspace config path.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

## `workspace validate`

Validate inbox backlog routing readiness without mutation.

Discovery tier: `managed_delivery`.

Usage:

```bash
gira workspace validate [--config .gira/config.yaml] [--json]
```

Flags:

- `--config`: Explicit workspace config path.
- `--json`: Emit stable JSON output.

Documented in: `docs/workspace.md`, `docs-site/workspace.md`

