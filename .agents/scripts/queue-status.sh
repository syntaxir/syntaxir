#!/usr/bin/env bash
# Usage: queue-status.sh
# Prints the measurement window (benchwindow.sh), then the run queue: the lock (free, its exclusive owner, or its shared holders out of K), every
# record of runs/ in rank order (start, seq) with its class, the stall log, a STALE line for each
# holder or record whose benchlock.sh is gone, and a STUCK line when jobs are queued but none runs.
# Only records of live wrappers count as queued or running. A record without class= (an earlier
# benchlock.sh) is exclusive. Earlier versions cannot take back the slot of a dead shared holder,
# so with only their waiters queued the queue stays stuck until a current benchlock.sh runs.
# The test slots follow: the slots held out of the shared count (slots/count), and the testslot.sh
# waiters in rank order (slots/queue, first served first; a record whose waiter is gone is shown as
# gone and is not a failure, the next claim removes it), the heavy testslot.sh jobs that wait for an
# idle memory lease without a slot (slots/leasewait), a SLOT HOLDER line when a slot holder waits for the
# lease (the order of an earlier testslot.sh: its slot sits idle), and testslot-stalls.log, which counts
# as stalls do.
# Then memory, under SXIR_MEM_DIR (default $SXIR_AGENT_STATE/mem): the lease holder and its waiters in
# rank order (a record whose wrapper is gone is shown as gone and is not a failure; the next taker
# removes it), the entries of memguard's ledger (test binaries, and each job's other processes) with
# their footprints, and the last lines of events.log, the stops for the memory budget.
# Then the power of the machine (sxir_power in lib.sh) and the last lines of benchlock-power.log, the
# refusals and invalid runs of the power guard of the exclusive jobs.
# Exit status 1 when stuck, when anything is stale, when the stall log is not empty, or when an
# exclusive job is queued or running on power that does not allow timing (see benchlock.sh), so
# that a poll can act on it.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
D=$sxir_state
echo "state: $D"
if sxir_window_live; then
  echo "window: open, $(cat "$D/window") (test slots and shared jobs wait; test slots still held: $(sxir_slots_held))"
else
  echo "window: none"
fi
L=$D/benchlock
stale=()
if [ -f "$L/owner" ]; then
  read -r otag opid _ < "$L/owner" || true
  echo "lock: exclusive, owner ${otag:-} ${opid:-}"
  if [ -n "${opid:-}" ] && ! sxir_bench_live "$opid" "$otag"; then
    stale+=("exclusive holder $otag $opid is gone; it holds benchlock/")
  fi
elif [ -d "$L/shared" ]; then
  holders=()
  for e in "$L/shared"/*; do
    [ -f "$e" ] || continue
    read -r htag hpid _ < "$e" || true
    holders+=("${htag:-} ${hpid:-}")
    if [ -n "${hpid:-}" ] && ! sxir_bench_live "$hpid" "$htag"; then
      stale+=("shared holder $htag $hpid is gone; its slot ${e##*/} holds benchlock/")
    fi
  done
  list=$(printf '%s, ' ${holders[@]+"${holders[@]}"}); list=${list%, }
  echo "lock: shared, ${#holders[@]} of $(sxir_shared_slots) slots: $list"
elif [ -d "$L" ]; then
  echo "lock: held, no owner yet: $(find "$L" -mindepth 1 -maxdepth 1 2>/dev/null | sed 's|.*/||' | tr '\n' ' ')"
else
  echo "lock: free"
fi
for f in "$D"/runs/*; do
  [ -f "$f" ] || continue
  read -r _ start seq class <<< "$(sxir_run_fields "$f")" || continue
  printf '%s %s %s\t%s\n' "$start" "$seq" "$class" "$(cut -c1-200 "$f" 2>/dev/null || true)"
done | sort
q=0; r=0; x=0
for f in "$D"/runs/*; do
  [ -f "$f" ] || continue
  read -r st _ _ class <<< "$(sxir_run_fields "$f")" || continue
  ft=${f##*/}
  if ! sxir_bench_live "${ft##*.}" "${ft%.*}"; then
    stale+=("$st record $ft: its benchlock.sh is gone")
    continue
  fi
  case $st in queued) q=$((q + 1)) ;; running) r=$((r + 1)) ;; esac
  [ "$class" != exclusive ] || x=$((x + 1))
