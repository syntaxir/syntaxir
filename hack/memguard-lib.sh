# The memory budget of a job (see machine-load.md); source it, do not run it. testslot.sh and benchlock.sh
# (through .agents/scripts/lib.sh) and hack/gate.sh use it, so that every queued job and every gate run is
# guarded the same way.
#
# A job runs with hack/memguard.sh's environment: its test binaries start through memguard (go test -exec),
# and a watch (memguard watch) guards its process group. Guards and watches write what they measure to one
# ledger, SXIR_MEM_DIR/bins, so the machine's guarded work stays within SXIR_MEM_BUDGET_GB.
#
# Reservations (mg_plan, mg_res_admit): before it runs, a job reserves memory and CPU threads. The memory
# reservation is the peak that the job's command reached before (the history of its command, keyed by
# mg_key), with a margin; a command without history reserves the largest peak of the commands of its class that differ
# only in the commits they name, when there are at least 3, else the typical peak of its kind and class of command,
# the latter at least SXIR_MEM_DEFAULT_FLOOR_GB (heavy) or SXIR_MEM_LIGHT_GB (light) (memguard.sh plan). The CPU share
# is planned from the threads that the command's last runs kept busy (the history's cpu line, memguard.sh
# plan), at most the class maximum (heavy and gate 12 threads, light 4, alone the whole CPU budget), which a
# command without such runs takes; at admission it is the threads free when fewer are free, and at least 2 (1
# when the CPU budget is 1); a job planned with SXIR_CPU_AT_PLAN=1 (each step of a gate under a step wrapper) is
# admitted only with every thread of its plan, since it keeps its share for its whole run. The threads it gets are
# recorded with it, and its -p and GOMAXPROCS are set within them (memguard.sh env). The reservation is the job's
# cap (SXIR_MEM_CAP_GB): a job that passes it is stopped and reruns (mg_rerun_how): shared, reserving the
# reservation it passed with the margin of a known command, or alone with the whole budget when that reservation
# would reach the most its class may reserve shared. When a job starts, and in what order, is not decided here: a
# job waits for its release by the dispatcher (mg_q_wait), and its admission then applies only the safety rules
# (mg_res_admit, below). A job inside a reserved job (SXIR_MEM_RESERVED) keeps the outer reservation and does not
# queue.
#
# Time limits (mg_deadline_begin): every job has a limit on the time it runs, the time limit of its plan
# (memguard.sh plan tlim: SXIR_TIME_LIMIT, or twice the longest of its command's recent runs, within the floor and
# the ceiling of its kind). The limit counts the time
# the job runs, not the time it waits in the queue: each admission sets the job's deadline to the time left of
# the limit, and a rerun carries the time left (SXIR_TIME_RERUN, set by the wrapper for the rerun alone). The
# watch stops a job at its deadline: it exits 77 and is never rerun, with the last line "FAILED: time limit
# <limit> exceeded after <run time> of running (<attempts> attempts); <job>", which events.log gets too. A rerun
# with no time left exits 77 the same way without running. A job inside a reserved job has a limit of its own.
# With SXIR_TIME_REPORT set, each run of the job adds its run time in whole seconds as a line to that file
# (hack/gate.sh reports a step's run time net of its queue waits with it).
#
# State, under SXIR_MEM_DIR (hack/memguard.sh: $SXIR_AGENT_STATE/mem by default): reserve/holders/<pid>, one
# line per reserved job; queue/, the records of the dispatcher (mg_q_register); reserve/history/<sha1 of the
# command key>, "<peak bytes> <key>", "class <class>", "cpu <runs>" and "wall <seconds> ..." (mg_history_note,
# mg_history_cpu, mg_history_wall;
# hack/memguard.sh reset-history forgets it); reserve/.lock (flock,
# fd 8); reports/<job> (the watch's reason and peak); events.log (one line per stop); bin/ (memguard builds);
# bins/ (the ledger).

mg_die() { echo "${0##*/}: $*" >&2; exit 1; }

# mg_lstart PID prints the start time of the process; empty when it is gone. ps prints it in the locale and the time
# zone of its caller, so both are fixed, the zone to the machine's own: the jobs of every shell on the machine compare
# these times.
mg_lstart() { LC_ALL=C env -u TZ ps -o lstart= -p "$1" 2>/dev/null | sed 's/^ *//; s/ *$//' || true; }

# mg_alive PID [LSTART]: the process runs and, with LSTART, is the one that started then.
mg_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ "$(mg_lstart "$1")" = "$2" ]
}

# mg_ps PID... reads the start time of the processes, and of this shell, with one ps: mg_ps_start[pid],
# empty for a process that is gone. A caller that judges many records reads them all at once,
# since a ps for each would hold its lock for seconds when a hundred jobs wait. It collects the pids from the records
# first: the process of a record is older than the record, so one that ps does not show is gone. mg_ps_ok is empty when
# ps failed (it does not show this shell); the functions below then take a pid that exists for the recorded process, so
# that a failed ps drops nobody's record.
mg_ps() {
  local p ls list=$$
  mg_ps_start=() mg_ps_ok=
  for p in "$@"; do
    case $p in '' | 0* | *[!0-9]*) continue ;; esac
    ! kill -0 "$p" 2>/dev/null || list=$list,$p
  done
  while read -r p ls; do
    [ -n "$p" ] || continue
    mg_ps_start[p]=$ls
  done <<< "$(LC_ALL=C env -u TZ ps -o pid= -o lstart= -p "$list" 2>/dev/null || true)"
  [ -z "${mg_ps_start[$$]:-}" ] || mg_ps_ok=1
}

# mg_ps_alive PID [LSTART]: as mg_alive, from the last mg_ps, which was given PID.
mg_ps_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ -z "$mg_ps_ok" ] || [ "${mg_ps_start[$1]:-}" = "$2" ]
}

# mg_env_names are the variables that the wiring of a job (mg_plan, mg_setup: hack/memguard.sh env) sets in
# this shell's environment, and mg_env0 their values in the caller's environment (NAME=value, for each that
# was set) when this file was sourced. A job that reruns by exec'ing its script again restores them
# first (mg_env_restore): the rerun plans with the machine's CPU budget and wires its guard anew, instead of
# inheriting the stopped run's share, -p, GOMAXPROCS and guard as a nested job would. The snapshot is taken
# once per shell: sourcing this file again, after a job was wired, keeps the caller's values.
mg_env_names="GOFLAGS GOMAXPROCS SXIR_CPU_BUDGET SXIR_CPU_AT_PLAN SXIR_MEM_KEY SXIR_MEM_DIR SXIR_MEM_BUDGET_GB SXIR_MEM_CAP_GB SXIR_MEM_PROCS SXIR_MEM_SOFT SXIR_MEM_BIN SXIR_MEM_POLL_MS SXIR_MEM_WATCH_MS SXIR_MEM_JOB"
if [ -z "${mg_env_taken:-}" ]; then
  mg_env_taken=1 mg_env0=()
  for mg_v in $mg_env_names; do
    [ -z "${!mg_v+x}" ] || mg_env0+=("$mg_v=${!mg_v}")
  done
  unset mg_v
fi

# mg_env_restore sets the variables of mg_env_names back to the caller's environment (mg_env0).
mg_env_restore() {
  local v kv
  for v in $mg_env_names; do unset "$v"; done
  for kv in ${mg_env0[@]+"${mg_env0[@]}"}; do export "${kv?}"; done
}

mg_job=
mg_nice=
mg_watch=
mg_report=
mg_rc=
mg_key=
mg_plan_class=
mg_res_bytes=
mg_res_budget=
mg_res_why=
mg_ps_ok=
mg_ps_start=()
# The clock of the admission, in Unix seconds: one date at its first use and bash's SECONDS after (mg_clock).
mg_epoch0=
mg_sec0=
mg_clock() {
  [ -n "$mg_epoch0" ] || { mg_epoch0=$(date +%s) && mg_sec0=$SECONDS; } || mg_die "cannot read the clock"
  mg_clock=$((mg_epoch0 + SECONDS - mg_sec0))
}
mg_clock=
mg_cpu=
mg_cpu_max=
mg_cpu_cap=
mg_cpu_total=
mg_dir=
mg_cap_gb=
mg_tag=
mg_reserve_stop=
mg_t0=
mg_c0=
mg_cpu_seconds=

