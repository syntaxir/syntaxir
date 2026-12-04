#!/usr/bin/env bash
# Usage: testslot.sh <cmd...>
# Counting semaphore for targeted `go test` runs. Each slot is a
# directory slots/<i> holding a `pid` file; a slot whose holder is dead is reclaimed. The holder
# is identified by its pid and its start time (slots/<i>.start), so a reused pid is not taken
# for the holder. An old holder, which writes only the pid, is judged by the pid alone.
#
# The number of slots is one value that every caller shares, kept in slots/count. The first caller
# creates the file with TESTSLOT_N, or 1 when TESTSLOT_N is unset; a caller without TESTSLOT_N takes
# the count from the file, and a caller whose TESTSLOT_N differs from it exits 2 at once, before it
# queues: callers that each counted their own slots would see slots free that the others' count does
# not have, and claim them beside the holders. To change the count, edit the file while no slot is
# held. A claim is admitted only while fewer holders than the count are alive in any slots/<i>, so a
# holder in a slot past the count (one left by a caller of an earlier version with more slots) still
# takes its share.
#
# Claiming is serialized between these scripts by an flock on slots/.lock, which the kernel
# drops when its holder dies, so reclaiming a dead holder's slot or a dead mutex is one step
# that no second waiter can interleave with. The earlier zsh holders serialize on the directory
# slots/.mutex; a claimer also takes that directory, writing its pid and start time to
# .mutex/owner. A .mutex of a dead owner, or without owner and older than a minute (an old
# holder killed inside it), is removed.
#
# Admission is first come, first served, ranked as benchlock.sh ranks its waiters: a waiter takes a
# ticket seq from slots/.seq under flock and, in the same step, writes its record
# slots/queue/<seq, 12 digits>.<pid> ("<pid> <start time>"), so the records sort in arrival order.
# Under the claim flock a waiter claims a slot only when the lowest record of a live waiter is its
# own; records of dead waiters (pid gone, or start time differing) are removed on the way. As a
# backstop, a waiter that sees a free slot for TESTSLOT_STALL seconds (default 300) while it is not
# first logs that to testslot-stalls.log and claims regardless, so the queue always progresses.
# Compatibility: holders and waiters of earlier versions do not queue. A holder is respected as
# before, and a live earlier waiter that polls just as a slot frees may still take it ahead of the
# queue (it is not ranked; only waiters of this version are served in order). Earlier versions
# ignore slots/queue and slots/.seq, and read slots/<i> only.
#
# The command runs in a process group of its own (job control), started before the script can
# be signalled again: TERM, INT or HUP, even one that arrives while the command starts, signals
# the group, waits for it, frees the slot and exits 143. The command runs as a background job,
# so its standard input is /dev/null, not the terminal: a queued command must not read it.
# A claim waits while a measurement window is open (benchwindow.sh) and while an exclusive
# benchlock.sh job holds the lock or is the first job of the queue: a timed run has the machine
# alone, and the claims queued meanwhile go on when it ends. The commands that hold slots when the
# window opens run to their end; the exclusive job waits for them (benchlock.sh). The command runs
# with SXIR_IN_TESTSLOT=1, so that an exclusive benchlock.sh inside it, which would wait for its own
# slot to drain, refuses at once.
# Memory (hack/memguard-lib.sh, machine-load.md): the command runs with memguard wired in
# (hack/memguard.sh env), so its test binaries and the rest of the job (under a watch) count in the
# machine's memory budget, SXIR_MEM_BUDGET_GB (default 32), and are stopped when they push it over.
# A heavy job also holds the memory lease while its command runs: one heavy job on the machine at a
# time, whatever its class. A job is heavy by default, since the command may be a whole package suite
# whose size the script cannot tell; SXIR_MEM_CLASS=light, for a targeted run of a few tests, skips the
# lease and is still counted. A heavy job never holds the slot while it waits for the lease: it takes
# a deferred ticket in the lease queue (hack/memguard-lib.sh) and waits holding nothing
# (slots/leasewait/<pid>, shown by queue-status.sh). When the lease is free and its record is the first,
# it is the job's turn: it claims a slot without waiting (slots/leasewait/<pid>.turn keeps other claims
# off the slot meanwhile) and takes the lease at once. If it finds no slot it yields the turn, so that
# the waiter behind it is not held up by a slot or a window, and keeps its place: it can be passed at
# most three times for a busy slot. A long gate that holds the lease therefore leaves the slot to light
# jobs, and a stream of lease waiters cannot starve the heavy job. The holder of both waits for
# nothing, and a waiter holds nothing, so no job waits for a resource that another waits for (machine-load.md). When memory stopped the job,
# the reason is the last line of its output and the exit status is 76. The job keeps -p times GOMAXPROCS
# within the CPU budget (SXIR_CPU_BUDGET, default the CPUs less 4) and runs its command at nice 10
# (SXIR_CPU_NICE).
# State: $SXIR_AGENT_STATE/slots (with leasewait/), testslot-stalls.log, window and runs/, and SXIR_MEM_DIR (default
# $SXIR_AGENT_STATE/mem).
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
D=$sxir_state/slots
[ $# -gt 0 ] || { echo "usage: testslot.sh <cmd...>" >&2; exit 2; }
command -v perl >/dev/null 2>&1 || { echo "testslot.sh: perl is required for the claim lock and is not installed" >&2; exit 127; }
Q=$D/queue
stall=${TESTSLOT_STALL:-300}
mkdir -p "$D" "$Q"
# slot_count prints the shared slot count, creating slots/count when it is absent. The file is written
# aside and linked into place, so that it appears with its value and the first link wins.
slot_count() {
  local c=
  if [ ! -e "$D/count" ]; then
    printf '%s\n' "${TESTSLOT_N:-1}" > "$D/.count.$$"
    ln "$D/.count.$$" "$D/count" 2>/dev/null || true
    rm -f "$D/.count.$$"
  fi
  read -r c < "$D/count" || true
  echo "$c"
}
case ${TESTSLOT_N-1} in ''|*[!0-9]*|0*) echo "testslot.sh: TESTSLOT_N must be a positive integer, not '$TESTSLOT_N'" >&2; exit 2 ;; esac
n=$(slot_count)
case $n in ''|*[!0-9]*|0*) echo "testslot.sh: $D/count holds '$n', not a positive slot count" >&2; exit 2 ;; esac
if [ -n "${TESTSLOT_N:-}" ] && [ "$TESTSLOT_N" != "$n" ]; then
  echo "testslot.sh: TESTSLOT_N=$TESTSLOT_N differs from the slot count $n that every caller shares ($D/count); unset TESTSLOT_N or set it to $n" >&2
  exit 2
