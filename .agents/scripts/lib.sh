#!/usr/bin/env bash
# Shared by the scripts in this directory; source it, do not run it.
#
# SXIR_AGENT_STATE is the per-machine coordination directory: one absolute path that every lane on
# the machine exports. It has no default: a default lets a lane that has not exported it run its
# gates through a second, private queue beside the shared one, and a warning would go unseen, as
# run-gate.sh sends the queue's output to the gate log. So a script that uses the state
# stops when the variable is unset or relative. A script that does not use it sets sxir_no_state=1
# before sourcing this file. Layout:
#   landing-train.md   the live queue of candidates
#   wt/<name>/         worktrees
#   pushed/<lane>      the branches a lane pushed (push-branch.sh), read by land-cleanup.sh
#   archive/branches-<date>/ bundles of branches that were not integrated; landing-cleanup-pending.md lists them
#   runs/ slots/ (with queue/ and .seq) testslot-stalls.log benchlock/ benchlock.lock benchlock.seq benchlock-stalls.log   run queue (written by the scripts only)
#   window window.log window-expired/   the measurement window (benchwindow.sh): while it is open, the
#                      test slots and the shared jobs wait, so that a timed run has the machine alone
#   power/<tag>.<pid>.log benchlock-power.log   the power readings of the running exclusive jobs and the
#                      refusals and invalid runs of the power guard (benchlock.sh)
#   gates/<tag>.log    gate logs

die() { echo "${0##*/}: $*" >&2; exit 1; }

# -h or --help as the first argument prints the script's header, its usage, and exits.
case ${1:-} in
  -h | --help) sed -n '2,/^set /p' "$0" | sed '$d' | grep -v '^# shellcheck' | sed 's/^# \{0,1\}//'; exit 0 ;;
esac

