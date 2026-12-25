#!/usr/bin/env bash
# Usage: [BENCHLOCK_CLASS=shared] benchlock.sh <owner-tag> <command...>
# Runs the command while holding the heavy-run lock in one of two classes:
#   exclusive (the default)  alone on the machine.
#   shared                   in one of K slots, beside other shared jobs. K is BENCHLOCK_SHARED,
#                            default the most heavy jobs that the CPU budget admits (lib.sh sxir_cpu_slots).
# The rule: every heavy run that measures no time is shared (gates, test suites, generation, the
# alpha-parsers check); only timed runs (benchmarks, A/B runs, profiles) are exclusive.
# An exclusive job starts only when no holder of either class runs, and no test slot (testslot.sh) has
# a live holder; inside a test slot job (SXIR_IN_TESTSLOT) it would wait for its own slot, so it
# refuses at once with status 2. The queue is first come, first
# served across both classes, with one exception: a shared job queued behind a queued exclusive job may run
# before it, at most SXIR_BENCHLOCK_PASSES times per exclusive job, and the steps of a gate that has passed
# one pass it again (lib.sh, sxir_pass_take). So a stream of shared jobs cannot starve the exclusive job, and
# a gate's steps are not held for its whole run. A holder whose PID is dead is taken over.
# The command runs in a process group of its own, recorded in runs/<tag>.<pid> while it runs, so
# benchstop.sh can stop exactly the groups this script started and nothing else.
#
# The command runs in a process group of its own (job control), created as the command is forked,
# so TERM, INT or HUP to this script, even one that arrives while the command starts, signals
# the group. The command's standard input is /dev/null, set explicitly: job control does not redirect it.
# State: $SXIR_AGENT_STATE (see lib.sh). The layout is the one of the earlier versions of this script
# (the zsh one and the bash one without classes), so jobs queued by any of them are ranked together:
#   benchlock/owner         "<tag> <pid>" of the exclusive holder; the directory is the lock.
#   benchlock/shared/<tag>.<pid>   one file per shared holder. Earlier versions see benchlock/
#                           without an owner while it is shared, so they wait and never take it over.
#   runs/<tag>.<pid>        the record: state= seq= class= tag= wrapper= goflags= ... cmd=. A record without
#                           class= (written by an earlier version) is exclusive.
#   benchlock/shared/light.<tag>.<pid>   one file per holder of the light lane (below), beside the shared
#                           holders, so that every version sees benchlock/ held while a light job runs.
#   benchlock-light/queue/<tag>.<pid>   the marks of the light lane's queued records in runs/.
# The light lane: a shared job whose admission is light (hack/memguard.sh plan: a gate step named light, a
# job queued with SXIR_MEM_CLASS=light, or a command whose history shows it small) waits and runs in a lane
# of its own, SXIR_LIGHT_SLOTS holders (default the most light jobs that the CPU budget admits) beside the shared slots, ranked only among the light jobs
# (its record in runs/ is marked by benchlock-light/queue/), so that a short step never waits behind long
# ones. A window, an exclusive holder and an exclusive job queued before it hold it, the stall backstop
# included, and its reservation (mg_res_try) bounds it by the memory budget and the free CPU threads, which
# the reserves of the light jobs keep for it. A light holder holds benchlock/ as a shared holder does (its
# file benchlock/shared/light.<tag>.<pid> does not count toward the K shared slots), so an exclusive job of
# any version waits for it. Earlier versions count it as a shared holder, and do not read
# benchlock-light/: they rank a light job's record as a shared one. A tag that starts with "light." is
# refused, so that a shared holder is never taken for a light one.
# Admission, reclaiming dead holders and the last shared holder's removal of benchlock/ are
# serialized between these scripts by an flock on benchlock.lock, which the kernel drops when its
# holder dies. Earlier versions do not take it; they only make benchlock/ with mkdir, which is
# atomic, and remove it only when its owner is dead.
# Earlier versions cannot take back the slot of a dead shared holder: until a waiter of this
# version comes, they wait, and queue-status.sh reports the queue as stuck.
#
# A measurement window (benchwindow.sh) and the test slots (testslot.sh): an exclusive job starts only
# when no test slot has a live holder, and while one is first in the queue or holds the lock, new
# test claims wait. While a window is open, shared jobs are not admitted (those already running
# finish), so that the timed runs of the window have the machine alone. An exclusive holder runs
# its command with SXIR_BENCHLOCK set to "<tag> <pid>", as benchlock/owner records it, so that the
# command can check that it holds the lock (the timed harness of syntaxir/bench does).
#
# The power guard: a timed (exclusive) job runs on AC power with at least BENCHLOCK_MIN_CHARGE percent
# of charge (default 50, on AC too; see sxir_power in lib.sh), for the whole run and for a lead time
# before it. It checks the power before it queues and again once admitted, and refuses to start on
# battery or under the floor: it says why on stderr, logs it to benchlock-power.log and exits 75. Once
# admitted it holds the lock for BENCHLOCK_POWER_LEAD seconds (default 300; 0 skips the lead) and
# reads the power every BENCHLOCK_POWER_POLL seconds (default 30) and at the end of the lead; a bad
# reading refuses the job in the same way, so that a run starts only on power that has held. While the
# command runs it reads the power every BENCHLOCK_POWER_POLL seconds into power/<tag>.<pid>.log, whose
# path and first reading it passes to the command in SXIR_POWER_LOG and SXIR_POWER_START. The first
# reading on battery or under the floor stops the command: the sampler signals the wrapper, which
# stops the command's group as on TERM. After the command it reads the power once more: when any
# reading was on battery or under the floor, the run is invalid: it says so on stderr (and that the
# command was stopped, when the guard stopped it) and in benchlock-power.log, keeps the readings, and
# exits 75 whatever the command's own status, which the message gives. On a Mac, a reading whose
# probe failed or named neither AC nor battery is refused like battery. A machine with no probe (not
# a Mac, probe=none) runs unchecked, without a lead: benchlock-power.log notes it, and its readings
# are kept. Shared jobs measure no time and are not checked.
#
# Memory (hack/memguard-lib.sh, machine-load.md): the command runs with memguard wired in (hack/memguard.sh
# env), so its test binaries and the rest of the job (under a watch) count in the machine's memory budget,
# SXIR_MEM_BUDGET_GB (default 44). Admission takes a reservation with the queue slot or lock: the peak that
# the command reached before (its history, keyed by mg_key), with a margin, or the typical peak of its kind
# and class of command when it has no history (hack/memguard.sh plan; a light run, SXIR_MEM_CLASS=light,
# at least SXIR_MEM_LIGHT_GB). Shared jobs run together while their reservations fit; an exclusive (timed) job needs
# the whole budget, so it runs alone. A job whose reservation fits none of that waits holding nothing, and
# takes the barrier when it is first in line, which later jobs that fit pass only when they cannot delay it past its
# shadow time (none when it runs alone, as a timed job does; hack/memguard-lib.sh mg_res_judge), so that no later job
# starves it. The reservation is the command's memory cap: when the command
# passes it, its peak goes to the history and the job reruns (hack/memguard-lib.sh mg_rerun_how): shared,
# reserving that peak with a margin (SXIR_MEM_RERUN), or alone with the whole budget (SXIR_MEM_ALONE=1) when
# that reservation would reach the most a shared job of its class may reserve. An exclusive job is guarded and counted without the GOMEMLIMIT that memguard sets for the others,
# so that a timed run measures the product's own GC, and its guards poll less often. Every job, exclusive
# ones included, keeps -p times GOMAXPROCS within its CPU share of SXIR_CPU_BUDGET (default the CPUs less 4;
# an exclusive job runs -p 1 with GOMAXPROCS at the budget) and runs its command at nice 10 (SXIR_CPU_NICE).
# When memory stopped the job for good, the reason is the last line of its output and the exit status is 76.
# The job has a limit on its run time, its reruns included and its queue waits left out (hack/memguard-lib.sh
# mg_deadline_begin): past it the watch stops the job, which exits 77 and is never rerun.
#
# Deadlock freedom: every waiter is ranked by the key (start, seq). seq is a counter handed out
# under flock, so no two waiters share a key and exactly one live waiter is first; all waiters
# rank with the same function. A shared waiter that its memory reservation refused is not ranked
# (scan), so it holds no turn while it waits in the machine's memory order; an exclusive job, too,
# no longer waits behind an older shared job that memory refused. As a backstop, a waiter
# that sees the lock free while it waits for BENCHLOCK_STALL seconds (default 300) logs the stall to
# benchlock-stalls.log and takes the lock, so the queue always makes progress even if the ranking
# were wrong.
# shellcheck disable=SC2329  # the admission functions run through with_flock
set -euo pipefail
# The physical directory of this script, resolved once: a job keeps the version of the scripts it started with
# when the shared copy (a symbolic link) is switched under it, its rerun included.
self_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$self_dir/lib.sh"
args0=("$@")
[ $# -ge 2 ] || { echo "usage: [BENCHLOCK_CLASS=shared] benchlock.sh <owner-tag> <command...>" >&2; exit 2; }
# SXIR_MEM_ALONE=1 is set by a rerun of this job alone (below): its reservation is the whole budget. It is
# read before it is unset, so that the rerun check at the end sees it.
alone0=${SXIR_MEM_ALONE:-}
D=$sxir_state
L=$D/benchlock
S=$L/shared
R=$D/runs
stall=${BENCHLOCK_STALL:-300}
poll=${BENCHLOCK_POLL:-20}
class=${BENCHLOCK_CLASS:-exclusive}
case $class in exclusive | shared) ;; *) echo "benchlock.sh: BENCHLOCK_CLASS must be exclusive or shared, not '$class'" >&2; exit 2 ;; esac
if [ "$class" = exclusive ] && [ -n "${SXIR_IN_TESTSLOT:-}" ]; then
  echo "benchlock.sh: an exclusive run cannot start inside a testslot.sh job: it would wait for its own test slot to drain. Run it outside the slot; a shared run (BENCHLOCK_CLASS=shared) may run here." >&2
  exit 2
