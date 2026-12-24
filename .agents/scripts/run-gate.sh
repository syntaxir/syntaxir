#!/usr/bin/env bash
# Usage: run-gate.sh [-w worktree] [-t tag] [-b base] LEVEL...
# Runs hack/gate.sh (levels docs, code, engine, full, all; see its header) in the worktree, in the run
# class its heaviest level needs, logs to $SXIR_AGENT_STATE/gates/<tag>.log, and prints the per-step
# summary with the exit status. The gate stops at the first failing step.
#   docs   directly, as a light job (nice 15; a light memory reservation)
#   code   each step through testslot.sh (GATE_STEP_WRAP), except those that hack/gate.sh runs itself (fmt)
#   engine, full, all   each step through benchlock.sh under <tag>, in its shared class (GATE_STEP_WRAP): never
#                  beside an exclusive (timed) run. Only a landing train runs them (train.sh sets SXIR_TRAIN to
#                  its name); a lane gates at code plus the long-tier tests of the packages it changed.
# The gate itself holds no memory. Each step that goes through the queue is a guarded job of its own with its own reservation (the history of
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
# Commit before running: the gate looks at base..HEAD. Exit status: the gate's, or 2 or 3 as below.
# One live gate per worktree: run-gate.sh keeps a live record of its gate in $SXIR_AGENT_STATE/gates/live/ (the
# worktree's path percent-encoded, as in sxir_gate_record; written under the flock on gates/live/.lock and removed on
# exit) with its pid, start time, the gate's process group (the gate runs in a group of its own), tag, tip and log. A
# record whose pid is gone or now names a later process is stale and replaced. When the worktree already has a live
# gate of the same tip, run-gate.sh refuses with exit 2 and names that gate; give every level to one run instead.
# When the live gate is of an older tip, run-gate.sh supersedes it: it sends TERM to that run-gate.sh, which stops
# its gate's group (each step's testslot.sh or benchlock.sh then releases its reservation, slot and queue record), waits
# for it to end (SXIR_GATE_SUPERSEDE_WAIT seconds, default 60, then KILL to the group), logs the change to
# gates/superseded.log, and runs. The superseded run prints that and exits with the stopped gate's status. While the
# gate runs, a watch reads the worktree's HEAD every SXIR_GATE_HEAD_POLL seconds (default 60), and when it has left
# the tip, stops the gate; run-gate.sh then exits 3 (also when HEAD moved after the watch last looked), since the
# gate tested neither tip. The rule holds for every worktree, detached ones and the gates of a train included.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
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
# record_gate RECORD WT TIP BASE BRANCH LEVEL...: after a passing gate on a clean worktree at TIP, write RECORD (see
# sxir_gate_record in lib.sh) with the tip, the resolved base the gate ran from, the branch and the levels. ready.sh
# accepts it for a change to the golden paths (hack/gate-paths.sh) only when the base covers the branch's range since
# main. Nothing is written for a worktree that moved during the gate or has uncommitted changes.
record_gate() {
  local rec=$1 wt=$2 tip=$3 bsha=$4 br=$5
  shift 5
  [ -n "$bsha" ] || return 0
  [ "$(git -C "$wt" rev-parse HEAD)" = "$tip" ] || return 0
  [ -z "$(git -C "$wt" status --porcelain --untracked-files=no)" ] || return 0
  # Renamed into place: gates of two worktrees at one commit share the file.
  echo "tip=$tip base=$bsha branch=$br levels=$(printf '%s\n' "$@" | sort -u | tr '\n' ' ')" > "$rec.$$"
  mv -f "$rec.$$" "$rec"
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
tip=$(git -C "$wt" rev-parse HEAD)
# One live gate per worktree (see the header): this gate takes the worktree's live record, or stops here.
live_dir=$sxir_state/gates/live
live=$(sxir_gate_live_record "$wt")
me_start=$(sxir_lstart $$)
child=
watch=
term=
live_mine=
# live_lock / live_unlock: the flock on gates/live/.lock (fd 6), under which the live records change.
live_lock() {
  exec 6>> "$live_dir/.lock" || die "cannot open $live_dir/.lock"
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 6) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 6>&-; die "cannot take $live_dir/.lock"; }
}
live_unlock() { exec 6>&-; }
# live_read FILE reads a live record into lv_pid, lv_pgid, lv_tag, lv_tip, lv_log and lv_start (start= last: it has
# spaces). It returns 1, the fields empty, when there is none.
live_read() {
  local line= w words=()
  lv_pid='' lv_pgid='' lv_tag='' lv_tip='' lv_log='' lv_start=''
  { IFS= read -r line < "$1"; } 2>/dev/null || [ -n "$line" ] || return 1
  lv_start=${line#* start=}; [ "$lv_start" != "$line" ] || lv_start=
  read -ra words <<< "${line%% start=*}"
  for w in ${words[@]+"${words[@]}"}; do
    case $w in
      pid=*) lv_pid=${w#*=} ;;
      pgid=*) lv_pgid=${w#*=} ;;
      tag=*) lv_tag=${w#*=} ;;
      tip=*) lv_tip=${w#*=} ;;
      log=*) lv_log=${w#*=} ;;
    esac
  done
}
# live_write PGID writes this gate's live record.
live_write() {
  printf 'pid=%s pgid=%s tag=%s tip=%s log=%s start=%s\n' "$$" "$1" "$tag" "$tip" "$log" "$me_start" > "$live.$$" \
    && mv -f "$live.$$" "$live" || die "cannot write $live"
}
# live_release removes the live record when it is this gate's, and stops the HEAD watch. It runs on every exit.
# shellcheck disable=SC2329  # runs from the trap
live_release() {
  [ -z "$watch" ] || kill "$watch" 2>/dev/null || true
  [ -n "$live_mine" ] || return 0
  live_lock
  if live_read "$live" && [ "$lv_pid" = "$$" ] && [ "$lv_start" = "$me_start" ]; then rm -f "$live"; fi
  live_unlock
  rm -f "$live.moved.$$"
}
trap live_release EXIT
# on_term passes TERM, INT and HUP on to the gate's process group; the wait below then sees the gate end.
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP
mkdir -p "$live_dir"
supersede_wait=${SXIR_GATE_SUPERSEDE_WAIT:-60}
case $supersede_wait in '' | *[!0-9]*) die "SXIR_GATE_SUPERSEDE_WAIT must be a number of seconds, not '$supersede_wait'" ;; esac
while :; do
  [ -z "$term" ] || exit 143
  live_lock
  if ! live_read "$live" || [ -z "$lv_pid" ] || ! sxir_holder_alive "$lv_pid" "$lv_start"; then
    # No live gate in this worktree (a record of a gate that is gone is stale and replaced). The pgid is written once
    # the gate runs; until then a superseding gate stops this script itself, which has no gate to pass the TERM to.
    live_write ""
    live_mine=1
    live_unlock
    break
  fi
  live_unlock
  if [ "$lv_tip" = "$tip" ]; then
    echo "run-gate.sh: a gate of this tip ($tip) already runs in $wt: tag $lv_tag, run-gate.sh pid $lv_pid, log $lv_log; wait for it, or give every level to one run" >&2
    exit 2
  fi
  # An older tip: its gate tests what the lane will not land, so this gate stops it and takes its place.
  echo "run-gate: superseding the gate of tip $lv_tip in $wt (tag $lv_tag, pid $lv_pid) by tip $tip"
  printf '%s run-gate: superseded by tip %s (tag %s, run-gate.sh pid %s)\n' "$(date +%FT%T)" "$tip" "$tag" "$$" > "$live_dir/superseded.$lv_pid"
  printf '%s %s: tip %s (tag %s, pid %s) superseded by tip %s (tag %s, pid %s)\n' "$(date +%FT%T)" "$wt" "$lv_tip" "$lv_tag" \
    "$lv_pid" "$tip" "$tag" "$$" >> "$sxir_state/gates/superseded.log"
  kill -TERM "$lv_pid" 2>/dev/null || true
  waited=0
  while sxir_holder_alive "$lv_pid" "$lv_start"; do
    if [ "$waited" -ge "$supersede_wait" ]; then
      echo "run-gate: the gate of pid $lv_pid did not end within ${supersede_wait}s of TERM; killing its group ${lv_pgid:-(none)}"
      [ -z "$lv_pgid" ] || kill -KILL -- "-$lv_pgid" 2>/dev/null || true
      kill -KILL "$lv_pid" 2>/dev/null || true
      sleep 1
      break
    fi
    sleep 1
    waited=$((waited + 1))
  done
  rm -f "$live_dir/superseded.$lv_pid"
