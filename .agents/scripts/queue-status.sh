#!/usr/bin/env bash
# Usage: queue-status.sh
# Prints the measurement window (benchwindow.sh), then the run queue: the lock (free, its exclusive owner, or its shared holders out of K), every
# record of runs/ in rank order (start, seq) with its class, one line each (the first line of the record, whose command may span lines), the stall log, a STALE line for each
# holder or record whose benchlock.sh is gone, and a STUCK line when jobs are queued but none runs.
# Only records of live wrappers count as queued or running. A record without class= (an earlier
# benchlock.sh) is exclusive. Earlier versions cannot take back the slot of a dead shared holder,
# so with only their waiters queued the queue stays stuck until a current benchlock.sh runs.
# The test slots follow: the slots held out of the shared count (slots/count), the testslot.sh
# waiters in rank order (slots/queue, first served first; a record whose waiter is gone is shown as
# gone and is not a failure, the next claim removes it), and testslot-stalls.log, which counts as stalls do.
# Then memory, under SXIR_MEM_DIR (default $SXIR_AGENT_STATE/mem): the memory reservations of the
# running jobs (reserve/holders: the job, its reserved GB and CPU threads, its class, and whether its
# process is alive), the GB and CPU threads reserved out of the budgets (the CPU budget as memguard.sh plan computes
# it, with a CPU line when fewer threads are free than a job needs), the barrier (the job that waits first for room, its class, and the jobs that passed it
# so far; the most that may pass is SXIR_MEM_BARRIER_BYPASS as this shell sets it, and none pass a barrier of a
# job that runs alone), the memory waiters of every queue in the order of their arrival, the entries of memguard's ledger (test binaries, and each job's other processes) with their footprints,
# and the last lines of events.log, the stops for the memory budget and for a reservation.
# Then the power of the machine (sxir_power in lib.sh) and the last lines of benchlock-power.log, the
# refusals and invalid runs of the power guard of the exclusive jobs.
# A memory waiter that runs another version of the queue scripts than the shared copy wt/slot-tools says so, and
# a barrier of another version gives an OLD COPY line: it is admitted by that version's rules only.
# Exit status 1 when stuck, when anything is stale, when the stall log is not empty, or when an
# exclusive job is queued or running on power that does not allow timing (see benchlock.sh), so
# that a poll can act on it.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
D=$sxir_state
echo "state: $D"
if sxir_window_live; then
  echo "window: open, $(cat "$D/window") (test slots and shared jobs wait; still held: test slots $(sxir_slots_held heavy) heavy and $(sxir_slots_held light) light, light benchlock holders $(sxir_light_bench_held))"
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
  holders=() lights=()
  for e in "$L/shared"/*; do
    [ -f "$e" ] || continue
    read -r htag hpid _ < "$e" || true
    case ${e##*/} in light.*) lights+=("${htag:-} ${hpid:-}") ;; *) holders+=("${htag:-} ${hpid:-}") ;; esac
    if [ -n "${hpid:-}" ] && ! sxir_bench_live "$hpid" "$htag"; then
      stale+=("shared holder $htag $hpid is gone; its slot ${e##*/} holds benchlock/")
    fi
  done
  list=$(printf '%s, ' ${holders[@]+"${holders[@]}"}); list=${list%, }
  llist=$(printf '%s, ' ${lights[@]+"${lights[@]}"}); llist=${llist%, }
  echo "lock: shared, ${#holders[@]} of $(sxir_shared_slots) slots: $list${llist:+; light lane: $llist}"
elif [ -d "$L" ]; then
  echo "lock: held, no owner yet: $(find "$L" -mindepth 1 -maxdepth 1 2>/dev/null | sed 's|.*/||' | tr '\n' ' ')"
else
  echo "lock: free"