sxir_state=${SXIR_AGENT_STATE:-}
if [ -z "${sxir_no_state:-}" ]; then
  [ -n "$sxir_state" ] || die "SXIR_AGENT_STATE is not set: export the machine's one state directory, the same for every lane (for example \${XDG_STATE_HOME:-\$HOME/.local/state}/sxir-team)"
  case $sxir_state in /*) ;; *) die "SXIR_AGENT_STATE must be an absolute path, not $sxir_state" ;; esac
fi

# sxir_repo_root prints the top level of the checkout that holds this script's directory, resolved when the
# script started: the shared copy of the scripts is a symbolic link that is switched to a new version while
# jobs of the old one wait or run (machine-load.md), and a job keeps the version it started with.
sxir_root_at_start=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)
sxir_repo_root() { printf '%s\n' "$sxir_root_at_start"; }

# Node.js for the TypeScript tests: the nodenv shims go first on PATH when the directory exists. A shell that
# the tools start (a subagent's, an editor's) does not always load the user's profile, and then node is not
# found. Every queue script sources this file, so every job it starts gets the shims.
if [ -d "$HOME/.nodenv/shims" ]; then
  case ":$PATH:" in *":$HOME/.nodenv/shims:"*) ;; *) PATH="$HOME/.nodenv/shims:$PATH"; export PATH ;; esac
fi

# sxir_test_needs_node WORDS...: a go test command (its words, as testslot.sh gets them) runs tests that need node
# (sxir_need_node). Decided from the packages it names, resolved with go list (-tags of the run included): node is
# needed when a named package is in the site module (its tests run node, and it cannot import tooltest), or when its
# test files import internal/testing/tooltest (the package that runs node or tsc for a test), or when a package its
# test files import has tooltest among its own imports (a test-support package, such as codegentest, that runs node
# for the tests that call it). A command that is not a go test, or whose packages go list cannot resolve, does not
# need it: the run then reports its own error. The package arguments are the words after "test" that name a
# package (./..., ./x, ., ..., or a path under syntaxir.dev/sxir).
sxir_test_needs_node() {
  local w i=0 n=$# found= tags= args=("$@") pkg tp imp
  local pats=() valflags=" -run -timeout -count -p -parallel -exec -coverprofile -coverpkg -cpu -shuffle -skip -bench -benchtime -fuzz -fuzztime -list "
  local tool=syntaxir.dev/sxir/internal/testing/tooltest
  while [ "$i" -lt "$n" ]; do
    w=${args[$i]}
    if [ -z "$found" ]; then
      if [ "$w" = go ] && [ "${args[$((i + 1))]:-}" = test ]; then found=1; i=$((i + 2)); continue; fi
    else
      case $w in
        -tags) tags=${args[$((i + 1))]:-}; i=$((i + 2)); continue ;;
        -tags=*) tags=${w#-tags=} ;;
        -args) break ;;
        -*) case $valflags in *" $w "*) i=$((i + 2)); continue ;; esac ;;
        ./* | . | ... | syntaxir.dev/sxir/*) pats+=("$w") ;;
      esac
    fi
    i=$((i + 1))
  done
  [ -n "$found" ] || return 1
  [ "${#pats[@]}" -gt 0 ] || pats=(.)
  local gl=(go list)
  [ -z "$tags" ] || gl+=(-tags "$tags")
  # The named packages: their import path, and the test imports of their test files (internal and external).
  pkg=$("${gl[@]}" -f '{{.ImportPath}} {{join .TestImports " "}} {{join .XTestImports " "}}' "${pats[@]}" 2>/dev/null) || return 1
  while read -r imp tp; do
    case $imp in syntaxir.dev/sxir/site | syntaxir.dev/sxir/site/*) return 0 ;; esac
  done <<<"$pkg"
  case $pkg in *"$tool"*) return 0 ;; esac
  local direct
  direct=$(printf '%s\n' "$pkg" | tr ' ' '\n' | grep '^syntaxir\.dev/sxir/' | sort -u)
  [ -n "$direct" ] || return 1
  # shellcheck disable=SC2086
  imp=$("${gl[@]}" -f '{{.ImportPath}} {{join .Imports " "}}' $direct 2>/dev/null) || return 1
  case $imp in *"$tool"*) return 0 ;; esac
  return 1
}

# sxir_need_node: the run needs node of Node.js 22.18 or later (the TypeScript and playground tests). Fails
# before the run queues when none is on PATH, or an older one is, unless SKIP_NODE=1 skips those tests.
sxir_need_node() {
  local v
  [ "${SKIP_NODE:-}" = 1 ] && return 0
  if ! command -v node >/dev/null 2>&1; then
    die "node is not on PATH (looked in \$HOME/.nodenv/shims too): the TypeScript and playground tests need Node.js 22.18 or later. Install it (nodenv), or set SKIP_NODE=1 to skip those tests (docs/development.md)"
  fi
  v=$(node -p 'process.versions.node' 2>/dev/null) || die "node on PATH does not run: $(command -v node)"
  awk -v v="$v" 'BEGIN { split(v, a, "."); exit !(a[1] + 0 > 22 || (a[1] + 0 == 22 && a[2] + 0 >= 18)) }' \
    || die "node $v is older than Node.js 22.18, which the TypeScript and playground tests need (set SKIP_NODE=1 to skip them)"
}

# sxir_cache_trim starts cache-trim.py in the background, which keeps the Go build cache under
# SXIR_CACHE_CAP_GB (cache-trim.py -h). A queue script calls it before it queues, and goes on whatever
# becomes of it. A trim that cannot start says why on stderr; what a running one says goes to its log.
sxir_cache_trim() {
  [ "${SXIR_CACHE_CAP_GB:-}" != 0 ] || return 0
  python3 -I "$sxir_root_at_start/.agents/scripts/cache-trim.py" --state "$sxir_state" --detach \
    < /dev/null > /dev/null || true
}
# sxir_branch_ok BRANCH: the branch prefixes of AGENTS.md.
sxir_branch_ok() { case $1 in feat/* | fix/* | perf/* | docs/*) return 0 ;; *) return 1 ;; esac; }

# sxir_gate_record TIP prints the file that run-gate.sh writes after a passing gate on the commit TIP (its full name)
# and that ready.sh reads. What a gate checked is a commit, so the record is keyed by it and holds under every branch
# name; the base, the levels and the branch of the run are its content.
sxir_gate_record() { printf '%s/gates/tips/%s.ok\n' "$sxir_state" "$1"; }

# sxir_lstart PID prints the start time of the process, which tells a process from a later one
# that reuses its pid. Empty when the process is gone.
sxir_lstart() { ps -o lstart= -p "$1" 2>/dev/null | sed 's/^ *//; s/ *$//' || true; }