done
rm -f "$sum"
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
bsha=$(git -C "$wt" rev-parse -q --verify "$base^{commit}" 2>/dev/null || true)
# The latest run on a commit decides: its record is removed before the run, so that a run that is killed leaves none,
# and again after a failed one, in case a run of another worktree at the same commit wrote it meanwhile.
br=$(git -C "$wt" symbolic-ref -q --short HEAD) || br='(detached)'
rec=$(sxir_gate_record "$tip")
mkdir -p "${rec%/*}"
rm -f "$rec"
rc=0
# The gate runs in a process group of its own (job control), so that a superseding gate, the HEAD watch and a
# signal to this script stop the gate and its steps, and nothing of the caller.
set -m
${wrap[@]+"${wrap[@]}"} "${run[@]}" > "$log" 2>&1 < /dev/null &
child=$!
set +m
if [ -n "$term" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
live_lock
live_write "$child"
live_unlock
# The HEAD watch: when the worktree's HEAD leaves the tip, the gate tests a tree that it cannot record, so it is
# stopped and this script exits 3.
moved=$live.moved.$$
poll=${SXIR_GATE_HEAD_POLL:-60}
case $poll in '' | *[!0-9]* | 0) die "SXIR_GATE_HEAD_POLL must be a positive number of seconds, not '$poll'" ;; esac
(
  nap=
  trap '[ -z "$nap" ] || kill "$nap" 2>/dev/null; exit 0' TERM
  while :; do
    sleep "$poll" &
    nap=$!
    wait "$nap" || true
    nap=
    h=$(git -C "$wt" rev-parse -q --verify HEAD 2>/dev/null) || continue
    if [ "$h" != "$tip" ]; then
      echo "$h" > "$moved"
      kill -TERM -- "-$child" 2>/dev/null || true
      exit 0
    fi
  done
) > /dev/null 2>&1 < /dev/null &
watch=$!
while :; do
  wait "$child" && rc=0 || rc=$?
  kill -0 "$child" 2>/dev/null || break
