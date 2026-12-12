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
- **Manual inputs**: a literal 40-hex SHA, and `--body`/`--body-file` content the operator had to author.
- **Command seconds** per phase, and **wall seconds** from the first command to the last.
- **Cleanup state** at the end:
  - issue state and `status:*` label
  - remote branch left
  - local branch left
  - worktree left
  - local base branch synced with origin

Phases are free-form labels. Use `create`, `start`, `pr`, `fix`, `checks`, `review`, `premerge`, `merge`, `verify`, and `cleanup` so tasks compare.

## Usage

```sh
export LIFECYCLE_LOG=/tmp/task-1234.jsonl
M=scripts/lifecycle-measure.sh
$M run start -- gira ticket start 1234 --apply
$M run checks -- gh pr checks 1240 --watch
$M probe OWNER/REPO 1234 issue/1234-some-branch   # run from the primary checkout
$M report
```

## Rules

- Never merge a real PR twice to get a measurement.
- The `gh` comparison column comes from one of two sources:
  - an isolated fixture repository
  - the minimal `gh` command sequence that gives the **same protections**

  A derived column must say it is derived.
- Code editing and test runs are not lifecycle cost. Leave them out of the wrapped commands.
