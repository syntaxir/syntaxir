#!/usr/bin/env bash
# Usage: benchstop.sh [--any] [-q] <tag>
# Stops the process groups that benchlock.sh started under <tag>, as recorded in runs/. It signals
# only a recorded group whose leader is still alive in that group; anything else is left alone. A job
# that waits for the queue or for memory has no group yet: its wrapper is stopped, and gives back what
# it holds (a reservation is only taken with the queue slot, so a waiter holds nothing). The jobs of a
# gate are named "<tag>.<step>" (hack/gate.sh run_step), so <tag> also stops the queued and running jobs of
# every step of the gate that <tag> names; another tag that merely starts with <tag> is not touched.
# A testslot.sh job is named "testslot.<pid>", the pid of its testslot.sh that queue-status.sh shows (and the
# start of its job id in events.log): its testslot.sh is stopped with TERM, which stops the command's group and
# gives back its slot, its reservation and its waiter's record (testslot.sh), whether it runs or waits for a slot
# (of either lane) or for memory. The pid must be that of the job its records name (their start time) and run
# testslot.sh under bash; another process is left alone. Only a
# live testslot.sh that holds a slot, a reservation or a waiter's record is stopped; benchstop.sh waits up to
# BENCHSTOP_WAIT seconds (default 30) for it to end.
# A lane stops only its own jobs: a job whose working directory is outside the git worktree of the caller's working
# directory is refused, and nothing is stopped, unless --any is given (the integrator, or an owner who stops a stuck
# job of another lane on purpose).
# -q stops nothing: it sends QUIT to the running test binaries of the same jobs (memguard quit, by the job ids of
# their guards in the memory ledger), so that each prints the stacks of its running tests while the job goes on;
# go test then reports the binary as failed. It is the way to see where a job of one's own hangs: never signal a
# process found by ps or pgrep, which may be another lane's.
# Every signal benchstop.sh sends is a line of signals.log (in $SXIR_MEM_DIR) with its target and reason, as each
# signal of memguard is, so that a signal that a job got and signals.log does not name came from outside the queue.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
R=$sxir_state/runs
any= quit=
while :; do
  case ${1:-} in
    --any) any=1; shift ;;
    -q) quit=1; shift ;;
    *) break ;;
  esac
