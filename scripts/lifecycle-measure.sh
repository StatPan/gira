#!/usr/bin/env bash
# Measure task lifecycle cost: invocations, manual inputs, wall time, cleanup state.
#
#   lifecycle-measure.sh run PHASE -- COMMAND [ARGS...]
#       Run one command and log it. The command's exit status is returned unchanged.
#   lifecycle-measure.sh probe REPO TICKET BRANCH [--base BRANCH] [--worktree PATH]
#       Log the cleanup state for a ticket. Run it from any checkout of REPO.
#   lifecycle-measure.sh report
#       Print the per-phase table and the latest cleanup probe.
#
# The log is JSONL at $LIFECYCLE_LOG (default ./lifecycle.jsonl), created owner-only.
# Requires bash 4+, jq, and GNU date (on macOS, put coreutils' gdate first in PATH as date).
set -euo pipefail

log=${LIFECYCLE_LOG:-lifecycle.jsonl}
umask 077

die() { echo "lifecycle-measure: $*" >&2; exit 2; }

now_ms() { date +%s%3N; }

preflight() {
  command -v jq >/dev/null || die "jq is required"
  [[ $(now_ms) =~ ^[0-9]{13,}$ ]] || die "GNU date with %3N is required"
  if ! { : >>"$log"; } 2>/dev/null || [[ ! -f $log ]]; then die "cannot write log $log"; fi
}

classify() {
  case "${1##*/}" in
    gira) echo gira ;;
    gh) echo gh ;;
    git) echo git ;;
    *) echo other ;;
  esac
}

