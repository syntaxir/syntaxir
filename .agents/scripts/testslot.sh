#!/usr/bin/env bash
# Usage: testslot.sh <cmd...>
# Counting semaphore for targeted `go test` runs. Each slot is a
# directory slots/<i> holding a `pid` file; a slot whose holder is dead is reclaimed. The holder
# is identified by its pid and its start time (slots/<i>.start), so a reused pid is not taken
# for the holder. An old holder, which writes only the pid, is judged by the pid alone.
#
# The number of slots is one value that every caller shares, kept in slots/count. It is the most heavy
# jobs that the CPU admission of their reservations can let run at once (lib.sh sxir_cpu_slots: each takes at least
# 2 threads of the heavy jobs' part of the CPU budget), so the count never holds back a job that its reservation
# would admit: the memory and CPU reservations bound the work, not the slots. Each caller without TESTSLOT_N, outside a
# reserved job (whose SXIR_CPU_BUDGET is its own share, not the machine's), writes that count to the file when it differs (a new file is linked into place, a changed one moved over it), so that a
# caller of an earlier version, which reads the file, counts the same slots. TESTSLOT_N sets the count instead (the
# script tests do): the first caller creates the file with it, and a caller whose TESTSLOT_N differs from the file
# exits 2 at once, before it queues: callers that each counted their own slots would see slots free that the
# others' count does not have, and claim them beside the holders. A claim is admitted only while fewer holders than
# the count are alive in any slots/<i>, so a holder in a slot past the count (one left by a caller of an earlier
# version with more slots) still takes its share.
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
# own, not counting the waiters that their memory reservation refused: those keep their place in the
# machine's order of memory waiters (hack/memguard-lib.sh mg_res_try) instead; records of dead waiters (pid gone, or start time differing) are removed on the way.
# A waiter touches its record at every poll, and a live waiter's record that was not touched for
# TESTSLOT_STALE seconds (default 10) is not ranked: its waiter does not poll (a waiter of an earlier
# version, or a stopped one), so it would hold every waiter behind it. The record stays where it is, and
# ranks again once its waiter polls.
# A landing train goes first: a job of a train (hack/memguard-lib.sh mg_train: train.sh sets SXIR_TRAIN for its
# gate) takes a seq from 1 to mg_train_last, after the records of other trains, and every other job takes one above
# that, so a train's job is the first waiter of its lane, and its reservation the first in the memory order. As a
# backstop, a waiter that sees a free slot for TESTSLOT_STALL seconds (default 300) while it is not
# first logs that to testslot-stalls.log and claims regardless, so the queue always progresses.
# A waiter looks before it takes the claim flock (must_wait), and takes none while it cannot be admitted, so that the
# jobs behind do not keep the flock from the first one, which waits for it in the kernel.
# Compatibility: holders and waiters of earlier versions do not queue. A holder is respected as
# before, and a live earlier waiter that polls just as a slot frees may still take it ahead of the
# queue (it is not ranked; only waiters of this version are served in order). Earlier versions
# ignore slots/queue and slots/.seq, and read slots/<i> only.
# The light lane: a light job (the class of its admission, hack/memguard.sh plan: a gate step named light, a
# job queued with SXIR_MEM_CLASS=light, or a command whose history shows it small) waits and runs in a lane
# of its own, SXIR_LIGHT_SLOTS slots (default the most light jobs that the CPU budget admits, lib.sh sxir_cpu_slots) numbered from slots/1001 (lib.sh sxir_light_slot_base) with its
# records in slots/light/queue, beside the heavy ones, ranked only among the light jobs: a short step never
# waits in line behind long ones. Its admission is the same: the claim lock, the window and a first exclusive
# job hold it, and its reservation (mg_res_try) bounds it by the memory budget and the free CPU threads, which
# the reserves of the light jobs keep for it. An exclusive job waits for its holders as for the heavy ones,
# and so does one of an earlier version, which counts every numbered slot; the test claims of an earlier
# version wait for a light holder as for a heavy one. Earlier versions do not read slots/light/queue.
#
# The command runs in a process group of its own (job control), started before the script can
# be signalled again: TERM, INT or HUP, even one that arrives while the command starts, signals
# the group, waits for it, frees the slot and exits 143. The command runs as a background job,
# so its standard input is /dev/null, not the terminal: a queued command must not read it.
# A claim waits while a measurement window is open (benchwindow.sh) and while an exclusive
# benchlock.sh job holds the lock: a timed run has the machine alone, and the claims queued meanwhile go on
# when it ends. A claim may pass a queued exclusive job, the pass budget of benchlock.sh (lib.sh,
# sxir_pass_take), so that a stream of test runs cannot starve the timed job and the timed job cannot hold
# every test run for its whole queue wait. The commands that hold slots when the
# window opens run to their end; the exclusive job waits for them (benchlock.sh). The command runs
# with SXIR_IN_TESTSLOT=1, so that an exclusive benchlock.sh inside it, which would wait for its own
# slot to drain, refuses at once.
# Memory and CPU (hack/memguard-lib.sh, machine-load.md): the job reserves memory and CPU threads in the same
# admission as its slot (mg_res_try, under the claim lock), so a waiter holds nothing and a slot holder never
# waits for memory. The memory reservation is the peak of the command's history with a margin; for a command
# without history, the typical peak of its kind and class of command (hack/memguard.sh plan), at least
# SXIR_MEM_LIGHT_GB when light (SXIR_MEM_CLASS=light). The CPU share is planned from the threads that the
# command's last runs kept busy, at most the class maximum (hack/memguard.sh plan), or the threads free at
# admission when fewer are, at least 2; the command's -p and GOMAXPROCS stay within it. A job that does not fit gives its slot back and takes the barrier, which a job
# that fits passes only when it cannot delay it past its shadow time, none when it runs alone (hack/memguard-lib.sh
# mg_res_judge). The
# command runs with memguard wired in (hack/memguard.sh env) at its reservation: its test binaries and the
# rest of the job (under a watch) count in the budget, SXIR_MEM_BUDGET_GB (default 44). A job that passes its
# reservation is stopped (the peak goes into the history) and reruns (hack/memguard-lib.sh mg_rerun_how):
# shared, reserving that peak with a margin, or alone when that reservation would reach the most its class may
# reserve shared (the budget, less the memory reserve of the light jobs when heavy); a
# stop for the budget itself, or a rerun alone that fails, exits 76 with the reason as the last line of its output. The
# job has a limit on its run time, its reruns included and its queue waits left out (hack/memguard-lib.sh
# mg_deadline_begin): past it the watch stops the job, which exits 77 and is never rerun. A go
# command that names GOMAXPROCS or -p is refused before it queues (mg_refuse_env_words); the command runs at
# nice 10 (SXIR_CPU_NICE). A go test run whose packages need node (lib.sh sxir_test_needs_node) fails before it
# queues when no node of Node.js 22.18 or later is on PATH (lib.sh sxir_need_node).
# State: $SXIR_AGENT_STATE/slots, testslot-stalls.log, window and runs/, and SXIR_MEM_DIR (default
# $SXIR_AGENT_STATE/mem).
set -euo pipefail
# The physical directory of this script, resolved once: a job keeps the version of the scripts it started with
# when the shared copy (a symbolic link) is switched under it, its rerun included.
self_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$self_dir/lib.sh"
D=$sxir_state/slots
[ $# -gt 0 ] || { echo "usage: testslot.sh <cmd...>" >&2; exit 2; }
# A go test run whose packages need node (sxir_test_needs_node: the packages' test binaries depend on tooltest, or
# they include the site module) fails before it queues when there is no node (sxir_need_node).
if sxir_test_needs_node "$@"; then sxir_need_node; fi
command -v perl >/dev/null 2>&1 || { echo "testslot.sh: perl is required for the claim lock and is not installed" >&2; exit 127; }
Q=$D/queue
stall=${TESTSLOT_STALL:-300}
stale=${TESTSLOT_STALE:-10}
case $stale in '' | *[!0-9]* | 0) echo "testslot.sh: TESTSLOT_STALE must be a positive number of seconds, not '$stale'" >&2; exit 2 ;; esac
mkdir -p "$D" "$Q"
sxir_cache_trim
# slot_count prints the shared slot count, creating slots/count when it is absent and, for a caller without
# TESTSLOT_N, setting it to the count of the CPU budget (sxir_cpu_slots). The file is written aside and linked into
# place, so that it appears with its value and the first link wins, or moved over the file it changes.
# A count that cannot be computed fails the job and changes no file, so that the count every caller reads stays as it was.
slot_count() {
  local c= want=${TESTSLOT_N:-}
  [ -n "$want" ] || want=$(sxir_cpu_slots heavy) || { echo "testslot.sh: cannot compute the slot count of the CPU budget" >&2; return 2; }
  case $want in '' | *[!0-9]* | 0*) echo "testslot.sh: the slot count of the CPU budget is '$want', not a positive integer" >&2; return 2 ;; esac
  if [ ! -e "$D/count" ]; then
    printf '%s\n' "$want" > "$D/.count.$$"
    ln "$D/.count.$$" "$D/count" 2>/dev/null || true
    rm -f "$D/.count.$$"
  fi
  read -r c < "$D/count" || true
  # A job inside a reserved job never rewrites the count: it counts with the slots of the outer job's queue.
  # The first rewrite keeps the count that callers of earlier copies read (count.earlier, a link to the file it
  # replaces), so that their waiters are counted with it (earlier_room, hack/memguard-lib.sh mg_res_head_slot).
  if [ -z "${TESTSLOT_N:-}" ] && [ -z "${SXIR_MEM_RESERVED:-}" ] && [ "$c" != "$want" ]; then
    [ -e "$D/count.earlier" ] || ln "$D/count" "$D/count.earlier" 2>/dev/null || true
    printf '%s\n' "$want" > "$D/.count.$$" && mv -f "$D/.count.$$" "$D/count"
    c=$want
  fi
  echo "$c"
}
case ${TESTSLOT_N-1} in ''|*[!0-9]*|0*) echo "testslot.sh: TESTSLOT_N must be a positive integer, not '$TESTSLOT_N'" >&2; exit 2 ;; esac
n=$(slot_count) || exit 2
case $n in ''|*[!0-9]*|0*) echo "testslot.sh: $D/count holds '$n', not a positive slot count" >&2; exit 2 ;; esac
if [ -n "${TESTSLOT_N:-}" ] && [ "$TESTSLOT_N" != "$n" ]; then
  echo "testslot.sh: TESTSLOT_N=$TESTSLOT_N differs from the slot count $n that every caller shares ($D/count); unset TESTSLOT_N or set it to $n" >&2
  exit 2
