#!/usr/bin/env bash
# Usage: benchstop.sh [--any] <tag>
#        benchstop.sh [--any] --gate <tag>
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
# --gate <tag> stops the gate that run-gate.sh runs under <tag>, as recorded in gates/<tag>.run (its pid, start time and
# worktree): the gate and every process below it get TERM (lib.sh sxir_stop_tree), so a step that waits in the queue
# or runs gives back its slot, its reservation and its waiter's record at once, and the gate exits 130. Only a live
# hack/gate.sh (or the testslot.sh or benchlock.sh that runs a gate as one job) whose start time is the record's is
# stopped; benchstop.sh waits up to BENCHSTOP_WAIT seconds for it.
# Stop a gate only this way, never with a pattern (pkill -f): a pattern matches the gates of other lanes too.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
R=$sxir_state/runs
any=
[ "${1:-}" != --any ] || { any=1; shift; }
gate=
[ "${1:-}" != --gate ] || { gate=1; shift; }
tag=${1:-}
[ -n "$tag" ] || { echo "usage: benchstop.sh [--any] [--gate] <tag>" >&2; exit 2; }
# own DIR: DIR, a job's working directory, is in the caller's git worktree (or --any is given): the top level of the
# worktree that holds DIR is the caller's, so a worktree nested in the caller's is another lane's.
mine=
if [ -z "$any" ]; then
  mine=$(git rev-parse --show-toplevel 2>/dev/null) && mine=$(cd "$mine" && pwd -P) || mine=
fi
own() {
  local d
  [ -z "$any" ] || return 0
  [ -n "$mine" ] || return 1
  d=$(git -C "$1" rev-parse --show-toplevel 2>/dev/null) && d=$(cd "$d" && pwd -P) || return 1
  [ "$d" = "$mine" ]
}
refuse() {
  echo "benchstop.sh: $1 runs in $2, outside this worktree (${mine:-none: the caller is in no git worktree}); stop it from its own lane, or give --any to stop it anyway" >&2
  exit 3
}
if [ -n "$gate" ]; then
  rec=$sxir_state/gates/$tag.run
  gpid= gstart= gwt=
  { IFS=$'\t' read -r gpid gstart gwt < "$rec"; } 2>/dev/null || true
  # The process is the gate that bash runs (bash -c and env exec into it), started when the record says, or the
  # queue script that run-gate.sh runs it under when the gate is one job (a gate.sh from before the jobs per step:
  # testslot.sh, or benchlock.sh for a heavy gate), which runs the gate below it.
  set -- $(ps -o command= -p "${gpid:-0}" 2>/dev/null || true)
  isgate=
  if [ "${1:-}" != "" ] && [ "${1##*/}" = bash ]; then
    case ${2:-} in */hack/gate.sh | */.agents/scripts/testslot.sh | */.agents/scripts/benchlock.sh) isgate=1 ;; esac
  fi
  if [ -z "$gpid" ] || ! sxir_holder_alive "$gpid" "$gstart" || [ -z "$isgate" ]; then
    echo "no running gate tagged $tag (no live hack/gate.sh, or queue script that runs one, that $rec names)"
    exit 0
  fi
  own "${gwt:-/nonexistent}" || refuse "the gate $tag" "${gwt:-an unknown directory}"
  echo "stopping the gate $tag: $(ps -o command= -p "$gpid" 2>/dev/null | cut -c1-200)"
  sxir_stop_tree "$gpid"
  wait_s=${BENCHSTOP_WAIT:-30}
  for _ in $(seq $((wait_s * 10))); do
    st=$(ps -o stat= -p "$gpid" 2>/dev/null | tr -d ' ') || true
    if [ -z "$st" ] || [ "${st#Z}" != "$st" ]; then echo "stopped the gate $tag"; exit 0; fi
    sleep 0.1
  done
  echo "benchstop.sh: the gate $tag still runs after ${wait_s}s; it and its processes were sent TERM" >&2
  exit 1
fi
case $tag in
  testslot.*)
    pid=${tag#testslot.}
    case $pid in '' | *[!0-9]*) echo "benchstop.sh: a testslot job is named testslot.<pid>, not $tag" >&2; exit 2 ;; esac
    S=$sxir_state/slots M=${SXIR_MEM_DIR:-$sxir_state/mem}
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
    echo "stopping testslot job $tag: $(ps -o command= -p "$pid" 2>/dev/null | cut -c1-200)"
    kill -TERM "$pid" 2>/dev/null || true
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
found=0
for rec in "$R/$tag".*; do
  [ -f "$rec" ] || continue
  pgid=$(grep -o 'pgid=[0-9]*' "$rec" | cut -d= -f2 || true)
  wrapper=$(grep -o 'wrapper=[0-9]*' "$rec" | cut -d= -f2 || true)
  # The job's own tag is the record's name without its pid: "<tag>" or "<tag>.<step>" (a gate's step).
  job=${rec##*/}; job=${job%.*}
  if [ -z "$pgid" ]; then
    echo "queued, stopping wrapper $wrapper: $(cat "$rec")"
    if ps -o command= -p "$wrapper" 2>/dev/null | grep -qF "benchlock.sh $job "; then
      kill -TERM "$wrapper" && rm -f "$rec"
    fi
    found=1; continue
  fi
  if [ "$(ps -o pgid= -p "$pgid" 2>/dev/null | tr -d ' ')" != "$pgid" ]; then
    echo "stale record, group $pgid is gone: $rec"; rm -f "$rec"; continue
  fi
  echo "stopping group $pgid: $(cat "$rec")"
  kill -TERM -- "-$pgid"
  found=1
done
[ "$found" = 1 ] || echo "no live run recorded for tag $tag"
