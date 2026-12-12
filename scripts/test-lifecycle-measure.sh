#!/usr/bin/env bash
# Tests for scripts/lifecycle-measure.sh with stub gira/gh and a local fixture remote.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
measure="$root/scripts/lifecycle-measure.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

mkdir -p "$tmp/bin"
printf '#!/bin/sh\nexit 0\n' >"$tmp/bin/gira"
cat >"$tmp/bin/gh" <<'SH'
#!/bin/sh
case "$1 $2" in
  "issue view") echo '{"state":"CLOSED","status":"status:done"}' ;;
  "repo view") echo main ;;
esac
exit 0
SH
chmod +x "$tmp/bin/gira" "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH"
export LIFECYCLE_LOG="$tmp/log.jsonl"

# --- run: counting, exit status, manual-input heuristics -------------------
sha=0123456789abcdef0123456789abcdef01234567
"$measure" run start -- gira ticket start 1 --apply
"$measure" run pr -- gira ticket pr 1 --apply --body-file body.md
"$measure" run pr -- gira ticket new "Document the --body flag" --apply
"$measure" run checks -- gh pr checks 2 --watch
"$measure" run merge -- gira ticket finish 1 --apply --expect-head "$sha"
"$measure" run merge -- "$tmp/bin/gira" ticket finish 1 --apply --expect-head="${sha^^}"
rc=0; "$measure" run cleanup -- sh -c 'exit 37' || rc=$?
[[ $rc == 37 ]] || fail "wrapped exit status must be returned unchanged, got $rc"
if "$measure" run cleanup 2>/dev/null; then fail "missing command must be rejected"; fi

[[ $(jq -s 'length' "$LIFECYCLE_LOG") == 7 ]] || fail "expected 7 logged invocations"
[[ $(jq -rs 'map(select(.tool=="gira"))|length' "$LIFECYCLE_LOG") == 5 ]] || fail "gira classified by basename"
[[ $(jq -rs 'map(.manual[]|select(.=="sha"))|length' "$LIFECYCLE_LOG") == 2 ]] || fail "lower and upper case SHA tokens"
[[ $(jq -rs 'map(.manual[]|select(.=="body"))|length' "$LIFECYCLE_LOG") == 1 ]] || fail "only a real body flag counts, not a title mentioning --body"
[[ $(jq -rs '.[0].argv|join(" ")' "$LIFECYCLE_LOG") == "gira ticket start --apply" ]] || fail "allowlisted argv shape"
[[ $(stat -c %a "$LIFECYCLE_LOG") == 600 ]] || fail "log must be owner-only"

# --- run: gh/gira argument values are never logged ---------------------------
export LIFECYCLE_LOG="$tmp/redact.jsonl"
"$measure" run pr -- gh pr edit 2 --body "private text" --title private1
"$measure" run pr -- gh issue create -b private2 -F file.md
"$measure" run pr -- gh pr edit 2 --body=private3
"$measure" run pr -- gh issue create -bprivate4 -b=private5
"$measure" run pr -- gh pr create -dbprivate6b --title private7
"$measure" run pr -- gira ticket new "private8 title" --apply
grep -q private "$LIFECYCLE_LOG" && fail "argument values must not be logged: $(cat "$LIFECYCLE_LOG")"
[[ $(jq -rs '.[0].argv|join(" ")' "$LIFECYCLE_LOG") == "gh pr edit --body --title" ]] || fail "logged shape: $(jq -rs '.[0].argv|join(" ")' "$LIFECYCLE_LOG")"
[[ $(jq -rs '.[5].argv|join(" ")' "$LIFECYCLE_LOG") == "gira ticket new --apply" ]] || fail "free-text positional dropped"
"$measure" run pr -- gh pr edit 2 --body 987654 --title --private9
"$measure" run pr -- gh api repos/example/private10/issues/2
grep -qE 'private|987654' "$LIFECYCLE_LOG" && fail "number- or flag-shaped values and api paths must not be logged"
[[ $(jq -rs '.[:6]|map(.manual|length)|join(",")' "$LIFECYCLE_LOG") == "1,2,1,0,0,0" ]] || fail "body counts on unambiguous tokens only: $(jq -rs 'map(.manual|length)|join(",")' "$LIFECYCLE_LOG")"
"$measure" run pr -- gh pr create -Bbranch
[[ $(jq -rs '.[-1].manual|length' "$LIFECYCLE_LOG") == 0 ]] || fail "-B base is not a body"
git init -q "$tmp/branchy"
"$measure" run start -- git -C "$tmp/branchy" checkout -q -btopic
[[ $(jq -rs '.[-1].manual|length' "$LIFECYCLE_LOG") == 0 ]] || fail "git -b is a branch, not a body"
[[ $(jq -rs '.[-1].argv[-1]' "$LIFECYCLE_LOG") == "-btopic" ]] || fail "non-gh args are logged unchanged"

# --- run: the wrapped command keeps the caller's umask ----------------------
[[ $(umask 022 && "$measure" run x -- sh -c umask) == 0022 ]] || fail "wrapped command must keep the caller umask"

# --- run: a non-regular log destination is refused without blocking ---------
mkfifo "$tmp/fifo"
rc=0; LIFECYCLE_LOG="$tmp/fifo" timeout 5 "$measure" run x -- true 2>/dev/null || rc=$?
[[ $rc == 2 ]] || fail "FIFO log must be rejected, got $rc"