done
held=0
for e in "$D"/slots/[0-9]*; do [ -d "$e" ] && held=$((held + 1)); done
count=$(cat "$D/slots/count" 2>/dev/null || true)
echo "test slots: $held held of ${count:-an unset count}"
for f in "$D"/slots/queue/[0-9]*; do
  [ -f "$f" ] || continue
  read -r wpid wstart < "$f" || true
  if [ -n "${wpid:-}" ] && kill -0 "$wpid" 2>/dev/null && [ "$(sxir_lstart "$wpid")" = "${wstart:-}" ]; then w=waiting; else w=gone; fi
  echo "  slot waiter ${f##*/} pid ${wpid:-}: $w"
done
for f in "$D"/slots/leasewait/[0-9]*; do
  [ -f "$f" ] || continue
  read -r wpid wstart < "$f" || true
  if [ -n "${wpid:-}" ] && kill -0 "$wpid" 2>/dev/null && [ "$(sxir_lstart "$wpid")" = "${wstart:-}" ]; then
    echo "  heavy test job pid ${wpid}: waiting for the memory lease to be idle, holds no slot"
  fi
done
M=${SXIR_MEM_DIR:-$D/mem}
lease_state() { if [ -n "${1:-}" ] && sxir_holder_alive "$1" "${2:-}"; then echo live; else echo gone; fi; }
if [ -f "$M/lease/holder" ]; then
  read -r lp lt lst < "$M/lease/holder" || true
  echo "memory lease: held by ${lt:-} pid ${lp:-} ($(lease_state "${lp:-}" "${lst:-}"))"
else
  echo "memory lease: free"
fi
for f in "$M"/lease/queue/[0-9]*; do
  [ -f "$f" ] || continue
  read -r lp lt lst < "$f" || true
  echo "  lease waiter ${f##*/} ${lt:-} pid ${lp:-}: $(lease_state "${lp:-}" "${lst:-}" | sed 's/live/waiting/')"
done
# A slot holder that also waits for the lease (the order of an earlier testslot.sh) keeps the slot idle.
for e in "$D"/slots/[0-9]*; do
  [ -d "$e" ] || continue
  hp=$(cat "$e/pid" 2>/dev/null || true)
  [ -n "$hp" ] || continue
  for f in "$M"/lease/queue/[0-9]*; do
    [ -f "$f" ] || continue
    read -r lp _ < "$f" || true
    [ "${lp:-}" = "$hp" ] && echo "  SLOT HOLDER pid $hp WAITS FOR THE MEMORY LEASE: slot ${e##*/} sits idle behind the lease holder"
  done
done
for f in "$M"/bins/[0-9]*; do
  case $f in *.tmp) continue ;; esac
  [ -f "$f" ] || continue
  awk -v o="${f##*/}" '{ l = $0; sub(/.* label=/, "", l); for (i = 1; i <= NF; i++) { split($i, kv, "="); v[kv[1]] = kv[2] }
    what = v["kind"] == "job" ? "job besides its test binaries" : "test binary"
    printf "  %s %s (owner %s, job %s): %.2f GB, peak %.2f GB\n", what, l, o, v["job"], v["fp"] / 2^30, v["peak"] / 2^30 }' "$f" 2>/dev/null || true
done
if [ -s "$M/events.log" ]; then echo "memory stops (last 5, $M/events.log):"; tail -n 5 "$M/events.log"; fi
rc=0
if [ -s "$D/testslot-stalls.log" ]; then echo "TESTSLOT STALLS (a queue bug, report it):"; cat "$D/testslot-stalls.log"; rc=1; fi
if [ -s "$D/benchlock-stalls.log" ]; then echo "STALLS (a queue bug, report it):"; cat "$D/benchlock-stalls.log"; rc=1; fi
power=$(sxir_power)
why=$(sxir_power_refusal "$power" "$(sxir_power_floor)")
echo "power: $power${why:+ ($why: timed jobs do not start)}"
if [ -s "$D/benchlock-power.log" ]; then echo "power guard log (last 5):"; tail -n 5 "$D/benchlock-power.log"; fi
if [ -n "$why" ] && [ "$x" -gt 0 ]; then echo "POWER: $x exclusive job(s) queued or running while the machine is $why"; rc=1; fi
for m in ${stale[@]+"${stale[@]}"}; do echo "STALE: $m"; rc=1; done
if [ "${#stale[@]}" -gt 0 ]; then echo "(any current benchlock.sh run takes back what is stale)"; fi
echo "queued: $q running: $r"
if [ "$q" -gt 0 ] && [ "$r" -eq 0 ]; then
  if sxir_window_live; then
    echo "paused: jobs are queued behind the measurement window"
  else
    echo "STUCK: jobs are queued and none runs"; rc=1
  fi
fi
exit "$rc"