# sxir_cpu_count prints the number of CPUs of the machine: SXIR_CPU_COUNT when set, else the system's count. The
# value is a decimal count of at least 1 without a leading zero (hack/memguard.sh checks it the same way).
sxir_cpu_count() {
  local n=${SXIR_CPU_COUNT:-}
  if [ -z "$n" ]; then
    n=$(getconf _NPROCESSORS_ONLN 2>&1) || die "cannot read the number of CPUs: getconf _NPROCESSORS_ONLN exited $?: $n"
  fi
  case $n in '' | 0* | *[!0-9]*) die "SXIR_CPU_COUNT must be a decimal integer of at least 1, not '$n'" ;; esac
  echo "$n"
}
# sxir_cpu_slots heavy|light prints the most jobs of the class that the CPU admission of their reservations
# (hack/memguard-lib.sh mg_res_try) can ever let run at once: each is admitted with at least 2 threads, a heavy one from
# the heavy jobs' part of the CPU budget (SXIR_CPU_BUDGET, default the CPUs less 4, less SXIR_CPU_LIGHT_RESERVE, kept
# when that leaves 2), a light one from the whole budget; at least 1. The slot counts of the queues default to it, so
# that they never hold a job back that its reservation would admit: the memory and CPU reservations bound the work on
# the machine, and a fixed count of slots below them would only leave room idle. The budget is the machine's: inside a
# reserved job (SXIR_MEM_RESERVED), SXIR_CPU_BUDGET is that job's own share, so the default of the machine counts there.
sxir_cpu_slots() {
  local c t r
  c=$(sxir_cpu_count) || exit 1
  t=${SXIR_CPU_BUDGET:-$((c - 4))}
  [ -z "${SXIR_MEM_RESERVED:-}" ] || t=$((c - 4))
  case $t in '' | *[!0-9-]*) t=$((c - 4)) ;; esac
  [ "$t" -ge 1 ] || t=1
  [ "$t" -le "$c" ] || t=$c
  r=${SXIR_CPU_LIGHT_RESERVE:-2}
  case $r in '' | *[!0-9]*) r=2 ;; esac
  [ $((t - r)) -ge 2 ] || r=0
  [ "$1" = light ] || t=$((t - r))
  t=$((t / 2)); [ "$t" -ge 1 ] || t=1
  echo "$t"
}

# sxir_shared_slots prints K, the number of benchlock.sh holders of the shared class that may run at
# once: BENCHLOCK_SHARED when set, else the most heavy jobs that the CPU admission allows (sxir_cpu_slots), so that the
# reservations alone decide how many run.
sxir_shared_slots() {
  local k=${BENCHLOCK_SHARED:-}
  [ -n "$k" ] || k=$(sxir_cpu_slots heavy) || exit 1
  case $k in '' | *[!0-9]* | 0) die "BENCHLOCK_SHARED must be a positive integer, not '$k'" ;; esac
  echo "$k"
}

# sxir_bench_live PID TAG: PID still runs benchlock.sh (of any version) with TAG. PIDs are reused, so
# a live PID alone does not make a holder or a waiter live.
sxir_bench_live() { ps -o command= -p "$1" 2>/dev/null | grep -qF "benchlock.sh $2 "; }

