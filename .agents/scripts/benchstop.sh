#!/usr/bin/env bash
# Usage: benchstop.sh <tag>
# Stops the process groups that benchlock.sh started under <tag>, as recorded in runs/. It signals
# only a recorded group whose leader is still alive in that group; anything else is left alone. A job
# that waits for the queue or for memory has no group yet: its wrapper is stopped, and gives back what
# it holds (a reservation is only taken with the queue slot, so a waiter holds nothing). The jobs of a
# gate are named "<tag>.<step>" (hack/gate.sh run_step), so <tag> also stops the queued and running jobs of
# every step of the gate that <tag> names; another tag that merely starts with <tag> is not touched.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
R=$sxir_state/runs
tag=${1:-}
[ -n "$tag" ] || { echo "usage: benchstop.sh <tag>" >&2; exit 2; }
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