fi
k=$(sxir_shared_slots)
tag=$1; shift
[ -n "$tag" ] || { echo "benchlock.sh: the owner tag is empty; name the job (the usage is benchlock.sh <owner-tag> <command...>)" >&2; exit 2; }
case $tag in light.*) echo "benchlock.sh: the owner tag '$tag' starts with light., which names the holders of the light lane; name the job otherwise" >&2; exit 2 ;; esac
case $tag in testslot.*) echo "benchlock.sh: the owner tag '$tag' starts with testslot., which names the jobs of testslot.sh (benchstop.sh testslot.<pid>); name the job otherwise" >&2; exit 2 ;; esac
mg_tag=$tag
# flags_agree WORDS...: the SyntaxIR trees that hold the working directory or a directory that WORDS name (a word, or
# the value of a word name=value) declare the same build flags; it says which differ otherwise.
flags_agree() {
  local w top seen= first= first_top= this
  for w in . "$@"; do
    w=${w#*=}
    [ -d "$w" ] || continue
    top=$(git -C "$w" rev-parse --show-toplevel 2>/dev/null) || continue
    grep -qx 'module syntaxir.dev/sxir' "$top/go.mod" 2>/dev/null || continue
    this=$("$(mg_hack_dir)/build-flags.sh" declared "$top") || return 1
    if [ -z "$seen" ]; then
      seen=1 first=$this first_top=$top
    elif [ "$this" != "$first" ]; then
      echo "benchlock.sh: $tag not started: a timed run builds both sides with the same flags, but $first_top declares '$first' and $top declares '$this' (hack/goflags). Bring both trees to one hack/goflags." >&2
      return 1
    fi
  done
}
mg_refuse_env_words "$@" || exit 2
# The build flags of the job: those of the tree it runs in (hack/build-flags.sh) with the caller's GOFLAGS, without the
# -exec and -p that the wiring sets. The job's record holds them, and benchlock-flags.log those of every timed run.
jflags=$("$(mg_hack_dir)/build-flags.sh" merge .) || exit 2
jflags=$(set -f; out=; for w in $jflags; do case $w in (-exec=* | -p=*) ;; (*) out="${out:+$out,}$w" ;; esac; done; printf '%s' "$out")
# A timed run compares builds, so both sides must be built with the same flags: the SyntaxIR trees that the command
# names (the working directory's included) must declare the same build flags.
if [ "$class" = exclusive ]; then flags_agree "$@" || exit 2; fi
P=$D/power
plog=$D/benchlock-power.log
ppoll=${BENCHLOCK_POWER_POLL:-30}
plead=${BENCHLOCK_POWER_LEAD:-300}
power_now=
# power_ok WHEN reads the power for an exclusive job and sets power_now; when the reading does not
# allow a timed run it says why, logs it and returns 1. A machine with no probe is logged and allowed.
power_ok() {
  local why
  power_now=$(sxir_power)
  why=$(sxir_power_refusal "$power_now" "$floor")
  if [ -n "$why" ]; then
    echo "benchlock.sh: $tag not started: a timed job needs AC power and at least $floor% charge (BENCHLOCK_MIN_CHARGE), and the machine is $why ($power_now)" >&2
    printf '%s refused (%s): %s.%s is %s: %s\n' "$(date +%FT%T)" "$1" "$tag" "$$" "$why" "$power_now" >> "$plog"
    return 1
  fi
  case $power_now in
    source=unknown*) printf '%s unknown (%s): %s.%s runs without a power check: %s\n' "$(date +%FT%T)" "$1" "$tag" "$$" "$power_now" >> "$plog" ;;
  esac
}
command -v perl >/dev/null 2>&1 || { echo "benchlock.sh: perl is required for the ticket and is not installed" >&2; exit 127; }
# The memory reservation is planned before the queue: an exclusive run needs the whole budget (it runs
# alone); a shared run reserves its command's history (mg_class is alone on a rerun alone, SXIR_MEM_ALONE=1;
# a shared rerun, SXIR_MEM_RERUN, plans from its peak).
# The wiring (mg_setup) waits for the admission, which gives the job its CPU share.
if [ "$class" = exclusive ]; then
  mg_plan "$(mg_key "$@")" exclusive
