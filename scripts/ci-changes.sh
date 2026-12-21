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
      case "$path" in
        .github/workflows/*|scripts/ci-changes.sh|scripts/test-ci-changes.sh|install.sh)
          full=true
          ;;
        scripts/refresh-docs-contract.go)
          go=true
          docs=true
          ;;
        scripts/check-docs-contract.sh|scripts/check-docs-links.mjs|scripts/build-docs-site.sh)
          docs=true
          scripts=true
          ;;
        scripts/check-security-deps.mjs)
          docs=true
          npm=true
          ;;
        *.go|go.mod|go.sum|cmd/*|internal/*|templates/*)
          go=true
          ;;
        docs/*|docs-site/*|README.md|AGENTS.md|CHANGELOG.md)
          docs=true
          ;;
        packages/npm/*)
          npm=true
          ;;
        package.json|package-lock.json)
          docs=true
          npm=true
          ;;
        packages/pypi/*)
          pypi=true
          ;;
        scripts/*)
          scripts=true
          ;;
        *)
          full=true
          ;;
      esac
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
