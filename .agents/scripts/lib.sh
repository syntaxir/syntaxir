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
#   mem/               the memory and CPU reservations, the history and the queue of the dispatcher: queue/pending,
#                      queue/running, queue/release, queue/refused (hack/memguard-lib.sh describes both)
#   runs/ benchlock/ benchlock.lock   the records of the benchlock.sh jobs, and the lock of a timed run
#   leader/dispatch-log.md   the decisions of the dispatcher (release.sh writes them)
#   window window.log window-expired/   the measurement window (benchwindow.sh): while it is open no job but a
#                      timed one starts, so that a timed run has the machine alone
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

# sxir_cache_trim starts cache-trim.py in the background, which keeps the Go build cache under SXIR_CACHE_CAP_GB and
# makes room on a short disk (cache-trim.py -h). A queue script calls it before it queues, and the wait of a job when
# the free disk space refuses it (hack/memguard-lib.sh mg_q_wait); both go on whatever becomes of it. A trim that
# cannot start says why on stderr; what a running one says goes to its log.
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
# that reuses its pid. Empty when the process is gone. The locale and the time zone are those of mg_lstart
# (hack/memguard-lib.sh), whose times it is compared with.
sxir_lstart() { LC_ALL=C env -u TZ ps -o lstart= -p "$1" 2>/dev/null | sed 's/^ *//; s/ *$//' || true; }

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
# sxir_bench_live PID TAG: PID still runs benchlock.sh (of any version) with TAG. PIDs are reused, so
# a live PID alone does not make a holder or a waiter live.
sxir_bench_live() { ps -o command= -p "$1" 2>/dev/null | grep -qF "benchlock.sh $2 "; }

# sxir_holder_alive PID START: PID runs and started at START (ps lstart). START is empty for a holder
# recorded by its pid alone, which is then judged by the pid.
sxir_holder_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ "$(sxir_lstart "$1")" = "$2" ]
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