fi
for f in "$D"/runs/*; do
  [ -f "$f" ] || continue
  read -r _ start seq class <<< "$(sxir_run_fields "$f")" || continue
  printf '%s %s %s\t%s\n' "$start" "$seq" "$class" "$(head -n 1 "$f" 2>/dev/null | cut -c1-200 || true)"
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
for e in "$D"/slots/[0-9]*; do [ -d "$e" ] && [ "$((10#${e##*/}))" -le "$sxir_light_slot_base" ] && held=$((held + 1)); done
count=$(cat "$D/slots/count" 2>/dev/null || true)
echo "test slots: $held held of ${count:-an unset count}"
# waiter_state RECORD PID START: gone (the pid ended or is another process); stopped, a live waiter that a signal
# stopped (ps state T); not polling, a live waiter that has not touched its record for TESTSLOT_STALE seconds
# (testslot.sh passes both over without removing them); else waiting.
waiter_state() {
  local st
  if [ -z "$2" ] || ! kill -0 "$2" 2>/dev/null || [ "$(sxir_lstart "$2")" != "$3" ]; then echo gone; return; fi
  st=$(ps -o stat= -p "$2" 2>/dev/null | tr -d ' ') || st=
  case $st in T*) echo "stopped (skipped: it does not poll)"; return ;; esac
  if perl -e 'my @s = stat $ARGV[0] or exit 1; exit(time - $s[9] >= $ARGV[1] ? 0 : 1)' "$1" "${TESTSLOT_STALE:-10}"; then
    echo "not polling (skipped)"
  else
    echo waiting
  fi
}
for f in "$D"/slots/queue/[0-9]*; do
  [ -f "$f" ] || continue
  read -r wpid wstart < "$f" || true
  w=$(waiter_state "$f" "${wpid:-}" "${wstart:-}")
  echo "  slot waiter ${f##*/} pid ${wpid:-}: $w"
done
# The light lanes (testslot.sh and benchlock.sh): their holders out of SXIR_LIGHT_SLOTS each, and their waiters.
lq=0
for f in "$D"/benchlock-light/queue/*; do [ -f "$f" ] && [ -f "$D/runs/${f##*/}" ] && lq=$((lq + 1)); done
echo "light lanes: test slots $(sxir_slots_held light) held of $(sxir_light_slots), benchlock $(sxir_light_bench_held) held of $(sxir_light_slots) ($lq of the records above)"
for f in "$D"/slots/light/queue/[0-9]*; do
  [ -f "$f" ] || continue
  read -r wpid wstart < "$f" || true
  w=$(waiter_state "$f" "${wpid:-}" "${wstart:-}")
  echo "  light slot waiter ${f##*/} pid ${wpid:-}: $w"
done
M=${SXIR_MEM_DIR:-$D/mem}
res_state() { if [ -n "${1:-}" ] && sxir_holder_alive "$1" "${2:-}"; then echo live; else echo gone; fi; }
mem_used=0; mem_cpu=0; mem_heavy=0; live_res=0
for f in "$M"/reserve/holders/[0-9]*; do
  [ -f "$f" ] || continue
  read -r rp rb rc rtag rcl rst < "$f" || true
  if [ -n "${rp:-}" ] && sxir_holder_alive "$rp" "${rst:-}"; then
    mem_used=$((mem_used + ${rb:-0})); mem_cpu=$((mem_cpu + ${rc:-0})); live_res=$((live_res + 1))
    [ "${rcl:-}" = light ] || mem_heavy=$((mem_heavy + ${rc:-0}))
    # A testslot job is stopped by the name testslot.<pid> (benchstop.sh), a benchlock job by its tag.
    [ "${rtag:-}" != testslot ] || rtag=testslot.$rp
    echo "  reserved ${rtag:-} pid ${rp}: $(awk -v b="${rb:-0}" 'BEGIN { printf "%.2f", b / 2^30 }') GB, ${rc:-0} threads, ${rcl:-} ($(res_state "$rp" "$rst"))"
  fi
done
mem_budget=${SXIR_MEM_BUDGET_GB:-44}
# The CPU budget as hack/memguard.sh plan computes it: SXIR_CPU_BUDGET, else the CPUs less 4, within 1 and the CPUs.
ncpu=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 1)
cpu_total=${SXIR_CPU_BUDGET:-$((ncpu - 4))}
case $cpu_total in '' | *[!0-9-]*) cpu_total=$((ncpu - 4)) ;; esac
[ "$cpu_total" -ge 1 ] || cpu_total=1
[ "$cpu_total" -le "$ncpu" ] || cpu_total=$ncpu
echo "memory: $(awk -v b="$mem_used" -v t="$mem_budget" 'BEGIN { printf "%.2f of %s GB reserved", b / 2^30, t }'), ${mem_cpu} of ${cpu_total} CPU threads reserved"
if [ "$mem_cpu" -ge $((cpu_total - 1)) ] && [ "$cpu_total" -ge 2 ]; then
  echo "  CPU: $((cpu_total - mem_cpu)) of the ${cpu_total} threads free; a job needs at least 2, so no job starts until a holder ends"