cmd_run() {
  [[ $# -ge 1 ]] || die "run: missing phase"
  local phase=$1; shift
  [[ ${1:-} == "--" ]] && shift
  [[ $# -gt 0 ]] || die "run: missing command"
  preflight

  # Inspect real argument tokens. Manual inputs are a heuristic: a 40-hex SHA
  # token, or a body flag whose content the operator had to author. A SHA that
  # arrived through a shell variable looks the same as a pasted one.
  local argv=() manual=() redact=0 arg
  for arg in "$@"; do
    if ((redact)); then argv+=("<redacted>"); redact=0; continue; fi
    if [[ ${arg#*=} =~ ^[0-9a-fA-F]{40}$ ]]; then manual+=(sha); fi
    case $arg in
      --body | -b) manual+=(body); argv+=("$arg"); redact=1 ;;
      --body=*) manual+=(body); argv+=("--body=<redacted>") ;;
      --body-file | -F | --body-file=*) manual+=(body); argv+=("$arg") ;;
      *) argv+=("$arg") ;;
    esac
  done

  local start end status=0
  start=$(now_ms)
  "$@" || status=$?
  end=$(now_ms)
  if ! jq -cn --arg phase "$phase" --arg tool "$(classify "$1")" \
    --argjson ms $((end - start)) --argjson exit "$status" --argjson ts "$start" \
    --arg manual "${manual[*]-}" \
    '{kind:"invocation", ts:$ts, phase:$phase, tool:$tool, argv:$ARGS.positional,
      ms:$ms, exit:$exit, manual:($manual|split(" ")|map(select(.!="")))}' \
    --args -- "${argv[@]}" >>"$log"; then
    echo "lifecycle-measure: failed to log invocation (command exit $status)" >&2
  fi
  return "$status"
}

cmd_probe() {
  [[ $# -ge 3 ]] || die "probe: usage: probe REPO TICKET BRANCH [--base BRANCH] [--worktree PATH]"
  local repo=$1 ticket=$2 branch=$3 base="" worktree_path=""
  shift 3
  while [[ $# -gt 0 ]]; do
    case $1 in
      --base) base=${2:?}; shift 2 ;;
      --worktree) worktree_path=${2:?}; shift 2 ;;
      *) die "probe: unknown argument $1" ;;
    esac
  done
  preflight

  # Branch checks must use the remote that is REPO, not whatever origin is.
  # Match the configured URL, not the insteadOf-rewritten one `git remote -v` shows.
  local key url remote=""
  while read -r key url; do
    if [[ ${url,,} =~ github\.com[:/]${repo,,}(\.git)?/?$ ]]; then
      remote=${key#remote.}; remote=${remote%.url}; break
    fi
  done < <(git config --get-regexp '^remote\..*\.url$' || true)
  [[ -n $remote ]] || die "probe: no git remote points at $repo"

  local issue
  issue=$(gh issue view "$ticket" --repo "$repo" --json state,labels \
    --jq '{state, status:([.labels[].name|select(startswith("status:"))]|join(","))}')
  [[ -n $base ]] || base=$(gh repo view "$repo" --json defaultBranchRef --jq .defaultBranchRef.name)

  # Each check is true/false on a successful lookup, or unknown when git itself failed.
  local rc remote_left local_left worktree_left synced worktrees local_sha remote_sha
  rc=0; git ls-remote --exit-code "$remote" "refs/heads/$branch" >/dev/null 2>&1 || rc=$?
  case $rc in 0) remote_left=true ;; 2) remote_left=false ;; *) remote_left=unknown ;; esac

  if git show-ref --verify --quiet "refs/heads/$branch"; then local_left=true; else local_left=false; fi

  if worktrees=$(git worktree list --porcelain); then
    worktree_left=false
    if grep -qFx "branch refs/heads/$branch" <<<"$worktrees"; then worktree_left=true; fi
    if [[ -n $worktree_path ]] && grep -qFx "worktree $(realpath -m "$worktree_path")" <<<"$worktrees"; then
      worktree_left=true
    fi
  else
    worktree_left=unknown
  fi

  if ! git fetch -q "$remote" "refs/heads/$base:refs/remotes/$remote/$base" 2>/dev/null; then
    synced=unknown
  elif local_sha=$(git rev-parse -q --verify "refs/heads/$base^{commit}") &&
    remote_sha=$(git rev-parse -q --verify "refs/remotes/$remote/$base^{commit}"); then
    if [[ $local_sha == "$remote_sha" ]]; then synced=true; else synced=false; fi
  else
    synced=false # no local base branch
  fi

  jq -cn --argjson ts "$(now_ms)" --argjson issue "$issue" --arg branch "$branch" --arg base "$base" \
    --arg remote "$remote_left" --arg local "$local_left" --arg worktree "$worktree_left" --arg synced "$synced" \
    'def tri: if .=="true" then true elif .=="false" then false else "unknown" end;
     {kind:"probe", ts:$ts, branch:$branch, base:$base, issue:$issue,
      remote_branch_left:($remote|tri), local_branch_left:($local|tri),
      worktree_left:($worktree|tri), local_base_synced:($synced|tri)}' | tee -a "$log"
}

cmd_report() {
  [[ -f $log ]] || die "report: no log at $log"
  jq -rs '
    def manual: [.[].manual[]] | group_by(.) | map("\(.[0]):\(length)") | join(",") | if . == "" then "-" else . end;
    def secs: (map(.ms) | add // 0) / 100 | round / 10;
    def count($t): map(select(.tool == $t)) | length;
    def failed: map(select(.exit != 0)) | length;
    map(select(.kind == "invocation")) as $inv
    | "phase\tgira\tgh\tgit\tother\tfailed\tmanual\tcmd_seconds",
      ($inv | group_by(.phase) | sort_by(map(.ts) | min) | .[]
        | [.[0].phase, count("gira"), count("gh"), count("git"), count("other"), failed, manual, secs] | @tsv),
      ($inv | ["TOTAL", count("gira"), count("gh"), count("git"), count("other"), failed, manual, secs] | @tsv)
  ' "$log" | column -t -s $'\t'
  # Wall time runs from the first command to the end of the last command or cleanup probe.
  jq -rs '
    (map(select(.kind == "invocation")) | map(.ts) | min) as $start
    | (map(.ts + (.ms // 0)) | max) as $end
    | (if $start then "wall_seconds: \((($end - $start) / 1000) | round)" else empty end),
      (map(select(.kind == "probe")) | last | select(.)
        | "cleanup: issue=\(.issue.state) \(.issue.status) remote_branch_left=\(.remote_branch_left) local_branch_left=\(.local_branch_left) worktree_left=\(.worktree_left) local_base_synced=\(.local_base_synced) (base \(.base))")
  ' "$log"
}

case ${1:-} in
  run) shift; cmd_run "$@" ;;
  probe) shift; cmd_probe "$@" ;;
  report) cmd_report ;;
  *) sed -n '2,12p' "$0"; exit 2 ;;
esac