else
  mg_plan "$(mg_key "$@")" "$(mg_class)"
fi
# The command keys the jobs it starts by their own commands (SXIR_MEM_KEY names this job's key only, and
# SXIR_CPU_AT_PLAN plans this job's admission only); a rerun gets the caller's values back (mg_env_restore).
unset SXIR_MEM_ALONE SXIR_MEM_RERUN SXIR_MEM_KEY SXIR_CPU_AT_PLAN
if [ "$class" = exclusive ]; then
  floor=$(sxir_power_floor)
  case $ppoll in '' | *[!0-9]* | 0) echo "benchlock.sh: BENCHLOCK_POWER_POLL must be a positive number of seconds, not '$ppoll'" >&2; exit 2 ;; esac
  case $plead in '' | *[!0-9]*) echo "benchlock.sh: BENCHLOCK_POWER_LEAD must be a number of seconds, not '$plead'" >&2; exit 2 ;; esac
  power_ok queued || exit 75
fi
# The light lane (see the header): LQ marks the light records; hold is this job's holder file while it holds the
# lock in the shared class, in either lane.
LQ=$D/benchlock-light/queue
lane=
hold=$S/$tag.$$
if [ "$class" = shared ] && [ "${mg_res_class:-}" = light ] && sxir_light_lane; then
  lane=light
  hold=$S/light.$tag.$$
  kl=$(sxir_light_slots)
  mkdir -p "$LQ"
