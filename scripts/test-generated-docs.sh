#!/usr/bin/env bash
# Regression tests for scripts/check-generated-docs.sh, including a committed
# deletion recreated as an untracked file by the docs refresh step.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
check="$root/scripts/check-generated-docs.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

git init -q -b main "$tmp/repo"
cd "$tmp/repo"
git config user.name test
git config user.email test@example.invalid
mkdir -p docs-site docs/skills
generated=(
  docs-site/command-reference.md
  docs-site/command-capabilities.md
  docs-site/agent-operator-skill.md
  docs/skills/gira-agent-operator.md
)
for file in "${generated[@]}"; do
  printf 'baseline\n' >"$file"
done
printf 'guide\n' >docs/guide.md
git add -A
git commit -q -m base

sh "$check" . >/dev/null || fail "clean generated docs must pass"

# A stale committed generated file fails the diff check.
printf 'stale\n' >>docs-site/command-reference.md
if sh "$check" . >/dev/null 2>&1; then fail "modified generated docs must fail"; fi
git checkout -- docs-site/command-reference.md

# A deleted tracked file (even with refresh recreating it) must fail.
rm docs-site/command-reference.md
if sh "$check" . >/dev/null 2>&1; then fail "deleted tracked generated docs must fail"; fi
git checkout -- docs-site/command-reference.md

# A committed deletion recreated as untracked by refresh must fail.
git rm -q docs-site/command-reference.md
git commit -q -m "delete generated docs page"
printf 'baseline\n' >docs-site/command-reference.md
if sh "$check" . >/dev/null 2>&1; then fail "untracked recreated generated docs must fail"; fi

echo "generated docs verification tests passed"