# mg_setup TAG [timed] wires memguard and the CPU budget into the environment (hack/memguard.sh env) for the
# job TAG, with the job's reservation (mg_plan) as its SXIR_MEM_CAP_GB and its admitted share (mg_res_admit) as
# SXIR_CPU_BUDGET. It runs after the job is admitted, since the share is known then. A job inside a reserved
# job (SXIR_MEM_RESERVED) keeps the outer reservation. It sets mg_nice, the nice(1) increment of the job's
# command (SXIR_CPU_NICE, default 10), and the job's id, which adds the pid, the start second, a random part
# and, for a rerun alone, "alone", so that a later job that reuses the pid, or the rerun of this one, is told
# apart in events.log. The environment of the shell that wired it before is the one memguard.sh sees, so a
# second wiring (after a rerun alone) starts from the caller's GOFLAGS and GOMAXPROCS. It stops the script
# when wiring fails: a job never runs unguarded.
mg_setup() {
  local out cap=()
  if [ -z "${mg_saved:-}" ]; then mg_goflags0=${GOFLAGS:-}; mg_gomaxprocs0=${GOMAXPROCS:-}; mg_saved=1; fi
  if [ -z "${SXIR_MEM_RESERVED:-}" ]; then
    [ -n "${mg_cap_gb:-}" ] && [ -n "${mg_cpu:-}" ] || mg_die "internal: the job $1 is set up before its reservation is admitted"
    cap=(SXIR_CPU_BUDGET="$mg_cpu" SXIR_MEM_CAP_GB="$mg_cap_gb")
  fi
  out=$(env GOFLAGS="$mg_goflags0" GOMAXPROCS="$mg_gomaxprocs0" ${cap[@]+"${cap[@]}"} "$(mg_hack_dir)/memguard.sh" env ${2:+"$2"}) \
    || mg_die "the memory guard could not be set up (hack/memguard.sh env failed above); the job does not run unguarded"
  eval "$out"
  mg_nice=${SXIR_CPU_NICE:-10}
  case $mg_nice in '' | *[!0-9]*) mg_die "SXIR_CPU_NICE must be a nice(1) increment from 0 to 20, not '$mg_nice'" ;; esac
  mg_job=$1.$$.$(date +%s).$RANDOM${SXIR_MEM_ALONE:+.alone}
  export SXIR_MEM_JOB=$mg_job
}

# mg_refuse_env_words ARGS...: decided from the words alone, before the job queues, so that the same command
# gets the same answer on an idle machine and a busy one. A go command that names GOMAXPROCS or GOFLAGS (as a
# word before go, or env GOMAXPROCS=4 go test) or a -p flag (go test -p 2, -p=2) is refused with exit 2: the
# job's wiring sets all three from its CPU share and the memguard flags, and a word would override them. Only
# the words of a go invocation are read, and not those after -args, which belong to the test binary: the prefix
# of env, nice and NAME=value assignments before `go`; any other program (mkdir -p) passes unread. A command
# that starts with a shell (zsh -f -c '...') passes one string and is not inspected.
mg_refuse_env_words() {
  local w
  for w in "$@"; do
    case $w in
      GOMAXPROCS=*) echo "${0##*/}: the command sets $w: GOMAXPROCS is set from the job's CPU share (machine-load.md); remove it" >&2; exit 2 ;;
      GOFLAGS=*) echo "${0##*/}: the command sets $w: GOFLAGS carries the job's memguard flags and -p (machine-load.md); remove it" >&2; exit 2 ;;
      go) break ;;
      env | nice | -* | [0-9]* | *=*) ;;
      *) return 0 ;;
    esac
  done
  # Reached only when the words start a go command (the loop above broke at go).
  local seen=0
  for w in "$@"; do
    [ "$seen" = 1 ] || { [ "$w" = go ] && seen=1; continue; }
    case $w in
      -args) break ;;
      -p | -p=*) echo "${0##*/}: the command sets $w: the job's -p is set from its CPU share (machine-load.md); remove it" >&2; exit 2 ;;
    esac
  done
}

# mg_hack_dir prints the directory of this file's hack/ (where memguard.sh is).
# The directory is resolved when the library is sourced, so that a job keeps the version of memguard.sh that it
# started with when the shared copy of the scripts (a symbolic link) is switched under it.
mg_hack_dir_at_start=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
mg_hack_dir() { printf '%s\n' "$mg_hack_dir_at_start"; }

# The time that a rerun has left (SXIR_TIME_RERUN, "<seconds left> <limit> <attempts> <seconds run>", set by the
# wrapper for its rerun alone; a limit of 0 is none): read when the library is sourced and taken out of the
# environment, so that the jobs that the command starts plan limits of their own. SXIR_TIME_REPORT is read the same
# way, for this job alone.
mg_time_carry=${SXIR_TIME_RERUN:-}
unset SXIR_TIME_RERUN
mg_time_report=${SXIR_TIME_REPORT:-}
unset SXIR_TIME_REPORT