# --- run: an unwritable log fails before the command executes ---------------
mkdir "$tmp/dir.jsonl"
rc=0; LIFECYCLE_LOG="$tmp/dir.jsonl" "$measure" run x -- touch "$tmp/ran" 2>/dev/null || rc=$?
[[ $rc == 2 && ! -e $tmp/ran ]] || fail "preflight must refuse before running the command"

# --- report ------------------------------------------------------------------
export LIFECYCLE_LOG="$tmp/log.jsonl"
report=$("$measure" report)
grep -Eq '^TOTAL +5 +1 +0 +1 +1 +body:1,sha:2 ' <<<"$report" || fail "report totals: $report"
grep -Eq '^merge +2 +0 +0 +0 +0 +sha:2 ' <<<"$report" || fail "per-phase manual counts: $report"
[[ $(awk 'NR>1{print $1}' <<<"$report" | head -5 | tr '\n' ' ') == "start pr checks merge cleanup " ]] || fail "phase order: $report"
grep -q '^wall_seconds: ' <<<"$report" || fail "wall time missing"

# --- probe against a fixture repo with a bare remote -------------------------
git init -q --bare "$tmp/remote.git"
git init -q -b main "$tmp/work"
cd "$tmp/work"
git -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m init
git remote add upstream "$tmp/remote.git"
git push -q upstream main
# The probe must pick the remote that is the repo, so point upstream's URL at it.
git config remote.upstream.url "$tmp/remote.git"
git config remote.upstream.pushurl "$tmp/remote.git"
git remote add origin https://github.com/fork/gira.git
git config url."$tmp/remote.git".insteadOf https://github.com/acme/gira.git
git remote set-url upstream https://github.com/acme/gira.git

git push -q upstream main:refs/heads/archive/issue/a.b
git branch issue/axb
git worktree add -q "$tmp/wt" issue/axb
export LIFECYCLE_LOG="$tmp/probe.jsonl"
"$measure" probe acme/gira 1 issue/a.b --worktree "$tmp/elsewhere" >/dev/null
p=$(tail -1 "$LIFECYCLE_LOG")
[[ $(jq -r .remote_branch_left <<<"$p") == false ]] || fail "remote lookup must be exact: $p"
[[ $(jq -r .local_branch_left <<<"$p") == false ]] || fail "local lookup must be exact: $p"
[[ $(jq -r .worktree_left <<<"$p") == false ]] || fail "worktree lookup must be exact: $p"
[[ $(jq -r .local_base_synced <<<"$p") == true ]] || fail "base synced: $p"

git push -q upstream main:refs/heads/issue/a.b
git branch issue/a.b
git -C "$tmp/wt" checkout -q --detach
git push -q upstream HEAD:refs/heads/next
git -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m remote-only
git push -q upstream HEAD:main
git reset -q --hard HEAD~1
"$measure" probe acme/gira 1 issue/a.b --worktree "$tmp/wt" >/dev/null
p=$(tail -1 "$LIFECYCLE_LOG")
[[ $(jq -r .remote_branch_left <<<"$p") == true ]] || fail "remote branch left: $p"
[[ $(jq -r .local_branch_left <<<"$p") == true ]] || fail "local branch left: $p"
[[ $(jq -r .worktree_left <<<"$p") == true ]] || fail "detached worktree found by path: $p"
[[ $(jq -r .local_base_synced <<<"$p") == false ]] || fail "stale base: $p"
"$measure" probe acme/gira 1 issue/a.b --base next >/dev/null
[[ $(tail -1 "$LIFECYCLE_LOG" | jq -r .local_base_synced) == false ]] || fail "missing local base branch is not synced"

if "$measure" probe other/repo 1 issue/a.b 2>/dev/null; then fail "probe must reject a repo with no matching remote"; fi
git remote add lookalike https://notgithub.com/acme/look.git
if "$measure" probe acme/look 1 issue/a.b 2>/dev/null; then fail "probe must match the github.com host exactly"; fi

# A ref that only tail-matches must not count, and a worktree path cannot inject patterns.
git push -q upstream main:refs/heads/archive/refs/heads/issue/c
"$measure" probe acme/gira 1 issue/c --worktree "$tmp/nope"$'\n'"detached" >/dev/null
p=$(tail -1 "$LIFECYCLE_LOG")
[[ $(jq -r .remote_branch_left <<<"$p") == false ]] || fail "tail-matched remote ref: $p"
[[ $(jq -r .worktree_left <<<"$p") == false ]] || fail "worktree path pattern injection: $p"

# A corrupt local ref is unknown, not absent.
mkdir -p "$(git rev-parse --git-common-dir)/refs/heads/issue"
printf 'not-a-sha\n' >"$(git rev-parse --git-common-dir)/refs/heads/issue/c"
"$measure" probe acme/gira 1 issue/c >/dev/null 2>&1 || true
[[ $(tail -1 "$LIFECYCLE_LOG" | jq -r .local_branch_left) == unknown ]] || fail "corrupt ref must be unknown: $(tail -1 "$LIFECYCLE_LOG")"
rm "$(git rev-parse --git-common-dir)/refs/heads/issue/c"

git remote set-url upstream https://github.com/acme/missing.git
git config url."$tmp/nonexistent.git".insteadOf https://github.com/acme/missing.git
"$measure" probe acme/missing 1 issue/a.b >/dev/null 2>&1 || true
p=$(tail -1 "$LIFECYCLE_LOG")
[[ $(jq -r .remote_branch_left <<<"$p") == unknown ]] || fail "git failure must be unknown, not absent: $p"

report=$("$measure" report)
grep -q '^cleanup: issue=CLOSED status:done' <<<"$report" || fail "probe-only log must report cleanup: $report"

echo "lifecycle-measure tests passed"
