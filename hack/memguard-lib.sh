#!/usr/bin/env bash
# The memory budget of a job; source it, do not run it. testslot.sh and benchlock.sh (through
# .agents/scripts/lib.sh) and hack/gate.sh use it, so that every queued job and every gate run is
# guarded the same way (see .agents/skills/team-workflow/references/machine-load.md).
#
# A job runs with hack/memguard.sh's environment: its test binaries start through memguard (go test
# -exec), and a watch (memguard watch) guards its process group. Guards and watches write what they
# measure to one ledger, SXIR_MEM_DIR/bins, so the machine's guarded work stays within
# SXIR_MEM_BUDGET_GB. A heavy job (SXIR_MEM_CLASS=heavy, the default) also holds the memory lease while
# its command runs: one heavy job at a time on the machine, whatever its run class, so that two gates
# do not each plan their parallelism with the whole budget. The lease is taken last, after the job's
# own lock (benchlock.sh) or together with its slot (testslot.sh, which waits in the lease queue holding
# nothing, claims a slot at its turn and takes the lease at once), and its holder waits for nothing
# else, so it cannot deadlock (machine-load.md). A light job
# (SXIR_MEM_CLASS=light, a targeted run of a few tests) does not take it, but is guarded and counted
# like any other. A job inside a job that holds the lease (SXIR_MEM_LEASE) uses the outer lease.
# Waiters are served in ticket order.
#
# State, under SXIR_MEM_DIR (hack/memguard.sh: $SXIR_AGENT_STATE/mem by default): lease/holder
# ("pid tag start"), lease/queue/<seq>.<pid> (the same fields), lease/.seq, lease/.lock (flock),
# reports/<job> (the watch's reason and peak), events.log (one line per stop), bin/ (memguard
# builds), bins/ (the ledger).

mg_die() { echo "${0##*/}: $*" >&2; exit 1; }

# mg_lstart PID prints the start time of the process; empty when it is gone.
mg_lstart() { ps -o lstart= -p "$1" 2>/dev/null | sed 's/^ *//; s/ *$//' || true; }

# mg_alive PID [LSTART]: the process runs and, with LSTART, is the one that started then.
mg_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ "$(mg_lstart "$1")" = "$2" ]
}

mg_job=
mg_nice=
mg_watch=
mg_report=
mg_lease_rec=
mg_lease_held=
mg_lease_holder=
mg_rc=

# mg_setup TAG [timed] wires memguard and the CPU budget into the environment (hack/memguard.sh env,
# from the checkout of this file) for the job TAG, and sets mg_nice, the nice(1) increment that the job's
# command runs with (SXIR_CPU_NICE, default 10), so that interactive use keeps its priority. The job's id adds the pid and the start second, so that a later job that
# reuses the pid is told apart in events.log. It stops the script when that fails: a job never runs
# unguarded.
mg_setup() {
  local out
  out=$("$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/memguard.sh" env ${2:+"$2"}) \
    || mg_die "the memory guard could not be set up (hack/memguard.sh env failed above); the job does not run unguarded"
  eval "$out"
  mg_nice=${SXIR_CPU_NICE:-10}
  case $mg_nice in '' | *[!0-9]*) mg_die "SXIR_CPU_NICE must be a nice(1) increment from 0 to 20, not '$mg_nice'" ;; esac
  mg_job=$1.$$.$(date +%s)
  export SXIR_MEM_JOB=$mg_job
}

# mg_lease_needed: this job takes the memory lease: it is heavy and no outer job holds the lease.
mg_lease_needed() {
  case ${SXIR_MEM_CLASS:-heavy} in
    heavy) [ -z "${SXIR_MEM_LEASE:-}" ] ;;
    light) return 1 ;;
    *) mg_die "SXIR_MEM_CLASS must be heavy or light, not '$SXIR_MEM_CLASS'" ;;
  esac
}

# mg_lease_ticket takes a ticket and writes this waiter's record in one step.
mg_lease_ticket() {
  local d=$SXIR_MEM_DIR/lease name
  mkdir -p "$d/queue" || mg_die "cannot create $d/queue"
  name=$(perl -e 'use Fcntl qw(:flock); my ($sf, $qd, $pid, $rec) = @ARGV; open(my $f, "+>>", $sf) or die "seq: $!\n"; flock($f, LOCK_EX) or die; seek($f, 0, 0); my $n = <$f> // 0; $n = int($n) + 1; truncate($f, 0); print $f "$n\n"; my $name = sprintf("%012d.%d", $n, $pid); open(my $r, ">", "$qd/.new.$name") or die "record: $!\n"; print $r "$rec\n"; close $r; rename("$qd/.new.$name", "$qd/$name") or die "record: $!\n"; close $f; print $name' \
    "$d/.seq" "$d/queue" "$$" "$$ $mg_job $(mg_lstart $$)") || mg_die "cannot take a memory lease ticket"
  mg_lease_rec=$d/queue/$name
}