# mg_train is 1 for a job of a landing train: SXIR_TRAIN names the train and the job starts inside its worktree,
# $SXIR_AGENT_STATE/wt/train-<name>, so that a lane with the variable in its environment stays a lane. Its pending
# record names the train (mg_q_register), which the dispatcher releases first.
mg_train=
if [ -n "${SXIR_TRAIN:-}" ] && [ -n "${SXIR_AGENT_STATE:-}" ]; then
  case "$(pwd -P)/" in "$(cd "$SXIR_AGENT_STATE/wt/train-$SXIR_TRAIN" 2>/dev/null && pwd -P || echo /dev/null)"/*) mg_train=1 ;; esac
fi

# mg_key ARGS...: the identity of a command for its reservation history. The words are taken as typed,
# with the paths of this repository's worktrees replaced by WT, so that every lane shares the history of a
# command, and the values of the options that name an output (--base, --summary, -o and the profiles)
# dropped, since they do not change what runs. Commands that differ in packages, tags, -run or -p have
# their own history; what a command without history reserves is in memguard.sh plan.
# A key is one line, since its history writes it on the first line ("<peak> <key>", then "class" and "cpu"
# lines): a command that spans lines (a bash -c script) has each newline written as a space.
# SXIR_MEM_KEY, when set, is the key in place of the command: a caller whose command text can change while
# what it runs stays alike (a gate step, whose command is a script template in hack/gate.sh that changes with
# every edit of that file) names a stable key, so that each run reserves the peak of the runs before it.
# benchlock.sh and testslot.sh unset it for the command they run, so that the jobs it starts key their own
# commands.
mg_key() {
  local s w
  if [ -n "${SXIR_MEM_KEY:-}" ]; then printf '%s\n' "${SXIR_MEM_KEY//$'\n'/ }"; return; fi
  s="$*"
  s=${s//$'\n'/ }
  while IFS= read -r w; do
    [ -n "$w" ] && s=${s//"$w"/WT}
  done < <(git worktree list --porcelain 2>/dev/null | sed -n 's/^worktree //p')
  printf '%s\n' "$s" | sed -E 's/(^| )(--base|--summary|-o|-coverprofile|-cpuprofile|-memprofile|-trace) +[^ ]+/\1\2 OUT/g'
}

# mg_plan KEY CLASS: plans the reservation of a job of CLASS (heavy, light, alone or exclusive: a timed run,
# which runs alone) of the command KEY. It sets mg_res_bytes and mg_res_budget (bytes), mg_cpu_max (the
# class maximum of threads) and mg_cpu_total (the machine's CPU budget), mg_cap_gb (the reservation in GiB,
# for SXIR_MEM_CAP_GB), mg_time_limit (the time limit of a job first admitted now, in seconds), mg_key, and
# mg_plan_class. The policy is hack/memguard.sh plan. The job's share,
# mg_cpu, is set by mg_res_admit when the job is admitted.
mg_plan() {
  local out kv
  local pc=$2
  mg_key=$1; mg_plan_class=$2; mg_res_class= mg_time_limit=
  mg_cpu_at_plan=${SXIR_CPU_AT_PLAN:-}
  case $mg_cpu_at_plan in '' | 0 | 1) ;; *) mg_die "SXIR_CPU_AT_PLAN must be 1 or 0, not '$mg_cpu_at_plan'" ;; esac
  case $2 in heavy | light | alone) ;; exclusive) pc=alone ;; *) mg_die "internal: a job of class $2" ;; esac
  out=$(SXIR_CPU_BUDGET=${mg_cpu_total:-${SXIR_CPU_BUDGET:-}} "$(mg_hack_dir)/memguard.sh" plan "$1" "$pc") \
    || mg_die "cannot plan the reservation of $1 (hack/memguard.sh plan failed above)"
  for kv in $out; do
    case $kv in
      res=*) mg_res_bytes=${kv#res=} ;;
      cpumax=*) mg_cpu_max=${kv#cpumax=} ;;
      total=*) mg_cpu_total=${kv#total=} ;;
      budget=*) mg_res_budget=${kv#budget=} ;;
      dir=*) mg_dir=${kv#dir=} ;;
      class=*) mg_res_class=${kv#class=} ;;
      tlim=*) mg_time_limit=${kv#tlim=} ;;
    esac
  done
  case ${mg_time_limit:-} in '' | *[!0-9]*) mg_die "cannot read the time limit of the plan of $1: '$out'" ;; esac
  # The class of the admission (memguard.sh plan): the planned class, or light for a heavy command whose history
  # shows it small. An exclusive job keeps its class; a plan that names none (an older memguard.sh) keeps the
  # planned class.
  case $2:${mg_res_class:-} in
    exclusive:* | *:) mg_res_class=$2 ;;
    *:heavy | *:light | *:alone) ;;
    *) mg_die "cannot read the class of the plan of $1: '$out'" ;;
  esac
  case "$mg_res_bytes$mg_cpu_max$mg_cpu_total$mg_res_budget" in *[!0-9]*) mg_die "cannot read the reservation of $1: '$out'" ;; esac
  # The ledger directory is known from the plan, so that admission (which reads the reservations there) can
  # run before the wiring (mg_setup) gives the command its environment.
  [ -n "${mg_dir:-}" ] || mg_die "cannot read the ledger directory of the plan: '$out'"
  export SXIR_MEM_DIR=$mg_dir
  # %.17g keeps the binary fraction of the GiB value exact, so SXIR_MEM_CAP_GB reads back the planned bytes.
  mg_cap_gb=$(awk -v r="$mg_res_bytes" 'BEGIN { printf "%.17g", r / 2^30 }')
}

# mg_res_lock and mg_res_unlock hold the reservation lock (flock on reserve/.lock, fd 8). A caller takes
# it once: a second lock on fd 8 would release the first.
mg_res_lock() {
  local d=$SXIR_MEM_DIR/reserve
  mkdir -p "$d/holders" "$d/history" || mg_die "cannot create $d"
  exec 8>> "$d/.lock" || mg_die "cannot open $d/.lock"
  perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 8) or exit 2; flock($f, LOCK_EX) or exit 2' \
    || { exec 8>&-; mg_die "cannot take $d/.lock"; }
}
mg_res_unlock() { exec 8>&-; }

# The admission (mg_res_admit) applies the safety rules only. When a job starts and in what order is the
# dispatcher's decision (the queue-dispatch skill): a job registers as pending (mg_q_register), waits for its
# release (mg_q_wait), and only then tries its reservation here. A release is a request, not an order: a job whose
# reservation the rules refuse at that moment does not start, says why (mg_q_refused) and waits for its next release.
# The rules:
# - memory: the job's reservation fits beside the reservations of the live holders within the budget
#   (SXIR_MEM_BUDGET_GB);
# - threads: the free threads of the CPU budget (SXIR_CPU_BUDGET) are at least the job's minimum (2, 1 when the budget
#   is 1, or every thread of its plan when it was planned with SXIR_CPU_AT_PLAN=1), and the job gets the free threads up
#   to its plan;
# - alone: a timed run (exclusive) or a rerun alone starts only with no holder at all, and no job starts beside one;
# - window: no job but a timed one starts while a measurement window is open (benchwindow.sh).
# - disk: no job starts while a disk that the jobs write to has less free than SXIR_DISK_FLOOR_GB (default 60 GiB; 0
#   turns the rule off). A full disk fails every running job, and looks to the memory guards like a memory shortage.
#   The rule holds on a machine with a queue only (SXIR_AGENT_STATE): a CI runner has less disk than that.
# The light reserves of the plan (SXIR_MEM_LIGHT_RESERVE_GB, SXIR_CPU_LIGHT_RESERVE) bound only how much one heavy job
# may plan (hack/memguard.sh plan); they hold nothing back at admission.

# mg_res_snap reads the processes of the holders at once (mg_ps), for mg_res_usage.
mg_res_snap() {
  local d=$SXIR_MEM_DIR/reserve f p pids=()
  for f in "$d"/holders/*; do
    [ -f "$f" ] || continue
    p=
    { read -r p _ < "$f"; } 2>/dev/null || true
    pids+=("$p")
  done
  mg_ps ${pids[@]+"${pids[@]}"}
}

# mg_res_usage, under the reservation lock and after mg_res_snap, adds up the reservations of the live holders: used
# bytes, cpus threads, holders (their count) and alone (the pid of a holder that runs alone, exclusive or alone, or
# empty). It removes the records of the dead holders (reserve/holders/<pid>, reserve/times/<pid>), and the times of
# holders that have no record. The start in a holder record (ps lstart) tells the process from a later one of its pid.
mg_res_usage() {
  local d=$SXIR_MEM_DIR/reserve f p r c tg cl st
  used=0 cpus=0 holders=0 alone=
  for f in "$d"/holders/*; do
    [ -f "$f" ] || continue
    case ${f##*/} in .*) continue ;; esac
    p= r= c= tg= cl= st=
    { read -r p r c tg cl st < "$f"; } 2>/dev/null || true
    if [ -z "$p" ] || ! mg_ps_alive "$p" "$st"; then
      rm -f "$f" "$d/times/${f##*/}"
      continue
    fi
    case $r:$c in *[!0-9:]* | :* | *:) continue ;; esac
    used=$((used + r)) cpus=$((cpus + c)) holders=$((holders + 1))
    case $cl in exclusive | alone) alone=$p ;; esac
  done
  for f in "$d"/times/*; do
    [ -f "$f" ] || continue
    case ${f##*/} in .*) continue ;; esac
    [ -f "$d/holders/${f##*/}" ] || rm -f "$f"
  done
}

# mg_res_end sets mg_end to the deadline that this job would have if it were admitted now: now plus the time it has
# left (mg_left: the limit of its plan, or the time a rerun carries; mg_deadline_begin), or empty for a job without a
# limit (mg_left empty too).
mg_res_end() {
  local r= l=
  mg_end= mg_left=
  if [ -n "$mg_time_carry" ]; then read -r r l _ <<< "$mg_time_carry"; else r=${mg_time_limit:-0} l=$r; fi
  case $r:$l in *[!0-9:]* | :* | *: | *:0) return 0 ;; esac
  mg_clock
  mg_end=$((mg_clock + r)) mg_left=$r
}

# mg_res_window returns 0 while a measurement window is open (benchwindow.sh: $SXIR_AGENT_STATE/window). lib.sh's
# sxir_window_live decides when the caller sourced it; a direct hack/gate.sh run, which did not, reads until= itself.
mg_res_window() {
  local w=${SXIR_AGENT_STATE:-}/window lim
  if declare -F sxir_window_live > /dev/null; then sxir_window_live; return; fi
  [ -n "${SXIR_AGENT_STATE:-}" ] && [ -f "$w" ] || return 1
  lim=$(sed -n '1s/^\(.* \)\{0,1\}until=\([0-9][0-9]*\) .*/\2/p' "$w" 2>/dev/null || true)
  [ -n "$lim" ] && [ "$(date +%s)" -lt "$lim" ]
}

