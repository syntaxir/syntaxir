#!/usr/bin/env bash
# Usage: queue-watch.sh [SECONDS]
# Waits until the run queue needs a decision of the dispatcher (the queue-dispatch skill), prints what changed, one line
# each, and exits 0. It waits at most SECONDS (default 1500) and then prints "quiet". What wakes it, compared with the
# state at the end of the last watch (queue/watch):
#   new <seq> <tag>       a job became pending (one queued since the last watch ended counts, so none is missed)
#   gone <seq> <tag>      a pending job left without running (stopped by its owner)
#   started <seq> <tag>   a job was admitted
#   ended <seq> <tag>     a running job ended, and its room is free
#   refused <seq> <why>   the safety checks refused a release
#   window open|closed    the measurement window changed
#   disk short: <why>     the free disk space lets no job start (hack/memguard-lib.sh mg_res_disk), or: disk ok
# Light jobs that start and end under the standing release are not decisions: "new" and "started" leave them out while it
# is on, and "ended" counts only while another job is pending.
# While it runs it keeps the dispatcher present (queue-status.sh) and removes the records of jobs that are gone. One watch
# runs at a time: a second one exits with status 3.
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
max=${1:-1500}
case $max in '' | *[!0-9]*) die "usage: queue-watch.sh [SECONDS]" ;; esac
poll=${SXIR_WATCH_POLL:-3}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
mem=${SXIR_MEM_DIR:-$sxir_state/mem}
q=$mem/queue
SXIR_MEM_DIR=$mem
mkdir -p "$q/pending" "$q/running" "$q/release" "$q/refused" "$q/standing"
exec 9>> "$q/.watch.lock"
perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 9) or exit 2; flock($f, LOCK_EX | LOCK_NB) or exit 3' || {
  rc=$?
  [ "$rc" != 3 ] || { echo "queue-watch.sh: another watch runs; one dispatcher serves the queue" >&2; exit 3; }
  die "cannot take $q/.watch.lock"
}
now=$(mktemp "${TMPDIR:-/tmp}/queue-watch.XXXXXX")
trap 'rm -f "$now"' EXIT
trap 'exit 143' TERM INT HUP
# snapshot prints the state as lines "<kind> <seq> <class> <tag or refusal>". A record that goes away while it is read is
# left out; it shows as gone or ended in the next one.
snapshot() {
  local d f
  for d in pending running; do
    for f in "$q/$d"/[0-9]*; do
      [ -f "$f" ] || continue
      awk -F= -v K="$d" -v S="${f##*/}" '$1 == "tag" { t = $2 } $1 == "class" { c = $2 } $1 == "pid" { p = $2 }
        END { if (c != "") print K, S, c, (t == "testslot" ? t "." p : t) }' "$f" 2>/dev/null || true
    done
  done
  for f in "$q/refused"/[0-9]*; do
    [ -f "$f" ] || continue
    # The time is part of the state: a second refusal for the same reason answers a second release.
    sed -n "s/^\([0-9]* .*\)/refused ${f##*/} - \1/p" "$f" 2>/dev/null || true
  done
  if [ -f "$q/standing/light" ]; then echo "standing - - on"; fi
  if sxir_window_live; then echo "window - - open"; else echo "window - - closed"; fi
  # The amounts change all the time: the state is only whether the disk is short.
  if mg_res_disk; then echo "disk - - short"; else echo "disk - - ok"; fi
}
changes() {
  awk -v why="${mg_res_why:-}" '
    { k = $1; s = $2; c = $3; t = $0; sub(/^[^ ]* [^ ]* [^ ]* /, "", t) }
    # By its name and not by FNR == NR, which takes the second file for the first when the first is empty.
    FILENAME == ARGV[1] { old[k, s] = t; if (k == "pending" || k == "running") { oc[s] = c; ot[s] = t; ok[s] = k } next }
    { new[k, s] = t; if (k == "pending" || k == "running") nc[s] = c; order[++n] = k SUBSEP s; if (k == "standing") st = 1; if (k == "pending") waiting = 1 }
    END {
      for (i = 1; i <= n; i++) {
        split(order[i], a, SUBSEP); k = a[1]; s = a[2]; t = new[k, s]
        lightly = st && nc[s] == "light"
        if (k == "pending" && !((k, s) in old) && !lightly) print "new", s, t
        if (k == "running" && !((k, s) in old) && !lightly) print "started", s, t
        # A light job under the standing release is refused again at every poll: that asks for no decision.
        if (k == "refused" && old[k, s] != t && !lightly) { sub(/^[0-9]* /, "", t); print "refused", s, t }
        if (k == "window" && (k, s) in old && old[k, s] != t) print "window", t
        if (k == "disk" && ((k, s) in old ? old[k, s] : "ok") != t) print "disk", (t == "ok" ? t : "short: " why)
      }
      for (s in ok) {
        if ((("pending", s) in new) || (("running", s) in new)) continue
        if (ok[s] == "running") { if (waiting) print "ended", s, ot[s] }
        else if (!(st && oc[s] == "light")) print "gone", s, ot[s]
      }
    }' "$1" "$2"
}
[ -f "$q/watch" ] || : > "$q/watch"
end=$((SECONDS + max))
clean=0
while :; do
  touch "$q/dispatcher"
  if [ "$SECONDS" -ge "$clean" ]; then
    python3 -I "$here/queue-status.py" --clean --mem "$mem" --state "$sxir_state" --ncpu 1 || die "the records of the queue cannot be read"
    clean=$((SECONDS + 30))
  fi
  snapshot > "$now"
  out=$(changes "$q/watch" "$now")
  if [ -n "$out" ] || [ "$SECONDS" -ge "$end" ]; then
    cp "$now" "$q/.watch.tmp" && mv -f "$q/.watch.tmp" "$q/watch"
    printf '%s\n' "${out:-quiet}"
    exit 0
  fi
  sleep "$poll"
done