# sxir_bench_ps PID... reads the commands of the processes, and of this shell, with one ps, for a caller that judges
# many records (mg_ps in hack/memguard-lib.sh says why): sxir_bench_cmd[pid], empty for a process that is gone, and
# sxir_bench_ok, empty when ps failed. sxir_bench_seen PID TAG is then sxir_bench_live for one of those pids; after a
# failed ps it takes a pid that exists for the wrapper, so that nobody's record is dropped.
sxir_bench_cmd=()
sxir_bench_ok=
sxir_bench_ps() {
  local p cmd list=$$
  sxir_bench_cmd=() sxir_bench_ok=
  for p in "$@"; do
    case $p in '' | 0* | *[!0-9]*) continue ;; esac
    ! kill -0 "$p" 2>/dev/null || list=$list,$p
  done
  while read -r p cmd; do
    case $p in '' | *[!0-9]*) continue ;; esac
    sxir_bench_cmd[p]=$cmd
  done <<< "$(ps -ww -o pid= -o command= -p "$list" 2>/dev/null || true)"
  [ -z "${sxir_bench_cmd[$$]:-}" ] || sxir_bench_ok=1
}
sxir_bench_seen() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -n "$sxir_bench_ok" ] || return 0
  case "${sxir_bench_cmd[$1]:-} " in *"benchlock.sh $2 "*) return 0 ;; esac
  return 1
}

# sxir_run_read RECORD reads the fields of a benchlock.sh record runs/<tag>.<pid> into run_st (state), run_t (start),
# run_s (seq, 12 digits) and run_c (class), without a process. They are read before its cmd=, which may hold any text.
# seq is the wrapper pid for records written before seq existed, and class is exclusive for records written before
# classes existed. It returns 1, the fields empty, when the record is gone.
sxir_run_read() {
  local line= w words=()
  run_st='' run_t='' run_s='' run_c=''
  { IFS= read -r line < "$1"; } 2>/dev/null || [ -n "$line" ] || return 1
  run_s=${1##*.} run_c=exclusive
  read -ra words <<< "${line%% cmd=*}"
  for w in ${words[@]+"${words[@]}"}; do
    case $w in
      state=*) run_st=${w#*=} ;;
      start=*) run_t=${w#*=} ;;
      seq=?*) run_s=${w#*=} ;;
      class=*) run_c=${w#*=} ;;
    esac
  done
  case $run_s in '' | *[!0-9]*) run_s=0 ;; esac
  printf -v run_s '%012d' "$((10#$run_s))"
}

# sxir_run_fields RECORD prints "state start seq class" of the record (sxir_run_read), or nothing when it is gone.
sxir_run_fields() {
  local run_st run_t run_s run_c
  ! sxir_run_read "$1" || printf '%s %s %s %s\n' "$run_st" "$run_t" "$run_s" "$run_c"
}

# sxir_holder_alive PID START: PID runs and started at START (ps lstart). START is empty for a holder
# recorded by its pid alone, which is then judged by the pid.
sxir_holder_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ "$(sxir_lstart "$1")" = "$2" ]
}

# sxir_slot_dead DIR: the holder of the test slot DIR (slots/<i>, with slots/<i>.start) is gone. A
# claimer writes its pid right after it makes the slot, inside the claim, so a slot without a pid
# that is older than a minute was left by a claimer that was killed between the two.
sxir_slot_dead() {
  local p st rec
  p=$(cat "$1/pid" 2>/dev/null || true)
  if [ -z "$p" ]; then
    [ -n "$(find "$1" -maxdepth 0 -mmin +1 2>/dev/null)" ]
    return
  fi
  st=
  rec=$(cat "$1.start" 2>/dev/null || true)
  # The start file counts only when it was written by that pid.
  if [ "${rec%% *}" = "$p" ] && [ "$rec" != "$p" ]; then st=${rec#* }; fi
  ! sxir_holder_alive "$p" "$st"
}

# The test slots are slots/<i>: the heavy lane's are numbered from 1, the light lane's from sxir_light_slot_base + 1
# (slots/1001 on). The light slots are numbered too, so that a copy of these scripts from before the light lanes,
# which counts every numbered slot as held, sees a light holder: its exclusive job does not start beside one, and
# its test claims wait for it as for a heavy holder.
sxir_light_slot_base=1000

# sxir_slots_held [LANE] prints the number of test slots (testslot.sh) whose holder is alive: of LANE heavy
# (slots/1 to slots/1000), light (slots/1001 on) or all (the default, what an exclusive job waits for).
sxir_slots_held() {
  local s n=0 i p rp st k lane=${1:-all} pids=() starts=()
  case $lane in heavy | light | all) ;; *) die "internal: sxir_slots_held of the lane '$lane'" ;; esac
  for s in "$sxir_state"/slots/*; do
    [ -d "$s" ] || continue
    i=${s##*/}
    case $i in '' | *[!0-9]*) continue ;; esac
    case $lane in
      heavy) [ "$((10#$i))" -le "$sxir_light_slot_base" ] || continue ;;
      light) [ "$((10#$i))" -gt "$sxir_light_slot_base" ] || continue ;;
    esac
    p=
    { read -r p < "$s/pid"; } 2>/dev/null || true
    if [ -z "$p" ]; then
      sxir_slot_dead "$s" || n=$((n + 1))
      continue
    fi
    # As sxir_slot_dead: the start file counts only when it was written by that pid.
    rp='' st=''
    { read -r rp st < "$s.start"; } 2>/dev/null || true
    [ "$rp" = "$p" ] || st=
    pids+=("$p") starts+=("$st")
  done
  # The holders are judged with one ps (mg_ps).
  if [ "${#pids[@]}" -gt 0 ]; then
    mg_ps "${pids[@]}"
    for k in "${!pids[@]}"; do
      ! mg_ps_alive "${pids[$k]}" "${starts[$k]}" || n=$((n + 1))
    done
  fi
  echo "$n"
}