fi
# A job that runs inside a reserved job (SXIR_MEM_RESERVED from its outer wrapper) uses that reservation.
outer_reserved=${SXIR_MEM_RESERVED:-}
# SXIR_MEM_ALONE=1 is set by a rerun of this job alone (below): its reservation is the whole budget. A shared
# rerun (SXIR_MEM_RERUN) may itself be stopped and rerun again, each time with a larger reservation.
alone_run=${SXIR_MEM_ALONE:-}
mine=
rec=
child=
term=
me="$$ $(sxir_lstart $$)"
# ticket takes the next seq (a train's from its own range, see the header) and writes the waiter's record in one step under the flock on slots/.seq,
# so a later ticket never exists before the earlier record does. It prints the record's path.
ticket() {
  local name
  name=$(perl -e 'use Fcntl qw(:flock); my ($sf, $qd, $pid, $rec, $last, $train) = @ARGV; open(my $f, "+>>", $sf) or die "seq: $!\n"; flock($f, LOCK_EX) or die; seek($f, 0, 0); my $n = <$f> // 0; if ($train) { $n = 0; for (glob("\Q$qd\E/0*")) { $n = int($1) if m{/(\d{12})\.\d+$} && $1 <= $last && $1 > $n } $n = $n < $last ? $n + 1 : $last } else { $n = int($n); $n = $last if $n < $last; $n++; truncate($f, 0); print $f "$n\n" } my $name = sprintf("%012d.%d", $n, $pid); open(my $r, ">", "$qd/.new.$name") or die "record: $!\n"; print $r "$rec\n"; close $r; rename("$qd/.new.$name", "$qd/$name") or die "record: $!\n"; close $f; print $name' "$D/.seq" "$Q" "$$" "$me" "$mg_train_last" "$mg_train") || { echo "testslot.sh: cannot allocate a ticket" >&2; exit 125; }
  rec=$Q/$name
  # The record of a waiter of this copy is marked (newq/<record>), so that a waiter of an earlier copy, which counts
  # fewer slots, is told apart (earlier_room).
  mkdir -p "$D/newq" && : > "$D/newq/$name" || { echo "testslot.sh: cannot mark the record" >&2; exit 125; }
}
# release gives back the job's reservation, its slot and its waiter's record. It runs on every exit, and
# before a rerun.
# shellcheck disable=SC2329  # runs from the traps
release() {
  mg_res_release
  [ -z "$rec" ] || rm -f "$rec" "$D/newq/${rec##*/}"
  rec=
  if [ -n "$mine" ]; then
    rm -f "$mine/pid" "$mine.start"; rmdir "$mine" 2>/dev/null || true; mine=
  fi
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
# first_waiter: under the claim flock, this job's record is the lowest of the live waiters that are not
# memory waiters and that poll. A waiter that its memory reservation refused is in the machine's order of
# memory waiters (hack/memguard-lib.sh mg_res_try, reserve/waiters/<pid>), which decides when it reserves,
# so it does not hold the jobs behind it from trying: they pass its barrier or wait in that order. A record
# not touched for TESTSLOT_STALE seconds is passed over and left in place (record_stale). Records of dead
# waiters are removed. A record that has gone is written again under its name.
first_waiter() {
  local f k p st pids=() starts=() recs=()
  [ -f "$rec" ] || echo "$me" > "$rec"
  for f in "$Q"/*; do
    [ -f "$f" ] || continue
    [ "$f" != "$rec" ] || break
    p='' st=''
    { read -r p st < "$f"; } 2>/dev/null || true
    pids+=("$p") starts+=("$st") recs+=("$f")
  done
  [ "${#recs[@]}" -gt 0 ] || return 0
  # The waiters are judged with one ps (mg_ps).
  mg_ps "${pids[@]}"
  for k in "${!recs[@]}"; do
    f=${recs[$k]} p=${pids[$k]}
    if [ -n "$p" ] && mg_ps_alive "$p" "${starts[$k]}"; then
      [ -f "$SXIR_MEM_DIR/reserve/waiters/$p" ] || record_stale "$f" || return 1
      continue
    fi
    rm -f "$f" "$D/newq/${f##*/}"
  done
}
# record_stale FILE: the record was last touched TESTSLOT_STALE seconds ago or earlier.
record_stale() { perl -e 'my @s = stat $ARGV[0] or exit 1; exit(time - $s[9] >= $ARGV[1] ? 0 : 1)' "$1" "$stale"; }
# slot_free: under the claim flock, fewer holders than the lane's count are alive, counting every slot of the
# lane (lib.sh sxir_slots_held).
slot_free() { [ "$(sxir_slots_held "$lane")" -lt "$lane_n" ]; }
# try_flock SECONDS returns 1 when the lock is held by another claimer, and stops the script when it cannot
# be asked for at all (the perl status 2), which a retry would not mend. It waits for the lock in the kernel for
# SECONDS (0: not at all), so that a job whose turn it is gets the lock as it is released, whatever the others do.
try_flock() {
  local rc=0
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 9) or exit 2; my $s = shift; $SIG{ALRM} = sub { exit 1 }; alarm $s if $s; flock($f, LOCK_EX | ($s ? 0 : LOCK_NB)) or exit 1' "$1" || rc=$?
  [ "$rc" -le 1 ] || { echo "testslot.sh: cannot take the claim lock (perl status $rc)" >&2; exit 127; }
  return "$rc"
}

