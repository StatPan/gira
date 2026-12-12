# Lifecycle Measurement

Gira has to earn its place by making whole tasks cheaper or safer than raw
`gh` + `git`, not by single-command latency. This protocol measures one task
from its first command to final cleanup (#1023, part of the #1012 go/no-go).

## What is counted

- **Invocations** per phase, split by tool:
  - `gira`
  - `gh`: any `gh` call during a Gira-driven task is a fallback
  - `git`
  - other
- **Failed or blocked attempts**: non-zero exit.
- **Manual inputs**, as a token heuristic:
  - a 40-hex SHA argument
  - a body flag (`--body`, `-b`, `--body-file`, `-F`) whose content the operator had to author

  A SHA passed through a shell variable counts the same as a pasted one. A body hidden in combined short flags, such as `-dbTEXT`, is not counted.

  For `gh` and `gira`, argument values are never logged. Only the command path, plain numbers, and flag names are kept.
- **Command seconds** per phase.
- **Wall seconds** from the first command to the end of the last command or cleanup probe, whichever is later.
- **Cleanup state** at the end:
  - issue state and `status:*` label
  - remote branch left
  - local branch left
  - worktree left
  - local base branch synced with the repository's remote (the default branch, or the one given with `--base`)

  Each cleanup check is `unknown` when git itself failed, never silently `false`.

Phases are free-form labels. Use `create`, `start`, `pr`, `fix`, `checks`, `review`, `premerge`, `merge`, `verify`, and `cleanup` so tasks compare.

## Usage

```sh
export LIFECYCLE_LOG=/tmp/task-1234.jsonl
M=scripts/lifecycle-measure.sh
$M run start -- gira ticket start 1234 --apply
$M run checks -- gh pr checks 1240 --watch
$M probe OWNER/REPO 1234 issue/1234-some-branch --worktree ../wt1234
$M report
```

Requires bash 4+, git 2.43+, `jq`, and GNU `date`. The log is created owner-only.

## Rules

- Never merge a real PR twice to get a measurement.
- The `gh` comparison column comes from one of two sources:
  - an isolated fixture repository
  - the minimal `gh` command sequence that gives the **same protections**

  A derived column must say it is derived.
- Code editing and test runs are not lifecycle cost. Leave them out of the wrapped commands.