fi
mkdir -p "$R"
seq=$(perl -e 'use Fcntl qw(:flock); open(my $f, "+>>", $ARGV[0]) or die "seq: $!\n"; flock($f, LOCK_EX) or die; seek($f, 0, 0); my $n = <$f> // 0; $n = int($n) + 1; truncate($f, 0); print $f "$n\n"; close $f; print $n' "$D/benchlock.seq") || { echo "benchlock: cannot allocate a ticket" >&2; exit 125; }
rec=$R/$tag.$$
recline="state=queued seq=$seq class=$class tag=$tag wrapper=$$ goflags=$jflags cwd=$PWD start=$(date +%FT%T) cmd=$*"
printf '%s\n' "$recline" > "$rec"
[ -z "$lane" ] || : > "$LQ/$tag.$$"
# The record of a wrapper of this copy is marked (benchlock-new/<record>), so that a waiter of an earlier copy, which
# counts fewer holders, is told apart (scan).
NEWM=$D/benchlock-new/$tag.$$
mkdir -p "$D/benchlock-new" && : > "$NEWM" || { echo "benchlock.sh: cannot mark the record" >&2; exit 125; }
# The slot lane of the reservation (hack/memguard-lib.sh mg_slot_lane): a job that passes a waiter first in line for
# memory keeps it the slot it needs.
case $class:$lane in shared:light) mg_slot_lane=bl-light mg_slot_n=$kl ;; shared:*) mg_slot_lane=bl-shared mg_slot_n=$k ;; esac
# A wrapper is live only if its PID still runs this script with its own tag: PIDs are reused, and a
# record whose PID now belongs to another process would otherwise block the queue forever.
# Records of wrappers that are no longer live, queued or running, are moved to runs-stale/.
live() { sxir_bench_live "$@"; }
# scan sets ahead to the number of live queued records ranked before this one by the key
# (start, seq), and ahead_x to those of them that are not shared. The start= may be edited by
# the integrator for train priority. A shared job that its memory reservation refused is not
# ranked: it keeps its place in the machine's order of memory waiters (hack/memguard-lib.sh
# mg_res_try, reserve/waiters/<pid>), which decides when it reserves, as testslot.sh does. Ranked,
# it would hold its turn while it waits for the barrier, and the barrier's job, queued after it here,
# would never reach its reservation: a cycle. An exclusive job ranks while it waits: it ignores the
# barrier and waits only for the holders. A light record (marked in LQ) ranks only in the light lane:
# ahead_l counts the light records before this one, and ahead and ahead_x leave them out. old_s and old_l are 1 when a
# shared or light record before this one is of an earlier copy (no mark in benchlock-new/): such a copy admits one
# shared holder per six CPUs, from 1 to 3, and 1 light one (its defaults), so admit counts with those (ks, kls, and
# kl_now for the wait loop) while one waits before this job: else the jobs of this copy would keep taking the holders
# that it counts, and it would never reach its reservation. The stall backstop still passes it: the lock counts as free
# only while no holder that it counts holds it, and a waiter that polls takes a free lock within a poll, so one that
# leaves it free for BENCHLOCK_STALL seconds is stopped or stuck.
scan() {
  local f w ft mine pids=() recs=() run_st run_t run_s run_c
  sxir_run_read "$rec" || true
  mine="$run_t $run_s"
  ahead=0; ahead_x=0; ahead_l=0; ex_ahead=(); old_s=0; old_l=0
  for f in "$R"/*; do
    [ -f "$f" ] && [ "$f" != "$rec" ] || continue
    pids+=("${f##*.}") recs+=("$f")
  done
  [ "${#recs[@]}" -gt 0 ] || return 0
  # The wrappers are judged with one ps: a ps for each would hold the lock for seconds when many jobs wait.
  sxir_bench_ps "${pids[@]}"
  for f in "${recs[@]}"; do
    w=${f##*.}; ft=${f##*/}; ft=${ft%.*}
    sxir_bench_seen "$w" "$ft" || { mkdir -p "$D/runs-stale"; mv -f "$f" "$D/runs-stale/" 2>/dev/null || true; rm -f "$D/benchlock-new/${f##*/}"; continue; }
    sxir_run_read "$f" || continue
    [ "$run_st" = queued ] || continue
    [ "$run_c" != shared ] || [ ! -f "$SXIR_MEM_DIR/reserve/waiters/$w" ] || continue
    if [ "$run_c" = shared ] && [ -f "$LQ/${f##*/}" ]; then
      if [[ ! "$run_t $run_s" > "$mine" ]]; then
        ahead_l=$((ahead_l + 1))
        [ -f "$D/benchlock-new/${f##*/}" ] || old_l=1
      fi
      continue
    fi
    if [[ "$run_t $run_s" < "$mine" ]]; then
      ahead=$((ahead + 1))
      [ "$run_c" != shared ] || [ -f "$D/benchlock-new/${f##*/}" ] || old_s=1
      if [ "$run_c" != shared ]; then ahead_x=$((ahead_x + 1)); ex_ahead+=("${f##*/}"); fi
    fi
  done
}
# reclaim, under the flock, frees the lock of dead holders: an exclusive owner, shared holders
# (benchlock/ goes when the last one does), and a benchlock/ with neither, older than a minute,
# left by an exclusive holder killed between making it and writing its owner.
reclaim() {
  local pid otag e t p
  [ -d "$L" ] || return 0
  if [ -f "$L/owner" ]; then
    pid=$(awk '{print $2}' "$L/owner" 2>/dev/null || true)
    otag=$(awk '{print $1}' "$L/owner" 2>/dev/null || true)
    if [ -n "$pid" ] && ! live "$pid" "$otag"; then rm -f "$L/owner"; rmdir "$L" 2>/dev/null || true; fi
  elif [ -d "$S" ]; then
    for e in "$S"/*; do
      [ -f "$e" ] || continue
      read -r t p _ < "$e" || true
      if [ -n "${p:-}" ] && ! live "$p" "$t"; then rm -f "$e"; fi
    done
    if rmdir "$S" 2>/dev/null; then rmdir "$L" 2>/dev/null || true; fi
  elif [ -n "$(find "$L" -maxdepth 0 -mmin +1 2>/dev/null)" ]; then
    rmdir "$L" 2>/dev/null || true
  fi
}
# reclaim_light, under the flock, removes the light marks of dead wrappers (reclaim removes their holders).
reclaim_light() {
  local e n pids=() marks=()
  for e in "$LQ"/*; do
    [ -f "$e" ] || continue
    pids+=("${e##*.}") marks+=("$e")
  done
  [ "${#marks[@]}" -gt 0 ] || return 0
  sxir_bench_ps "${pids[@]}"
  for e in "${marks[@]}"; do
    n=${e##*/}
    sxir_bench_seen "${n##*.}" "${n%.*}" || rm -f "$e"
  done
}
# shared_held prints the shared holders that count toward the K shared slots: not the light ones.
shared_held() { find "$S" -mindepth 1 -maxdepth 1 -type f ! -name 'light.*' | wc -l; }
# with_flock CMD... runs CMD while holding the flock on benchlock.lock.
with_flock() {
  local rc=0
  exec 9>> "$D/benchlock.lock"
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 9) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 9>&-; echo "benchlock.sh: cannot take benchlock.lock" >&2; exit 125; }
  "$@" || rc=$?
  exec 9>&-
  return "$rc"
}
# admit takes the lock in this job's class when the queue lets it; it returns 1 when it must be
# retried. An exclusive job must be first and find benchlock/ absent. A shared job must have no
# exclusive job queued before it, and a slot that the shared jobs queued before it leave free.
# After BENCHLOCK_STALL seconds of a free lock, either takes a free lock regardless of rank.
admit() {
  local stalled=0 h passed=0 ks=$k kls=${kl:-1}
  memwait=0
  [ "$free" -lt "$stall" ] || stalled=1
  [ -f "$rec" ] || printf '%s\n' "$recline" > "$rec"
  reclaim
  scan
  if [ "$lane" = light ] && [ "$old_l" = 1 ]; then kls=1; fi
  kl_now=$kls
  if [ "$lane" != light ] && [ "$old_s" = 1 ]; then
    h=$(sxir_cpu_count) || exit 1
    h=$((h / 6)); [ "$h" -ge 1 ] || h=1; [ "$h" -le 3 ] || h=3
    [ "$ks" -le "$h" ] || ks=$h
  fi
  if [ "$lane" = light ]; then
    # A light job waits for an exclusive job that runs or is queued ahead of it, unless it passes that job (pass_ahead),
    # and for a window. The stall backstop takes it past the light jobs queued before it only: while an exclusive job
    # or a window holds it back, the wait below counts no free time.
    ! sxir_window_live || return 1
    [ ! -f "$L/owner" ] || return 1
    reclaim_light
    h=$(sxir_light_bench_held)
    [ "$h" -lt "$kls" ] || return 1
    { [ $((ahead_l + h)) -lt "$kls" ] || [ "$stalled" = 1 ]; } || return 1
    pass_ahead || return 1
    # The light holder holds benchlock/ as a shared one does; benchlock/ without shared/ is an exclusive job's
    # (an earlier version's, which takes no flock, between its mkdir and its owner file).
    if [ ! -d "$L" ]; then
      mkdir "$L" 2>/dev/null || { pass_undo; return 1; }
      mkdir "$S" || { rmdir "$L"; pass_undo; return 1; }
      if ! mem_admit; then memwait=1; pass_undo; rmdir "$S"; rmdir "$L"; return 1; fi
    elif [ -d "$S" ]; then
      mem_admit || { memwait=1; pass_undo; return 1; }
    else
      pass_undo
      return 1
    fi
    echo "$tag $$ $(sxir_lstart $$)" > "$hold"
    return 0
  fi
  if [ "$class" = exclusive ]; then
    # Every test slot, the light lane's included; the light holders of benchlock.sh hold benchlock/.
    [ "$(sxir_slots_held)" = 0 ] || return 1
    { [ "$ahead" = 0 ] || [ "$stalled" = 1 ]; } || return 1
    mkdir "$L" 2>/dev/null || return 1
    if ! mem_admit; then memwait=1; rmdir "$L"; return 1; fi
    echo "$tag $$" > "$L/owner"
    return 0
  fi
  ! sxir_window_live || return 1
  # The shared jobs ahead of this one take the slots; the exclusive jobs ahead are passed (pass_ahead) or hold it back.
  if [ ! -d "$L" ]; then
    { { [ $((ahead - ahead_x)) -lt "$ks" ] && pass_ahead; } || [ "$stalled" = 1 ]; } || return 1
    mkdir "$L" 2>/dev/null || { pass_undo; return 1; }
    mkdir "$S" || { rmdir "$L"; pass_undo; return 1; }
    if ! mem_admit; then memwait=1; pass_undo; rmdir "$S"; rmdir "$L"; return 1; fi
  elif [ -d "$S" ] && [ ! -f "$L/owner" ]; then
    h=$(shared_held)
    [ $((ahead - ahead_x + h)) -lt "$ks" ] && pass_ahead || return 1
    mem_admit || { memwait=1; pass_undo; return 1; }
  else
    return 1
  fi
  echo "$tag $$ $(sxir_lstart $$)" > "$hold"
}
# try_admit is one poll: a job that the memory barrier holds back (mg_res_held, a look without a lock) waits without
# taking benchlock.lock, and admit decides every other case under it.
try_admit() {
  if [ -z "${SXIR_MEM_RESERVED:-}" ] && mg_res_held; then memwait=1; return 1; fi
  with_flock admit
}
# pass_ahead takes a pass before each queued exclusive job ahead of this one (scan's ex_ahead), for the gate of this
# job (see sxir_pass_take in lib.sh). It sets passed when it took any, so that pass_undo gives them back
# when the job is not admitted after all; it returns 1 when one of them has no pass left.
pass_ahead() {
  [ "${#ex_ahead[@]}" -eq 0 ] && return 0
  sxir_pass_take ${ex_ahead[@]+"${ex_ahead[@]}"} || return 1
  passed=1
}
pass_undo() {
  [ "$passed" = 1 ] || return 0
  sxir_pass_undo
  passed=0
}
# mem_admit takes this job's memory reservation (memguard-lib.sh mg_res_try) as the queue admits it, so
# that a waiting job holds nothing. A job inside a reserved job (SXIR_MEM_RESERVED) keeps the outer one.
mem_admit() { [ -n "${SXIR_MEM_RESERVED:-}" ] || mg_res_try; }
# release frees this job's hold; the last shared holder removes benchlock/. A stray file in
# benchlock/ keeps it from going: release reports that on stderr and in benchlock-stalls.log, which
# queue-status.sh shows, and returns 1. It never changes the command's exit status.
release() {
  [ -z "$lane" ] || rm -f "$LQ/$tag.$$"
  if [ "$class" = exclusive ]; then
    [ "$(cat "$L/owner" 2>/dev/null || true)" = "$tag $$" ] || return 0
    rm -f "$L/owner"
  else
    rm -f "$hold"
    rmdir "$S" 2>/dev/null || return 0
  fi
  rmdir "$L" 2>/dev/null && return 0
  local msg
  msg="$(date +%FT%T) stray: $tag.$$ ($class) could not remove benchlock/, which holds: $(find "$L" -mindepth 1 -maxdepth 1 2>/dev/null | sed 's|.*/||' | tr '\n' ' ')"
  echo "benchlock.sh: $msg" >&2
  printf '%s\n' "$msg" >> "$D/benchlock-stalls.log"
  return 1
}
# A waiter holds nothing; benchstop.sh stops it with TERM, and the EXIT trap gives back its barrier.
trap 'mg_res_release; rm -f "$NEWM"; [ -z "$lane" ] || rm -f "$LQ/$tag.$$" "$hold"' EXIT
trap 'exit 143' TERM INT HUP
free=0
# The lock counts as free for the stall backstop only when nothing legitimate holds this job back:
# not the lock, not the test slots an exclusive job waits for (its own, or the first exclusive job's
# ahead of a shared one), not a window a shared job waits for, and not this job's memory reservation,
# which memguard refused (memwait): the reservations of the holders, test slot jobs among them, or the
# barrier hold it back then, and the lock stays free because no queued job fits.
memwait=0
kl_now=${kl:-1}
until try_admit; do
  if [ "$lane" = light ]; then
    # A light job is held back legitimately by its own lane's holders, an exclusive holder or one queued
    # before it, or a window.
    if [ "$memwait" = 1 ] || [ -f "$L/owner" ] || sxir_window_live || [ "$(sxir_light_bench_held)" -ge "$kl_now" ] \
      || [ "$ahead_x" != 0 ] || sxir_exclusive_first; then
      free=0
    else
      free=$((free + poll))
    fi
  elif [ "$memwait" = 1 ] || [ -d "$L" ] || { [ "$(sxir_slots_held)" != 0 ] && { [ "$class" = exclusive ] || sxir_exclusive_first; }; } \
    || { [ "$class" = shared ] && sxir_window_live; }; then
    free=0
  else
    free=$((free + poll))
  fi
  sleep "$poll"