# mg_res_disk returns 0 with the reason in mg_res_why while the free disk space is below SXIR_DISK_FLOOR_GB: on the disk
# of the queue's state, of the Go build cache (go env GOCACHE, or the home directory without a go command) or of TMPDIR.
# A directory that does not exist yet counts as the nearest one above it. Free space that cannot be read refuses too,
# since nothing then shows that a job has room.
mg_gocache=
mg_res_disk() {
  local floor=${SXIR_DISK_FLOOR_GB:-60} free dirs=() p
  [ -n "${SXIR_AGENT_STATE:-}" ] || return 1
  case $floor in '' | *[!0-9]*) mg_die "SXIR_DISK_FLOOR_GB must be a whole number of GiB, not '$floor'" ;; esac
  floor=$((10#$floor)) # not octal with a leading zero
  [ "$floor" -gt 0 ] || return 1
  [ -n "$mg_gocache" ] || mg_gocache=${GOCACHE:-$(cd / && go env GOCACHE 2>/dev/null || true)}
  for p in "$SXIR_MEM_DIR" "${mg_gocache:-${HOME:-/}}" "${TMPDIR:-/tmp}"; do
    case $p in /*) ;; *) p=$PWD/$p ;; esac
    while [ ! -d "$p" ]; do p=$(dirname "$p"); done
    dirs+=("$p")
  done
  # df prints one line for each directory, in their order.
  free=$(df -Pk "${dirs[@]}" 2>/dev/null | awk 'NR > 1 { for (i = NF; i > 1; i--) if ($i ~ /%$/) break
    if (i > 1) { v = $(i - 1); if (!n++ || v < m) { m = v; at = NR - 2 } } } END { if (n) printf "%d %d", m, at }') || free=
  if [ -z "$free" ]; then
    mg_res_why="the free disk space cannot be read (df ${dirs[*]})"
  elif [ "${free% *}" -lt $((floor * 1048576)) ]; then
    mg_res_why="the disk of ${dirs[${free#* }]:-?} has $((${free% *} / 1048576)) GiB free, less than the $floor GiB that a job needs to start (SXIR_DISK_FLOOR_GB)"
  else
    return 1
  fi
}

# mg_res_admit makes the reservation of this job under the reservation lock: the planned memory (mg_res_bytes) and
# a CPU share (mg_cpu: the free threads up to its plan, and up to the most its release gives it, mg_cpu_cap, when that
# is set), when the safety rules above allow them now. It returns 0 when the job holds the reservation
# (reserve/holders/<pid>: "<pid> <bytes> <threads> <tag> <class> <start>"; reserve/times/<pid>: "<admitted>
# <deadline> <start>", the deadline 0 for none), and 1 with the reason in mg_res_why.
mg_res_admit() {
  local d=$SXIR_MEM_DIR/reserve n=$$ me used cpus holders alone free need want rcl
  rcl=${mg_res_class:-$mg_plan_class}
  mg_res_why= mg_res_short=
  if mg_res_disk; then mg_res_short=1; return 1; fi
  mg_res_lock
  mg_res_snap
  me=${mg_ps_start[$n]:-}
  [ -n "$me" ] || me=$(mg_lstart "$n")
  mg_res_usage
  free=$((mg_cpu_total - cpus))
  [ "$free" -ge 0 ] || free=0
  need=2; [ "$mg_cpu_total" -ge 2 ] || need=1
  [ "${mg_cpu_at_plan:-}" != 1 ] || [ "$mg_cpu_max" -le "$need" ] || need=$mg_cpu_max
  want=$mg_cpu_max; [ "$want" -le "$free" ] || want=$free
  [ -z "$mg_cpu_cap" ] || [ "$want" -le "$mg_cpu_cap" ] || want=$mg_cpu_cap
  mg_res_why=
  if [ "$rcl" != exclusive ] && mg_res_window; then
    mg_res_why="a measurement window is open (benchwindow.sh), and only a timed run starts in it"
  elif [ -n "$alone" ]; then
    mg_res_why="a job that runs alone holds the machine (pid $alone)"
  elif { [ "$rcl" = exclusive ] || [ "$rcl" = alone ]; } && [ "$holders" -gt 0 ]; then
    mg_res_why="this job runs alone ($rcl), and $holders other jobs hold reservations"
  elif [ $((used + mg_res_bytes)) -gt "$mg_res_budget" ]; then
    mg_res_why=$(awk -v u="$used" -v b="$mg_res_budget" -v r="$mg_res_bytes" 'BEGIN { printf "the reservations hold %.2f GB of the %.2f GB budget, and this job reserves %.2f GB", u / 2^30, b / 2^30, r / 2^30 }')
  elif [ -n "$mg_cpu_cap" ] && [ "$mg_cpu_cap" -lt "$need" ]; then
    mg_res_why="its release gives it at most $mg_cpu_cap CPU threads, and this job needs at least $need"
  elif [ "$want" -lt "$need" ]; then
    mg_res_why="the reservations hold $cpus of the $mg_cpu_total CPU threads, leaving $free, and this job needs at least $need"
    [ "$need" != "$mg_cpu_max" ] || [ "${mg_cpu_at_plan:-}" != 1 ] || mg_res_why="$mg_res_why, the threads of its plan (SXIR_CPU_AT_PLAN=1)"
  fi
  if [ -n "$mg_res_why" ]; then
    mg_res_unlock
    return 1
  fi
  mg_cpu=$want
  # The times come before the holder record, so that a reader never sees a holder of this file without its deadline.
  mg_res_end
  mg_clock
  mkdir -p "$d/times" && printf '%s %s %s\n' "$mg_clock" "${mg_end:-0}" "$me" > "$d/times/.$n.tmp" \
    && mv -f "$d/times/.$n.tmp" "$d/times/$n" || mg_die "cannot write the times of the reservation"
  printf '%s %s %s %s %s %s\n' "$n" "$mg_res_bytes" "$mg_cpu" "${mg_tag// /_}" "$rcl" "$me" > "$d/holders/.$n.tmp" \
    && mv -f "$d/holders/.$n.tmp" "$d/holders/$n" || mg_die "cannot write the reservation"
  mg_res_unlock
  return 0
}

# mg_res_release drops this job's reservation and its queue records. A job that holds none is a no-op.
mg_res_release() {
  local d=${SXIR_MEM_DIR:-}/reserve
  [ -n "${SXIR_MEM_DIR:-}" ] || return 0
  if [ -d "$d" ]; then
    mg_res_lock
    rm -f "$d/holders/$$" "$d/times/$$"
    mg_res_unlock
  fi
  mg_q_forget
}

# The queue (under mg_q_dir, $SXIR_MEM_DIR/queue): the records that the dispatcher reads (queue-status.sh --json) and
# the releases it writes (release.sh).
#   seq                 the last seq handed out (flock on .seq.lock)
#   pending/<seq>       a job that waits for its release: key=value lines (mg_q_register)
#   running/<seq>       the same record, moved there when the job is admitted, with admitted=<epoch> and cpu=<threads>
#   release/<seq>       a release of the dispatcher (release.sh <seq>): the job tries its reservation at its next poll.
#                       It holds the most CPU threads the job may take (release.sh --threads), or nothing
#   refused/<seq>       "<epoch> <reason>": the latest refusal of a released job; the job waits for a new release
#   standing/light      a standing release of the dispatcher (release.sh --standing light on): a light job tries its
#                       reservation at each poll without a release of its own
#   dispatcher          touched by the dispatcher's scripts (queue-watch.sh, release.sh); queue-status.sh reports the
#                       dispatcher as absent when it is older than 5 minutes
# A seq is 12 digits, so the records sort in arrival order. A record names its job's pid and process start, so
# that a reader tells a dead job's record from a live one (queue-status.sh and release.sh remove dead ones).
mg_q_seq=
mg_q_rec=
mg_q_dir() { printf '%s/queue\n' "$SXIR_MEM_DIR"; }

# mg_q_field NAME VALUE prints one key=value line, the value folded to one line.
mg_q_field() { local v=${2//$'\n'/ }; printf '%s=%s\n' "$1" "$v"; }

# mg_q_pend writes the job's pending record (mg_q_rec, from mg_q_register).
mg_q_pend() {
  local q
  q=$(mg_q_dir)
  printf '%s\n' "$mg_q_rec" > "$q/pending/.$mg_q_seq.tmp" && mv -f "$q/pending/.$mg_q_seq.tmp" "$q/pending/$mg_q_seq" \
    || mg_die "cannot write the pending record of the job"
}

# mg_q_register SCRIPT CMD... writes this job's pending record, once per job (a rerun of the job registers anew),
# after its plan (mg_plan) and before it waits (mg_q_wait).
mg_q_register() {
  local q script=$1 seq me br hd
  shift
  q=$(mg_q_dir)
  mkdir -p "$q/pending" "$q/running" "$q/release" "$q/refused" "$q/standing" || mg_die "cannot create $q"
  seq=$(perl -e 'use Fcntl qw(:flock); my ($l, $s) = @ARGV; open(my $f, ">>", $l) or die "lock: $!\n"; flock($f, LOCK_EX) or die;
    my $n = 0; if (open(my $r, "<", $s)) { $n = int(<$r> // 0); close $r } $n++;
    open(my $w, ">", "$s.tmp") or die "seq: $!\n"; print $w "$n\n"; close $w; rename("$s.tmp", $s) or die "seq: $!\n";
    printf "%012d\n", $n' "$q/.seq.lock" "$q/seq") || mg_die "cannot take a seq of the queue"
  me=$(mg_lstart $$)
  br=$(git symbolic-ref -q --short HEAD 2>/dev/null || echo '(detached)')
  hd=$(git rev-parse -q --verify HEAD 2>/dev/null || true)
  mg_res_end
  mg_q_rec=$(
    mg_q_field seq "$seq"
    mg_q_field pid "$$"
    mg_q_field start "$me"
    mg_q_field script "$script"
    mg_q_field tag "${mg_tag:-}"
    mg_q_field class "${mg_res_class:-$mg_plan_class}"
    mg_q_field bytes "$mg_res_bytes"
    mg_q_field cpu_min "$( [ "${mg_cpu_at_plan:-}" = 1 ] && echo "$mg_cpu_max" || { [ "$mg_cpu_total" -ge 2 ] && echo 2 || echo 1; } )"
    mg_q_field cpu_max "$mg_cpu_max"
    mg_q_field limits 1 # this library reads the limit of a release (mg_q_released); release.sh --threads needs it
    mg_q_field time_limit "${mg_left:-0}"
    mg_q_field cwd "$PWD"
    mg_q_field branch "$br"
    mg_q_field head "$hd"
    mg_q_field train "$( [ "$mg_train" = 1 ] && echo "$SXIR_TRAIN" || true )"
    mg_q_field gate "${SXIR_QUEUE_GATE:-}"
    mg_q_field key "$mg_key"
    mg_q_field rerun "$( [ -n "${SXIR_MEM_RERUN:-}${SXIR_MEM_ALONE:-}${mg_time_carry:-}" ] && echo 1 || echo 0 )"
    mg_q_field queued "$(date +%s)"
    mg_q_field cmd "$*"
  )
  mg_q_seq=$seq
  mg_q_pend
}

# mg_q_released returns 0 when this job may try its reservation now: the dispatcher released it (release/<seq>), or
# it is light and the dispatcher's standing release of light jobs is on (standing/light). It sets mg_cpu_cap to the
# most threads that the release gives the job, empty for no such limit.
mg_q_released() {
  local q
  q=$(mg_q_dir)
  mg_cpu_cap=
  if [ -f "$q/release/$mg_q_seq" ]; then
    read -r mg_cpu_cap < "$q/release/$mg_q_seq" || true
    case $mg_cpu_cap in *[!0-9]*) mg_die "the release of this job names no number of threads: '$mg_cpu_cap'" ;; esac
    return 0
  fi
  [ "${mg_res_class:-$mg_plan_class}" = light ] && [ -f "$q/standing/light" ]
}

# mg_q_refused records a refusal of a released job (refused/<seq>, the latest only) and takes back its release, so
# that the dispatcher sees the reason and releases it again when it judges that it fits. It says the reason on
# stderr once per distinct reason.
mg_q_refused() {
  local q
  q=$(mg_q_dir)
  rm -f "$q/release/$mg_q_seq"
  printf '%s %s\n' "$(date +%s)" "$mg_res_why" > "$q/refused/.$mg_q_seq.tmp" && mv -f "$q/refused/.$mg_q_seq.tmp" "$q/refused/$mg_q_seq" \
    || mg_die "cannot record the refusal of the job"
  if [ "$mg_res_why" != "${mg_q_said:-}" ]; then
    echo "${0##*/}: released, but not started: $mg_res_why; it waits for the next release" >&2
    mg_q_said=$mg_res_why
  fi
}