fi
mine=
rec=
lw=
norank=
gate=0
child=
term=
me="$$ $(sxir_lstart $$)"
# ticket takes the next seq and writes the waiter's record in one step under the flock on slots/.seq,
# so a later ticket never exists before the earlier record does. It prints the record's path.
ticket() {
  local name
  name=$(perl -e 'use Fcntl qw(:flock); my ($sf, $qd, $pid, $rec) = @ARGV; open(my $f, "+>>", $sf) or die "seq: $!\n"; flock($f, LOCK_EX) or die; seek($f, 0, 0); my $n = <$f> // 0; $n = int($n) + 1; truncate($f, 0); print $f "$n\n"; my $name = sprintf("%012d.%d", $n, $pid); open(my $r, ">", "$qd/.new.$name") or die "record: $!\n"; print $r "$rec\n"; close $r; rename("$qd/.new.$name", "$qd/$name") or die "record: $!\n"; close $f; print $name' "$D/.seq" "$Q" "$$" "$me") || { echo "testslot.sh: cannot allocate a ticket" >&2; exit 125; }
  rec=$Q/$name
}
# shellcheck disable=SC2329  # runs from the traps
release() {
  [ -z "$lw" ] || rm -f "$lw" "$lw.turn"
  [ -z "$rec" ] || rm -f "$rec"
  if [ -n "$mine" ]; then
    rm -f "$mine/pid" "$mine.start"; rmdir "$mine" 2>/dev/null || true; mine=
  fi
  # The slot first, then the lease: a job at its turn finds the slot free the moment the lease is.
  mg_lease_release
}
trap release EXIT
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP

