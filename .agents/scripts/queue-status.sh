#!/usr/bin/env bash
# Usage: queue-status.sh [--json]
# Prints the machine's run queue, and nothing it starts or stops: what the dispatcher (the queue-dispatch skill) decides
# from, and what a lane reads to see where its job is. --json prints the same facts as one JSON object.
#   dispatcher     present, or absent when none of its scripts (queue-watch.sh, release.sh) ran in the last 5 minutes:
#                  released jobs still start then, and the others wait
#   standing light on when light jobs start on arrival without a release of their own (release.sh --standing light on)
#   window         the measurement window (benchwindow.sh), in which only a timed run starts
#   budget         the memory and the CPU threads that the live reservations hold, of SXIR_MEM_BUDGET_GB (default 44) and
#                  of the CPU budget (SXIR_CPU_BUDGET, default the CPUs)
#   running        the jobs that hold a reservation: their class, share, time since the admission and to the deadline.
#                  A holder without a queue record (seq -) registered none. "usually" is the median, over the last 10
#                  runs of the same command, of the time a run took and of the threads it kept busy
#   pending        the jobs that wait for their release, in arrival order: class, memory, threads (least-most), what
#                  its command usually takes ("no earlier run" when none is on record), time waited, gate and train,
#                  branch and head. "moved": the HEAD of the job's worktree is not the one it queued at, so its result
#                  may no longer be wanted. "released": its release waits for the job's next poll, with the most
#                  threads it gives (release.sh --threads). "refused": why its last release did not start it
#   stopped        a pending or running job that a signal stopped (ps state T)
#   stops          the last lines of events.log: the jobs that memory or their time limit stopped
#   power          the power of the machine (sxir_power in lib.sh); a timed run does not start on a power refused here
#   disk           shown when the free disk space lets no job start (SXIR_DISK_FLOOR_GB, hack/memguard-lib.sh mg_res_disk)
#   stale          the records of jobs that are gone (release.sh and queue-watch.sh remove them)
#   timed job      shown when a timed job waits without a release while the dispatcher is absent, or while a window is
#                  open and nothing runs, with the command that releases it
# Exit status 1 when the dispatcher is absent while jobs wait, when a timed job waits as above, when a record is stale,
# when the disk is short, or when a timed job is queued or running on power that does not allow timing, so that a poll
# can act on it.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
json=
case ${1:-} in '') ;; --json) json=--json ;; *) die "unknown argument $1 (usage: queue-status.sh [--json])" ;; esac
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
command -v python3 >/dev/null 2>&1 || die "python3 is required and is not installed"
window=
if sxir_window_live; then window=$(cat "$sxir_state/window"); fi
power=$(sxir_power)
refusal=$(sxir_power_refusal "$power" "$(sxir_power_floor)")
mem=${SXIR_MEM_DIR:-$sxir_state/mem}
disk=$(SXIR_MEM_DIR=$mem; if mg_res_disk; then printf '%s\n' "$mg_res_why"; fi) || exit 1
ncpu=$(sxir_cpu_count) || exit 1
exec python3 -I "$here/queue-status.py" --mem "$mem" --state "$sxir_state" --window "$window" \
  --power "$power" --disk-refusal "$disk" --power-refusal "$refusal" --ncpu "$ncpu" --cpu-budget "${SXIR_CPU_BUDGET:-}" \
  --mem-budget "${SXIR_MEM_BUDGET_GB:-44}" $json
