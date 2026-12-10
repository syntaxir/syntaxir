#!/usr/bin/env bash
# Usage: run-gate.sh [-w worktree] [-t tag] [-b base] LEVEL...
# Runs hack/gate.sh (levels docs, code, engine, full, all; see its header) in the worktree, in the run
# class its heaviest level needs, logs to $SXIR_AGENT_STATE/gates/<tag>.log, and prints the per-step
# summary with the exit status. The gate stops at the first failing step.
#   docs   directly, as a light job (nice 15; a light memory reservation)
#   code   each step through testslot.sh (GATE_STEP_WRAP)
#   engine, full, all   each step through benchlock.sh under <tag>, in its shared class (GATE_STEP_WRAP): never
#                  beside an exclusive (timed) run
# The gate itself holds no memory. Each step is a guarded job of its own with its own reservation (the history of
# its command, or the whole budget when it has none; hack/gate.sh run_step), so a targeted test or a docs gate runs
# beside a gate's long step while their reservations fit. A step that memory stopped exits 76, with the reason at
# the end of the log. Each step runs at nice 15 within the CPU budget (SXIR_CPU_BUDGET: -p times GOMAXPROCS; see
# machine-load.md).
# Node: lib.sh puts $HOME/.nodenv/shims on PATH when it exists. The code and heavier levels run TypeScript tests, so
# they stop before any step when no node of Node.js 22.18 or later is on PATH (SKIP_NODE=1 skips those tests).
# Defaults: worktree = the current one, tag = the worktree directory name, base = origin/main.
# Commit before running: the gate looks at base..HEAD. Exit status: the gate's.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
wt=$PWD; tag=; base=origin/main
while getopts w:t:b: o; do
  case $o in w) wt=$OPTARG ;; t) tag=$OPTARG ;; b) base=$OPTARG ;; *) exit 2 ;; esac
done
shift $((OPTIND - 1))
[ $# -ge 1 ] || { sed -n '2,/^set /p' "$0" | sed '$d;s/^# \{0,1\}//' >&2; exit 2; }
wt=$(cd "$wt" && git rev-parse --show-toplevel)
[ -x "$wt/hack/gate.sh" ] || die "$wt/hack/gate.sh is missing: rebase on a main that has the gate"
[ -n "$tag" ] || tag=$(basename "$wt")
# record_gate WT TIP LEVEL...: after a passing gate on a clean branch at TIP, write gates/<branch>.ok (tip and levels,
# the format of train-<name>.ok) for ready.sh, which requires it for a change to the golden paths
# (hack/gate-paths.sh). The branch's "/" becomes "_" in the file name. Nothing is written for a detached HEAD, a
# worktree that moved during the gate, or uncommitted changes.
record_gate() {
  local wt=$1 tip=$2 br
  shift 2
  br=$(git -C "$wt" symbolic-ref -q --short HEAD) || return 0
  [ "$(git -C "$wt" rev-parse HEAD)" = "$tip" ] || return 0
  [ -z "$(git -C "$wt" status --porcelain --untracked-files=no)" ] || return 0
  echo "tip=$tip levels=$(printf '%s\n' "$@" | sort -u | tr '\n' ' ')" > "$sxir_state/gates/${br//\//_}.ok"
}
class=docs
for l in "$@"; do
  case $l in
    docs) ;;
    code) [ "$class" = docs ] && class=code ;;
    engine | full | all) class=heavy ;;
    *) die "unknown level $l (docs, code, engine, full, all)" ;;
  esac
done
[ "$class" = docs ] || sxir_need_node
mkdir -p "$sxir_state/gates"
log=$sxir_state/gates/$tag.log; sum=$sxir_state/gates/$tag.sum
rm -f "$sum"
# shellcheck disable=SC2016  # the inner script expands its own arguments
run=(bash -c 'cd "$1" && shift && exec "$@"' _ "$wt" env GATE_NICE=15 "$wt/hack/gate.sh" --base "$base" --summary "$sum" "$@")
case $class in
  docs) wrap=(env SXIR_MEM_CLASS=light) ;;
  code) wrap=(env GATE_STEP_WRAP="$here/testslot.sh" GATE_STEP_TAG="$tag") ;;
  heavy) wrap=(env GATE_STEP_WRAP="$here/benchlock.sh" GATE_STEP_TAG="$tag") ;;
  *) die "internal: class $class" ;;
esac
echo "run-gate: $* in $wt (class $class), log $log"
tip=$(git -C "$wt" rev-parse HEAD)
rc=0
${wrap[@]+"${wrap[@]}"} "${run[@]}" > "$log" 2>&1 || rc=$?
[ -f "$sum" ] && cat "$sum"
echo "run-gate: exit $rc (log $log)"
[ "$rc" = 0 ] || tail -n 15 "$log"
[ "$rc" != 0 ] || record_gate "$wt" "$tip" "$@"
exit "$rc"