# sxir_light_slots prints the slots of each light lane, SXIR_LIGHT_SLOTS when it is set, else the most light jobs that
# the CPU admission allows (sxir_cpu_slots): the light jobs of
# testslot.sh (slots/1001 on, their records in slots/light/queue) and the shared light jobs of benchlock.sh
# (benchlock/shared/light.<tag>.<pid>) each run in that many slots of their own, beside the heavy ones, ranked
# only among themselves.
# sxir_light_lane: light jobs take their light lane; SXIR_LIGHT_LANE=0 turns the lanes off, so that light
# jobs wait in the slots and the queue of the heavy ones (the script tests of the slots use it).
sxir_light_lane() {
  case ${SXIR_LIGHT_LANE:-1} in
    1) return 0 ;;
    0) return 1 ;;
    *) die "SXIR_LIGHT_LANE must be 0 or 1, not '$SXIR_LIGHT_LANE'" ;;
  esac
}

sxir_light_slots() {
  local k=${SXIR_LIGHT_SLOTS:-}
  [ -n "$k" ] || k=$(sxir_cpu_slots light) || exit 1
  case $k in '' | *[!0-9]* | 0) die "SXIR_LIGHT_SLOTS must be a positive integer, not '$k'" ;; esac
  echo "$k"
}

# sxir_light_bench_held prints the number of live holders of benchlock.sh's light lane
# (benchlock/shared/light.<tag>.<pid>, "<tag> <pid> <start>").
sxir_light_bench_held() {
  local e t p n=0
  for e in "$sxir_state"/benchlock/shared/light.*; do
    [ -f "$e" ] || continue
    read -r t p _ < "$e" || true
    [ -n "${p:-}" ] && sxir_bench_live "$p" "$t" && n=$((n + 1))
  done
  echo "$n"
}

# sxir_window_field KEY FILE prints the value of KEY in a window record: one line of key=value fields,
# reason= last, whose value is free text and is not searched.
sxir_window_field() {
  awk -v k="$1" 'NR == 1 { for (i = 1; i <= NF; i++) { if ($i ~ /^reason=/) exit; if (index($i, k "=") == 1) { print substr($i, length(k) + 2); exit } } }' "$2" 2>/dev/null || true
}

# sxir_window_live: a measurement window (benchwindow.sh) is open: the record window exists and its
# until= is in the future. A window past its until= no longer counts, so a window that its owner
# forgot to close cannot stop the queue for good: the first script that sees it moves it to
# window-expired/ and logs that to window.log.
sxir_window_live() {
  local w=$sxir_state/window lim now
  [ -f "$w" ] || return 1
  lim=$(sxir_window_field until "$w")
  now=$(date +%s)
  if [ -n "$lim" ] && [ "$now" -lt "$lim" ]; then return 0; fi
  mkdir -p "$sxir_state/window-expired"
  if mv "$w" "$sxir_state/window-expired/window.$now.$$" 2>/dev/null; then
    printf '%s expired (until=%s), ignored by %s: %s\n' "$(date +%FT%T)" "${lim:-none}" "${0##*/}" \
      "$(cat "$sxir_state/window-expired/window.$now.$$")" >> "$sxir_state/window.log"
  fi
  return 1
}

