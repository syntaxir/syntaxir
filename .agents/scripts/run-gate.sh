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
# Commit before running: the gate looks at base..HEAD. Exit status: the gate's, or 1, 2 or 3 as below.
# One live gate per worktree: run-gate.sh keeps a live record of its gate in $SXIR_AGENT_STATE/gates/live/ (lib.sh
# sxir_gate_live_record; written under the flock on gates/live/.lock) with its pid and start time, the gate's process
# group and its leader's start (the gate runs in a group of its own), the tag, the tip and the log. A gate's command
# line names its worktree first (run-gate.sh -w WORKTREE; a run without that form runs again with it), and a record
# counts as live only while its run-gate.sh runs with that command line and start time, or while its group does (the
# leader running this worktree's hack/gate.sh with the recorded start, or gone while the group is not and the record is
# newer than the machine's start or a process of the group runs the gate's scripts). Any other record, a corrupt one
# included, is stale and replaced, and is never signalled; start times are compared in UTC (sxir_lstart_utc), and a
# process for which ps prints nothing counts as live without being signalled.
# When the worktree already has a live gate of the same tip, run-gate.sh refuses with exit 2 and names that gate; give
# every level to one run instead. When the live gate is of an older tip, run-gate.sh supersedes it: it logs that to
# gates/superseded.log and sends TERM to that run-gate.sh and its group, again every 5 seconds, until both have ended
# (each step's testslot.sh or benchlock.sh then releases its reservation, slot and queue record), and runs. It kills
# nothing: when the old gate has not ended within SXIR_GATE_SUPERSEDE_WAIT seconds (default 60), it exits 1 and leaves
# the old gate for its owner to stop. The superseded run prints that and exits with the stopped gate's status. A run
# exits only after its gate's whole group has ended; one whose group runs on that long after the gate exits 1 and keeps
# the live record. A watch beside the gate reads the worktree's HEAD every SXIR_GATE_HEAD_POLL seconds (default 60),
# and when it has left the tip, stops the gate; run-gate.sh then exits 3 (also when HEAD moved after the watch last
# looked), since the gate tested neither tip. When run-gate.sh is killed, alone or with its process group (the watch
# and the gate run in groups of their own), the watch stops the gate and removes the live record once the group has
# ended. A gate that does not count (superseded, moved, failed) withdraws the record
# of its tip. The rule holds for every worktree, detached ones and the gates of a train included.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
wt=$PWD; tag=; base=
args=("$@")
while getopts w:t:b: o; do
  case $o in w) wt=$OPTARG ;; t) tag=$OPTARG ;; b) base=$OPTARG ;; *) exit 2 ;; esac
