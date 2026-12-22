#!/usr/bin/env bash
# Classify changed paths for CI selection.
#
# Emits full/go/docs/npm/pypi/scripts booleans as key=value lines and appends
# the same lines to $GITHUB_OUTPUT when set. The full suite is forced for:
#   - every non-pull_request event (main push, tags, schedule, dispatch)
#   - pull requests labeled ci:full
#   - workflow/CI/install changes
#   - any path that is not mapped to a selected area (fail-safe)
set -euo pipefail

emit() {
  printf '%s=%s\n' "$1" "$2"
  if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
    printf '%s=%s\n' "$1" "$2" >> "$GITHUB_OUTPUT"
  fi
}

full=false
go=false
docs=false
npm=false
pypi=false
scripts=false

classify_path() {
  local path="$1"
  local known=false

  case "$path" in
    .github/workflows/*|scripts/ci-changes.sh|scripts/test-ci-changes.sh|install.sh)
      full=true
      return 0
      ;;
  esac

  case "$path" in
    *.go|go.mod|go.sum|cmd/*|internal/*|templates/*)
      go=true
      known=true
      ;;
  esac

  case "$path" in
    docs/*|docs-site/*|README.md|AGENTS.md|CHANGELOG.md)
      docs=true
      known=true
      ;;
  esac

  case "$path" in
    packages/npm/*)
      npm=true
      known=true
      ;;
  esac

  case "$path" in
    packages/pypi/*)
      pypi=true
      known=true
      ;;
  esac

  case "$path" in
    scripts/*.sh)
      scripts=true
      known=true
      ;;
  esac

  # Root Node manifests affect both the docs build and npm wrapper checks.
  case "$path" in
    package.json|package-lock.json|pnpm-lock.yaml)
      docs=true
      npm=true
      known=true
      ;;
  esac

  # Nested Node manifests are scanned by scripts/check-security-deps.mjs from
  # both npm tests and the docs build, so keep their original area and add npm.
  case "$path" in
    */package.json|*/package-lock.json|*/pnpm-lock.yaml)
      npm=true
      known=true
      ;;
  esac

  case "$path" in
    scripts/check-docs-contract.sh|scripts/check-docs-links.mjs|scripts/build-docs-site.sh|scripts/check-generated-docs.sh|scripts/test-generated-docs.sh|scripts/check-docs-analytics.mjs|scripts/test-docs-analytics.mjs)
      docs=true
      scripts=true
      known=true
      ;;
  esac

  case "$path" in
    scripts/check-security-deps.mjs)
      docs=true
      npm=true
      known=true
      ;;
  esac

  # Docs refresh entry point and the generator implementation it executes.
  case "$path" in
    scripts/refresh-docs-contract.go|internal/gira/docs_contract.go|internal/gira/agent_guidance.go|internal/gira/command_registry.go)
      docs=true
      known=true
      ;;
  esac

  if [[ "$known" != true ]]; then
    full=true
  fi
}

if [[ "${EVENT_NAME:-}" == pull_request ]]; then
  case ",${PR_LABELS:-}," in
    *,ci:full,*) full=true ;;
  esac
  if [[ "$full" != true ]]; then
    base="${BASE_SHA:-}"
    head="${HEAD_SHA:-}"
    if [[ ! "$base" =~ ^[0-9a-f]{40}$ || ! "$head" =~ ^[0-9a-f]{40}$ ]]; then
      echo "ci-changes: invalid pull_request base/head SHA" >&2
      exit 1
    fi
    if ! git cat-file -e "${base}^{commit}" 2>/dev/null || ! git cat-file -e "${head}^{commit}" 2>/dev/null; then
      echo "ci-changes: pull_request base/head commit is missing from the checkout" >&2
      exit 1
    fi

    diff_file="$(mktemp)"
    trap 'rm -f "$diff_file"' EXIT
    git diff -z --name-only --no-renames "${base}...${head}" >"$diff_file"
    while IFS= read -r -d '' path; do
      classify_path "$path"
      if [[ "$full" == true ]]; then
        break
      fi
    done <"$diff_file"
  fi
else
  full=true
fi

if [[ "$full" == true ]]; then
  go=true
  docs=true
  npm=true
  pypi=true
  scripts=true
fi

emit full "$full"
emit go "$go"
emit docs "$docs"
emit npm "$npm"
emit pypi "$pypi"
emit scripts "$scripts"
