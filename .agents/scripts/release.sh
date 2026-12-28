#!/usr/bin/env bash
# Usage: release.sh [--why TEXT] [--threads N] <seq>...
#        release.sh --standing light on|off [--why TEXT]
#        release.sh --log TEXT
# The dispatcher's decisions on the run queue (the queue-dispatch skill). The first form releases pending jobs, named
# by their numbers in queue-status.sh. Jobs released together start in no set order. A released job starts when the
# safety checks of its own script allow it (hack/memguard-lib.sh mg_res_admit), and otherwise stays pending with the
# reason (queue-status.sh shows it) and needs a new release. --threads gives each of these jobs at most N CPU threads,
# for a command that keeps fewer busy than its plan ("usually" in queue-status.sh); without it a job takes the free
# threads up to its plan. N is at least the least threads of each job, and a job that runs alone takes none. The
# second form decides whether light jobs start on arrival without a release of their own. The third writes a decision
# that releases nothing, such as a pending job left alone because newer work replaces it. Each decision is a line of
# $SXIR_AGENT_STATE/leader/dispatch-log.md, with the time and the TEXT given. It releases nothing when one of the
# numbers is not a pending job of a live process, or when N does not suit one of the jobs: it names those and exits
# with status 1. It removes the records of jobs that are gone.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
usage() { die "usage: release.sh [--why TEXT] [--threads N] <seq>... | --standing light on|off [--why TEXT] | --log TEXT"; }
why='' standing='' note='' threads='' seqs=()
while [ $# -gt 0 ]; do
  case $1 in
    --why) [ $# -ge 2 ] || usage; why=$2; shift 2 ;;
    --threads)
      [ $# -ge 2 ] || usage
      case $2 in '' | 0* | *[!0-9]* | ????*) usage ;; esac
      threads=$2; shift 2 ;;
    --log) [ $# -ge 2 ] && [ -n "$2" ] || usage; note=$2; shift 2 ;;
    --standing)
      [ $# -ge 3 ] && [ "$2" = light ] || usage
      case $3 in on | off) standing=$3 ;; *) usage ;; esac
      shift 3 ;;
    *)
      case $1 in '' | *[!0-9]*) usage ;; esac
      [ "${#1}" -le 12 ] || usage
      # The numbers are padded to 12 digits in the records; 10# reads leading zeros as decimal.
      seqs+=("$(printf '%012d' "$((10#$1))")"); shift ;;
  esac
done
forms=0
[ ${#seqs[@]} -eq 0 ] || forms=$((forms + 1))
[ -z "$standing" ] || forms=$((forms + 1))
[ -z "$note" ] || forms=$((forms + 1))
[ "$forms" -eq 1 ] || usage
[ -z "$threads" ] || [ ${#seqs[@]} -gt 0 ] || usage
q=${SXIR_MEM_DIR:-$sxir_state/mem}/queue
mkdir -p "$q/pending" "$q/running" "$q/release" "$q/refused" "$q/standing" "$sxir_state/leader"
touch "$q/dispatcher"
log() {
  # A decision is one line, whatever the text holds.
  printf -- '- %s %s%s\n' "$(date '+%F %T')" "$1" "${why:+: $(printf '%s' "$why" | tr '\n' ' ')}" >> "$sxir_state/leader/dispatch-log.md"
}
if [ -n "$note" ]; then log "$(printf '%s' "$note" | tr '\n' ' ')"; exit 0; fi
if [ -n "$standing" ]; then
  if [ "$standing" = on ]; then : > "$q/standing/light"; else rm -f "$q/standing/light"; fi
  log "standing release of light jobs $standing"
  echo "release.sh: standing release of light jobs $standing"
  exit 0
fi
python3 -I "$(dirname "${BASH_SOURCE[0]}")/queue-status.py" --clean --mem "${SXIR_MEM_DIR:-$sxir_state/mem}" --state "$sxir_state" --ncpu 1 \
  || die "the records of the queue cannot be read (queue-status.py above)"
bad=()
for s in "${seqs[@]}"; do [ -f "$q/pending/$s" ] || bad+=("$s"); done
if [ ${#bad[@]} -gt 0 ]; then echo "release.sh: not pending: ${bad[*]}; nothing was released" >&2; exit 1; fi
if [ -n "$threads" ]; then
  for s in "${seqs[@]}"; do
    class=$(sed -n 's/^class=//p' "$q/pending/$s" 2>/dev/null || true)
    least=$(sed -n 's/^cpu_min=//p' "$q/pending/$s" 2>/dev/null || true)
    if [ "$class" = exclusive ] || [ "$class" = alone ]; then
      bad+=("$s runs alone ($class) and takes no limit of threads")
    elif ! grep -qx 'limits=1' "$q/pending/$s" 2>/dev/null; then
      bad+=("$s runs an older hack/memguard-lib.sh, which reads no limit of threads")
    elif [ "$threads" -lt "${least:-2}" ]; then
      bad+=("$s needs at least $least threads")
    fi
  done
  if [ ${#bad[@]} -gt 0 ]; then
    for b in "${bad[@]}"; do echo "release.sh: --threads $threads: $b; nothing was released" >&2; done
    exit 1
  fi
fi
for s in "${seqs[@]}"; do
  tag=$(sed -n 's/^tag=//p' "$q/pending/$s" 2>/dev/null || true)
  # The old refusal goes first, so that a refusal that is there afterwards answers this release.
  rm -f "$q/refused/$s"
  # In one step, so that the job never reads a release without its limit.
  printf '%s\n' "$threads" > "$q/release/.$s.tmp" && mv -f "$q/release/.$s.tmp" "$q/release/$s" || die "cannot write the release of $s"
  # A job that ended between the check and the release leaves no release behind.
  [ -f "$q/pending/$s" ] || [ -f "$q/running/$s" ] || { rm -f "$q/release/$s"; echo "release.sh: $s ended meanwhile" >&2; continue; }
  log "release $s ${tag:-?}${threads:+ with at most $threads threads}"
  echo "released $s ${tag:-?}${threads:+ with at most $threads threads}"
done
