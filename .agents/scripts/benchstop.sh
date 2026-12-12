#!/usr/bin/env bash
# Usage: benchstop.sh <tag>
# Stops the process groups that benchlock.sh started under <tag>, as recorded in runs/. It signals
# only a recorded group whose leader is still alive in that group; anything else is left alone. A job
# that waits for the queue or for memory has no group yet: its wrapper is stopped, and gives back what
# it holds (a reservation is only taken with the queue slot, so a waiter holds nothing). The jobs of a
# gate are named "<tag>.<step>" (hack/gate.sh run_step), so <tag> also stops the queued and running jobs of
# every step of the gate that <tag> names; another tag that merely starts with <tag> is not touched.
# A testslot.sh job is named "testslot.<pid>", the pid of its testslot.sh that queue-status.sh shows (and the
# start of its job id in events.log): its testslot.sh is stopped with TERM, which stops the command's group and
# gives back its slot, its reservation and its waiter's record (testslot.sh), whether it runs or waits for a slot
# (of either lane) or for memory. Only a
# live testslot.sh that holds a slot, a reservation or a waiter's record is stopped; benchstop.sh waits up to
# BENCHSTOP_WAIT seconds (default 30) for it to end.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
R=$sxir_state/runs
tag=${1:-}
[ -n "$tag" ] || { echo "usage: benchstop.sh <tag>" >&2; exit 2; }
case $tag in
  testslot.*)
    pid=${tag#testslot.}
    case $pid in '' | *[!0-9]*) echo "benchstop.sh: a testslot job is named testslot.<pid>, not $tag" >&2; exit 2 ;; esac
    S=$sxir_state/slots M=${SXIR_MEM_DIR:-$sxir_state/mem}
    known=0
    for f in "$S"/[0-9]*/pid; do [ -f "$f" ] && [ "$(cat "$f" 2>/dev/null)" = "$pid" ] && known=1; done
    # A waiter's record: in the queue of the test slots or of the light lane, or in the order of memory waiters.
    for f in "$S"/queue/*."$pid" "$S"/light/queue/*."$pid" "$M/reserve/waiters/$pid"; do [ -f "$f" ] && known=1; done
    { read -r _ _ _ htag _ < "$M/reserve/holders/$pid"; } 2>/dev/null && [ "${htag:-}" = testslot ] && known=1
    if [ "$known" = 0 ] || ! ps -o command= -p "$pid" 2>/dev/null | grep -q 'testslot\.sh'; then
      echo "no live testslot job $tag (no testslot.sh $pid that holds a slot, a reservation or a waiter's record)"
      exit 0
    fi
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