# mg_q_admitted moves the job's record to running/<seq>, with the time of its admission and its share, and drops its
# release and refusal.
mg_q_admitted() {
  local q
  q=$(mg_q_dir)
  { printf '%s\n' "$mg_q_rec" && mg_q_field admitted "$(date +%s)" && mg_q_field cpu "$mg_cpu"; } > "$q/running/.$mg_q_seq.tmp" \
    && mv -f "$q/running/.$mg_q_seq.tmp" "$q/running/$mg_q_seq" || mg_die "cannot record the start of the job"
  rm -f "$q/pending/$mg_q_seq" "$q/release/$mg_q_seq" "$q/refused/$mg_q_seq"
}

# mg_q_requeue gives the reservation of an admitted job back and puts its record back to pending with the refusal
# mg_res_why: a check of the wrapper after the admission failed (benchlock.sh take_owner).
mg_q_requeue() {
  local q
  q=$(mg_q_dir)
  mg_res_lock
  rm -f "$SXIR_MEM_DIR/reserve/holders/$$" "$SXIR_MEM_DIR/reserve/times/$$"
  mg_res_unlock
  mg_q_pend
  rm -f "$q/running/$mg_q_seq"
  mg_q_refused
}

# mg_q_forget drops every queue record of this job (it ended, or reruns under a new seq).
mg_q_forget() {
  local q
  [ -n "$mg_q_seq" ] || return 0
  q=$(mg_q_dir)
  rm -f "$q/pending/$mg_q_seq" "$q/running/$mg_q_seq" "$q/release/$mg_q_seq" "$q/refused/$mg_q_seq"
  mg_q_seq=
}

# mg_q_unattended says on stderr that nobody releases this job, while the dispatcher is absent (as queue-status.sh
# judges it: its last sign is older than 5 minutes). It looks when the wait starts and then once a minute, and repeats
# the notice every 10 minutes, so that the tail of the job's log shows it. A timed job is told apart, with the command
# that releases it: the leader who stopped the dispatcher for a measurement window has to release it.
mg_q_look=0
mg_q_told=
mg_q_unattended() {
  local age who=job how
  [ "$SECONDS" -ge "$mg_q_look" ] || return 0
  mg_q_look=$((SECONDS + 60))
  age=$(perl -e 'my @s = stat $ARGV[0]; print @s ? time - $s[9] : ""' "$(mg_q_dir)/dispatcher")
  if [ -n "$age" ] && [ "$age" -le 300 ]; then
    mg_q_told=
    return 0
  fi
  [ -z "$mg_q_told" ] || [ "$SECONDS" -ge "$((mg_q_told + 600))" ] || return 0
  mg_q_told=$SECONDS
  how="tell the leader, who starts one"
  if [ "${mg_res_class:-$mg_plan_class}" = exclusive ]; then
    who="TIMED JOB"
    how="$how, or in a window releases it: release.sh --why TEXT $mg_q_seq"
  fi
  echo "${0##*/}: NOBODY RELEASES THIS $who ($mg_q_seq): the dispatcher is absent ($([ -n "$age" ] && echo "last seen $((age / 60)) minutes ago" || echo "never seen")); $how" >&2
}

