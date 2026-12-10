#!/usr/bin/env bash
# Hermetic contract test: a missing, unrelated or failed candidate never qualifies.
set -euo pipefail
root=$(cd "$(dirname "$0")" && pwd)
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
export PATH="$fixture:$PATH"
export TEST_SHA=0123456789012345678901234567890123456789
cat > "$fixture/gh" <<'MOCK'
#!/usr/bin/env bash
set -eu
case " $* " in
  *'/actions/workflows/release.yml/runs '*)
    status=success; sha=$TEST_SHA; branch=main
    case "$CASE" in
      failed) status=failure;;
      wrong-sha) sha=ffffffffffffffffffffffffffffffffffffffff;;
      wrong-branch) branch=topic;;
      api-error) exit 1;;
    esac
    printf '{"workflow_runs":[{"id":123,"head_sha":"%s","head_branch":"%s","event":"workflow_dispatch","conclusion":"%s"}]}\n' "$sha" "$branch" "$status"
    ;;
  *'/actions/runs/123/artifacts '*)
    name=candidate-bundle-v4.1.0; expired=false
    case "$CASE" in
      wrong-version) name=candidate-bundle-v4.2.0;;
      expired) expired=true;;
      no-bundle) printf '{"artifacts":[]}\n'; exit 0;;
    esac
    printf '{"artifacts":[{"name":"%s","expired":%s}]}\n' "$name" "$expired"
    ;;
  *) exit 1;;
esac
MOCK
chmod +x "$fixture/gh"
CASE=pass bash "$root/require-release-candidate.sh" example/gira "$TEST_SHA" v4.1.0
for scenario in failed wrong-sha wrong-branch api-error wrong-version expired no-bundle; do
  if CASE="$scenario" bash "$root/require-release-candidate.sh" example/gira "$TEST_SHA" v4.1.0 >"$fixture/output" 2>&1; then
    printf 'Unexpected candidate acceptance: %s\n' "$scenario" >&2
    exit 1
  fi
done
printf 'Release candidate gate rejection cases passed.\n'