# queued_behind: without a lock, a job that its reservation has not refused is behind another one in its lane: a
# record before its own is of a live waiter that polls and is not a memory waiter. first_waiter decides when none is.
queued_behind() {
  local f p st
  for f in "$Q"/*; do
    [ "$f" != "$rec" ] || return 1
    p='' st=''
    { read -r p st < "$f"; } 2>/dev/null || true
    [ -n "$p" ] && kill -0 "$p" 2>/dev/null && [ ! -f "$SXIR_MEM_DIR/reserve/waiters/$p" ] || continue
    ! holder_alive "$p" "$st" || record_stale "$f" || return 0
  done
  return 1
}
# must_wait looks, without the claim lock, whether the job cannot be admitted now, and returns 0 then: the job
# takes no lock, so that the job whose turn it is finds it free however many wait. The look only ever decides to
# wait; any other answer is claim_once's, under the lock. The job waits when the memory barrier holds it back
# (hack/memguard-lib.sh mg_res_held), when its lane has no free slot, and when it is behind another waiter
# (queued_behind), where it counts how long it has seen a slot free, as claim_once does (not while a window or a
# first exclusive job holds every claim), until the stall backstop lets it claim. It sets lock_wait, the seconds that
# claim_once waits for the lock: 5 for a job whose turn it is (first in its lane, the barrier's or a train's),
# and 0 for one that may pass the barrier.
must_wait() {
  lock_wait=0
  if [ -z "$outer_reserved" ] && mg_res_held; then return 0; fi
  if ! slot_free; then free=0; return 0; fi
  if [ "$free" -lt "$stall" ] && [ ! -f "$SXIR_MEM_DIR/reserve/waiters/$$" ] && queued_behind; then
    [ -f "$sxir_state/window" ] || sxir_exclusive_first || free=$((free + 1))
    return 0
  fi
  if [ ! -f "$SXIR_MEM_DIR/reserve/waiters/$$" ] || [ -n "$mg_train" ] || mg_res_mine; then lock_wait=5; fi
  return 1
}
# earlier_room: under the claim lock, a claim of the stall backstop (which passes the waiters before this one) leaves a
# waiter of an earlier copy among them a slot of the count it uses. Such a copy read slots/count when it started (the
# count before this copy first rewrote it, kept in count.earlier), and 1 light slot (the default of SXIR_LIGHT_SLOTS
# then), and claims only when fewer holders than that are alive, so that jobs of this copy that kept taking the slots it
# counts would keep it from ever reaching its reservation. The claim may take a slot while the holders and this job stay
# below that count, or while no slot is held at all: a slot that stayed free for TESTSLOT_STALL seconds with none held
# is one that the earlier waiter did not take, and the backstop serves for it as for any waiter that does not claim.
# Records of this copy are marked in newq/; a waiter that polls (record_stale), waits for no memory and is alive counts.
earlier_room() {
  local f p st old=0 n=1 h
  if [ "$lane" = heavy ]; then
    { read -r n < "$D/count.earlier"; } 2>/dev/null || n=$lane_n
    case $n in '' | *[!0-9]* | 0*) n=1 ;; esac
    [ "$n" -le "$lane_n" ] || n=$lane_n
  fi
  for f in "$Q"/*; do
    [ -f "$f" ] || continue
    [ "$f" != "$rec" ] || break
    p='' st=''
    { read -r p st < "$f"; } 2>/dev/null || true
    [ -n "$p" ] && kill -0 "$p" 2>/dev/null && [ ! -f "$SXIR_MEM_DIR/reserve/waiters/$p" ] || continue
    holder_alive "$p" "$st" || continue
    ! record_stale "$f" || continue
    [ -f "$D/newq/${f##*/}" ] || { old=1; break; }
  done
  [ "$old" = 1 ] || return 0
  h=$(sxir_slots_held "$lane")
  [ "$h" = 0 ] || [ $((h + 1)) -lt "$n" ]
}
# claim_once takes a slot and the job's reservation together when both are free; it returns 1 when it
# must be retried. A slot taken for a job that does not fit is given back at once, with the barrier taken
# (mg_res_try), so the holder of a slot never waits for memory.
claim_once() {
  # The waiter polls: its record shows that it does (record_stale), and is never created here.
  [ -z "$rec" ] || touch -c "$rec" 2>/dev/null || true
  ! must_wait || return 1
  exec 9>> "$D/.lock"
  try_flock "$lock_wait" || { exec 9>&-; return 1; }
  # A measurement window, or a running exclusive job, holds every claim, ranked or not. A queued exclusive job
  # does not: the claim passes it (the pass budget of lib.sh), and gives the passes back when it does not claim.
  if sxir_window_live || sxir_exclusive_running; then exec 9>&-; return 1; fi
  # Ranking applies to the waiters of this version: a waiter that is not first leaves a free slot
  # to the first, and counts how long it has seen one free (see the backstop in the header).
  if [ "$free" -lt "$stall" ] && ! first_waiter; then
    if slot_free; then free=$((free + 1)); else free=0; fi
    exec 9>&-
    return 1
  fi
  if [ "$free" -ge "$stall" ] && ! earlier_room; then exec 9>&-; return 1; fi
  passed=0
  ex=$(sxir_queued_exclusives)
  if [ -n "$ex" ]; then
    # shellcheck disable=SC2086  # the records are names without spaces
    sxir_pass_take $ex || { exec 9>&-; return 1; }
    passed=1
  fi
  if [ -d "$D/.mutex" ] && mutex_stale; then rm -f "$D/.mutex/owner"; rmdir "$D/.mutex" 2>/dev/null || true; fi
  if mkdir "$D/.mutex" 2>/dev/null; then
    echo "$me" > "$D/.mutex/owner"
    local i=1 s
    slot_free || i=$((lane_n + 1))
    while [ "$i" -le "$lane_n" ]; do
      s=$D/$((slot0 + i))
      if [ -d "$s" ] && slot_dead "$s"; then rm -f "$s/pid" "$s.start"; rmdir "$s" 2>/dev/null || true; fi
      if mkdir "$s" 2>/dev/null; then echo $$ > "$s/pid"; echo "$me" > "$s.start"; mine=$s; break; fi
      i=$((i + 1))
    done
    rm -f "$D/.mutex/owner"; rmdir "$D/.mutex" 2>/dev/null || true
  fi
  if [ -n "$mine" ] && [ -z "$outer_reserved" ] && ! mg_res_try; then
    rm -f "$mine/pid" "$mine.start"; rmdir "$mine" 2>/dev/null || true; mine=
    [ "$passed" = 0 ] || sxir_pass_undo
    exec 9>&-
    return 1
  fi
  if [ -z "$mine" ] && [ "$passed" = 1 ]; then sxir_pass_undo; fi
  if [ -n "$mine" ]; then
    if [ "$free" -ge "$stall" ]; then
      printf '%s stall: slot free %ss, %s took %s of %s ahead of the queue: %s\n' "$(date +%FT%T)" "$free" "$$" "${mine#"$D"/}" "$lane_n" \
        "$(cat "$Q"/* 2>/dev/null | tr '\n' '|')" >> "$sxir_state/testslot-stalls.log"
    fi
    rm -f "$rec" "$D/newq/${rec##*/}"; rec=
  fi
  exec 9>&-
  [ -n "$mine" ]
}
# The reservation and the slot are planned for this command; a rerun alone plans the whole budget. The
# wiring (mg_setup) waits for the admission, which gives the job its CPU share.
mg_refuse_env_words "$@"
key=$(mg_key "$@")
mg_tag=testslot
mg_plan "$key" "$(mg_class)"
# The command keys the jobs it starts by their own commands (SXIR_MEM_KEY names this job's key only, and
# SXIR_CPU_AT_PLAN plans this job's admission only); a rerun gets the caller's values back (mg_env_restore).
unset SXIR_MEM_ALONE SXIR_MEM_RERUN SXIR_MEM_KEY SXIR_CPU_AT_PLAN
# The lane this job waits in: its slots are slots/<slot0 + i> for i from 1 to lane_n, and its records are in Q.
lane=heavy
slot0=0
lane_n=$n
if [ "${mg_res_class:-}" = light ] && sxir_light_lane; then
  lane=light
  slot0=$sxir_light_slot_base
  Q=$D/light/queue
  lane_n=$(sxir_light_slots)
  mkdir -p "$Q"