fi
# The reserve of the light jobs as hack/memguard-lib.sh mg_res_try applies it.
cpu_rsv=${SXIR_CPU_LIGHT_RESERVE:-2}
case $cpu_rsv in '' | *[!0-9]*) cpu_rsv=2 ;; esac
[ $((cpu_total - cpu_rsv)) -ge 2 ] || cpu_rsv=0
if [ "$cpu_rsv" -gt 0 ]; then
  echo "  CPU reserve: heavy jobs hold ${mem_heavy} of the $((cpu_total - cpu_rsv)) threads they may hold; the last ${cpu_rsv} are kept for light jobs"
fi
# The copy of the queue scripts that each memory waiter runs. Every job on one queue must run the same version
# (machine-load.md, rollout): a job of another copy keeps the admission rules of that copy, which the current copy
# cannot change, so a barrier of an older copy can hold every other job back on rules the current copy no longer has
# (an older gate step that waits for every thread of its plan). The reference is the shared copy
# $SXIR_AGENT_STATE/wt/slot-tools, else this script's own. A waiter's copy is the worktree of the script that its
# bash reads (descriptor 255), and it is the same version when its queue scripts are identical to the reference's.
ref_root=$(sxir_shared_root) || ref_root=$sxir_root_at_start
copies=$(mktemp "${TMPDIR:-/tmp}/queue-status.XXXXXX")
trap 'rm -f "$copies"' EXIT
wpids=$(for f in "$M"/reserve/waiters/[0-9]*; do [ ! -f "$f" ] || echo "${f##*/}"; done | paste -sd, -)
if [ -n "$wpids" ]; then
  # lsof exits 1 when a pid has ended since the list was read; the others are still listed.
  { lsof -a -p "$wpids" -d 255 -Fpn 2>/dev/null || true; } | awk '/^p/ { p = substr($0, 2) } /^n/ { print p, substr($0, 2) }' |
    while read -r cp script; do echo "$cp ${script%/.agents/scripts/*}"; done | sort -k2 |
    while read -r cp dir; do
      # Each copy is compared once.
      if [ "$dir" != "${last:-}" ]; then
        last=$dir
        root=$(cd "$dir" 2>/dev/null && pwd -P) || root=
        same=1
        if [ -n "$root" ]; then for qf in $sxir_queue_files; do cmp -s "$root/$qf" "$ref_root/$qf" || { same=0; break; }; done; fi
      fi
      [ -z "$root" ] || echo "$cp $same $root"
    done > "$copies"
fi
# copy_note PID: empty for a waiter of the reference version (or one whose copy cannot be read), else the copy.
copy_note() {
  local cp same root
  while read -r cp same root; do
    [ "$cp" = "$1" ] || continue
    [ "$same" = 1 ] || echo "another version of the queue scripts, in $root"
    return 0
  done < "$copies"
  return 0
}
if [ -s "$M/reserve/barrier" ]; then
  read -r bp bst < "$M/reserve/barrier" || true
  sp= sc= sn=
  { read -r sp sc sn < "$M/reserve/barrier.state"; } 2>/dev/null || true
  case $sc in
    heavy | light) [ "${sp:-}" = "${bp:-}" ] && [ "${sn:-0}" = 999999 ] && pass="$sc, a landing train: no job passes it" ||
      { [ "${sp:-}" = "${bp:-}" ] && pass="$sc, passed by ${sn:-0} of at most ${SXIR_MEM_BARRIER_BYPASS:-4} jobs (the limit of this shell's SXIR_MEM_BARRIER_BYPASS)"; } || pass="no state: no job passes it" ;;
    *) [ "${sp:-}" = "${bp:-}" ] && pass="$sc: no job passes it" || pass="no state: no job passes it" ;;
  esac
  echo "  barrier: pid ${bp:-}, the first job in line for room ($(res_state "${bp:-}" "${bst:-}")), $pass"
  bnote=$(copy_note "${bp:-}")
  if [ -n "$bnote" ]; then
    old_copy="the barrier, pid $bp, runs $bnote, not the version of $ref_root: only that copy's rules admit it, and every job it holds back waits for them; its owner stops it (benchstop.sh) and queues it again with the current scripts"
  fi
