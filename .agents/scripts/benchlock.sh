#!/usr/bin/env bash
# Usage: [BENCHLOCK_CLASS=shared] benchlock.sh <owner-tag> <command...>
# Runs a heavy command as a job of the machine's queue, in one of two classes:
#   exclusive (the default)  alone on the machine: a timed run (benchmarks, A/B runs, profiles).
#   shared                   beside other jobs while their reservations fit: every heavy run that measures no
#                            time (gates, test suites, generation, the alpha-parsers check).
# The job plans its reservation (hack/memguard-lib.sh mg_plan), registers as pending (mg_q_register:
# SXIR_MEM_DIR/queue/pending/<seq>), and waits, holding nothing, for its release by the dispatcher, the agent that
# decides when each job starts and in what order (the queue-dispatch skill; queue-status.sh shows the queue, release.sh
# is the dispatcher's). Released, it takes its reservation only when the safety rules allow it then (mg_res_admit:
# its memory fits the budget beside the live reservations, the free threads cover its minimum, an exclusive job finds
# no other holder and no job starts beside one, no job but a timed one starts in a measurement window); otherwise it
# records why (queue/refused/<seq>) and waits for the next release. With no dispatcher it waits; queue-status.sh says
# the dispatcher is absent. An exclusive job also takes benchlock/owner ("<tag> <pid>") for its run and runs its
# command with SXIR_BENCHLOCK set to it, so that the command can check that it holds the lock (the timed harness of
# syntaxir/bench does). Inside a testslot.sh job (SXIR_IN_TESTSLOT) an exclusive job would wait for its own job to
# end, so it refuses at once with status 2.
# The command runs in a process group of its own, recorded in runs/<tag>.<pid> while it runs (state=queued, then
# state=running with its pgid), so benchstop.sh can stop exactly the groups this script started and nothing else.
#
# The command runs in a process group of its own (job control), created as the command is forked,
# so TERM, INT or HUP to this script, even one that arrives while the command starts, signals
# the group. The command's standard input is /dev/null, set explicitly: job control does not redirect it.
# A signal while the job waits drops its records and exits 143.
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
# SXIR_MEM_BUDGET_GB (default 44). The reservation is the peak that the command reached before (its history, keyed by
# mg_key), with a margin, or the typical peak of its kind and class of command when it has no history (hack/memguard.sh
# plan; a light run, SXIR_MEM_CLASS=light, at least SXIR_MEM_LIGHT_GB); an exclusive (timed) job reserves the whole
# budget. The reservation is the command's memory cap: when the command passes it, the job reruns as a new pending job
# (hack/memguard-lib.sh mg_rerun_how): shared, reserving that peak with a margin (SXIR_MEM_RERUN), or alone with the
# whole budget (SXIR_MEM_ALONE=1) when that reservation would reach the most a shared job of its class may reserve. An
# exclusive job is guarded and counted without the GOMEMLIMIT that memguard sets for the others, so that a timed run
# measures the product's own GC, and its guards poll less often. Every job, exclusive ones included, keeps -p times
# GOMAXPROCS within its CPU share of SXIR_CPU_BUDGET (default the CPUs less 4; an exclusive job runs -p 1 with
# GOMAXPROCS at the budget) and runs its command at nice 10 (SXIR_CPU_NICE). When memory stopped the job for good, the
# reason is the last line of its output and the exit status is 76. The job has a limit on its run time, its reruns
# included and its queue waits left out (hack/memguard-lib.sh mg_deadline_begin): past it the watch stops the job,
# which exits 77 and is never rerun. A job inside a reserved job (SXIR_MEM_RESERVED) keeps the outer reservation and
# does not queue.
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
R=$D/runs
class=${BENCHLOCK_CLASS:-exclusive}
case $class in exclusive | shared) ;; *) echo "benchlock.sh: BENCHLOCK_CLASS must be exclusive or shared, not '$class'" >&2; exit 2 ;; esac
if [ "$class" = exclusive ] && [ -n "${SXIR_IN_TESTSLOT:-}" ]; then
  echo "benchlock.sh: an exclusive run cannot start inside a testslot.sh job: it would wait for the reservation of the job around it. Run it outside that job; a shared run (BENCHLOCK_CLASS=shared) may run here." >&2
  exit 2
fi
tag=$1; shift
[ -n "$tag" ] || { echo "benchlock.sh: the owner tag is empty; name the job (the usage is benchlock.sh <owner-tag> <command...>)" >&2; exit 2; }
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
command -v perl >/dev/null 2>&1 || { echo "benchlock.sh: perl is required for the queue's seq lock and is not installed" >&2; exit 127; }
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
# A job inside a reserved job keeps the outer reservation and does not queue, so it cannot have the machine alone.
nested=${SXIR_MEM_RESERVED:-}
if [ "$class" = exclusive ] && [ -n "$nested" ]; then
  echo "benchlock.sh: an exclusive run cannot start inside another queued job, which would run beside it. Run it as a job of its own; a shared run (BENCHLOCK_CLASS=shared) may run here." >&2
  exit 2