# sxir_exclusive_first: an exclusive benchlock.sh job holds the lock, or is the first live job of the
# queue by its rank (start, seq) and waits only for the machine to drain. A new test slot is not
# claimed then, so that the timed job is not starved by a stream of test runs.
sxir_exclusive_first() {
  local o otag='' opid='' f ft best='' bestc='' pids=() recs=() run_st run_t run_s run_c
  o=$sxir_state/benchlock/owner
  { read -r otag opid _ < "$o"; } 2>/dev/null || true
  for f in "$sxir_state"/runs/*; do
    [ -f "$f" ] || continue
    pids+=("${f##*.}") recs+=("$f")
  done
  [ -n "$opid" ] || [ "${#recs[@]}" -gt 0 ] || return 1
  sxir_bench_ps "$opid" ${pids[@]+"${pids[@]}"}
  if [ -n "$opid" ] && sxir_bench_seen "$opid" "$otag"; then return 0; fi
  for f in ${recs[@]+"${recs[@]}"}; do
    ft=${f##*/}
    sxir_bench_seen "${ft##*.}" "${ft%.*}" || continue
    sxir_run_read "$f" || continue
    [ "$run_st" = queued ] || continue
    if [ -z "$best" ] || [[ "$run_t $run_s" < "$best" ]]; then best="$run_t $run_s"; bestc=$run_c; fi
  done
  [ "$bestc" = exclusive ]
}

# sxir_exclusive_running: an exclusive benchlock.sh job holds the lock (benchlock/owner names a live job).
sxir_exclusive_running() {
  local otag='' opid=''
  { read -r otag opid _ < "$sxir_state/benchlock/owner"; } 2>/dev/null || true
  [ -n "$opid" ] || return 1
  sxir_bench_ps "$opid"
  sxir_bench_seen "$opid" "$otag"
}

# sxir_queued_exclusives prints the names (tag.pid, the runs/ record) of the live queued exclusive jobs of
# benchlock.sh that a test slot claim passes, in rank order (start, seq): those ranked ahead of every queued shared
# job that ranks, as benchlock.sh scan ranks them (not a memory waiter, nor a record of the light lane). Only they wait
# for the claims to drain; one behind a queued shared job waits for that job first, so a claim does not hold it back
# and takes no pass of it.
sxir_queued_exclusives() {
  local f ft w pids=() recs=() run_st run_t run_s run_c
  for f in "$sxir_state"/runs/*; do
    [ -f "$f" ] || continue
    pids+=("${f##*.}") recs+=("$f")
  done
  [ "${#recs[@]}" -gt 0 ] || return 0
  sxir_bench_ps "${pids[@]}"
  for f in "${recs[@]}"; do
    ft=${f##*/} w=${f##*.}
    sxir_bench_seen "${ft##*.}" "${ft%.*}" || continue
    sxir_run_read "$f" || continue
    [ "$run_st" = queued ] || continue
    if [ "$run_c" = shared ]; then
      [ ! -f "${SXIR_MEM_DIR:-$sxir_state/mem}/reserve/waiters/$w" ] || continue
      [ ! -f "$sxir_state/benchlock-light/queue/$ft" ] || continue
    fi
    printf '%s %s %s %s\n' "$run_t" "$run_s" "$run_c" "$ft"
  done | sort -k1,1 -k2,2n | awk '$3 != "exclusive" { exit } { print $4 }'
}