fi
# The memory waiters of every queue, in the order of their arrival (the oldest live one holds the barrier).
for f in "$M"/reserve/waiters/[0-9]*; do
  [ -f "$f" ] || continue
  read -r wp wa wc ws < "$f" || true
  printf '%s %s %s %s\n' "${wa:-0}" "${wp:-}" "${wc:-}" "$(res_state "${wp:-}" "${ws:-}")"
done | sort -n | while read -r wa wp wc wst; do
  # An arrival up to mg_train_last (hack/memguard-lib.sh) is a landing train's job.
  train=; [ "$wa" -gt 999 ] || train=" (a landing train)"
  note=$(copy_note "$wp")
  echo "  memory waiter: arrival $wa$train, pid $wp ($(ps -o command= -p "$wp" 2>/dev/null | cut -c1-60 || true)), $wc ($wst)${note:+, $note}"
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
# Each stall is one line; the queue it lists is cut, so that a record whose command spans lines does not fill the screen.
if [ -s "$D/testslot-stalls.log" ]; then echo "TESTSLOT STALLS (a queue bug, report it):"; cut -c1-300 "$D/testslot-stalls.log"; rc=1; fi
if [ -s "$D/benchlock-stalls.log" ]; then echo "STALLS (a queue bug, report it):"; cut -c1-300 "$D/benchlock-stalls.log"; rc=1; fi
power=$(sxir_power)
why=$(sxir_power_refusal "$power" "$(sxir_power_floor)")
echo "power: $power${why:+ ($why: timed jobs do not start)}"
if [ -s "$D/benchlock-power.log" ]; then echo "power guard log (last 5):"; tail -n 5 "$D/benchlock-power.log"; fi
if [ -n "$why" ] && [ "$x" -gt 0 ]; then echo "POWER: $x exclusive job(s) queued or running while the machine is $why"; rc=1; fi
for m in ${stale[@]+"${stale[@]}"}; do echo "STALE: $m"; rc=1; done
if [ -n "${old_copy:-}" ]; then echo "OLD COPY: $old_copy"; rc=1; fi
if [ "${#stale[@]}" -gt 0 ]; then echo "(any current benchlock.sh run takes back what is stale)"; fi
echo "queued: $q running: $r reserved: $live_res"
# Running work is benchlock runs and live memory holders, which include the test slot jobs. STUCK means queued
# jobs and no running work at all; with holders running, the queue waits for them, and when they fill the CPU or
# the memory budget that is saturated.
if [ "$q" -gt 0 ] && [ "$r" -eq 0 ] && [ "$live_res" -eq 0 ]; then
  if sxir_window_live; then
    echo "paused: jobs are queued behind the measurement window"
  else
    echo "STUCK: jobs are queued and none runs"; rc=1
  fi
elif [ "$q" -gt 0 ] && [ "$live_res" -gt 0 ]; then
  full_cpu=0; full_mem=0
  [ "$mem_cpu" -ge $((cpu_total - 1)) ] && [ "$cpu_total" -ge 2 ] && full_cpu=1
  awk -v u="$mem_used" -v t="$mem_budget" 'BEGIN { exit !(u >= t * 2^30) }' && full_mem=1
  if [ "$full_cpu" = 1 ] || [ "$full_mem" = 1 ]; then
    echo "saturated: the $live_res running holder(s) reserve $mem_cpu of $cpu_total CPU threads and $(awk -v b="$mem_used" -v t="$mem_budget" 'BEGIN { printf "%.2f of %s GB", b / 2^30, t }') of memory; the $q queued job(s) wait for them"
  fi
fi
exit "$rc"