# mg_lease_defer_ticket takes a ticket for a job that holds nothing while it waits (a heavy testslot.sh
# job, which must hold a test slot together with the lease or not at all). Its record sits in the queue
# in arrival order, with a file lease/defer/<record> "<stamp> <reason> <passes>". Another waiter may
# pass it for one turn when the job could not take a slot at its latest turn, at most 5 seconds ago
# (mg_lease_yield): always when a window or an exclusive job held the slots back (reason gate, which
# the waiter ahead may be waiting for), and at most three times when a job held the slot (reason
# busy), after which the deferred job is served first.
mg_lease_defer_ticket() {
  local d=$SXIR_MEM_DIR/lease
  mg_lease_ticket
  mkdir -p "$d/defer" || mg_die "cannot create $d/defer"
  echo "0 busy 0" > "$d/defer/${mg_lease_rec##*/}"
}

# mg_lease_yield REASON (gate or busy): the deferred job had its turn and could not take a slot.
mg_lease_yield() {
  local df=$SXIR_MEM_DIR/lease/defer/${mg_lease_rec##*/} s r n
  read -r s r n < "$df" 2>/dev/null || n=0
  echo "$(date +%s) $1 ${n:-0}" > "$df.$$" && mv -f "$df.$$" "$df"
}

# mg_lease_try [peek], under the flock on lease/.lock, makes this waiter the holder when the holder is
# gone and this waiter's record is the first live one, not counting the deferred records that may be
# passed (mg_lease_defer_ticket); records of dead waiters are removed. With "peek" it only tells whether
# that is so. It returns 1 when it must be retried, with the holder ("pid job") in mg_lease_holder when
# one runs. It sets the script's state, so it must not run in a subshell.
mg_lease_try() {
  local d=$SXIR_MEM_DIR/lease f p t st df ds dr dn rc=1 peek=${1:-} now skipped=()
  mg_lease_holder=
  now=$(date +%s)
  exec 7>> "$d/.lock"
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 7) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 7>&-; mg_die "cannot take lease/.lock"; }
  [ -f "$mg_lease_rec" ] || echo "$$ $mg_job $(mg_lstart $$)" > "$mg_lease_rec"
  if [ -f "$d/holder" ]; then
    read -r p t st < "$d/holder" || true
    if [ -n "${p:-}" ] && mg_alive "$p" "${st:-}"; then
      mg_lease_holder="$p ${t:-}"
      exec 7>&-
      return 1
    fi
    rm -f "$d/holder"
  fi
  for f in "$d/queue"/[0-9]*; do
    [ -f "$f" ] || continue
    read -r p t st < "$f" || true
    if [ -n "${p:-}" ] && mg_alive "$p" "${st:-}"; then
      if [ "$f" = "$mg_lease_rec" ]; then
        if [ -n "$peek" ]; then
          rc=0
        elif mv -f "$f" "$d/holder"; then
          rm -f "$d/defer/${f##*/}"
          mg_lease_rec= mg_lease_held=1 rc=0
          for df in ${skipped[@]+"${skipped[@]}"}; do
            read -r ds dr dn < "$df" || continue
            echo "$ds $dr $((${dn:-0} + 1))" > "$df.$$" && mv -f "$df.$$" "$df"
          done
        fi
        break
      fi
      df=$d/defer/${f##*/}
      if [ -f "$df" ]; then
        read -r ds dr dn < "$df" || true
        if [ -n "${ds:-}" ] && [ $((now - ds)) -le 5 ] && { [ "${dr:-}" = gate ] || [ "${dn:-3}" -lt 3 ]; }; then
          skipped+=("$df")
          continue
        fi
      fi
      break
    fi
    rm -f "$f" "$d/defer/${f##*/}"
  done
  exec 7>&-
  return "$rc"
}

# mg_lease_release gives the lease back (or drops the waiter's record).
mg_lease_release() {
  local d=$SXIR_MEM_DIR/lease p
  [ -z "$mg_lease_rec" ] || rm -f "$mg_lease_rec" "$d/defer/${mg_lease_rec##*/}"
  mg_lease_rec=
  if [ -n "$mg_lease_held" ]; then
    read -r p _ < "$d/holder" 2>/dev/null || true
    [ "${p:-}" != "$$" ] || rm -f "$d/holder"
    mg_lease_held=
  fi
}

