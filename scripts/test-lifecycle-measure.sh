#!/usr/bin/env bash
# Tests for scripts/lifecycle-measure.sh using stub gira/gh/git on PATH.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
measure="$root/scripts/lifecycle-measure.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/bin"
for tool in gira gh; do
  printf '#!/bin/sh\nexit 0\n' >"$tmp/bin/$tool"
  chmod +x "$tmp/bin/$tool"
done
export PATH="$tmp/bin:$PATH"
export LIFECYCLE_LOG="$tmp/log.jsonl"

fail() { echo "FAIL: $*" >&2; exit 1; }

sha=0123456789abcdef0123456789abcdef01234567
"$measure" run start -- gira ticket start 1 --apply
"$measure" run pr -- gira ticket pr 1 --apply --body-file body.md
"$measure" run checks -- gh pr checks 2 --watch
"$measure" run merge -- gira ticket finish 1 --apply --expect-head "$sha"
"$measure" run merge -- "$tmp/bin/gira" ticket finish 1 --apply
if "$measure" run cleanup -- false; then fail "failing command must propagate its exit status"; fi
if "$measure" run cleanup 2>/dev/null; then fail "missing command must be rejected"; fi

[[ $(jq -s 'length' "$LIFECYCLE_LOG") == 6 ]] || fail "expected 6 logged invocations"
[[ $(jq -rs 'map(select(.tool=="gira"))|length' "$LIFECYCLE_LOG") == 4 ]] || fail "gira classified by basename, including absolute path"
[[ $(jq -rs 'map(select(.tool=="gh"))|length' "$LIFECYCLE_LOG") == 1 ]] || fail "gh count"
[[ $(jq -rs 'map(select(.exit!=0))|length' "$LIFECYCLE_LOG") == 1 ]] || fail "failed count"
[[ $(jq -rs 'map(select(.manual|index("sha")))|length' "$LIFECYCLE_LOG") == 1 ]] || fail "literal full SHA must be flagged once"
[[ $(jq -rs 'map(select(.manual|index("body")))|length' "$LIFECYCLE_LOG") == 1 ]] || fail "body input must be flagged"
[[ $(jq -rs '.[0].argv|join(" ")' "$LIFECYCLE_LOG") == "gira ticket start 1 --apply" ]] || fail "argv preserved"

report=$("$measure" report)
grep -Eq '^TOTAL +4 +1 +0 +1 +1 +2 ' <<<"$report" || fail "report totals: $report"
grep -Eq '^checks +0 +1 ' <<<"$report" || fail "report phase row: $report"
# Phases are ordered by first use.
[[ $(awk 'NR>1{print $1}' <<<"$report" | head -5 | tr '\n' ' ') == "start pr checks merge cleanup " ]] || fail "phase order: $report"

echo "lifecycle-measure tests passed"