done
if [ "$free" -ge "$stall" ]; then
  printf '%s stall: lock free %ss, %s.%s (seq %s, %s) took it; queue: %s\n' "$(date +%FT%T)" "$free" "$tag" "$$" "$seq" "$class" \
    "$(awk 'FNR == 1' "$R"/* 2>/dev/null | cut -c1-80 | tr '\n' '|')" >> "$D/benchlock-stalls.log"
fi
# The power can change while the job waits: check it again before the command starts.
if [ "$class" = exclusive ] && ! power_ok admitted; then
  rm -f "$rec" "$NEWM"
  with_flock release || true
  exit 75
fi
# The lead: the power must hold for BENCHLOCK_POWER_LEAD seconds before the command starts. The job
# holds the lock meanwhile, so the machine is as quiet as during the run. A signal ends the lead and
# gives the lock back.
if [ "$class" = exclusive ] && [ "$plead" -gt 0 ]; then
  case $power_now in
    source=unknown*) ;;
    *)
      trap 'rm -f "$rec" "$NEWM"; with_flock release || true; exit 143' TERM INT HUP
      # The naps count the lead: bash's SECONDS is whole seconds, so a lead timed by it can end a
      # second early. Each nap sleeps at least its length, so the lead lasts at least plead seconds.
      remaining=$plead
      while [ "$remaining" -gt 0 ]; do
        nap=$remaining; [ "$nap" -le "$ppoll" ] || nap=$ppoll
        sleep "$nap"
        remaining=$((remaining - nap))
        if ! power_ok lead; then
          rm -f "$rec" "$NEWM"
          with_flock release || true
          exit 75
        fi
      done
      trap - TERM INT HUP
      ;;
  esac