fi
free=0
lock_wait=0
# The slot lane of the reservation (hack/memguard-lib.sh mg_slot_lane): a job that passes a waiter first in line for
# memory keeps it the slot it needs.
mg_slot_lane=ts-$lane mg_slot_n=$lane_n
# child_gone: the command's leader has exited (a zombie counts: it only waits to be reaped).
child_gone() {
  local st
  kill -0 "$1" 2>/dev/null || return 0
  st=$(ps -o stat= -p "$1" 2>/dev/null | tr -d ' ') || true
  [ "${st#Z}" != "$st" ]
}
ticket
until claim_once; do
  [ -z "$term" ] || exit 143
  mg_barrier_wait
  [ -z "$term" ] || exit 143
done
# The job's run time starts at its admission; a rerun carries the time it has left, and one with none fails without
# running.
mg_deadline_begin || { release; exit 77; }
mg_setup testslot
# The job's reservation (or the outer one) goes to the command's environment, not to this shell.
reserved=${outer_reserved:-$mg_job $$}
# Job control gives the command a process group of its own as it is forked, so a signal sent to
# the group from here on cannot miss it. A signal that came earlier is replayed below.
set -m
SXIR_IN_TESTSLOT=1 SXIR_MEM_RESERVED="$reserved" nice -n "$mg_nice" "$@" < /dev/null &
child=$!
set +m
if [ -n "$term" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
mg_watch_start "$child"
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
if [ "$mg_reserve_stop" = 1 ] && [ -z "$alone_run" ] && [ -z "$term" ] && [ -z "$outer_reserved" ]; then
  # The job passed its reservation: its peak is in the history now. It reruns in this script again, which
  # gives up the slot and the reservation first: shared with the reservation of that peak (SXIR_MEM_RERUN),
  # or alone with the whole budget (SXIR_MEM_ALONE=1) when that reservation would reach the most its class may
  # reserve shared.
  mg_rerun_how
  passed=$mg_res_bytes
  release
  # The rerun plans and wires itself from the caller's environment, not from this run's share.
  mg_env_restore
  if [ "$mg_rerun_class" = alone ]; then
    SXIR_TIME_RERUN=$(mg_time_rerun) SXIR_MEM_ALONE=1 exec "$self_dir/testslot.sh" "$@"
  fi
  SXIR_TIME_RERUN=$(mg_time_rerun) SXIR_MEM_RERUN=$passed exec "$self_dir/testslot.sh" "$@"
fi
release
[ "$mg_rc" = 76 ] || [ "$mg_rc" = 77 ] || [ -z "$term" ] || exit 143
exit "$mg_rc"
