#!/usr/bin/env bash
# Require a successful, non-expired candidate from the canonical release workflow.
set -euo pipefail

repo=${1:?repository required}
sha=${2:?commit SHA required}
version=${3:?version required}
[[ "$sha" =~ ^[a-f0-9]{40}$ && "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]

runs=$(gh api --method GET --paginate "repos/$repo/actions/workflows/release.yml/runs" \
  -f branch=main -f event=workflow_dispatch -f status=success -f head_sha="$sha" \
  -F per_page=100 | jq -r --arg sha "$sha" '
    .workflow_runs[] | select(.head_sha == $sha and .head_branch == "main"
      and .event == "workflow_dispatch" and .conclusion == "success") | .id')

for run in $runs; do
  artifacts=$(gh api --method GET "repos/$repo/actions/runs/$run/artifacts" \
    -f name="candidate-bundle-$version")
  if jq -e --arg name "candidate-bundle-$version" \
    'any(.artifacts[]; .name == $name and .expired == false)' <<< "$artifacts" >/dev/null; then
    printf 'Release candidate verified: %s/actions/runs/%s\n' "https://github.com/$repo" "$run"
    exit 0
  fi
done

printf 'No successful release candidate for %s at %s. Dispatch Go release on main before tagging.\n' "$version" "$sha" >&2
exit 1