fi
term=
child=
sampler=
# stop_sampler ends the power sampler and the sleep it waits in.
stop_sampler() {
  [ -n "$sampler" ] || return 0
  pkill -TERM -P "$sampler" 2>/dev/null || true
  kill -TERM "$sampler" 2>/dev/null || true
  wait "$sampler" 2>/dev/null || true
  sampler=
}
trap 'stop_sampler; mg_res_release; rm -f "$NEWM"; [ -z "$lane" ] || rm -f "$LQ/$tag.$$" "$hold"' EXIT
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP
# The job is admitted: its run time starts now, with the time a rerun has left, and a rerun with none fails without
# running (hack/memguard-lib.sh mg_deadline_begin).
if ! mg_deadline_begin; then
  mg_res_release
  rm -f "$rec" "$NEWM"
  with_flock release || true
  exit 77
fi
# Its wiring takes the share that its reservation got (SXIR_CPU_BUDGET).
if [ "$class" = exclusive ]; then mg_setup "$tag" timed; else mg_setup "$tag"; fi
if [ "$class" = exclusive ]; then
  export SXIR_BENCHLOCK="$tag $$"
  mkdir -p "$P"
  powerlog=$P/$tag.$$.log
  printf '%s %s\n' "$(date +%FT%T)" "$power_now" > "$powerlog"
  export SXIR_POWER_LOG=$powerlog SXIR_POWER_START=$power_now
  printf '%s %s.%s goflags=%s cwd=%s cmd=%s\n' "$(date +%FT%T)" "$tag" "$$" "$jflags" "$PWD" "$*" >> "$D/benchlock-flags.log"
  stopfile=$powerlog.stopped
  # The sampler writes nothing to this script's output, so that a caller reading it is not held open.
  # kill -0 $$ ends the sampler when the wrapper dies without running its EXIT trap (SIGKILL). On the
  # first reading that does not allow timing it marks the run as stopped and signals the wrapper,
  # which stops the command.
  ( while kill -0 $$ 2>/dev/null && sleep "$ppoll"; do
      reading=$(sxir_power) || true
      printf '%s %s\n' "$(date +%FT%T)" "$reading" >> "$powerlog"
      if [ -n "$(sxir_power_refusal "$reading" "$floor")" ]; then
        : > "$stopfile"
        kill -TERM $$ 2>/dev/null || true
        exit 0
      fi
    done ) < /dev/null > /dev/null 2>&1 &
  sampler=$!