fi
mkdir -p "$R"
rec=$R/$tag.$$
# release frees the timed job's lock. It never changes the command's exit status.
release() {
  [ "$class" = exclusive ] || return 0
  [ "$(cat "$L/owner" 2>/dev/null || true)" = "$tag $$" ] || return 0
  rm -f "$L/owner"
  rmdir "$L" 2>/dev/null || true
}
# The lock is given back before the reservation, so that the next timed job, which its reservation lets start, finds
# it free. The records are dropped however the wait ends; benchstop.sh stops a waiter with TERM.
trap 'release; mg_res_release; rm -f "$rec"' EXIT
term=
child=
# on_term notes the signal for the wait (mg_q_term) and for the run (term), and stops the command when it runs.
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1 mg_q_term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP
# The job registers as pending (hack/memguard-lib.sh mg_q_register) and waits for its release by the dispatcher.
seq=nested
if [ -z "$nested" ]; then
  [ "$class" = exclusive ] || sxir_cache_trim
  mg_q_register benchlock "$@"
  seq=$mg_q_seq
fi
recline="state=queued seq=$seq class=$class tag=$tag wrapper=$$ goflags=$jflags cwd=$PWD start=$(date +%FT%T) cmd=$*"
printf '%s\n' "$recline" > "$rec"
# A wrapper is live only if its PID still runs this script with its own tag: PIDs are reused.
live() { sxir_bench_live "$@"; }
# with_flock CMD... runs CMD while holding the flock on benchlock.lock, which serializes the lock directory of the
# timed runs between the copies of this script.
with_flock() {
  local rc=0
  exec 9>> "$D/benchlock.lock"
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 9) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 9>&-; echo "benchlock.sh: cannot take benchlock.lock" >&2; exit 125; }
  "$@" || rc=$?
  exec 9>&-
  return "$rc"
}
# take_owner, under the flock, makes benchlock/owner ("<tag> <pid>") for a timed job that its admission let start
# alone: the lock that the timed harness reads (SXIR_BENCHLOCK). A lock of a dead holder, or a benchlock/ of no owner
# older than a minute, is taken over; one that a live job holds refuses (mg_res_why).
take_owner() {
  local pid otag
  if [ -d "$L" ] && [ -f "$L/owner" ]; then
    read -r otag pid _ < "$L/owner" 2>/dev/null || true
    if [ -n "${pid:-}" ] && ! live "$pid" "${otag:-}"; then rm -f "$L/owner"; rmdir "$L" 2>/dev/null || true; fi
  elif [ -d "$L" ] && [ -n "$(find "$L" -maxdepth 0 -mmin +1 2>/dev/null)" ]; then
    rmdir "$L" 2>/dev/null || true
  fi
  if mkdir "$L" 2>/dev/null; then
    echo "$tag $$" > "$L/owner"
    return 0
  fi
  mg_res_why="benchlock/ is held ($(find "$L" -mindepth 1 2>/dev/null | sed "s|^$L/||" | tr '\n' ' '))"
  return 1
}
if [ -z "$nested" ]; then
  while :; do
    mg_q_wait || exit 143
    [ "$class" = exclusive ] || break
    with_flock take_owner && break
    # The lock is held after all: the job gives its reservation back and waits for its next release.
    mg_q_requeue
  done
fi
[ -z "$mg_q_term" ] || exit 143
# The power can change while the job waits: check it again before the command starts.
if [ "$class" = exclusive ] && ! power_ok admitted; then
  rm -f "$rec"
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
      trap 'rm -f "$rec"; with_flock release || true; exit 143' TERM INT HUP
      # A signal from before this trap ends the lead too.
      [ -z "$mg_q_term" ] || exit 143
      # The naps count the lead: bash's SECONDS is whole seconds, so a lead timed by it can end a
      # second early. Each nap sleeps at least its length, so the lead lasts at least plead seconds.
      remaining=$plead
      while [ "$remaining" -gt 0 ]; do
        nap=$remaining; [ "$nap" -le "$ppoll" ] || nap=$ppoll
        sleep "$nap"
        remaining=$((remaining - nap))
        if ! power_ok lead; then
          rm -f "$rec"
          with_flock release || true
          exit 75
        fi
      done
      trap on_term TERM INT HUP
      ;;
  esac
fi
sampler=
# stop_sampler ends the power sampler and the sleep it waits in.
stop_sampler() {
  [ -n "$sampler" ] || return 0
  pkill -TERM -P "$sampler" 2>/dev/null || true
  kill -TERM "$sampler" 2>/dev/null || true
  wait "$sampler" 2>/dev/null || true
  sampler=
}
trap 'stop_sampler; release; mg_res_release; rm -f "$rec"' EXIT
# The job is admitted: its run time starts now, with the time a rerun has left, and a rerun with none fails without
# running (hack/memguard-lib.sh mg_deadline_begin).
if ! mg_deadline_begin; then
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
reserved=${nested:-$mg_job $$}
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
with_flock release || true
mg_res_release
rm -f "$rec"
if [ "$class" = shared ] && [ "$mg_reserve_stop" = 1 ] && [ -z "$alone0" ] && [ -z "$term" ] && [ -z "$nested" ]; then
  # The command passed its reservation. It reruns as a new queue entry of this script, and the rerun's status
  # is the job's: shared, planned from the reservation it passed (SXIR_MEM_RERUN), or alone with the whole budget (SXIR_MEM_ALONE=1) when that reservation would reach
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