# mg_watch_start PGID starts the watch of the job whose process group is PGID, for this script, which
# waits for the job: the watch stops the job if this script is killed.
mg_watch_start() {
  mkdir -p "$SXIR_MEM_DIR/reports"
  mg_report=$SXIR_MEM_DIR/reports/$mg_job
  rm -f "$mg_report" "$mg_report.peak"
  "$SXIR_MEM_BIN" watch "$1" "$mg_report" "$$" < /dev/null > /dev/null &
  mg_watch=$!
}

# mg_finish RC ends the watch and prints the job's peak. It sets mg_rc to the status of the job: RC,
# or 76 when memory stopped the job: the watch stopped its group, the watch itself failed, or the job
# failed and memguard stopped one of its test binaries (which exits 1, so go test reports a failure)
# or found that it could not measure. The reason is on stderr as the last lines of the job's output.
mg_finish() {
  local rc=$1 wrc=0 why= ev= peak= st
  # A watch that still runs is ended here, and its status then says nothing; a watch that ended
  # before the job did (a zombie counts as ended) left the job unwatched, and its status counts.
  if [ -n "$mg_watch" ]; then
    st=$(ps -o stat= -p "$mg_watch" 2>/dev/null | tr -d ' ') || true
    if [ -n "$st" ] && [ "${st#Z}" = "$st" ]; then
      kill -TERM "$mg_watch" 2>/dev/null || true
      wait "$mg_watch" || true
    else
      wait "$mg_watch" || wrc=$?
    fi
    mg_watch=
  fi
  mg_rc=$rc
  [ -n "$mg_report" ] || return 0
  { read -r peak < "$mg_report.peak"; } 2>/dev/null || true
  why=$(cat "$mg_report" 2>/dev/null || true)
  if [ "$wrc" != 0 ] && [ -z "$why" ]; then why="the memory watch failed with status $wrc"; fi
  ev=$(grep -F " job=$mg_job " "$SXIR_MEM_DIR/events.log" 2>/dev/null || true)
  [ -z "$peak" ] || echo "${0##*/}: $mg_job: memory peak $(awk -v b="$peak" 'BEGIN { printf "%.2f", b / 2^30 }') GB of the $SXIR_MEM_BUDGET_GB GB budget" >&2
  rm -f "$mg_report" "$mg_report.peak"
  if [ -n "$why" ]; then
    echo "${0##*/}: $mg_job FAILED: $why (stopped by the memory watch; exit 76)" >&2
    mg_rc=76; return 0
  fi
  if [ "$rc" != 0 ] && [ -n "$ev" ]; then
    printf '%s\n' "$ev" | sed "s|^|${0##*/}: |" >&2
    echo "${0##*/}: $mg_job FAILED: memory budget exceeded: memguard stopped a test binary (exit 76; the command exited $rc)" >&2
    mg_rc=76
  fi
}

# mg_run TAG CMD... runs CMD as a guarded job outside the queue scripts (a direct hack/gate.sh run):
# the memory lease when the job is heavy, CMD at mg_nice in a process group of its own, the watch, and
# the status of mg_finish, which it exits with.
mg_run() {
  local tag=$1 child rc=0 said=
  shift
  mg_setup "$tag"
  if mg_lease_needed; then
    trap 'mg_lease_release; exit 143' TERM INT HUP
    mg_lease_ticket
    until mg_lease_try; do
      if [ -z "$said" ]; then echo "${0##*/}: waiting for the memory lease (one heavy job at a time), held by ${mg_lease_holder:-a waiter ahead}" >&2; said=1; fi
      sleep 1
    done
    export SXIR_MEM_LEASE="$mg_job $$"
  fi
  set -m
  nice -n "$mg_nice" "$@" &
  child=$!
  set +m
  # shellcheck disable=SC2064  # the child's pid is fixed now
  trap "kill -TERM -- -$child 2>/dev/null || true" TERM INT HUP
  mg_watch_start "$child"
  while :; do
    wait "$child" && rc=0 || rc=$?
    # wait returns early (status > 128) when a trapped signal arrives; the child still runs then.
    kill -0 "$child" 2>/dev/null || break
  done
  trap - TERM INT HUP
  mg_finish "$rc"
  mg_lease_release
  exit "$mg_rc"
}
