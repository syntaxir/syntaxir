#!/usr/bin/env bash
# Usage: testslot.sh <cmd...>
# Runs a targeted `go test` (or another command that measures no time) as a job of the machine's queue. The job
# plans its reservation (hack/memguard-lib.sh mg_plan), registers as pending (mg_q_register: SXIR_MEM_DIR/queue/
# pending/<seq>), and waits, holding nothing, for its release by the dispatcher, the agent that decides when each job
# starts and in what order (the queue-dispatch skill; queue-status.sh shows the queue, release.sh is the dispatcher's).
# Released, it takes its reservation only when the safety rules allow it then (mg_res_admit: its memory fits the
# budget beside the live reservations, the free threads cover its minimum, no job runs alone, no measurement window
# is open); otherwise it records why (queue/refused/<seq>) and waits for the next release. With no dispatcher it
# waits; queue-status.sh says the dispatcher is absent.
#
# The command runs in a process group of its own (job control), started before the script can
# be signalled again: TERM, INT or HUP, even one that arrives while the command starts, signals
# the group, waits for it, gives the reservation back and exits 143; one that arrives while the job waits
# drops its pending record and exits 143. The command runs as a background job,
# so its standard input is /dev/null, not the terminal: a queued command must not read it. The
# command runs with SXIR_IN_TESTSLOT=1, so that an exclusive benchlock.sh inside it, which would wait for
# the machine to drain of its own job, refuses at once.
# Memory and CPU (hack/memguard-lib.sh, machine-load.md): the memory reservation is the peak of the command's
# history with a margin; for a command without history, the largest peak of commands that differ only in the commits
# they name, when there are at least 3, else the typical peak of its kind and class of command,
# the latter at least SXIR_MEM_LIGHT_GB when light (SXIR_MEM_CLASS=light) (hack/memguard.sh plan). The CPU share is planned
# from the threads that the command's last runs kept busy, at most the class maximum (hack/memguard.sh plan), or the
# threads free at admission when fewer are, at least 2; the command's -p and GOMAXPROCS stay within it. The
# command runs with memguard wired in (hack/memguard.sh env) at its reservation: its test binaries and the
# rest of the job (under a watch) count in the budget, SXIR_MEM_BUDGET_GB (default 44). A job that passes its
# reservation is stopped and reruns (hack/memguard-lib.sh mg_rerun_how) as a new pending job: shared, reserving the
# reservation it passed with a margin, or alone when that reservation would reach the most its class may
# reserve shared (the budget, less the memory reserve of the light jobs when heavy); a
# stop for the budget itself, or a rerun alone that fails, exits 76 with the reason as the last line of its output. The
# job has a limit on its run time, its reruns included and its queue waits left out (hack/memguard-lib.sh
# mg_deadline_begin): past it the watch stops the job, which exits 77 and is never rerun. A go
# command that names GOMAXPROCS or -p is refused before it queues (mg_refuse_env_words); the command runs at
# nice 10 (SXIR_CPU_NICE). A go test run whose packages need node (lib.sh sxir_test_needs_node) fails before it
# queues when no node of Node.js 22.18 or later is on PATH (lib.sh sxir_need_node). A job inside a reserved job
# (SXIR_MEM_RESERVED from its outer wrapper) uses that reservation and does not queue.
# State: SXIR_MEM_DIR (default $SXIR_AGENT_STATE/mem): queue/ and reserve/.
set -euo pipefail
# The physical directory of this script, resolved once: a job keeps the version of the scripts it started with
# when the shared copy (a symbolic link) is switched under it, its rerun included.
self_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$self_dir/lib.sh"
[ $# -gt 0 ] || { echo "usage: testslot.sh <cmd...>" >&2; exit 2; }
# A go test run whose packages need node (sxir_test_needs_node: the packages' test binaries depend on tooltest, or
# they include the site module) fails before it queues when there is no node (sxir_need_node).
if sxir_test_needs_node "$@"; then sxir_need_node; fi
command -v perl >/dev/null 2>&1 || { echo "testslot.sh: perl is required for the queue's seq lock and is not installed" >&2; exit 127; }
# A job that runs inside a reserved job (SXIR_MEM_RESERVED from its outer wrapper) uses that reservation.
outer_reserved=${SXIR_MEM_RESERVED:-}
# SXIR_MEM_ALONE=1 is set by a rerun of this job alone (below): its reservation is the whole budget. A shared
# rerun (SXIR_MEM_RERUN) may itself be stopped and rerun again, each time with a larger reservation.
alone_run=${SXIR_MEM_ALONE:-}
child=
term=
# release gives back the job's reservation and its queue records. It runs on every exit, and before a rerun.
# shellcheck disable=SC2329  # runs from the traps
release() { mg_res_release; }
trap release EXIT
# shellcheck disable=SC2329  # runs from the trap
on_term() {
  term=1 mg_q_term=1
  if [ -n "$child" ]; then kill -TERM -- "-$child" 2>/dev/null || true; fi
}
trap on_term TERM INT HUP
# The reservation is planned for this command; a rerun alone plans the whole budget. The wiring (mg_setup) follows the
# admission, which gives the job its CPU share.
mg_refuse_env_words "$@"
key=$(mg_key "$@")
mg_tag=testslot
mg_plan "$key" "$(mg_class)"
if [ -z "$outer_reserved" ]; then sxir_cache_trim; mg_q_register testslot "$@"; fi
# The command keys the jobs it starts by their own commands (SXIR_MEM_KEY names this job's key only, and
# SXIR_CPU_AT_PLAN plans this job's admission only); a rerun gets the caller's values back (mg_env_restore).
unset SXIR_MEM_ALONE SXIR_MEM_RERUN SXIR_MEM_KEY SXIR_CPU_AT_PLAN
# child_gone: the command's leader has exited (a zombie counts: it only waits to be reaped).
child_gone() {
  local st
  kill -0 "$1" 2>/dev/null || return 0
  st=$(ps -o stat= -p "$1" 2>/dev/null | tr -d ' ') || true
  [ "${st#Z}" != "$st" ]
}
if [ -z "$outer_reserved" ]; then mg_q_wait || exit 143; fi
[ -z "$term" ] || exit 143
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
  # The job passed its reservation. It reruns in this script again, which gives up the reservation and its queue
  # records first, and queues anew: shared, planned from the reservation it passed (SXIR_MEM_RERUN),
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