else
  unset SXIR_BENCHLOCK SXIR_POWER_LOG SXIR_POWER_START
fi
# The command gets this job's reservation (SXIR_MEM_RESERVED): a job it starts keeps it rather than reserving again.
reserved=${SXIR_MEM_RESERVED:-$mg_job $$}
set -m
SXIR_MEM_RESERVED="$reserved" nice -n "$mg_nice" "$@" < /dev/null &
child=$!
set +m
printf '%s\n' "state=running seq=$seq class=$class tag=$tag wrapper=$$ pgid=$child goflags=$jflags cwd=$PWD start=$(date +%FT%T) cmd=$*" > "$rec"
if [ -n "$term" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
mg_watch_start "$child"
# child_gone: the command's leader has exited (a zombie counts: it only waits to be reaped).
child_gone() {
  local st
  kill -0 "$1" 2>/dev/null || return 0
  st=$(ps -o stat= -p "$1" 2>/dev/null | tr -d ' ') || true
  [ "${st#Z}" != "$st" ]
}
# A TERM can reach the command's group while the forked shell still runs this script's handler,
# before it has reset its traps: the signal is then lost. So once TERM was received, repeat it
# until the group leader is gone, and kill the group if it ignores TERM for five seconds.
rc=0; reaped=0; tries=0
until child_gone "$child"; do
  if [ -n "$term" ]; then
    kill -TERM -- "-$child" 2>/dev/null || true
    tries=$((tries + 1))
    if [ "$tries" -gt 50 ]; then kill -KILL -- "-$child" 2>/dev/null || true; fi
    sleep 0.1 || true
  else
    wait "$child" && rc=0 || rc=$?
    if [ -z "$term" ]; then reaped=1; fi
  fi
done
if [ "$reaped" = 0 ]; then wait "$child" && rc=0 || rc=$?; fi
mg_finish "$rc"
rc=$mg_rc
mg_res_release
rm -f "$rec" "$NEWM"
with_flock release || true
if [ "$class" = shared ] && [ "$mg_reserve_stop" = 1 ] && [ -z "$alone0" ] && [ -z "$term" ] && [ -z "${SXIR_MEM_RESERVED:-}" ]; then
  # The command passed its reservation: its peak is in the history now. It reruns as a new queue entry of
  # this script, and the rerun's status is the job's: shared with the reservation of that peak
  # (SXIR_MEM_RERUN), or alone with the whole budget (SXIR_MEM_ALONE=1) when that reservation would reach
  # the most a shared job of its class may reserve.
  mg_rerun_how
  passed=$mg_res_bytes
  # The rerun plans and wires itself from the caller's environment, not from this run's share.
  mg_env_restore
  if [ "$mg_rerun_class" = alone ]; then
    SXIR_TIME_RERUN=$(mg_time_rerun) SXIR_MEM_ALONE=1 exec "$self_dir/benchlock.sh" "${args0[@]}"
  fi
  SXIR_TIME_RERUN=$(mg_time_rerun) SXIR_MEM_RERUN=$passed exec "$self_dir/benchlock.sh" "${args0[@]}"
fi
if [ "$class" = exclusive ]; then
  stop_sampler
  printf '%s %s\n' "$(date +%FT%T)" "$(sxir_power)" >> "$powerlog"
  bad='' unchecked=''
  while read -r when reading; do
    why=$(sxir_power_refusal "$reading" "$floor")
    if [ -n "$why" ]; then bad="$why at $when"; break; fi
    case $reading in source=unknown*) unchecked=${unchecked:-$when} ;; esac
  done < "$powerlog"
  stopped=
  if [ -e "$stopfile" ]; then stopped=' was stopped and'; rm -f "$stopfile"; fi
  if [ -n "$bad" ]; then
    echo "benchlock.sh: $tag ran on power that does not allow timing ($bad): its timings are invalid; the command$stopped exited $rc; readings in $powerlog" >&2
    printf '%s invalid: %s.%s ran %s; the command%s exited %s; readings in %s\n' "$(date +%FT%T)" "$tag" "$$" "$bad" "$stopped" "$rc" "$powerlog" >> "$plog"
    exit 75
  fi
  if [ -n "$unchecked" ]; then
    # No probe on this machine: the run stays allowed, and its readings stay as the trace.
    printf '%s unchecked: %s.%s ran without a power check from %s; readings in %s\n' "$(date +%FT%T)" "$tag" "$$" "$unchecked" "$powerlog" >> "$plog"
  else
    rm -f "$powerlog"
  fi
fi
exit "$rc"