# mg_q_wait waits, holding nothing, until the job is released and its reservation admitted (mg_res_admit). It polls
# every SXIR_QUEUE_POLL seconds (default 1), and five times slower after a refusal under the standing release, so that
# many light jobs that do not fit do not keep the reservation lock busy. Between polls it returns 143 when the caller's
# TERM handler set mg_q_term. A job that the free disk space refused starts the trim of the build cache (sxir_cache_trim
# of the queue scripts' lib.sh, when the caller sourced it), and again every 60 polls while the disk is short, released
# or not: the dispatcher releases it again only once there is room, which the trim has to make. It says once that it
# waits for the dispatcher, and why when a release was refused, and again and again that the dispatcher is absent
# (mg_q_unattended).
mg_q_term=
mg_q_wait() {
  local said= own nap short= polls=0 poll=${SXIR_QUEUE_POLL:-1}
  case $poll in '' | *[!0-9.]* | *.*.* | .*) mg_die "SXIR_QUEUE_POLL must be a number of seconds, not '$poll'" ;; esac
  mg_q_look=0 mg_q_told=
  while :; do
    [ -z "$mg_q_term" ] || return 143
    own=
    # Without its record nobody can see or release the job.
    if [ ! -f "$(mg_q_dir)/pending/$mg_q_seq" ]; then
      echo "${0##*/}: the pending record $mg_q_seq of this job was removed; writing it again" >&2
      mg_q_pend
    fi
    nap=$poll
    if mg_q_released; then
      [ ! -f "$(mg_q_dir)/release/$mg_q_seq" ] || own=1
      if mg_res_admit; then
        mg_q_admitted
        return 0
      fi
      mg_q_refused
      if [ -z "$mg_res_short" ]; then
        short=
      elif [ -z "$short" ]; then
        short=1 polls=60
      fi
      [ -n "$own" ] || { nap=$(awk -v p="$poll" 'BEGIN { print p * 5 }'); polls=$((polls + 4)); }
    elif [ -z "$said" ]; then
      echo "${0##*/}: queued as $mg_q_seq; waits for its release by the dispatcher (queue-status.sh)" >&2
      said=1
    fi
    mg_q_unattended
    if [ -n "$short" ]; then
      if [ "$polls" -ge 60 ]; then
        polls=0
        if ! mg_res_disk; then
          short=
        elif declare -F sxir_cache_trim > /dev/null; then
          sxir_cache_trim
        fi
      fi
      polls=$((polls + 1))
    fi
    sleep "$nap" || true
  done
}

# mg_res_wait CMD... waits for the admission of a job outside the queue scripts (a direct gate run, mg_run). On a machine
# with a coordination directory (SXIR_AGENT_STATE) it is a job of the queue as any other. Without one there is no queue
# and no dispatcher (a CI runner, a checkout of its own), so the job starts as soon as the safety rules allow it.
mg_res_wait() {
  local said=
  if [ -n "${SXIR_AGENT_STATE:-}" ]; then
    mg_q_register "${mg_tag:-job}" "$@"
    mg_q_wait || { mg_res_release; exit 143; }
    return 0
  fi
  until mg_res_admit; do
    [ -z "$mg_q_term" ] || exit 143
    if [ "$mg_res_why" != "$said" ]; then echo "${0##*/}: waits: $mg_res_why" >&2; said=$mg_res_why; fi
    sleep 1 || true
  done
}

# mg_history_note KEY BYTES [CLASS] notes a run of KEY that peaked at BYTES (reserve/history/<sha1 of KEY>:
# the line "<peak> <key>", then "class <class>", the class of the run whose peak it is, and "peak <bytes>/<class> ...",
# the peaks of the last 10 runs that the window holds, oldest first, each with the class it ran in). The first line's
# peak, which the reservation of
# the next run is planned from (hack/memguard.sh plan), is the largest of those 10, so that a peak of a run long ago
# (an old regression, a branch that has gone) ages out after 10 later runs instead of holding the reservation of every
# later run up. Only a run that tells the command's peak is noted (mg_finish): one that ran to its end and exited 0.
# A run that ended early (it failed, ran past its time limit, or memguard stopped it, for its reservation or for the
# machine's budget) tells only a lower bound of the peak, and a stop for the reservation is one that the next plan
# would multiply by its margin: noted as a peak, each stop would raise the plan of every later run by the margin, and
# a run that grows without bound (a leak on one branch) would keep raising it. The rerun of a stopped job plans from
# the reservation it passed (SXIR_MEM_RERUN, mg_rerun_how), and a run that completes notes its own peak, so a stop
# raises the plan of its rerun only. A go test under the queue never takes its results from the test cache, since its
# -exec (hack/memguard.sh env) makes them uncacheable, so a complete run of one ran every test. A history without a
# peak line (an older copy of this file wrote it) starts the line with its peak, of the class of its class line, which
# ages out as any run's; a peak without a class (from before the classes were kept per run) has that class too. The
# class line is the class of the window's largest peak, the one the plan reads (the latest run of it when several
# share it), and follows it as it ages out; it lets the plan of a command without history sample the peaks of its own
# class only. A run without CLASS (an older caller) takes the class line's, and a history without a class line takes
# CLASS for it. A KEY of several lines is folded to one line, as mg_key writes it, since the history holds it on
# its first line.
mg_history_note() {
  local f tmp class=${3:-} key=${1//$'\n'/ }
  [ -n "${2:-}" ] && [ "$2" -gt 0 ] 2>/dev/null || return 0
  f=$SXIR_MEM_DIR/reserve/history/$(printf '%s' "$key" | shasum | cut -c1-40)
  mg_res_lock
  tmp=$f.$$
  { [ -f "$f" ] && cat "$f"; true; } | K=$key awk -v r="$2" -v C="$class" '
    BEGIN { n = 0 }
    NR == 1 { first = $1; next }
    NR == 2 && $1 == "class" { oc = $2; next }
    $1 == "peak" && !seen {
      for (i = 2; i <= NF; i++) {
        v = $i; k = ""
        if (index(v, "/")) { k = substr(v, index(v, "/") + 1); v = substr(v, 1, index(v, "/") - 1) }
        if (v ~ /^[0-9]+$/) { p[n] = v; pc[n++] = k }
      }
      seen = 1; at = m; next
    }
    { rest[m++] = $0 }
    END {
      if (oc == "") oc = C
      if (!seen && first ~ /^[0-9]+$/ && first > 0) { p[n] = first; pc[n++] = "" }
      p[n] = r; pc[n++] = (C != "" ? C : oc)
      max = 0; c = ""; line = "peak"
      for (i = (n > 10 ? n - 10 : 0); i < n; i++) {
        k = (pc[i] != "" ? pc[i] : oc)
        line = line " " p[i] (k != "" ? "/" k : "")
        if (p[i] + 0 >= max + 0) { max = p[i]; c = k }
      }
      print max " " ENVIRON["K"]
      if (c != "") print "class " c
      if (!seen) at = m
      for (i = 0; i < m; i++) { if (i == at) print line; print rest[i] }
      if (at == m) print line
    }' > "$tmp" && mv -f "$tmp" "$f" || { rm -f "$tmp"; mg_res_unlock; mg_die "cannot note the peak of $key"; }
  mg_res_unlock
}

# mg_history_cpu KEY USED SHARE adds a run to the cpu line of KEY's history ("cpu <used>/<share> ...", the
# last 10 runs, oldest first): USED is the threads the run kept busy on average, in hundredths (its CPU time
# over its wall time), and SHARE the threads it had (its SXIR_CPU_BUDGET). The plan of the command's next
# share reads them (hack/memguard.sh plan). A command without a history (no peak was measured) keeps none. KEY
# is folded to one line as in mg_history_note.
mg_history_cpu() {
  case "${2:-}" in '' | *[!0-9]*) return 0 ;; esac
  case "${3:-}" in '' | *[!0-9]* | 0) return 0 ;; esac
  mg_history_runs "$1" cpu "$2/$3"
}