done
shift $((OPTIND - 1))
[ $# -ge 1 ] || { sed -n '2,/^set /p' "$0" | sed '$d;s/^# \{0,1\}//' >&2; exit 2; }
wt=$(cd "$wt" && git rev-parse --show-toplevel)
# The command line of a gate names its worktree first (-w), so that a live record's process can be told from any other
# (see the live record below): a run that does not start with -w and the worktree's top level runs again with them.
if [ "${args[0]:-}" != -w ] || [ "${args[1]:-}" != "$wt" ]; then exec bash "$here/run-gate.sh" -w "$wt" "${args[@]}"; fi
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
num_ok() { case $1 in '' | *[!0-9]*) return 1 ;; esac; [ "$((10#$1))" -gt 1 ]; }
supersede_wait=${SXIR_GATE_SUPERSEDE_WAIT:-60}
case $supersede_wait in '' | *[!0-9]*) die "SXIR_GATE_SUPERSEDE_WAIT must be a number of seconds, not '$supersede_wait'" ;; esac
supersede_wait=$((10#$supersede_wait))
poll=${SXIR_GATE_HEAD_POLL:-60}
case $poll in '' | *[!0-9]*) die "SXIR_GATE_HEAD_POLL must be a positive number of seconds, not '$poll'" ;; esac
[ "$((10#$poll))" -gt 0 ] || die "SXIR_GATE_HEAD_POLL must be a positive number of seconds, not '$poll'"
poll=$((10#$poll))
live_dir=$sxir_state/gates/live
live=$(sxir_gate_live_record "$wt")
moved=$live.moved.$$
me_start=$(sxir_lstart_utc $$)
child=
child_start=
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
# live_read FILE reads a live record into lv_pid, lv_start, lv_pgid, lv_gstart, lv_tag, lv_tip and lv_log; a field
# that the record lacks is empty. It returns 1 when there is no record.
live_read() {
  local line= w words=()
  lv_pid='' lv_start='' lv_pgid='' lv_gstart='' lv_tag='' lv_tip='' lv_log=''
  { IFS= read -r line < "$1"; } 2>/dev/null || [ -n "$line" ] || return 1
  read -ra words <<< "$line"
  for w in ${words[@]+"${words[@]}"}; do
    case $w in
      pid=*) lv_pid=${w#*=} ;;
      start=*) lv_start=${w#*=} ;;
      pgid=*) lv_pgid=${w#*=} ;;
      gstart=*) lv_gstart=${w#*=} ;;
      tag=*) lv_tag=${w#*=} ;;
      tip=*) lv_tip=${w#*=} ;;
      log=*) lv_log=${w#*=} ;;
    esac
  done
}
# live_write PGID GSTART writes this gate's live record (the gate's group and its leader's start, once it runs).
live_write() {
  printf 'pid=%s start=%s pgid=%s gstart=%s tag=%s tip=%s log=%s\n' "$$" "$me_start" "$1" "$2" "$tag" "$tip" "$log" \
    > "$live.$$" && mv -f "$live.$$" "$live" || die "cannot write $live"
}
# proc_state PID START WORDS returns 0 when PID started at START and its command line holds WORDS, 1 when it does not
# (no such process, or one with another start or command line: a reused pid), and 2 when that is unknown: the process
# exists and ps printed nothing for it, three times. Only a start that ps printed and that differs counts as reuse.
proc_state() {
  local i st cmd
  for i in 1 2 3; do
    kill -0 "$1" 2>/dev/null || return 1
    st=$(sxir_lstart_utc "$1")
    cmd=$(ps -ww -o command= -p "$1" 2>/dev/null) || cmd=
    if [ -n "$st" ] && [ -n "$cmd" ]; then
      [ "$st" = "$2" ] || return 1
      case $cmd in *"$3"*) return 0 ;; *) return 1 ;; esac
    fi
    [ -z "$st" ] || [ "$st" = "$2" ] || return 1
    sleep 0.2
  done
  return 2
}
# boot_time prints when the machine started (seconds since the epoch); empty when it cannot tell.
boot_time() {
  sysctl -n kern.boottime 2>/dev/null | sed -n 's/^{ *sec = \([0-9][0-9]*\),.*/\1/p' || true
  [ ! -r /proc/stat ] || sed -n 's/^btime //p' /proc/stat 2>/dev/null || true
}
# group_names_gate PGID: a process of the group runs something of this worktree's gate: its command line names the
# worktree or a queue wrapper of the steps (testslot.sh, benchlock.sh).
group_names_gate() {
  local pg cmd
  while read -r pg cmd; do
    [ "$pg" = "$1" ] || continue
    case $cmd in *"$wt"* | *testslot.sh* | *benchlock.sh*) return 0 ;; esac
  done <<< "$(ps -ax -ww -o pgid= -o command= 2>/dev/null || true)"
  return 1
}
# gate_proc_alive PID START returns as proc_state: PID is (0), is not (1), or may be (2) a run-gate.sh of this worktree
# that started at START. A pid that is not a number above 1 (0 and 1 would signal a group or init), or an empty start,
# names no gate.
gate_proc_alive() {
  num_ok "$1" && [ -n "$2" ] || return 1
  proc_state "$1" "$2" "run-gate.sh -w $wt "
}
# gate_group_alive PGID GSTART returns 0 when the group of a gate of this worktree (as the live record names it) has
# a process, 1 when not, and 2 when that is unknown. While its leader runs, that is the leader running this worktree's
# hack/gate.sh with the start GSTART. A group whose leader has ended is the gate's only while the record is newer than
# the machine's start (a group id is not reused while the group has a process, but a record from before a restart
# names nothing) or while a process of the group runs something of the gate (group_names_gate); else it is stale.
gate_group_alive() {
  local m b
  num_ok "$1" && [ -n "$2" ] || return 1
  kill -0 -- "-$1" 2>/dev/null || return 1
  if kill -0 "$1" 2>/dev/null; then
    proc_state "$1" "$2" "$wt/hack/gate.sh"
    return
  fi
  m=$(stat -f %m "$live" 2>/dev/null || stat -c %Y "$live" 2>/dev/null || true)
  b=$(boot_time | head -n 1)
  if [ -n "$m" ] && [ -n "$b" ] && [ "$m" -gt "$b" ]; then return 0; fi
  group_names_gate "$1"
}
# live_alive: the record just read names a gate that runs, or may: its run-gate.sh, or its group when run-gate.sh is
# gone (killed) and the gate is not.
live_alive() {
  local r=0
  gate_proc_alive "$lv_pid" "$lv_start" || r=$?
  [ "$r" = 1 ] || return 0
  r=0
  gate_group_alive "$lv_pgid" "$lv_gstart" || r=$?
  [ "$r" != 1 ]
}
# live_release removes the live record when it is this gate's and the gate's group has ended, and stops the HEAD
# watch. It runs on every exit. A group that still runs keeps the record, so that the worktree's gate stays live.
# shellcheck disable=SC2329  # runs from the trap
live_release() {
  [ -z "$watch" ] || kill "$watch" 2>/dev/null || true
  [ -n "$live_mine" ] || return 0
  if [ -n "$child" ]; then
    local r=0
    gate_group_alive "$child" "$child_start" || r=$?
    [ "$r" = 1 ] || return 0
  fi
  live_lock
  if live_read "$live" && [ "$lv_pid" = "$$" ] && [ "$lv_start" = "$me_start" ]; then rm -f "$live"; fi
  live_unlock
  rm -f "$moved"
}
trap live_release EXIT
# on_term passes TERM, INT and HUP on to the gate's process group; the wait below then sees the gate end.
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP
# stop_live stops the gate of the record just read: TERM to its run-gate.sh and to its group, again every 5 seconds
# (a TERM that a step receives before its trap is set is lost), until both have ended. The record is read again on
# the way, since a gate that was starting writes its group once it runs. Nothing is killed: a gate that has not ended
# within SXIR_GATE_SUPERSEDE_WAIT seconds stops this run instead, since a KILL would end the wrappers and leave the
# steps' own groups running with their slots taken away.
stop_live() {
  local pid=$lv_pid start=$lv_start pg=$lv_pgid gs=$lv_gstart old=$lv_tip waited=0 a g
  # a and g: 0 alive (signalled), 2 unknown (waited for, not signalled), 1 ended.
  while :; do
    [ -z "$term" ] || exit 143
    live_lock
    if live_read "$live" && [ "$lv_pid" = "$pid" ] && [ "$lv_start" = "$start" ]; then pg=$lv_pgid gs=$lv_gstart; fi
    live_unlock
    a=0; gate_proc_alive "$pid" "$start" || a=$?
    g=0; gate_group_alive "$pg" "$gs" || g=$?
    [ "$a$g" != 11 ] || return 0
    [ "$waited" -lt "$supersede_wait" ] \
      || die "the gate of tip $old in $wt (run-gate.sh pid $pid, group ${pg:-none}) did not end within ${supersede_wait}s of TERM; nothing was killed: stop it, then run again"
    if [ $((waited % 5)) = 0 ]; then
      [ "$a" != 0 ] || kill -TERM "$pid" 2>/dev/null || true
      [ "$g" != 0 ] || kill -TERM -- "-$pg" 2>/dev/null || true
    fi
    sleep 1
    waited=$((waited + 1))
  done
}
mkdir -p "$live_dir"
# A note that a gate of this pid was superseded belongs to an earlier process with this pid.
rm -f "$live_dir/superseded.$$"
while :; do
  [ -z "$term" ] || exit 143
  live_lock
  if ! live_read "$live" || ! live_alive; then
    # No live gate in this worktree: a record whose gate has ended, or one that names no gate, is replaced. The group
    # is written once the gate runs; until then a superseding gate stops this script, which then starts no gate.
    live_write "" ""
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
  old_pid=$lv_pid
  echo "run-gate: superseding the gate of tip $lv_tip in $wt (tag $lv_tag, pid $lv_pid) by tip $tip"
  printf '%s run-gate: superseded by tip %s (tag %s, run-gate.sh pid %s)\n' "$(date +%FT%T)" "$tip" "$tag" "$$" > "$live_dir/superseded.$old_pid"
  printf '%s %s: tip %s (tag %s, pid %s) superseded by tip %s (tag %s, pid %s)\n' "$(date +%FT%T)" "$wt" "$lv_tip" "$lv_tag" \
    "$lv_pid" "$tip" "$tag" "$$" >> "$sxir_state/gates/superseded.log"
  stop_live
  rm -f "$live_dir/superseded.$old_pid"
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
child_start=$(sxir_lstart_utc "$child")
if [ -n "$term" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
live_lock
live_write "$child" "$child_start"
live_unlock
# gate_running: the gate's group has a process. This script is the leader's parent, so the group id is its own until
# the group ends.
gate_running() { kill -0 -- "-$child" 2>/dev/null; }
# The watch, beside the gate. When the worktree's HEAD leaves the tip (read every SXIR_GATE_HEAD_POLL seconds), the
# gate tests a tree that it cannot record: the watch stops the gate and this script exits 3. When this script is gone
# (killed, with its process group too: the watch runs in a group of its own), the watch stops the gate and then
# removes the live record, which names the gate's group until then. It sends TERM again every 5 seconds until the
# group has ended, and kills nothing. This script counts as gone when its pid has ended, or when ps prints another
# start for it; a ps that prints nothing tells nothing, and the watch looks again a second later.
parent=$$
set -m
(
  trap '' INT HUP
  trap 'exit 0' TERM
  ticks=0 why= since=0
  while :; do
    sleep 1
    ticks=$((ticks + 1))
    if [ "$why" != orphan ]; then
      if ! kill -0 "$parent" 2>/dev/null; then
        why=orphan since=$ticks
      else
        st=$(sxir_lstart_utc "$parent")
        if [ -n "$st" ] && [ "$st" != "$me_start" ]; then why=orphan since=$ticks; fi
      fi
    fi
    if [ "$why" = orphan ]; then
      :
    elif [ -z "$why" ] && [ $((ticks % poll)) = 0 ] && h=$(git -C "$wt" rev-parse -q --verify HEAD 2>/dev/null) && [ "$h" != "$tip" ]; then
      echo "$h" > "$moved"
      why=moved since=$ticks
    fi
    [ -n "$why" ] || continue
    r=0
    gate_group_alive "$child" "$child_start" || r=$?
    if [ "$r" = 1 ]; then
      if [ "$why" = orphan ]; then
        live_lock
        if live_read "$live" && [ "$lv_pid" = "$parent" ] && [ "$lv_start" = "$me_start" ]; then rm -f "$live"; fi
        live_unlock
        rm -f "$moved"
      fi
      exit 0
    fi
    [ "$r" != 0 ] || [ $(((ticks - since) % 5)) != 0 ] || kill -TERM -- "-$child" 2>/dev/null || true
  done
) > /dev/null 2>&1 < /dev/null &
watch=$!
set +m
while :; do
  wait "$child" && rc=0 || rc=$?
  kill -0 "$child" 2>/dev/null || break
done
# The rest of the gate's group (a step's testslot.sh or benchlock.sh releasing its reservation, slot and queue
# record after a TERM) ends before this script does, so that a superseding gate starts after that release. Members
# that run on get TERM after 5 seconds, and again every 5; a group that has not ended within SXIR_GATE_SUPERSEDE_WAIT
# seconds fails the run and keeps the live record (nothing is killed).
ds=0
while gate_running; do
  if [ "$ds" -ge $((supersede_wait * 10)) ]; then
    kill "$watch" 2>/dev/null || true
    watch=
    rm -f "$rec"
    echo "run-gate: the gate's group $child still runs ${supersede_wait}s after the gate ended; nothing was killed, and the worktree's live record stays until the group ends (log $log)"
    exit 1
  fi
  if [ "$ds" -ge 50 ] && [ $((ds % 50)) = 0 ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
  sleep 0.1
  ds=$((ds + 1))
done
child=
kill "$watch" 2>/dev/null || true
watch=
[ -f "$sum" ] && cat "$sum"
# A superseded gate says so (its HEAD has usually moved too) and exits with the status of the stopped gate. Like a
# failed one, it withdraws the record of its tip, which another worktree's gate may have written meanwhile.
if [ -f "$live_dir/superseded.$$" ]; then
  tee -a "$log" < "$live_dir/superseded.$$"
  rm -f "$live_dir/superseded.$$" "$rec"
  [ "$rc" != 0 ] || rc=143
  echo "run-gate: exit $rc (log $log)"
  exit "$rc"
fi
# A move since the watch last looked counts too: the gate did not test the tip that the worktree now has.
if [ ! -f "$moved" ] && h=$(git -C "$wt" rev-parse -q --verify HEAD 2>/dev/null) && [ "$h" != "$tip" ]; then echo "$h" > "$moved"; fi
if [ -f "$moved" ]; then
  rm -f "$rec"
  echo "run-gate: the worktree moved from $tip to $(cat "$moved") during the gate, so the gate does not count for either tip; re-run it on the new tip" | tee -a "$log"
  exit 3
fi
echo "run-gate: exit $rc (log $log)"
[ "$rc" = 0 ] || tail -n 15 "$log"
if [ "$rc" = 0 ]; then record_gate "$rec" "$wt" "$tip" "$bsha" "$br" "$@"; else rm -f "$rec"; fi
exit "$rc"