# The pass budget of the queued exclusive jobs (benchlock.sh and testslot.sh). A queued exclusive job waits for
# the machine to drain, and a shared job queued behind it waits for it, which holds the shared jobs back for the
# whole exclusive run. A shared job may instead run before the queued exclusive jobs ahead of it, while they wait:
# at most SXIR_BENCHLOCK_PASSES times per exclusive job (default 2), so that the exclusive job still starts after
# a bounded number of jobs. Every job passes on its own count: a gate's steps are separate jobs and each one takes a
# pass, so a long gate cannot hold a queued exclusive job back beyond the budget. The state is $sxir_state/passes,
# one line each: "count <record> <passes>", where record is the name of an exclusive job's runs/ record. Every change is made under
# the flock on passes.lock (fd 7), which is taken last: nothing is waited for while it is held. A record without a
# runs/ file (its job ended) is dropped.
# sxir_pass_take RECORD...: takes a pass before each RECORD that the caller's job is behind (its queued
# exclusive jobs, in rank order). It takes nothing and returns 1 when a RECORD has no pass
# left. It sets sxir_pass_log to the changes, which sxir_pass_undo gives back when the caller does not admit the job.
sxir_pass_log=
sxir_pass_take() { sxir_pass_edit take "$@"; }
sxir_pass_undo() { sxir_pass_edit undo; }
sxir_pass_edit() {
  local mode=$1 e lim=${SXIR_BENCHLOCK_PASSES:-2} f=$sxir_state/passes l k1 k2 k3 n j1 j2 j3 c found who
  local -a lines=() out=() logs=() pass=() recs=()
  case $lim in '' | *[!0-9]*) die "SXIR_BENCHLOCK_PASSES must be a nonnegative integer, not '$lim'" ;; esac
  if [ "$mode" = take ]; then
    shift
    recs=("$@")
  fi
  exec 7>> "$sxir_state/passes.lock" || return 1
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 7) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 7>&-; return 1; }
  if [ -f "$f" ]; then while IFS= read -r l; do lines+=("$l"); done < "$f"; fi
  if [ "$mode" = undo ]; then
    # Each logged change is reverted: a "count" gives its pass back, a "bind" is removed.
    while IFS= read -r l; do
      [ -n "$l" ] || continue
      read -r k1 k2 k3 <<< "$l"
      for ((n = 0; n < ${#lines[@]}; n++)); do
        read -r j1 j2 j3 <<< "${lines[$n]}"
        if [ "$k1" = count ] && [ "$j1 $j2" = "count $k2" ]; then
          c=$((j3 - 1)); if [ "$c" -gt 0 ]; then lines[$n]="count $k2 $c"; else lines[$n]=; fi
        elif [ "$k1" = bind ] && [ "$j1 $j2 $j3" = "bind $k2 $k3" ]; then lines[$n]=; fi
      done
    done <<< "$sxir_pass_log"
    sxir_pass_log=
  else
    # Every record is checked before any pass is taken: nothing changes when one of them has none left.
    for e in ${recs[@]+"${recs[@]}"}; do
      c=0
      for l in ${lines[@]+"${lines[@]}"}; do read -r k1 k2 k3 <<< "$l"; [ "$k1 $k2" = "count $e" ] && c=$k3; done
      if [ "$c" -ge "$lim" ]; then exec 7>&-; return 1; fi
      case " ${pass[*]-} " in *" $e "*) ;; *) pass+=("$e") ;; esac
    done
    for e in ${pass[@]+"${pass[@]}"}; do
      found=0
      for ((n = 0; n < ${#lines[@]}; n++)); do
        read -r k1 k2 k3 <<< "${lines[$n]}"
        if [ "$k1 $k2" = "count $e" ]; then lines[$n]="count $e $((k3 + 1))"; found=1; break; fi
      done
      [ "$found" = 1 ] || lines+=("count $e 1")
      logs+=("count $e")
    done
    sxir_pass_log=$(printf '%s\n' ${logs[@]+"${logs[@]}"})
  fi
  # A record of an exclusive job that has ended is dropped, and the file is written.
  for l in ${lines[@]+"${lines[@]}"}; do
    [ -n "$l" ] || continue
    read -r k1 k2 k3 <<< "$l"
    case $k1 in count) who=$k2 ;; *) continue ;; esac
    [ -f "$sxir_state/runs/$who" ] && out+=("$l")
  done
  if [ "${#out[@]}" -gt 0 ]; then
    printf '%s\n' "${out[@]}" > "$f.$$" && mv -f "$f.$$" "$f"
  else
    rm -f "$f"
  fi
  exec 7>&-
}

# sxir_power prints the power state of the machine as one line "source=ac|battery|unknown charge=N|-
# probe=P". On macOS (the timing host) it reads pmset -g batt (probe=pmset): a machine without a battery
# reports charge=-, and an output that names neither AC nor battery is source=unknown; when pmset fails
# the probe is probe=failed. On any other system there is no probe: source=unknown probe=none.
# The tests replace the probe: SXIR_POWER_CMD is a command whose output is read as that of pmset
# (probe=test), or "none" for a system without a probe; it counts only with SXIR_POWER_TEST=1 beside
# it, so that a stray SXIR_POWER_CMD in an environment cannot replace the real probe.
sxir_power() {
  local out src=unknown charge probe
  if [ -n "${SXIR_POWER_CMD:-}" ] && [ "${SXIR_POWER_TEST:-}" = 1 ]; then
    if [ "$SXIR_POWER_CMD" = none ]; then echo "source=unknown charge=- probe=none"; return 0; fi
    probe='test'
    out=$(bash -c "$SXIR_POWER_CMD" 2>/dev/null) || probe=failed
  elif [ "$(uname -s)" = Darwin ]; then
    probe=pmset
    out=$(pmset -g batt 2>/dev/null) || probe=failed
  else
    echo "source=unknown charge=- probe=none"
    return 0
  fi
  if [ "$probe" = failed ]; then echo "source=unknown charge=- probe=failed"; return 0; fi
  case $out in
    *"drawing from 'AC Power'"*) src=ac ;;
    *"drawing from 'Battery Power'"*) src=battery ;;
  esac
  charge=$(printf '%s\n' "$out" | sed -n 's/.*[[:space:]]\([0-9][0-9]*\)%;.*/\1/p' | head -n 1)
  echo "source=$src charge=${charge:--} probe=$probe"
}