# mg_history_wall KEY SECONDS adds a run's wall time, in whole seconds, to the wall line of KEY's history ("wall
# <seconds> ...", the last 10 runs, oldest first), from which the plan takes the time limit of the command's next
# job (hack/memguard.sh plan tlim). A command without a history keeps none.
mg_history_wall() {
  case "${2:-}" in '' | *[!0-9]*) return 0 ;; esac
  mg_history_runs "$1" wall "$2"
}

# mg_history_runs KEY FIELD RUN adds RUN to the FIELD line of KEY's history, keeping the last 10.
mg_history_runs() {
  local f tmp key=${1//$'\n'/ }
  f=$SXIR_MEM_DIR/reserve/history/$(printf '%s' "$key" | shasum | cut -c1-40)
  mg_res_lock
  if [ -f "$f" ]; then
    tmp=$f.$$
    awk -v F="$2" -v r="$3" '
      NR > 1 && $1 == F { for (i = 2; i <= NF; i++) c[n++] = $i; next }
      { print }
      END { c[n++] = r; line = F; for (i = (n > 10 ? n - 10 : 0); i < n; i++) line = line " " c[i]; print line }
    ' "$f" > "$tmp" && mv -f "$tmp" "$f" || { rm -f "$tmp"; mg_res_unlock; mg_die "cannot note the $2 runs of $1"; }
  fi
  mg_res_unlock
}

# mg_dur SECONDS prints a duration as Go does: 45s, 10m0s, 1h2m3s.
mg_dur() {
  awk -v s="$1" 'BEGIN { s = int(s); h = int(s / 3600); m = int(s % 3600 / 60); x = s % 60
    if (h > 0) printf "%dh%dm%ds", h, m, x; else if (m > 0) printf "%dm%ds", m, x; else printf "%ds", x }'
}

# mg_deadline_begin starts the job's run time at its admission: its deadline is now plus the time it has left, the
# limit of its plan (mg_time_limit) for a first run, and the time a rerun carries (mg_time_carry), which counts one
# attempt more. It sets mg_deadline (Unix seconds; empty for a job without a limit), mg_time_lim (the limit in
# seconds, 0 for none), mg_time_left, mg_attempts, mg_time_ran (the seconds of the earlier runs) and mg_time_start,
# and returns 1 after reporting the failure (mg_time_fail) when no time is left: the wrapper gives up its admission
# and exits 77 without running the command.
mg_deadline_begin() {
  local r l a ran
  mg_time_start=$(date +%s)
  if [ -n "$mg_time_carry" ]; then
    read -r r l a ran <<< "$mg_time_carry"
    case "$r:$l:$a:$ran" in *[!0-9:]* | :* | *::* | *:) mg_die "SXIR_TIME_RERUN must be '<seconds left> <limit> <attempts> <seconds run>', not '$mg_time_carry'" ;; esac
    mg_time_left=$r mg_time_lim=$l mg_attempts=$((a + 1)) mg_time_ran=$ran
  else
    mg_time_left=$mg_time_limit mg_time_lim=$mg_time_limit mg_attempts=1 mg_time_ran=0
  fi
  mg_time_carry= mg_deadline=
  [ "$mg_time_lim" != 0 ] || return 0
  if [ "$mg_time_left" -le 0 ]; then
    mg_time_fail "${mg_job:-${mg_tag:-job}.$$}"
    return 1
  fi
  mg_deadline=$((mg_time_start + mg_time_left))
}

# mg_time_rerun prints the SXIR_TIME_RERUN value of a rerun of this job, once its run has ended: the time left
# less this run's.
mg_time_rerun() {
  local used left
  used=$(($(date +%s) - mg_time_start)); left=$((mg_time_left - used))
  [ "$left" -ge 0 ] || left=0
  printf '%s %s %s %s\n' "$left" "$mg_time_lim" "$mg_attempts" "$((mg_time_ran + used))"
}

# mg_time_fail JOB reports that JOB ran past its time limit, as the last line of its output and in events.log.
mg_time_fail() {
  local line
  line="FAILED: time limit $(mg_dur "$mg_time_lim") exceeded after $(mg_dur $((mg_time_ran + $(date +%s) - mg_time_start))) of running ($mg_attempts attempts); $1"
  echo "${0##*/}: $line" >&2
  mkdir -p "$SXIR_MEM_DIR"
  printf '%s job=%s %s\n' "$(date +%FT%T)" "$1" "$line" >> "$SXIR_MEM_DIR/events.log"
}

# mg_now prints the wall clock in seconds, to the millisecond.
mg_now() { perl -MTime::HiRes=time -e 'printf "%.3f\n", time'; }

# mg_children_cpu FILE sets mg_cpu_seconds to the CPU time (user and system) of this shell's children that
# ended and were waited for: a job's whole process tree once the job is reaped, since each process of it is
# waited for by its parent. It runs in this shell (times reports nothing of the shell in a subshell); FILE
# takes the output of times.
mg_children_cpu() {
  times > "$1" || mg_die "cannot read the CPU time of the job"
  mg_cpu_seconds=$(awk 'NR == 2 { s = 0; for (i = 1; i <= 2; i++) { v = $i; m = v; sub(/m.*/, "", m); sub(/^[0-9]+m/, "", v); sub(/s$/, "", v); s += m * 60 + v } printf "%.3f", s }' "$1")
  rm -f "$1"
}

# mg_rerun_how decides how a job that its reservation stopped (mg_reserve_stop) reruns, sets mg_rerun_class
# and mg_rerun_bytes, and says so on stderr. The rerun reserves the larger of its history's peak and the reservation
# it passed (the stop is not noted in the history, mg_finish), with the margin of a known command (hack/memguard.sh plan with
# SXIR_MEM_RERUN=<the bytes it passed>), in place of a declared reservation: mg_rerun_bytes. mg_rerun_class is
# "shared" when that is less than the most its class may reserve shared (the whole budget, or for a heavy job the
# budget less the memory reserve of the light jobs), so the rerun runs beside the other jobs instead of
# waiting until the machine is free, and "alone" when it reaches that, which only the machine to itself gives. (A reservation of the whole budget is never stopped as a reservation: passing it
# is a stop for the budget, which is not rerun.) A shared rerun that is stopped again reruns the same way
# with more, so the reruns end. It runs in the job's shell, not in a subshell, so that a failure to plan
# stops the job instead of rerunning it unplanned.
mg_rerun_class= mg_rerun_bytes=
mg_rerun_how() {
  local out kv next= gb lr=0 cl= most
  out=$(SXIR_MEM_RERUN=$mg_res_bytes SXIR_CPU_BUDGET=${mg_cpu_total:-${SXIR_CPU_BUDGET:-}} "$(mg_hack_dir)/memguard.sh" plan "$mg_key" "$mg_plan_class") \
    || mg_die "cannot plan the rerun of $mg_key (hack/memguard.sh plan failed above)"
  for kv in $out; do
    case $kv in res=*) next=${kv#res=} ;; lrsv=*) lr=${kv#lrsv=} ;; class=*) cl=${kv#class=} ;; esac
  done
  case $next$lr in '' | *[!0-9]*) mg_die "cannot read the reservation of the rerun of $mg_key: '$out'" ;; esac
  mg_rerun_bytes=$next
  gb=$(awk -v r="$next" 'BEGIN { printf "%.3g", r / 2^30 }')
  most=$mg_res_budget
  [ "$cl" != heavy ] || most=$((mg_res_budget - lr))
  if [ "$next" -ge "$most" ]; then
    mg_rerun_class=alone
    echo "${0##*/}: $mg_job passed its reservation of $mg_cap_gb GB and was stopped: its peak with a margin needs more than a shared job of its class may reserve, so it reruns alone" >&2
  else
    mg_rerun_class=shared
    echo "${0##*/}: $mg_job passed its reservation of $mg_cap_gb GB and was stopped: it reruns shared, reserving $gb GB for that peak with a margin" >&2
  fi
}