done
tag=${1:-}
[ -n "$tag" ] && [ $# -eq 1 ] || { echo "usage: benchstop.sh [--any] [-q] <tag>" >&2; exit 2; }
M=${SXIR_MEM_DIR:-$sxir_state/mem}
by="benchstop.sh${any:+ --any}${quit:+ -q} $tag from ${PWD}"
# signal SIG PID ROLE: send SIG to PID (a negative PID is a group), and log it with its target and reason.
signal() {
  local rc=0
  kill "-$1" -- "$2" 2>/dev/null || rc=$?
  mkdir -p "$M" 2>/dev/null || true
  printf '%s job=%s sent SIG%s to %s %s (%s): %s%s\n' "$(date +%FT%T)" "$tag" "$1" \
    "$([ "${2#-}" != "$2" ] && echo group || echo pid)" "${2#-}" "$3" "$by" \
    "$([ "$rc" = 0 ] || echo " (the signal failed)")" >> "$M/signals.log" 2>/dev/null || true
  return "$rc"
}
# quit PREFIX: QUIT, for their stacks, to the running test binaries of the jobs whose id starts with PREFIX.
quit() {
  local mg
  mg=$("$(dirname "${BASH_SOURCE[0]}")/../../hack/memguard.sh" build) || { echo "benchstop.sh: cannot build memguard" >&2; return 1; }
  SXIR_MEM_DIR=$M "$mg" quit "$1" "$by"
}
# own DIR: DIR, a job's working directory, is in the caller's git worktree (or --any is given).
mine=
if [ -z "$any" ]; then
  mine=$(git rev-parse --show-toplevel 2>/dev/null) && mine=$(cd "$mine" && pwd -P) || mine=
fi
own() {
  local d
  [ -z "$any" ] || return 0
  [ -n "$mine" ] || return 1
  d=$(cd "$1" 2>/dev/null && pwd -P) || return 1
  case $d in "$mine" | "$mine"/*) return 0 ;; esac
  return 1
}
refuse() {
  echo "benchstop.sh: $1 runs in $2, outside this worktree (${mine:-none: the caller is in no git worktree}); stop it from its own lane, or give --any to stop it anyway" >&2
  exit 3
}
case $tag in
  testslot.*)
    pid=${tag#testslot.}
    case $pid in '' | *[!0-9]*) echo "benchstop.sh: a testslot job is named testslot.<pid>, not $tag" >&2; exit 2 ;; esac
    S=$sxir_state/slots
    # The records of the job: its slot (slots/<i>/pid, with "<pid> <start>" in slots/<i>.start), its waiter's
    # record in the queue of either lane ("<pid> <start>"), or its reservation (reserve/holders/<pid>, tag testslot,
    # start last). Each gives the start time of the pid it names, so a record left by a job that was killed does
    # not name a later process that took its pid.
    start=
    for f in "$S"/[0-9]*/pid; do
      [ -f "$f" ] && [ "$(cat "$f" 2>/dev/null)" = "$pid" ] || continue
      # slots/<i>.start holds "<pid> <start>", and counts only when that pid wrote it (as in sxir_slot_dead).
      rec=$(cat "${f%/pid}.start" 2>/dev/null || true)
      if [ "${rec%% *}" = "$pid" ] && [ "$rec" != "$pid" ]; then start=${rec#* }; fi
    done
    for f in "$S"/queue/*."$pid" "$S"/light/queue/*."$pid"; do
      [ -f "$f" ] && { read -r _ start < "$f"; } 2>/dev/null
    done
    { read -r _ _ _ htag _ hst < "$M/reserve/holders/$pid"; } 2>/dev/null && [ "${htag:-}" = testslot ] && start=${hst:-}
    # The process is the testslot.sh that bash runs, not a command that merely names it.
    set -- $(ps -o command= -p "$pid" 2>/dev/null || true)
    if [ -z "$start" ] || ! sxir_holder_alive "$pid" "$start" || [ "${1##*/}" != bash ] || [ "${2:-}" = "" ] || [ "${2##*/}" != testslot.sh ]; then
      echo "no live testslot job $tag (no testslot.sh $pid that holds a slot, a reservation or a waiter's record)"
      exit 0
    fi
    cwd=$(lsof -a -p "$pid" -d cwd -Fn 2>/dev/null | sed -n 's/^n//p' | head -1)
    own "${cwd:-/nonexistent}" || refuse "$tag" "${cwd:-an unknown directory}"
    # The job's id is testslot.<pid>.<time>.<n> (hack/memguard-lib.sh mg_setup).
    if [ -n "$quit" ]; then quit "$tag."; exit; fi
    echo "stopping testslot job $tag: $(ps -o command= -p "$pid" 2>/dev/null | cut -c1-200)"
    signal TERM "$pid" "the testslot.sh of the job" || true
    wait_s=${BENCHSTOP_WAIT:-30}
    for _ in $(seq $((wait_s * 10))); do
      # Ended: gone, or a zombie that only waits for its parent to reap it.
      st=$(ps -o stat= -p "$pid" 2>/dev/null | tr -d ' ') || true
      if [ -z "$st" ] || [ "${st#Z}" != "$st" ]; then echo "stopped $tag: its slot and reservation are given back"; exit 0; fi
      sleep 0.1
    done
    echo "benchstop.sh: $tag still runs after ${wait_s}s; it was sent TERM" >&2
    exit 1
    ;;
esac
# Every job of the tag must be the caller's before any is stopped.
for rec in "$R/$tag".*; do
  [ -f "$rec" ] || continue
  cwd=$(grep -o 'cwd=[^ ]*' "$rec" | head -1 | cut -d= -f2- || true)
  own "${cwd:-/nonexistent}" || refuse "${rec##*/}" "${cwd:-an unknown directory}"
done
found=0 quitrc=1
for rec in "$R/$tag".*; do
  [ -f "$rec" ] || continue
  pgid=$(grep -o 'pgid=[0-9]*' "$rec" | cut -d= -f2 || true)
  wrapper=$(grep -o 'wrapper=[0-9]*' "$rec" | cut -d= -f2 || true)
  # The job's own tag is the record's name without its pid: "<tag>" or "<tag>.<step>" (a gate's step).
  job=${rec##*/}; job=${job%.*}
  if [ -z "$pgid" ]; then
    if [ -n "$quit" ]; then echo "queued, no test binary runs yet: $(cat "$rec")"; found=1; continue; fi
    echo "queued, stopping wrapper $wrapper: $(cat "$rec")"
    if ps -o command= -p "$wrapper" 2>/dev/null | grep -qF "benchlock.sh $job "; then
      signal TERM "$wrapper" "the benchlock.sh of the queued job $job" && rm -f "$rec"
    fi
    found=1; continue
  fi
  if [ "$(ps -o pgid= -p "$pgid" 2>/dev/null | tr -d ' ')" != "$pgid" ]; then
    echo "stale record, group $pgid is gone: $rec"; rm -f "$rec"; continue
  fi
  found=1
  if [ -n "$quit" ]; then
    # The job's id is <job>.<the pid of its benchlock.sh>.<time>.<n> (hack/memguard-lib.sh mg_setup).
    quit "$job.$wrapper." && quitrc=0
    continue
  fi
  echo "stopping group $pgid: $(cat "$rec")"
  signal TERM "-$pgid" "the process group of the job $job"
done
[ "$found" = 1 ] || { echo "no live run recorded for tag $tag"; [ -z "$quit" ] || exit 1; exit 0; }
[ -z "$quit" ] || exit "$quitrc"
