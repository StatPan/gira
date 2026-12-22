#!/usr/bin/env bash
# Tests for scripts/ci-changes.sh using a temporary git fixture repository.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
script="$root/scripts/ci-changes.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

git init -q -b main "$tmp/repo"
cd "$tmp/repo"
git config user.name test
git config user.email test@example.invalid
git commit -q --allow-empty -m base
base=$(git rev-parse HEAD)

fail() { echo "FAIL: $*" >&2; exit 1; }

commit_changes() {
  local name="$1"
  shift
  git checkout -q -b "$name" "$base"
  local path
  for path in "$@"; do
    mkdir -p "$(dirname "$path")"
    printf 'change\n' >>"$path"
  done
  git add -A
  git commit -q -m "$name"
}

run_pr() {
  local branch="$1" labels="${2:-}"
  EVENT_NAME=pull_request \
    BASE_SHA="$base" \
    HEAD_SHA="$(git rev-parse "$branch")" \
    PR_LABELS="$labels" \
    bash "$script"
}

assert_flag() {
  local out="$1" key="$2" want="$3" case_name="$4"
  local got
  got=$(printf '%s\n' "$out" | sed -n "s/^${key}=//p")
  [[ "$got" == "$want" ]] || fail "${case_name}: ${key} got='${got}' want='${want}'"
}

expect() {
  local case_name="$1" full="$2" go="$3" docs="$4" npm="$5" pypi="$6" scripts="$7" out="$8"
  assert_flag "$out" full "$full" "$case_name"
  assert_flag "$out" go "$go" "$case_name"
  assert_flag "$out" docs "$docs" "$case_name"
  assert_flag "$out" npm "$npm" "$case_name"
  assert_flag "$out" pypi "$pypi" "$case_name"
  assert_flag "$out" scripts "$scripts" "$case_name"
}

# Docs-only changes select docs, not go/npm/pypi/scripts.
commit_changes docs-only docs/guide.md docs-site/page.md README.md CHANGELOG.md "docs/with space.md"
out=$(run_pr docs-only)
expect docs-only false false true false false false "$out"

# Go changes select only go.
commit_changes go-only internal/gira/example.go cmd/gira/main.go templates/default/AGENTS.md.j2 go.mod
out=$(run_pr go-only)
expect go-only false true false false false false "$out"

# npm changes select only npm.
commit_changes npm-only packages/npm/bin/gira.js
out=$(run_pr npm-only)
expect npm-only false false false true false false "$out"

# Root node manifests affect both docs build and npm checks.
commit_changes root-node package.json package-lock.json
out=$(run_pr root-node)
expect root-node false false true true false false "$out"

# security dependency checker affects docs build and npm pretest.
commit_changes security-deps scripts/check-security-deps.mjs
out=$(run_pr security-deps)
expect security-deps false false true true false false "$out"

# PyPI changes select only pypi.
commit_changes pypi-only packages/pypi/src/gira_cli/installer.py
out=$(run_pr pypi-only)
expect pypi-only false false false false true false "$out"

# Generic scripts select script checks.
commit_changes scripts-only scripts/lifecycle-measure.sh
out=$(run_pr scripts-only)
expect scripts-only false false false false false true "$out"

# Docs tooling and refresh generator affect docs and their own areas.
commit_changes docs-script scripts/check-docs-contract.sh scripts/check-docs-links.mjs scripts/build-docs-site.sh scripts/check-generated-docs.sh scripts/test-generated-docs.sh scripts/check-docs-analytics.mjs scripts/test-docs-analytics.mjs
out=$(run_pr docs-script)
expect docs-script false false true false false true "$out"
commit_changes refresh-docs scripts/refresh-docs-contract.go
out=$(run_pr refresh-docs)
expect refresh-docs false true true false false false "$out"
commit_changes docs-generator internal/gira/docs_contract.go internal/gira/command_registry.go internal/gira/agent_guidance.go
out=$(run_pr docs-generator)
expect docs-generator false true true false false false "$out"

# Nested Node manifests keep their original area and add npm checks.
commit_changes nested-manifest templates/default/package.json
out=$(run_pr nested-manifest)
expect nested-manifest false true false true false false "$out"
commit_changes docs-manifest docs-site/package.json
out=$(run_pr docs-manifest)
expect docs-manifest false false true true false false "$out"

# Workflow, CI helper, install script and unknown paths force the full suite.
for case_name in workflow ci-install unknown; do
  case "$case_name" in
    workflow) branch=ci-workflow; path=.github/workflows/release.yml ;;
    ci-install) branch=ci-install; path=install.sh ;;
    unknown) branch=ci-unknown; path=LICENSE ;;
  esac
  commit_changes "$branch" "$path"
  out=$(run_pr "$branch")
  expect "$case_name" true true true true true true "$out"
done

# The ci:full label forces the full suite even on a docs-only diff.
out=$(run_pr docs-only "bug,ci:full")
expect label-full true true true true true true "$out"

# An unrelated label does not force full.
out=$(run_pr docs-only "bug,area:infra")
expect label-other false false true false false false "$out"

# Non-PR events always force the full suite without requiring a PR diff.
out=$(cd "$tmp" && EVENT_NAME=push bash "$script")
expect push-full true true true true true true "$out"
out=$(cd "$tmp" && EVENT_NAME=schedule bash "$script")
expect schedule-full true true true true true true "$out"
out=$(cd "$tmp" && EVENT_NAME=workflow_dispatch bash "$script")
expect dispatch-full true true true true true true "$out"

# GITHUB_OUTPUT receives the same flags.
out_file="$tmp/github-output"
: >"$out_file"
out=$(GITHUB_OUTPUT="$out_file" run_pr docs-only)
expect github-output false false true false false false "$(cat "$out_file")"

# Missing or malformed PR commits fail closed instead of silently selecting nothing.
if EVENT_NAME=pull_request BASE_SHA=bad HEAD_SHA="$base" PR_LABELS="" bash "$script" >/dev/null 2>&1; then
  fail "invalid SHA must fail"
fi
if EVENT_NAME=pull_request BASE_SHA=0123456789012345678901234567890123456789 HEAD_SHA="$base" PR_LABELS="" bash "$script" >/dev/null 2>&1; then
  fail "missing base commit must fail"
fi

echo "ci-changes tests passed"