holder_alive() { sxir_holder_alive "$@"; }
slot_dead() { sxir_slot_dead "$@"; }
# mutex_stale: under the flock, the .mutex directory has no live owner.
mutex_stale() {
  local rec
  rec=$(cat "$D/.mutex/owner" 2>/dev/null || true)
  if [ -n "$rec" ]; then
    if holder_alive "${rec%% *}" "${rec#* }"; then return 1; else return 0; fi
  fi
  [ -n "$(find "$D/.mutex" -maxdepth 0 -mmin +1 2>/dev/null)" ]
}
# first_waiter: under the claim flock, this job's record is the lowest of the live waiters. Records
# of dead waiters are removed. A record that has gone is written again under its name.
first_waiter() {
  local f p st
  [ -f "$rec" ] || echo "$me" > "$rec"
  for f in "$Q"/*; do
    [ -f "$f" ] || continue
    read -r p st < "$f" || true
    if [ -n "${p:-}" ] && holder_alive "$p" "${st:-}"; then
      [ "$f" = "$rec" ]
      return
    fi
    rm -f "$f"
  done
  return 1
}
# slot_free: under the claim flock, fewer holders than the count are alive, counting every slots/<i>.
slot_free() { [ "$(sxir_slots_held)" -lt "$n" ]; }
# try_flock returns 1 when the lock is held by another claimer, and stops the script when it cannot
# be asked for at all (the perl status 2), which a retry would not mend.
try_flock() {
  local rc=0
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 9) or exit 2; flock($f, LOCK_EX | LOCK_NB) or exit 1' || rc=$?
  [ "$rc" -le 1 ] || { echo "testslot.sh: cannot take the claim lock (perl status $rc)" >&2; exit 127; }
  return "$rc"
}

# turn_pending: a heavy job of this version has its turn for the lease and is claiming a slot (its
# slots/leasewait/<pid>.turn was written in the last 3 seconds), so the other claims leave the slot to it.
turn_pending() {
  local f t p now
  now=$(date +%s)
  for f in "$D"/leasewait/*.turn; do
    [ -f "$f" ] || continue
    p=${f##*/}; p=${p%.turn}
    [ "$p" != "$$" ] || continue
    read -r t < "$f" || continue
    if [ -n "${t:-}" ] && [ $((now - t)) -le 3 ] && kill -0 "$p" 2>/dev/null; then return 0; fi
  done
  return 1
}
# claim_once takes a slot when one is free; it returns 1 when it must be retried. With norank set (a
# heavy job at its turn) it neither waits behind the ranked waiters nor leaves the slot to a job at
# its turn, and gate says afterwards why a claim failed: 1 a window or an exclusive job held it back,
# 2 another claimer held the claim lock (no verdict on the slots), 0 otherwise (no slot was free).
claim_once() {
  gate=0
  exec 9>> "$D/.lock"
  try_flock || { exec 9>&-; gate=2; return 1; }
  # A measurement window or a first exclusive job holds every claim, ranked or not.
  if sxir_window_live || sxir_exclusive_first; then gate=1; exec 9>&-; return 1; fi
  # A heavy job whose turn for the lease has come claims the slot first (see turn_pending).
  if [ -z "$norank" ] && turn_pending; then exec 9>&-; return 1; fi
  # Ranking applies to the waiters of this version: a waiter that is not first leaves a free slot
  # to the first, and counts how long it has seen one free (see the backstop in the header).
  if [ -z "$norank" ] && [ "$free" -lt "$stall" ] && ! first_waiter; then
    if slot_free; then free=$((free + 1)); else free=0; fi
    exec 9>&-
    return 1
  fi
  if [ -d "$D/.mutex" ] && mutex_stale; then rm -f "$D/.mutex/owner"; rmdir "$D/.mutex" 2>/dev/null || true; fi
  if mkdir "$D/.mutex" 2>/dev/null; then
    echo "$me" > "$D/.mutex/owner"
    local i=1 s
    slot_free || i=$((n + 1))
    while [ "$i" -le "$n" ]; do
      s=$D/$i
      if [ -d "$s" ] && slot_dead "$s"; then rm -f "$s/pid" "$s.start"; rmdir "$s" 2>/dev/null || true; fi
      if mkdir "$s" 2>/dev/null; then echo $$ > "$s/pid"; echo "$me" > "$s.start"; mine=$s; break; fi
      i=$((i + 1))
    done
    rm -f "$D/.mutex/owner"; rmdir "$D/.mutex" 2>/dev/null || true
  fi
  if [ -n "$mine" ]; then
    if [ "$free" -ge "$stall" ]; then
      printf '%s stall: slot free %ss, %s took %s of %s ahead of the queue: %s\n' "$(date +%FT%T)" "$free" "$$" "${mine##*/}" "$n" \
        "$(cat "$Q"/* 2>/dev/null | tr '\n' '|')" >> "$sxir_state/testslot-stalls.log"
    fi
    rm -f "$rec"; rec=
  fi
  exec 9>&-
  [ -n "$mine" ]
}
mg_setup testslot
if mg_lease_needed; then
  # A heavy job: a deferred ticket in the lease queue, holding nothing; see the header.
  mkdir -p "$D/leasewait"
  lw=$D/leasewait/$$
  echo "$me" > "$lw"
  mg_lease_defer_ticket
  echo "testslot.sh: waiting for the memory lease (one heavy job at a time) without a slot" >&2
  free=0
  while :; do
    [ -z "$term" ] || exit 143
    if mg_lease_try peek; then
      # The turn: claim a slot without waiting, then the lease at once.
      date +%s > "$lw.turn"
      got=
      norank=1
      for _ in 1 2 3; do
        if claim_once; then got=1; break; fi
        [ "$gate" != 1 ] || break
        sleep 0.1
      done
      norank=
      if [ -n "$got" ]; then
        if mg_lease_try; then
          export SXIR_MEM_LEASE="$mg_job $$"
          break
        fi
        rm -f "$mine/pid" "$mine.start"; rmdir "$mine" 2>/dev/null || true; mine=
      else
        # Only a verdict on the slots counts: lock contention is retried at the next round, with no pass spent.
        case "$gate" in 1) mg_lease_yield gate ;; 0) mg_lease_yield busy ;; esac
      fi
    else
      rm -f "$lw.turn"
    fi
    sleep 1
  done
  rm -f "$lw" "$lw.turn"; lw=
else
  free=0
  ticket
  until claim_once; do
    [ -z "$term" ] || exit 143
    sleep 1
    [ -z "$term" ] || exit 143
  done
fi
# Job control gives the command a process group of its own as it is forked, so a signal sent to
# the group from here on cannot miss it. A signal that came earlier is replayed below.
set -m
SXIR_IN_TESTSLOT=1 nice -n "$mg_nice" "$@" < /dev/null &
child=$!
set +m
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
child=
mg_finish "$rc"
[ "$mg_rc" = 76 ] || [ -z "$term" ] || exit 143
exit "$mg_rc"