# sxir_power_floor prints the least charge in percent at which a timed job runs: BENCHLOCK_MIN_CHARGE,
# default 50. It applies on AC power too: a machine that charges a low battery under load runs hot.
sxir_power_floor() {
  local f=${BENCHLOCK_MIN_CHARGE:-50}
  case $f in '' | *[!0-9]*) die "BENCHLOCK_MIN_CHARGE must be a percentage from 0 to 100, not '$f'" ;; esac
  [ "$f" -le 100 ] || die "BENCHLOCK_MIN_CHARGE must be a percentage from 0 to 100, not '$f'"
  echo "$f"
}

# sxir_power_refusal READING FLOOR prints why a reading of sxir_power does not allow a timed run (on
# battery, a charge under FLOOR, or a power that a probe could not tell), or nothing when it does. Only a
# system without a probe (probe=none, not a Mac) runs with an unknown source.
sxir_power_refusal() {
  local src charge probe
  src=$(printf '%s\n' "$1" | sed -n 's/.*source=\([a-z]*\).*/\1/p')
  charge=$(printf '%s\n' "$1" | sed -n 's/.*charge=\([0-9-]*\).*/\1/p')
  probe=$(printf '%s\n' "$1" | sed -n 's/.*probe=\([a-z]*\).*/\1/p')
  if [ "$src" != ac ] && [ "$src" != battery ] && [ "$probe" != none ]; then
    if [ "$probe" = failed ]; then echo "on unknown power: the power probe failed"; else echo "on unknown power: the probe named neither AC nor battery"; fi
    return 0
  fi
  if [ "$src" = battery ]; then
    if [ -n "$charge" ] && [ "$charge" != - ]; then echo "on battery ($charge%)"; else echo "on battery"; fi
    return 0
  fi
  case $charge in '' | - | *[!0-9]*) return 0 ;; esac
  if [ "$charge" -lt "$2" ]; then echo "at $charge% charge, under the floor of $2%"; fi
}

# The memory budget (see machine-load.md): the mg_* functions of hack/memguard-lib.sh.
# shellcheck source=../../hack/memguard-lib.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")/../../hack" && pwd -P)/memguard-lib.sh" || die "cannot load hack/memguard-lib.sh"