done
# The rest of the gate's group (a step's testslot.sh or benchlock.sh releasing its reservation, slot and queue
# record after a TERM) ends before this script does, so that a superseding gate starts after that release.
waited=0
while kill -0 -- "-$child" 2>/dev/null; do
  if [ "$waited" -ge $((supersede_wait * 10)) ]; then
    echo "run-gate: the gate's group $child did not end within ${supersede_wait}s after the gate; killing it"
    kill -KILL -- "-$child" 2>/dev/null || true
    break
  fi
  sleep 0.1
  waited=$((waited + 1))
done
child=
kill "$watch" 2>/dev/null || true
watch=
[ -f "$sum" ] && cat "$sum"
# A superseded gate says so (its HEAD has usually moved too) and exits with the status of the stopped gate.
if [ -f "$live_dir/superseded.$$" ]; then
  tee -a "$log" < "$live_dir/superseded.$$"
  rm -f "$live_dir/superseded.$$"
  [ "$rc" != 0 ] || rc=143
  echo "run-gate: exit $rc (log $log)"
  exit "$rc"
fi
# A move since the watch last looked counts too: the gate did not test the tip that the worktree now has.
if [ ! -f "$moved" ] && h=$(git -C "$wt" rev-parse -q --verify HEAD 2>/dev/null) && [ "$h" != "$tip" ]; then echo "$h" > "$moved"; fi
if [ -f "$moved" ]; then
  echo "run-gate: the worktree moved from $tip to $(cat "$moved") during the gate, so the gate does not count for either tip; re-run it on the new tip" | tee -a "$log"
  exit 3
fi
echo "run-gate: exit $rc (log $log)"
[ "$rc" = 0 ] || tail -n 15 "$log"
if [ "$rc" = 0 ]; then record_gate "$rec" "$wt" "$tip" "$bsha" "$br" "$@"; else rm -f "$rec"; fi
exit "$rc"