# mg_class prints the class of a job that is not timed: SXIR_MEM_CLASS, heavy by default; light for a
# targeted run of a few tests (the reservation of an unknown light command is SXIR_MEM_LIGHT_GB).
mg_class() {
  # A rerun alone (SXIR_MEM_ALONE, set by the wrapper of a stopped job whose peak needs the whole budget) plans the whole budget.
  [ -z "${SXIR_MEM_ALONE:-}" ] || { echo alone; return 0; }
  case ${SXIR_MEM_CLASS:-heavy} in
    heavy | light) echo "${SXIR_MEM_CLASS:-heavy}" ;;
    *) mg_die "SXIR_MEM_CLASS must be heavy or light, not '$SXIR_MEM_CLASS'" ;;
  esac
}

# mg_watch_start PGID starts the watch of the job whose process group is PGID, for this script, which
# waits for the job: the watch stops the job if this script is killed, and at its deadline (mg_deadline).
mg_watch_start() {
  mkdir -p "$SXIR_MEM_DIR/reports"
  mg_report=$SXIR_MEM_DIR/reports/$mg_job
  rm -f "$mg_report" "$mg_report.peak"
  SXIR_TIME_DEADLINE=${mg_deadline:-} "$SXIR_MEM_BIN" watch "$1" "$mg_report" "$$" < /dev/null > /dev/null &
  mg_watch=$!
  # The CPU that the job's process tree uses is what this shell's children use from here on (mg_finish). It is
  # read once the watch runs, so that the watch's first sample is as early as the job.
  mg_children_cpu "$mg_report.times"
  mg_c0=$mg_cpu_seconds
  mg_t0=$(mg_now)
}

# mg_finish RC ends the watch and prints the job's peak. It sets mg_rc to the status of the job: RC,
# 77 when the watch stopped it at its deadline (mg_time_fail; it is never rerun), or 76 when memory stopped the job: the watch stopped its group, the watch itself failed, or the job
# failed and memguard stopped one of its test binaries (which exits 1, so go test reports a failure)
# or found that it could not measure. The reason is on stderr as the last lines of the job's output.
# A stop for the job's reservation sets mg_reserve_stop: the wrapper reruns the job (mg_rerun_how). The job's peak
# goes into its command's window of peaks (mg_history_note) when the run completed: exit 0, and memguard did not stop
# it. A run that ended early tells only a lower bound, which plans its rerun alone. A run that memguard did not stop notes the
# threads it kept busy on average, with the share it had (mg_history_cpu), for a run of at least a second, and its
# wall time (mg_history_wall).
mg_finish() {
  local rc=$1 wrc=0 why= ev= peak= st hc used= t1 ran
  mg_reserve_stop=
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
  # The job and its watch are reaped: their CPU time is in this shell's children now.
  t1=$(mg_now)
  mg_children_cpu "$mg_report.times"
  used=$(awk -v c0="$mg_c0" -v c1="$mg_cpu_seconds" -v t0="$mg_t0" -v t1="$t1" 'BEGIN { w = t1 - t0; if (w >= 1) printf "%d", (c1 - c0) / w * 100 + 0.5 }')
  { read -r peak < "$mg_report.peak"; } 2>/dev/null || true
  why=$(cat "$mg_report" 2>/dev/null || true)
  if [ "$wrc" != 0 ] && [ -z "$why" ]; then why="the memory watch failed with status $wrc"; fi
  ev=$(grep -F " job=$mg_job " "$SXIR_MEM_DIR/events.log" 2>/dev/null || true)
  [ -z "$peak" ] || echo "${0##*/}: $mg_job: memory peak $(awk -v b="$peak" 'BEGIN { printf "%.2f", b / 2^30 }') GB, reserved $(awk -v b="$mg_res_bytes" 'BEGIN { printf "%.2f", b / 2^30 }') GB of the $SXIR_MEM_BUDGET_GB GB budget" >&2
  rm -f "$mg_report" "$mg_report.peak"
  # The class of the command, not of this run: a rerun alone is a rerun of a heavy or light command.
  hc=$mg_plan_class
  [ "$hc" != alone ] || hc=${SXIR_MEM_CLASS:-heavy}
  # Only a completed run tells the command's peak (mg_history_note); a run that ended early tells a lower bound,
  # which plans its rerun only (SXIR_MEM_RERUN, mg_rerun_how).
  if [ -n "$peak" ] && [ -z "$why$ev" ] && [ "$rc" = 0 ]; then mg_history_note "$mg_key" "$peak" "$hc"; fi
  # A run that memguard stopped ended early, so its threads and its wall time say little of the command's: they
  # are not noted.
  ran=$(awk -v t0="$mg_t0" -v t1="$t1" 'BEGIN { w = t1 - t0; s = int(w); if (s < w) s++; printf "%d", s }')
  if [ -z "$why$ev" ]; then
    [ -z "$used" ] || mg_history_cpu "$mg_key" "$used" "${SXIR_CPU_BUDGET:-}"
    mg_history_wall "$mg_key" "$ran"
  fi
  [ -z "$mg_time_report" ] || echo "$ran" >> "$mg_time_report" || true
  case $why in
    "time limit exceeded"*)
      # Past its deadline: the job fails, and is never rerun, whatever else stopped it.
      mg_time_fail "$mg_job"
      mg_rc=77; return 0 ;;
  esac
  case "$why$ev" in *"memory reservation exceeded"*) mg_reserve_stop=1 ;; esac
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

# mg_run TAG CMD... runs CMD as a guarded job outside the queue scripts (a direct hack/gate.sh run): it
# plans and makes its reservation (mg_res_wait), runs CMD at mg_nice in a process group of its own under a
# watch, and exits with the status of mg_finish; its deadline (mg_deadline_begin) holds across its reruns. A stop
# for the job's reservation (mg_reserve_stop) reruns
# CMD as testslot.sh does (mg_rerun_how): shared with the reservation of its peak (SXIR_MEM_RERUN), or alone
# (SXIR_MEM_ALONE=1, the whole budget) when its peak needs the whole budget, unless the job is itself a rerun
# alone or runs inside a reserved job. The rerun gives up the reservation first and plans again.
mg_run() {
  local tag=$1 child rc=0 outer=${SXIR_MEM_RESERVED:-} alone0=${SXIR_MEM_ALONE:-}
  shift
  mg_tag=$tag
  while :; do
    mg_plan "$(mg_key "$@")" "$(mg_class)"
    trap 'mg_q_term=1' TERM INT HUP
    mg_res_wait "$@"
    unset SXIR_MEM_RERUN
    # Each admission starts the run time anew; a rerun carries the time it has left (mg_time_carry).
    mg_deadline_begin || { mg_res_release; exit 77; }
    mg_setup "$tag"
    trap 'mg_res_release; exit 143' TERM INT HUP
    [ -z "$mg_q_term" ] || { mg_res_release; exit 143; }
    export SXIR_MEM_RESERVED="$mg_job $$"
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
    mg_res_release
    unset SXIR_MEM_RESERVED
    if [ "$mg_reserve_stop" = 1 ] && [ -z "$alone0" ] && [ -z "$outer" ]; then
      mg_rerun_how
      mg_time_carry=$(mg_time_rerun)
      if [ "$mg_rerun_class" = alone ]; then
        SXIR_MEM_ALONE=1 alone0=1
      else
        # memguard.sh plan, a child, reads it; it is unset once the rerun has planned.
        export SXIR_MEM_RERUN=$mg_res_bytes
      fi
      continue
    fi
    break
  done
  exit "$mg_rc"
}
