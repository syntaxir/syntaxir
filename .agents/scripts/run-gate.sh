#!/usr/bin/env bash
# Usage: run-gate.sh [-w worktree] [-t tag] [-b base] LEVEL...
# Runs hack/gate.sh (levels docs, code, engine, full, all; see its header) in the worktree, in the run
# class its heaviest level needs, logs to $SXIR_AGENT_STATE/gates/<tag>.log, and prints the per-step
# summary with the exit status. The gate stops at the first failing step.
#   docs   directly, as a light job (nice 15; a light memory reservation)
#   code   each step through testslot.sh (GATE_STEP_WRAP)
#   engine, full, all   each step through benchlock.sh under <tag>, in its shared class (GATE_STEP_WRAP): never
#                  beside an exclusive (timed) run. Only a landing train runs them (train.sh sets SXIR_TRAIN to
#                  its name); a lane gates at code plus the long-tier tests of the packages it changed.
# The gate itself holds no memory. Each step is a guarded job of its own with its own reservation (the history of
# its command, or the budget less the light jobs' memory reserve when it has none; hack/gate.sh run_step), so a targeted test or a docs gate runs
# beside a gate's long step while their reservations fit. A step that memory stopped exits 76, and one that ran past
# its time limit (at least 2 hours of run time for a gate step, 4 for a long-tier one; hack/memguard.sh plan tlim)
# exits 77 and fails the gate, each
# with the reason at the end of the log. Each step runs at nice 15 within the CPU budget (SXIR_CPU_BUDGET: -p times GOMAXPROCS; see
# machine-load.md).
# A worktree whose hack/gate.sh predates the jobs per step (it does not read GATE_STEP_WRAP) would run every step
# outside the queue under that scheme, so its gate runs as one guarded job instead: a code gate through testslot.sh,
# a heavier one through benchlock.sh under <tag> in its shared class, reserving SXIR_GATE_RESERVE_GB (default 15 GiB).
# run-gate.sh then prints a note to rebase the worktree onto main, which gives each step its own reservation.
# In a landing train the gate records the steps that ran in $SXIR_AGENT_STATE/gates/passes and does not repeat a step
# whose recorded pass holds for the new tip (hack/gate.sh --passes, hack/gate-carry.py); train.sh land checks it again.
# Node: lib.sh puts $HOME/.nodenv/shims on PATH when it exists. The code and heavier levels run TypeScript tests, so
# they stop before any step when no node of Node.js 22.18 or later is on PATH (SKIP_NODE=1 skips those tests).
# A docs gate needs the same Node when the change plans the site tests: hack/gate.sh checks that before its first step.
# Defaults: worktree = the current one, tag = the worktree directory name, base = the merge base of the worktree's HEAD
# and origin/main, so that the gate checks the branch's own commits and records a base that is an ancestor of its tip
# however far main has moved since the branch left it.
# Stop a running gate only with benchstop.sh --gate <tag>, never with a pattern (pkill -f): a pattern matches the
# gates of other lanes too. A second gate under the tag of a running one is refused.
# Commit before running: the gate looks at base..HEAD. Exit status: the gate's.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
sxir_require_shared_copy
wt=$PWD; tag=; base=
while getopts w:t:b: o; do
  case $o in w) wt=$OPTARG ;; t) tag=$OPTARG ;; b) base=$OPTARG ;; *) exit 2 ;; esac
done
shift $((OPTIND - 1))
[ $# -ge 1 ] || { sed -n '2,/^set /p' "$0" | sed '$d;s/^# \{0,1\}//' >&2; exit 2; }
wt=$(cd "$wt" && git rev-parse --show-toplevel)
[ -x "$wt/hack/gate.sh" ] || die "$wt/hack/gate.sh is missing: rebase on a main that has the gate"
[ -n "$tag" ] || tag=$(basename "$wt")
if [ -z "$base" ]; then
  base=$(git -C "$wt" merge-base HEAD origin/main) || die "no merge base of HEAD and origin/main in $wt: fetch origin, or pass -b"
fi
# record_gate RECORD WT TIP BASE LEVEL...: after a passing gate on a clean branch at TIP, write RECORD (see
# sxir_gate_record in lib.sh) with the tip, the resolved base the gate ran from, and the levels. ready.sh accepts it
# for a change to the golden paths (hack/gate-paths.sh) only when the base covers the branch's range since main.
# Nothing is written for a detached HEAD, a worktree that moved during the gate, or uncommitted changes.
record_gate() {
  local rec=$1 wt=$2 tip=$3 bsha=$4
  shift 4
  [ -n "$rec" ] && [ -n "$bsha" ] || return 0
  [ "$(git -C "$wt" rev-parse HEAD)" = "$tip" ] || return 0
  [ -z "$(git -C "$wt" status --porcelain --untracked-files=no)" ] || return 0
  echo "tip=$tip base=$bsha levels=$(printf '%s\n' "$@" | sort -u | tr '\n' ' ')" > "$rec"
}
class=docs
for l in "$@"; do
  case $l in
    docs) ;;
    code) [ "$class" = docs ] && class=code ;;
    engine | full | all)
      [ -n "${SXIR_TRAIN:-}" ] || die "level $l runs only in a landing train (train.sh sets SXIR_TRAIN): gate a lane at code plus the long-tier tests of the packages it changed (testslot.sh go test -tags sxir_long ./<pkg>/...); the train runs the long tier once, on GitHub Actions (train.sh actions)"
      class=heavy ;;
    *) die "unknown level $l (docs, code, engine, full, all)" ;;
  esac
