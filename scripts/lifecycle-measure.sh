#!/usr/bin/env bash
# Measure task lifecycle cost: invocations, manual inputs, wall time, cleanup state.
#
#   lifecycle-measure.sh run PHASE -- COMMAND [ARGS...]   run and log one invocation
#   lifecycle-measure.sh probe REPO TICKET BRANCH          log cleanup state for a ticket
#   lifecycle-measure.sh report                            print the phase table
#
# The log is JSONL at $LIFECYCLE_LOG (default ./lifecycle.jsonl).
set -euo pipefail

log=${LIFECYCLE_LOG:-lifecycle.jsonl}

now_ms() { date +%s%3N; }

classify() {
  case "$(basename -- "$1")" in
    gira) echo gira ;;
    gh) echo gh ;;
    git) echo git ;;
    *) echo other ;;
  esac
}

cmd_run() {
  local phase=$1; shift
  [[ ${1:-} == "--" ]] && shift
  [[ $# -gt 0 ]] || { echo "run: missing command" >&2; exit 2; }
  local start end status=0 joined manual=()
  joined=$*
  # Manual inputs the operator had to supply literally.
  [[ $joined =~ (^|[^0-9a-f])[0-9a-f]{40}([^0-9a-f]|$) ]] && manual+=(sha)
  [[ $joined =~ --body(-file)?[[:space:]=] ]] && manual+=(body)
  start=$(now_ms)
  "$@" || status=$?
  end=$(now_ms)
  jq -cn --arg phase "$phase" --arg tool "$(classify "$1")" --args \
    --argjson ms $((end - start)) --argjson exit "$status" --argjson ts "$start" \
    --arg manual "${manual[*]-}" \
    '{kind:"invocation", ts:$ts, phase:$phase, tool:$tool, argv:$ARGS.positional,
      ms:$ms, exit:$exit, manual:($manual|split(" ")|map(select(.!="")))}' -- "$@" >>"$log"
  return "$status"
}

cmd_probe() {
  local repo=$1 ticket=$2 branch=$3 issue remote local_branch worktree base_synced
  issue=$(gh issue view "$ticket" --repo "$repo" --json state,labels \
    --jq '{state, status:([.labels[].name|select(startswith("status:"))]|join(","))}')
  remote=$(git ls-remote --heads origin "$branch" | grep -c . || true)
  local_branch=$(git branch --list "$branch" | grep -c . || true)
  worktree=$(git worktree list --porcelain | grep -c "^branch refs/heads/$branch$" || true)
  git fetch -q origin
  local base
  base=$(gh repo view "$repo" --json defaultBranchRef --jq .defaultBranchRef.name)
  if [[ $(git rev-parse "$base") == $(git rev-parse "origin/$base") ]]; then base_synced=true; else base_synced=false; fi
  jq -cn --argjson ts "$(now_ms)" --argjson issue "$issue" --arg branch "$branch" \
    --argjson remote "$remote" --argjson local "$local_branch" --argjson worktree "$worktree" \
    --argjson synced "$base_synced" \
    '{kind:"probe", ts:$ts, branch:$branch, issue:$issue,
      remote_branch_left:($remote>0), local_branch_left:($local>0),
      worktree_left:($worktree>0), local_base_synced:$synced}' | tee -a "$log"
}

cmd_report() {
  jq -rs '
    (map(select(.kind=="invocation"))) as $inv
    | ($inv|group_by(.phase)|map({
        phase:.[0].phase, ts:(map(.ts)|min),
        gira:(map(select(.tool=="gira"))|length),
        gh:(map(select(.tool=="gh"))|length),
        git:(map(select(.tool=="git"))|length),
        other:(map(select(.tool=="other"))|length),
        failed:(map(select(.exit!=0))|length),
        manual:(map(.manual[])|unique|join(",")),
        s:((map(.ms)|add)/1000)})|sort_by(.ts)) as $rows
    | "phase\tgira\tgh\tgit\tother\tfailed\tmanual\tcmd_seconds",
      ($rows[]|[.phase,.gira,.gh,.git,.other,.failed,.manual,(.s*10|round/10)]|@tsv),
      (["TOTAL",($inv|map(select(.tool=="gira"))|length),($inv|map(select(.tool=="gh"))|length),
        ($inv|map(select(.tool=="git"))|length),($inv|map(select(.tool=="other"))|length),
        ($inv|map(select(.exit!=0))|length),($inv|map(.manual[])|length|tostring),
        (($inv|map(.ms)|add)/100|round/10)]|@tsv),
      (if ($inv|length)>0 then "wall_seconds\t\(((map(.ts+(.ms//0))|max)-($inv|map(.ts)|min))/1000|round)" else empty end)
  ' "$log" | column -t -s $'\t'
  jq -rs 'map(select(.kind=="probe"))|last|select(.)
    |"cleanup: issue=\(.issue.state) \(.issue.status) remote_branch_left=\(.remote_branch_left) local_branch_left=\(.local_branch_left) worktree_left=\(.worktree_left) local_base_synced=\(.local_base_synced)"' "$log"
}

case ${1:-} in
  run) shift; cmd_run "$@" ;;
  probe) shift; cmd_probe "$@" ;;
  report) cmd_report ;;
  *) sed -n '2,8p' "$0"; exit 2 ;;
esac