done
[ "$class" = docs ] || sxir_need_node
mkdir -p "$sxir_state/gates"
log=$sxir_state/gates/$tag.log; sum=$sxir_state/gates/$tag.sum
# shellcheck disable=SC2016  # the inner script expands its own arguments
run=(bash -c 'cd "$1" && shift && exec "$@"' _ "$wt" env GATE_NICE=15 "$wt/hack/gate.sh" --base "$base" --summary "$sum")
if [ -n "${SXIR_TRAIN:-}" ] && grep -q -- '--passes)' "$wt/hack/gate.sh"; then run+=(--passes "$sxir_state/gates/passes"); fi
run+=("$@")
steps=1
grep -q GATE_STEP_WRAP "$wt/hack/gate.sh" || steps=
case $class:$steps in
  docs:*) wrap=(env SXIR_MEM_CLASS=light) ;;
  code:1) wrap=(env GATE_STEP_WRAP="$here/testslot.sh" GATE_STEP_TAG="$tag") ;;
  heavy:1) wrap=(env GATE_STEP_WRAP="$here/benchlock.sh" GATE_STEP_TAG="$tag") ;;
  code:) wrap=("$here/testslot.sh") ;;
  heavy:) wrap=(env SXIR_MEM_RESERVE_GB="${SXIR_GATE_RESERVE_GB:-15}" BENCHLOCK_CLASS=shared "$here/benchlock.sh" "$tag") ;;
  *) die "internal: class $class" ;;
esac
if [ "$class" != docs ] && [ -z "$steps" ]; then
  echo "run-gate: note: $wt/hack/gate.sh predates the jobs per step, so the gate runs as one job; rebase onto main to give each step its own reservation"
fi
echo "run-gate: $* in $wt (class $class), log $log"
tip=$(git -C "$wt" rev-parse HEAD)
bsha=$(git -C "$wt" rev-parse -q --verify "$base^{commit}" 2>/dev/null || true)
rec=
br=$(git -C "$wt" symbolic-ref -q --short HEAD) && rec=$(sxir_gate_record "$br")
# The gate runs as a child whose pid, start time and worktree (tab-separated) are in gates/<tag>.run while it runs, so that
# benchstop.sh --gate <tag> stops this gate and nothing else. A signal to run-gate.sh stops the gate the same way
# (sxir_stop_tree). The check that no gate runs under the tag and the record of this one are one step under the lock
# gates/<tag>.run.lock (mkdir), so that two starts cannot both pass the check; a lock older than a minute was left by
# a run-gate.sh that was killed while it held it. A start that is refused touches nothing of the running gate: its
# summary, its log and the record of its branch stay.
run_rec=$sxir_state/gates/$tag.run
run_lock=$run_rec.lock
gate_pid= signaled=
# A signal before the gate starts is kept, and stops the gate as soon as it runs.
trap 'signaled=1; [ -z "$gate_pid" ] || sxir_stop_tree "$gate_pid"' INT TERM HUP
locked=
for _ in $(seq 100); do
  if mkdir "$run_lock" 2>/dev/null; then locked=1; break; fi
  if [ -n "$(find "$run_lock" -maxdepth 0 -mmin +1 2>/dev/null)" ]; then rmdir "$run_lock" 2>/dev/null || true; continue; fi
  sleep 0.1
done
[ -n "$locked" ] || die "another run-gate.sh is starting a gate tagged $tag ($run_lock): try again"
if { IFS=$'\t' read -r rpid rstart _ < "$run_rec"; } 2>/dev/null && sxir_holder_alive "$rpid" "$rstart"; then
  rmdir "$run_lock"
  die "a gate tagged $tag runs (pid $rpid, $run_rec): stop it with benchstop.sh --gate $tag, or give another tag (-t)"
fi
# The summary and the record of the branch go before the run, so that a failed run leaves none for its tip.
rm -f "$sum"
[ -z "$rec" ] || rm -f "$rec"
rc=0
${wrap[@]+"${wrap[@]}"} "${run[@]}" > "$log" 2>&1 &
gate_pid=$!
printf '%s\t%s\t%s\n' "$gate_pid" "$(sxir_lstart "$gate_pid")" "$wt" > "$run_rec.$$" && mv -f "$run_rec.$$" "$run_rec"
rmdir "$run_lock"
[ -z "$signaled" ] || sxir_stop_tree "$gate_pid"
while :; do
  wait "$gate_pid" && rc=0 || rc=$?
  # wait returns early (status > 128) when a trapped signal arrives; the gate still runs then.
  kill -0 "$gate_pid" 2>/dev/null || break
done
trap - INT TERM HUP
rm -f "$run_rec"
[ -f "$sum" ] && cat "$sum"
echo "run-gate: exit $rc (log $log)"
[ "$rc" = 0 ] || tail -n 15 "$log"
[ "$rc" != 0 ] || record_gate "$rec" "$wt" "$tip" "$bsha" "$@"
exit "$rc"
