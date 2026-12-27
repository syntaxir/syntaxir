# The memory budget of a job (see machine-load.md); source it, do not run it. testslot.sh and benchlock.sh
# (through .agents/scripts/lib.sh) and hack/gate.sh use it, so that every queued job and every gate run is
# guarded the same way.
#
# A job runs with hack/memguard.sh's environment: its test binaries start through memguard (go test -exec),
# and a watch (memguard watch) guards its process group. Guards and watches write what they measure to one
# ledger, SXIR_MEM_DIR/bins, so the machine's guarded work stays within SXIR_MEM_BUDGET_GB.
#
# Reservations (mg_plan, mg_res_try): before it runs, a job reserves memory and CPU threads. The memory
# reservation is the peak that the job's command reached before (the history of its command, keyed by
# mg_key), with a margin; a command without history reserves the typical peak of its kind and class of command
# (memguard.sh plan), at least SXIR_MEM_DEFAULT_FLOOR_GB (heavy) or SXIR_MEM_LIGHT_GB (light). The CPU share
# is planned from the threads that the command's last runs kept busy (the history's cpu line, memguard.sh
# plan), at most the class maximum (heavy and gate 12 threads, light 4, alone the whole CPU budget), which a
# command without such runs takes; at admission it is the threads free when fewer are free, and at least 2 (1
# when the CPU budget is 1); a job planned with SXIR_CPU_AT_PLAN=1 (each step of a gate under a step wrapper) is
# admitted only with every thread of its plan, since it keeps its share for its whole run, except as the first
# job in line once no other job takes the threads that free up (no job may pass it, or other heavy jobs wait and none
# fits in the free threads), when it starts with the free threads, at least half its plan, and a time limit grown by
# its plan over its share (mg_res_judge). A job is admitted when
# its memory reservation fits the budget and its share is at least that minimum; the threads it gets are recorded with it, and its -p and GOMAXPROCS are set within them
# (memguard.sh env). The heavy jobs together hold at most the CPU budget less SXIR_CPU_LIGHT_RESERVE threads (default
# 2), the reserve of the light jobs (the class of the admission, memguard.sh plan), even while it is idle; a light job
# takes threads from the whole budget, at least 2 even when planned with SXIR_CPU_AT_PLAN=1 (mg_res_try). Memory has a
# reserve of the light jobs too (SXIR_MEM_LIGHT_RESERVE_GB, memguard.sh plan): the heavy jobs together reserve at most
# the budget less it, and a heavy plan is at most that. The reservation is the job's cap
# (SXIR_MEM_CAP_GB): a job that passes it is stopped, its peak is kept in the history, and it reruns
# (mg_rerun_how): shared, reserving that peak with the margin of a known command, or alone with the whole
# budget when that reservation would reach the most its class may reserve shared. Admission is atomic with the job's queue slot or lock, so a waiting job holds nothing;
# a job that does not fit, in memory or in threads, takes the barrier, and another job is admitted before it only
# when that cannot delay it past its shadow time, the time by which the deadlines of the holders free what it needs
# (backfill; mg_res_judge), so that it starts by then (no starvation) while the room it cannot use yet is used. A job inside a reserved job (SXIR_MEM_RESERVED) keeps the outer reservation.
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
# line per reserved job; reserve/barrier, the job that waits first for room; reserve/history/<sha1 of the
# command key>, "<peak bytes> <key>", "class <class>", "cpu <runs>" and "wall <seconds> ..." (mg_history_note,
# mg_history_cpu, mg_history_wall;
# hack/memguard.sh reset-history forgets it); reserve/.lock (flock,
# fd 8); reports/<job> (the watch's reason and peak); events.log (one line per stop); bin/ (memguard builds);
# bins/ (the ledger).

mg_die() { echo "${0##*/}: $*" >&2; exit 1; }

# mg_lstart PID prints the start time of the process; empty when it is gone.
mg_lstart() { ps -o lstart= -p "$1" 2>/dev/null | sed 's/^ *//; s/ *$//' || true; }

# mg_alive PID [LSTART]: the process runs and, with LSTART, is the one that started then.
mg_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ "$(mg_lstart "$1")" = "$2" ]
}

# mg_ps PID... reads the state and the start time of the processes, and of this shell, with one ps: mg_ps_stat[pid]
# and mg_ps_start[pid], empty for a process that is gone. A caller that judges many records reads them all at once,
# since a ps for each would hold its lock for seconds when a hundred jobs wait. It collects the pids from the records
# first: the process of a record is older than the record, so one that ps does not show is gone. mg_ps_ok is empty when
# ps failed (it does not show this shell); the functions below then take a pid that exists for the recorded process, so
# that a failed ps drops nobody's record.
mg_ps() {
  local p st ls list=$$
  mg_ps_stat=() mg_ps_start=() mg_ps_ok=
  for p in "$@"; do
    case $p in '' | 0* | *[!0-9]*) continue ;; esac
    ! kill -0 "$p" 2>/dev/null || list=$list,$p
  done
  while read -r p st ls; do
    [ -n "$p" ] || continue
    mg_ps_stat[p]=$st mg_ps_start[p]=$ls
  done <<< "$(ps -o pid= -o stat= -o lstart= -p "$list" 2>/dev/null || true)"
  [ -z "${mg_ps_start[$$]:-}" ] || mg_ps_ok=1
}

# mg_ps_alive PID [LSTART]: as mg_alive, from the last mg_ps, which was given PID.
mg_ps_alive() {
  kill -0 "$1" 2>/dev/null || return 1
  [ -z "${2:-}" ] || [ -z "$mg_ps_ok" ] || [ "${mg_ps_start[$1]:-}" = "$2" ]
}

# mg_ps_waiting PID [LSTART]: as mg_ps_alive, and the process is not a zombie: a waiter that was killed and not yet
# reaped waits for nothing, and must not hold the order of the memory waiters.
mg_ps_waiting() {
  mg_ps_alive "$@" || return 1
  [ -n "$mg_ps_ok" ] || return 0
  case ${mg_ps_stat[$1]:-Z} in Z*) return 1 ;; esac
}

# mg_ps_stopped PID: the process is stopped (SIGSTOP, SIGTSTP from job control, or a tracer): it polls for
# nothing while it stays so, and must not hold the barrier, which would hold every other job back.
mg_ps_stopped() {
  case ${mg_ps_stat[$1]:-} in T* | t*) return 0 ;; esac
  return 1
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
mg_res_oldest=
mg_res_oldest_class=
mg_res_oldest_start=
mg_res_legacy=
mg_res_newest=0
mg_res_bytes=
mg_res_budget=
mg_res_why=
mg_res_lrsv=
mg_ps_ok=
mg_ps_stat=()
mg_ps_start=()
mg_res_refused=
mg_look_pid=
mg_look_ps=0
mg_look_try=
# The clock of the admission rule, in Unix seconds: one date at its first use and bash's SECONDS after, so that a look
# (mg_res_held), which runs every second in every waiter, starts no process for it (mg_clock).
mg_epoch0=
mg_sec0=
mg_clock() {
  [ -n "$mg_epoch0" ] || { mg_epoch0=$(date +%s) && mg_sec0=$SECONDS; } || mg_die "cannot read the clock"
  mg_clock=$((mg_epoch0 + SECONDS - mg_sec0))
}
mg_clock=
# The queue slot that the job holds while it reserves, set by the queue scripts before mg_res_try: its lane, one of
# ts-heavy and ts-light (the test slots of testslot.sh) and bl-shared and bl-light (the holders of benchlock.sh), and
# the most holders of that lane that its copy admits (mg_slot_n). Empty for a job that holds no slot (a direct gate
# run). A refused job records them (reserve/waitslot/<pid>), so that a job that passes it keeps the slot that it needs
# at its shadow time (mg_res_slot_room).
mg_slot_lane=${mg_slot_lane:-}
mg_slot_n=${mg_slot_n:-}
mg_hslot_pid=
mg_hslot_lane=
mg_hslot_n=
mg_pid_end=()
# The longest time limit of a plan, its ceiling (hack/memguard.sh plan tlim), which bounds the deadline assumed for a
# holder that records none (mg_res_assumed_end).
mg_time_ceil=28800
mg_admit_of=()
mg_admit_at=()
mg_slot_busy=0
mg_res_slot_short=
mg_cpu=
mg_cpu_max=
mg_cpu_total=
mg_dir=
mg_cap_gb=
mg_tag=
mg_reserve_stop=
mg_t0=
mg_c0=
mg_cpu_seconds=

# mg_setup TAG [timed] wires memguard and the CPU budget into the environment (hack/memguard.sh env) for the
# job TAG, with the job's reservation (mg_plan) as its SXIR_MEM_CAP_GB and its admitted share (mg_res_try) as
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
# $SXIR_AGENT_STATE/wt/train-<name>, so that a lane with the variable in its environment stays a lane.
mg_train=
if [ -n "${SXIR_TRAIN:-}" ] && [ -n "${SXIR_AGENT_STATE:-}" ]; then
  case "$(pwd -P)/" in "$(cd "$SXIR_AGENT_STATE/wt/train-$SXIR_TRAIN" 2>/dev/null && pwd -P || echo /dev/null)"/*) mg_train=1 ;; esac
fi
# The arrivals of the trains' jobs are 1 to mg_train_last, and a train's barrier counts mg_train_passes passes (see
# mg_res_try).
mg_train_last=999
mg_train_passes=999999

# mg_key ARGS...: the identity of a command for its reservation history. The words are taken as typed,
# with the paths of this repository's worktrees replaced by WT, so that every lane shares the history of a
# command, and the values of the options that name an output (--base, --summary, -o and the profiles)
# dropped, since they do not change what runs. Commands that differ in packages, tags, -run or -p have
# their own history: a command without history reserves the typical peak of its kind (memguard.sh plan).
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
# mg_cpu, is set by mg_res_try when the job is admitted.
mg_plan() {
  local out kv
  local pc=$2
  mg_key=$1; mg_plan_class=$2; mg_res_class= mg_res_lrsv= mg_time_limit=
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
      lrsv=*) mg_res_lrsv=${kv#lrsv=} ;;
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
  case "$mg_res_bytes$mg_cpu_max$mg_cpu_total$mg_res_budget${mg_res_lrsv:-0}" in *[!0-9]*) mg_die "cannot read the reservation of $1: '$out'" ;; esac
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

# mg_res_limits, mg_res_usage and mg_res_judge are the admission rule, in the variables of the caller (the locals of
# mg_res_try, which decides by it under the lock, and of mg_res_held, which only looks).
# mg_res_limits reads the settings: limit, rsv, mrsv, and rcl, the class of the admission.
# shellcheck disable=SC2034  # the caller's locals
mg_res_limits() {
  limit=${SXIR_MEM_BARRIER_BYPASS:-} rcl=${mg_res_class:-$mg_plan_class} mrsv=${mg_res_lrsv:-0}
  case $limit in *[!0-9]*) mg_die "SXIR_MEM_BARRIER_BYPASS must be a nonnegative integer or unset, not '$limit'" ;; esac
  rsv=${SXIR_CPU_LIGHT_RESERVE:-2}
  case $rsv in '' | *[!0-9]*) mg_die "SXIR_CPU_LIGHT_RESERVE must be a nonnegative integer, not '$rsv'" ;; esac
  # The reserve applies only when the heavy jobs keep at least 2 threads beside it.
  [ $((mg_cpu_total - rsv)) -ge 2 ] || rsv=0
  case $mrsv in *[!0-9]*) mrsv=0 ;; esac
}

# mg_res_none_fits FREE ROOM, for the barrier's job (this one) that waits for the threads of its plan, returns 0 when
# another heavy memory waiter than this job waits and none of them would be admitted with FREE threads and ROOM bytes:
# its recorded need of threads (reserve/waitcpu/<pid>) or its memory (reserve/waitbytes/<pid>) does not fit, or the
# backfill rule of mg_res_judge refuses it (mg_res_waiter_passes). A waiter without records (an older copy's) counts as
# one that may be admitted. Light waiters do not count: they pass the barrier within the reserves of the light jobs,
# which a heavy job cannot use. With no other heavy waiter it returns 1: a job alone in line holds nobody back by
# waiting for its plan. It reads the deadlines of the holders (mg_res_usage, in the caller).
mg_res_none_fits() {
  local d=$SXIR_MEM_DIR/reserve f wp wa wc ws c b seen=0 mg_shadow= shadowed=0
  for f in "$d"/waiters/*; do
    [ -f "$f" ] || continue
    case ${f##*/} in .* | "$$") continue ;; esac
    wp= wa= wc= ws=
    read -r wp wa wc ws < "$f" 2>/dev/null || true
    [ "$wc" = heavy ] || continue
    c= b=
    { read -r c < "$d/waitcpu/$wp"; } 2>/dev/null || true
    { read -r b < "$d/waitbytes/$wp"; } 2>/dev/null || true
    case $c$b in '' | *[!0-9]*) return 1 ;; esac
    if [ "$c" -le "$1" ] && [ "$b" -le "$2" ]; then
      if [ "$shadowed" = 0 ]; then
        mg_clock
        mg_res_shadow "$mg_res_bytes" "$mg_cpu_max" heavy
        shadowed=1
      fi
      ! mg_res_waiter_passes "$wp" "$ws" "$b" "$1" || return 1
    fi
    seen=1
  done
  [ "$seen" = 1 ]
}

# mg_res_waiter_passes PID START BYTES FREE returns 0 when the backfill rule of mg_res_judge would let the heavy waiter
# PID (of the START, which needs BYTES) pass this job, the barrier's job, which waits for the threads of its plan
# (mg_res_bytes and mg_cpu_max; its shadow time mg_shadow, of mg_res_shadow): when the waiter ends by the shadow time
# (what it has left of its time limit, reserve/waittime/<pid>, "<seconds or none> <threads of its plan> <start>"), or
# when this job fits then beside it, with the threads it would take (those of its plan, at most FREE), and the slot of
# its queue (reserve/waitslot/<pid>) leaves this job one of its own lane then. With no shadow time only the slot counts,
# as in mg_res_slot_room. A waiter without a time record of its process (an older copy's) counts as one that passes.
mg_res_waiter_passes() {
  local d=$SXIR_MEM_DIR/reserve left= max= ts= l= n= ss= end= take
  { read -r left max ts < "$d/waittime/$1"; } 2>/dev/null || true
  [ -n "$ts" ] && [ "$ts" = "$2" ] || return 0
  if [ -n "$mg_shadow" ]; then
    case $left in none) ;; '' | *[!0-9]*) return 0 ;; *) end=$((mg_clock + left)) ;; esac
    case $max in '' | *[!0-9]*) return 0 ;; esac
    [ -z "$end" ] || [ "$end" -gt "$mg_shadow" ] || return 0
    take=$max; [ "$take" -le "$4" ] || take=$4
    mg_res_head_fits "$mg_res_bytes" "$mg_cpu_max" heavy "$3" "$take" 0 "$mg_shadow" || return 1
  fi
  # The slot counts with no shadow time too (mg_res_slot_room): then the holders that have a deadline hold it.
  [ -n "$mg_slot_lane" ] || return 0
  { read -r l n ss < "$d/waitslot/$1"; } 2>/dev/null || true
  [ "$ss" = "$2" ] && [ "$l" = "$mg_slot_lane" ] || return 0
  case $mg_slot_n in '' | *[!0-9]*) return 0 ;; esac
  mg_res_slot_busy "$mg_slot_lane" "$mg_shadow"
  [ $((mg_slot_busy + 1)) -lt "$mg_slot_n" ]
}

# mg_res_train_guard ADDL returns 0 when this job (mg_res_bytes, the threads it would take, want, light when ADDL is 1)
# may pass while a landing train's job holds the barrier: when no job of a train that waits before it starts later or
# gets less for it. The jobs it guards are the waiters of an arrival up to mg_train_last that came before this job (a
# train's job thus never holds back one that came before it; a job of no train, or one without a place yet, comes
# after them all) and are waiting: neither gone, a zombie, nor stopped (mg_ps_waiting, mg_ps_stopped of the last
# mg_ps), as in mg_res_order. Each counts with its memory (reserve/waitbytes), the threads of its plan (reserve/waittime,
# at most the heavy jobs' part), not the fewer threads that a train's job first in line may start with (mg_res_judge),
# and the time it has left of its limit (reserve/waittime; none for a job without a limit).
# Their start times are planned in arrival order, as the train serves them: each starts at the earliest time at
# which it delays none of the jobs planned before it (mg_res_train_fits): it fits beside the holders that still hold
# then and the jobs planned before it that still run then, which end at their start plus the time they have left,
# and keeps fitting at each later start of those before it ends. A job that does not fit beside the ones before it
# thus starts when enough of them end, and a later job that fits in a gap before an earlier one starts there, as the
# queue lets it backfill. This job
# passes when, at the start of each of them that comes before its own deadline (mg_res_end), it fits beside the
# holders that still hold then and all the planned jobs that run then, that one included, together, and leaves those
# of them that queue in its own lane their slots then (mg_res_slot_busy). The room each of them would get by its start
# then stays its, since holders only leave as time goes on and every later pass is judged beside this one. It returns
# 1 when the start of one of them is not known (it needs a holder without a known deadline to end, or a job before it that
# has no limit, or it must run alone), and nothing passes then. mg_shadow is the start of the first of them (the
# barrier's job, whose slot mg_res_slot_room checks at that time) when this job passes, the start that refused it
# when one did, and empty when no start is known.
mg_res_train_guard() {
  local d=$SXIR_MEM_DIR/reserve f wp wa wc ws b c left max ts heavy l n ss own= i t e lo first=
  local -a ra rb rc rl rt rs re cand
  heavy=$((mg_cpu_total - rsv))
  mg_shadow=
  { read -r _ own _ < "$d/waiters/$$"; } 2>/dev/null || true
  case $own in '' | *[!0-9]*) own= ;; esac
  # The guarded jobs, by arrival.
  local rows=()
  for f in "$d"/waiters/*; do
    [ -f "$f" ] || continue
    case ${f##*/} in .*) continue ;; esac
    wp= wa= wc= ws=
    { read -r wp wa wc ws < "$f"; } 2>/dev/null || true
    case $wa in '' | *[!0-9]*) continue ;; esac
    [ "$wa" -le "$mg_train_last" ] && [ "$wp" != $$ ] || continue
    [ -z "$own" ] || [ "$wa" -lt "$own" ] || continue
    mg_ps_waiting "$wp" "$ws" && ! mg_ps_stopped "$wp" || continue
    case $wc in heavy | light) ;; *) return 1 ;; esac
    b= c= left= max= ts=
    { read -r b < "$d/waitbytes/$wp"; } 2>/dev/null || true
    case $b in '' | *[!0-9]*) b=$((mg_res_budget - mrsv)) ;; esac
    { read -r left max ts < "$d/waittime/$wp"; } 2>/dev/null || true
    if [ -n "$ts" ] && [ "$ts" = "$ws" ]; then c=$max; else c=; left=; { read -r c < "$d/waitcpu/$wp"; } 2>/dev/null || true; fi
    case $c in '' | *[!0-9]*) c=$heavy ;; esac
    [ "$c" -le "$heavy" ] || c=$heavy
    case $left in '' | none | *[!0-9]*) left=- ;; esac
    l=0
    if [ -n "$mg_slot_lane" ]; then
      ss=
      { read -r l n ss < "$d/waitslot/$wp"; } 2>/dev/null || true
      if [ "$ss" = "$ws" ] && [ "$l" = "$mg_slot_lane" ]; then l=1; else l=0; fi
    fi
    rows+=("$wa $b $c $left $l $wc")
  done
  [ ${#rows[@]} -gt 0 ] || return 0
  n=0
  while read -r wa b c left l wc; do
    [ -n "$wa" ] || continue
    rb[n]=$b rc[n]=$c rl[n]=$left rs[n]=$l ra[n]=$wc n=$((n + 1))
  done < <(printf '%s\n' "${rows[@]}" | sort -n)
  # Plan the starts in arrival order: each at its earliest start that delays none of the jobs before it.
  lo=$mg_clock
  for ((i = 0; i < n; i++)); do
    cand=("$lo")
    for e in ${mg_hold_end[@]+"${mg_hold_end[@]}"} ${re[@]+"${re[@]}"}; do
      [ -n "$e" ] && [ "$e" != - ] && [ "$e" -gt "$lo" ] && cand+=("$e")
    done
    rt[i]=
    for t in $(printf '%s\n' "${cand[@]}" | sort -nu); do
      mg_res_train_fits "$i" "$t" && { rt[i]=$t; break; }
    done
    [ -n "${rt[i]}" ] || return 1
    if [ "${rl[i]}" = - ]; then re[i]=-; else re[i]=$((rt[i] + rl[i])); fi
  done
  first=${rt[0]}
  # Judge this job at each start before its deadline.
  mg_res_end
  for ((i = 0; i < n; i++)); do
    t=${rt[i]}
    [ -z "$mg_end" ] || [ "$mg_end" -gt "$t" ] || continue
    mg_res_train_running "$n" "$t"
    if ! mg_res_head_fits "$mg_run_bytes" "$mg_run_cpus" heavy "$mg_res_bytes" "$want" "$1" "$t"; then mg_shadow=$t; return 1; fi
    if [ "$mg_run_slots" -gt 0 ]; then
      mg_res_slot_busy "$mg_slot_lane" "$t"
      if [ $((mg_slot_busy + 1 + mg_run_slots)) -gt "${mg_slot_n:-1}" ]; then mg_shadow=$t; return 1; fi
    fi
  done
  mg_shadow=$first
  return 0
}

# mg_res_train_fits I AT tells whether the job I that mg_res_train_guard plans can start at the time AT: it fits
# (mg_res_head_fits) beside the holders that still hold then and the jobs planned before it that run then, and, at
# the start of each of those jobs that comes later, before its own end (rl), beside the ones that run then, so that
# it delays none of them. Their starts are the only times at which what runs grows: holders only leave.
mg_res_train_fits() {
  local i=$1 t=$2 j p end=-
  [ "${rl[i]}" = - ] || end=$((t + rl[i]))
  for p in "$t" $(for ((j = 0; j < i; j++)); do echo "${rt[j]}"; done | sort -nu); do
    [ "$p" -ge "$t" ] || continue
    [ "$end" = - ] || [ "$p" -lt "$end" ] || continue
    mg_res_train_running "$i" "$p"
    mg_res_head_fits "${rb[i]}" "${rc[i]}" "${ra[i]}" "$mg_run_bytes" "$mg_run_cpus" 0 "$p" || return 1
  done
  return 0
}

# mg_res_train_running N AT sets mg_run_bytes, mg_run_cpus and mg_run_slots to the memory, the threads and the slots of
# this job's lane of the first N jobs that mg_res_train_guard planned (its arrays rb, rc, rs, rt and re) that run at
# the time AT: started by then, and not ended (an end of - is none).
mg_res_train_running() {
  local k
  mg_run_bytes=0 mg_run_cpus=0 mg_run_slots=0
  for ((k = 0; k < $1; k++)); do
    [ -n "${rt[k]:-}" ] && [ "${rt[k]}" -le "$2" ] || continue
    [ "${re[k]}" = - ] || [ "${re[k]}" -gt "$2" ] || continue
    mg_run_bytes=$((mg_run_bytes + rb[k])) mg_run_cpus=$((mg_run_cpus + rc[k])) mg_run_slots=$((mg_run_slots + rs[k]))
  done
}

# mg_res_snap, under the reservation lock, reads the processes of the holders, the waiters and the barrier (mg_ps).
# The records change only under the lock, so the reading serves until it is released.
mg_res_snap() {
  local d=$SXIR_MEM_DIR/reserve f p pids=()
  for f in "$d"/holders/* "$d"/waiters/* "$d/barrier"; do
    [ -f "$f" ] || continue
    p=
    { read -r p _ < "$f"; } 2>/dev/null || true
    pids+=("$p")
  done
  mg_ps ${pids[@]+"${pids[@]}"}
}

# mg_res_usage locked|look adds up the reservations of the live holders: used and lused bytes, cpus and lcpus threads (all,
# and the light ones'). With locked (after mg_res_snap) it removes the records of the dead, and the times of holders that
# have no record (reserve/times/<pid> of a holder that an older copy removed); a look takes a pid that exists for the
# holder. It also lists the holders for the shadow time of the barrier (mg_res_shadow): mg_hold_end, the deadline of
# each (reserve/times/<pid>, written at its admission, empty for a job without a limit; when it has no record of its
# own, the deadline assumed for it, mg_res_assumed_end, and empty when that has passed too), with mg_hold_bytes, mg_hold_cpus and
# mg_hold_light, and mg_pid_end, the deadline of each by its pid ("none" for none).
# The start in a holder record (and in the ledger) is the process
# start (ps lstart), which tells the process from a later one with its pid; it includes the time the job waited in the
# queue, so it is no run time: the admission and the deadline come from reserve/times only.
mg_res_usage() {
  local d=$SXIR_MEM_DIR/reserve f p r c tg cl st ta te ts i=0
  used=0 lused=0 cpus=0 lcpus=0
  mg_hold_end=() mg_hold_bytes=() mg_hold_cpus=() mg_hold_light=() mg_pid_end=()
  for f in "$d"/holders/*; do
    [ -f "$f" ] || continue
    p= r= c= tg= cl= st=
    { read -r p r c tg cl st < "$f"; } 2>/dev/null || true
    if [ "$1" = look ]; then
      # The holder may have ended since the glob, and its record gone.
      [ -n "$c" ] && kill -0 "$p" 2>/dev/null || continue
    elif [ -z "$p" ] || ! mg_ps_alive "$p" "$st"; then
      rm -f "$f" "$d/times/${f##*/}"
      continue
    fi
    used=$((used + r)) cpus=$((cpus + c))
    [ "$cl" != light ] || lcpus=$((lcpus + c)) lused=$((lused + r))
    ta= te= ts=
    { read -r ta te ts < "$d/times/$p"; } 2>/dev/null || true
    # A record of its own with the deadline 0 is a job of this file without a limit, which no deadline bounds.
    if [ -n "$ts" ] && [ "$ts" = "$st" ]; then
      case $te in '' | 0 | *[!0-9]*) te= ;; esac
    else
      te=
      mg_res_assumed_end "$f" "$p" "$st $r"
    fi
    mg_hold_end[i]=$te mg_hold_bytes[i]=$r mg_hold_cpus[i]=$c mg_hold_light[i]=0 mg_pid_end[p]=${te:-none}
    [ "$cl" != light ] || mg_hold_light[i]=1
    i=$((i + 1))
  done
  if [ "$1" = locked ]; then
    for f in "$d"/times/*; do
      [ -f "$f" ] || continue
      case ${f##*/} in .*) continue ;; esac
      [ -f "$d/holders/${f##*/}" ] || rm -f "$f"
    done
  fi
}

# mg_res_assumed_end RECORD PID KEY sets te, for a holder that records no deadline of its own (reserve/times/<pid>), to the
# deadline that it is assumed to have: its admission, the time its holder RECORD was written (once, at its admission or
# its rerun's, by every copy of this file), plus the longest time limit of a plan (mg_time_ceil). A holder of an
# earlier copy, which records no times, has a deadline that its own watch keeps, the limit of its plan from its
# admission, so that it ends by then; only a limit that the job declares longer (SXIR_TIME_LIMIT), a floor raised
# past the ceiling (SXIR_TIME_FLOOR_S), a limit that grows for a share below its plan (mg_res_try), and a copy older
# than the time limits, whose jobs have none, may outlast the assumption. Such a holder, alive past its assumed deadline,
# has none again (te empty), so that the barrier's job waits for its end as for an unknown one. Without it, the
# barrier's job that needs such a holder to end would have no shadow time, and the jobs that pass it as they fit
# could keep it waiting for as long as they keep coming. The admission is read once for the holder's reservation (its
# PID, and a KEY of its start and bytes, which a rerun's admission changes, as it reserves more than it passed), so
# that a look starts no process for it after the first.
mg_res_assumed_end() {
  local m
  if [ "${mg_admit_of[$2]:-}" = "$3" ]; then
    m=${mg_admit_at[$2]}
  else
    m=$(stat -c %Y "$1" 2>/dev/null || stat -f %m "$1" 2>/dev/null || true)
    case $m in '' | *[!0-9]*) return 0 ;; esac
    mg_admit_of[$2]=$3 mg_admit_at[$2]=$m
  fi
  te=$((m + mg_time_ceil))
  mg_clock
  [ "$te" -gt "$mg_clock" ] || te=
}

# mg_res_head_fits BYTES THREADS CLASS ADDB ADDC ADDL AT returns 0 when the barrier's job (its memory BYTES, the THREADS
# it needs and its CLASS) fits beside the holders that still hold at the time AT (those without a deadline, or with
# one after AT) and a job of ADDB bytes and ADDC threads (light when ADDL is 1) that holds then too; AT empty is the
# end of every holder with a deadline. It applies the rule of mg_res_judge as the barrier's job would, with the
# reserves of the light jobs taken as full: light jobs that fit in them pass a heavy barrier (mg_res_judge), so a
# heavy barrier's job counts with them. A job that would fit on no machine (an older copy planned it past the heavy
# jobs' part) fits once no holder is left, as it then waits for a machine without reservations.
mg_res_head_fits() {
  local hb=$1 hn=$2 hc=$3 u=$4 c=$5 lu=0 lc=0 at=$7 i n=0 e lb lt
  [ "$6" != 1 ] || lu=$4 lc=$5
  for i in ${mg_hold_end[@]+"${!mg_hold_end[@]}"}; do
    e=${mg_hold_end[i]}
    [ -z "$e" ] || { [ -n "$at" ] && [ "$e" -gt "$at" ]; } || continue
    n=$((n + 1)) u=$((u + mg_hold_bytes[i])) c=$((c + mg_hold_cpus[i]))
    [ "${mg_hold_light[i]}" != 1 ] || lu=$((lu + mg_hold_bytes[i])) lc=$((lc + mg_hold_cpus[i]))
  done
  [ "$n" -gt 0 ] || [ "$4" -gt 0 ] || return 0
  if [ "$hc" = light ]; then
    [ $((u + hb)) -le "$mg_res_budget" ] && [ $((mg_cpu_total - c)) -ge "$hn" ]
    return
  fi
  lb=$lu; [ "$lb" -ge "$mrsv" ] || lb=$mrsv
  lt=$lc; [ "$lt" -ge "$rsv" ] || lt=$rsv
  [ $((u - lu + hb)) -le $((mg_res_budget - mrsv)) ] && [ $((u - lu + lb + hb)) -le "$mg_res_budget" ] \
    && [ $((mg_cpu_total - rsv - (c - lc))) -ge "$hn" ] && [ $((mg_cpu_total - (c - lc) - lt)) -ge "$hn" ]
}

# mg_res_shadow BYTES THREADS CLASS sets mg_shadow to the shadow time of the barrier's job: the earliest time, now or
# a deadline of a holder, at which it fits (mg_res_head_fits) once the holders whose deadlines have come have ended.
# The deadlines are kept (the watch stops a job at its deadline, and that of an earlier copy by the deadline assumed
# for it, mg_res_assumed_end), so the barrier's job can start by then, whatever else happens, as long as no job
# admitted meanwhile holds what it needs then (mg_res_judge). mg_shadow is empty when the job needs a holder without
# a deadline to end (one that outlived the deadline assumed for it), so that no time is known.
mg_res_shadow() {
  local i e
  mg_shadow=
  if mg_res_head_fits "$1" "$2" "$3" 0 0 0 "$mg_clock"; then mg_shadow=$mg_clock; return 0; fi
  for i in ${mg_hold_end[@]+"${!mg_hold_end[@]}"}; do
    e=${mg_hold_end[i]}
    [ -n "$e" ] && [ "$e" -gt "$mg_clock" ] || continue
    [ -z "$mg_shadow" ] || [ "$e" -lt "$mg_shadow" ] || continue
    ! mg_res_head_fits "$1" "$2" "$3" 0 0 0 "$e" || mg_shadow=$e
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
  mg_end=$((mg_clock + r)) mg_left=$r
}

# mg_res_head_slot BPID CLASS sets mg_hslot_lane and mg_hslot_n, the lane of the queue slot that the waiter BPID (of
# the CLASS) needs and the most holders of it that its copy admits: what it recorded (reserve/waitslot/<pid>, when the
# start in it is that of the waiter), or, for a waiter of an earlier copy, which records none, the lane of its script
# (the first word of its command, or the second after a shell; a ps, once for each waiter) with the default counts of
# those copies: the test slots of slots/count before the current copies first rewrote it (slots/count.earlier), 1 light
# test slot, one shared holder of benchlock.sh per six CPUs (from 1 to 3) and 1 light one. An earlier copy reads its
# counts when it starts. A count that it read from its environment above these only lets the waiter start sooner than
# this rule plans; one below them (in practice a BENCHLOCK_SHARED below the default) is not kept. A waiter of no queue
# script holds no slot (lane none).
mg_res_head_slot() {
  local l= n= ws= cmd w1= w2= script st=${sxir_state:-${SXIR_AGENT_STATE:-}} c hs
  hs=${mg_ps_start[$1]:-}
  [ -n "$hs" ] || [ "$1" != "$mg_res_oldest" ] || hs=$mg_res_oldest_start
  # The answer is kept for the process (its pid and start), which a new head of the same pid is not.
  [ "$mg_hslot_pid" != "$1 $hs" ] || return 0
  { read -r l n ws < "$SXIR_MEM_DIR/reserve/waitslot/$1"; } 2>/dev/null || true
  # A record of another process of the pid (an earlier copy leaves a dead waiter's behind) does not count.
  [ -n "$ws" ] && [ "$ws" = "$hs" ] || l=
  case $l:$n in
    none:* | ts-heavy:[1-9]* | ts-light:[1-9]* | bl-shared:[1-9]* | bl-light:[1-9]*) case $n in *[!0-9]*) l=none ;; esac ;;
    *)
      # The script is the first word of the command, or the second after a shell (bash script args).
      cmd=$(ps -o command= -p "$1" 2>/dev/null || true)
      # Without its command (a failed ps, or a process that just ended) the waiter keeps the slot of this job's lane,
      # and the answer is not kept, so that the next look reads the command again.
      if [ -z "$cmd" ]; then
        mg_hslot_pid= mg_hslot_lane=${mg_slot_lane:-none} mg_hslot_n=1
        return 0
      fi
      read -r w1 w2 _ <<< "$cmd"
      script=$w1
      case ${w1##*/} in bash | sh | zsh | -bash) script=$w2 ;; esac
      case ${script##*/} in
        testslot.sh)
          l=ts-light n=1
          if [ "$2" != light ]; then
            l=ts-heavy n=
            { read -r n < "$st/slots/count.earlier"; } 2>/dev/null || { read -r n < "$st/slots/count"; } 2>/dev/null || true
            case $n in '' | *[!0-9]* | 0*) n=1 ;; esac
          fi
          ;;
        benchlock.sh)
          l=bl-light n=1
          if [ "$2" != light ]; then
            c=${SXIR_CPU_COUNT:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 6)}
            case $c in '' | *[!0-9]*) c=6 ;; esac
            l=bl-shared n=$((c / 6)); [ "$n" -ge 1 ] || n=1; [ "$n" -le 3 ] || n=3
          fi
          ;;
        *) l=none n=0 ;;
      esac
      ;;
  esac
  mg_hslot_pid="$1 $hs" mg_hslot_lane=$l mg_hslot_n=$n
}

# mg_res_slot_busy LANE AT sets mg_slot_busy to the holders of the queue slots of LANE that still hold at the time AT: each live one
# whose deadline (mg_pid_end, of mg_res_usage) is none or after AT, or that holds no reservation of its own (a job
# inside a reserved one). With no AT (no shadow time is known), it counts the holders that have a deadline: the
# barrier's job waits for the others to end in any case. This job is left out. The test slots are slots/<i> of the state directory (the light ones
# numbered past 1000), and the holders of benchlock.sh are benchlock/shared/<tag>.<pid> ("light." for the light ones).
mg_res_slot_busy() {
  local st=${sxir_state:-${SXIR_AGENT_STATE:-}} s i p e n=0 t
  mg_slot_busy=0
  [ -n "$st" ] || return 0
  case $1 in
    ts-*)
      for s in "$st"/slots/*; do
        [ -d "$s" ] || continue
        i=${s##*/}
        case $i in '' | *[!0-9]*) continue ;; esac
        if [ "$1" = ts-heavy ]; then [ "$((10#$i))" -le 1000 ] || continue; else [ "$((10#$i))" -gt 1000 ] || continue; fi
        p=
        { read -r p < "$s/pid"; } 2>/dev/null || true
        case $p in '' | *[!0-9]*) continue ;; esac
        [ "$p" != $$ ] && kill -0 "$p" 2>/dev/null || continue
        e=${mg_pid_end[p]:-none}
        if [ -z "$2" ]; then [ "$e" != none ] || continue; else [ "$e" = none ] || [ "$e" -gt "$2" ] || continue; fi
        n=$((n + 1))
      done
      ;;
    bl-*)
      for s in "$st"/benchlock/shared/*; do
        [ -f "$s" ] || continue
        case ${s##*/} in light.*) [ "$1" = bl-light ] || continue ;; *) [ "$1" = bl-shared ] || continue ;; esac
        t= p=
        { read -r t p _ < "$s"; } 2>/dev/null || true
        case $p in '' | *[!0-9]*) continue ;; esac
        [ "$p" != $$ ] && kill -0 "$p" 2>/dev/null || continue
        e=${mg_pid_end[p]:-none}
        if [ -z "$2" ]; then [ "$e" != none ] || continue; else [ "$e" = none ] || [ "$e" -gt "$2" ] || continue; fi
        n=$((n + 1))
      done
      ;;
  esac
  mg_slot_busy=$n
}

# mg_res_slot_room BPID CLASS returns 0 when this job, if it passes the barrier's job BPID (of the CLASS), leaves it a
# queue slot at its shadow time (mg_shadow): when the two need slots of different lanes, when this job ends by then
# (mg_end), or when the holders of the lane that still hold then, this job among them, are fewer than the slots that
# the barrier's job may count. Without a shadow time, this job and the holders of the lane that have a deadline must
# be fewer than those slots (mg_res_slot_busy). A barrier's job that cannot get a slot would never even try its reservation, and the
# shadow time would be no bound.
mg_res_slot_room() {
  [ -n "$mg_slot_lane" ] || return 0
  mg_res_head_slot "$1" "$2"
  [ "$mg_hslot_lane" = "$mg_slot_lane" ] || return 0
  [ -z "$mg_shadow" ] || [ -z "$mg_end" ] || [ "$mg_end" -gt "$mg_shadow" ] || return 0
  mg_res_slot_busy "$mg_slot_lane" "$mg_shadow"
  [ $((mg_slot_busy + 1)) -lt "$mg_hslot_n" ]
}

# mg_res_judge applies the rule to the usage and to the order of the waiters (mg_res_oldest and mg_res_legacy, with
# mg_res_oldest_class and mg_res_oldest_train): other is 1 when another job has the barrier (bpid, of the class bclass, passed bypassed
# times), fits when this job fits beside the reservations with want threads (at least need), inrsv when it
# fits in the reserves of the light jobs, and held when it must wait for the barrier: when no pass is allowed, or the
# backfill rule refuses (backfill 0): the barrier's job can start at mg_shadow (mg_res_shadow), this job would end at
# mg_end (mg_res_end, empty for no limit), and it passes only when mg_end comes by mg_shadow or the barrier's job
# still fits at mg_shadow beside it (mg_res_head_fits). Without a shadow time (a holder the barrier's job needs has
# no deadline), a job that fits passes unless it would take the slot of its queue that the barrier's job needs
# (mg_res_slot_room).
mg_res_judge() {
  local d=$SXIR_MEM_DIR/reserve sp= sn= bbytes= bneed= hfree=0 ownpasses=0 hb= hn= addl=0
  other=0 bpid= bclass= bypassed=0 fits=0 inrsv=0 held=0 atplan_waived=0 backfill=1 mg_shadow= mg_end= mg_res_slot_short=
  if [ "${mg_res_oldest:-}" = "$$" ]; then
    { read -r sp sn < "$d/barrier.passes"; } 2>/dev/null || true
    case ${sn:-} in '' | *[!0-9]*) sn=0 ;; esac
    [ "${sp:-}" != "$$" ] || ownpasses=$sn
    sp= sn=
  fi
  if [ -n "$mg_res_legacy" ] && [ "$mg_res_legacy" != "$$" ]; then other=1 bpid=$mg_res_legacy
  elif [ -n "$mg_res_oldest" ] && [ "$mg_res_oldest" != "$$" ] && { [ -z "$mg_train" ] || [ -n "$mg_res_oldest_train" ]; }; then
    other=1 bpid=$mg_res_oldest bclass=$mg_res_oldest_class
    { read -r sp sn < "$d/barrier.passes"; } 2>/dev/null || true
    case ${sn:-} in '' | *[!0-9]*) sn=0 ;; esac
    [ "${sp:-}" != "$bpid" ] || bypassed=$sn
  fi
  free=$((mg_cpu_total - cpus))
  # The CPU reserve of the light jobs (SXIR_CPU_LIGHT_RESERVE threads, default 2): the heavy jobs together hold at
  # most the budget less the reserve, even while the reserve is idle, so that a light job always finds threads
  # once the light jobs before it end. A light job takes threads from the whole budget.
  if [ "$rcl" = heavy ] && [ $((mg_cpu_total - rsv - (cpus - lcpus))) -lt "$free" ]; then
    free=$((mg_cpu_total - rsv - (cpus - lcpus)))
    # Holders of an older copy of this file may hold more than the heavy jobs' part.
    [ "$free" -ge 0 ] || free=0
  fi
  want=$mg_cpu_max; [ "$want" -le "$free" ] || want=$free
  need=2; [ "$mg_cpu_total" -ge 2 ] || need=1
  # A job planned with SXIR_CPU_AT_PLAN=1 is admitted only with every thread of its plan (mg_cpu_max, at most the
  # budget): it keeps its share for its whole run, so it waits for the threads rather than starting with fewer.
  # A light job is short and is admitted with the minimum, so that the reserve admits it.
  # The job that holds the barrier is not held to its plan once no other job takes the threads that free up: when it
  # is a train's (a pass is judged against the threads of its plan, mg_res_train_guard, so none takes them), when
  # SXIR_MEM_BARRIER_BYPASS passes are used up, or when no heavy waiter fits in the
  # heavy jobs' free threads and memory, or that fits is refused by the backfill rule, while some do wait
  # (mg_res_none_fits), so that no job the rule admits will take the threads. Waiting for
  # all of its plan would leave the threads idle until enough holders end, and a long holder (another step of its own
  # gate) can hold them for hours. It starts with the free threads instead, at least half its plan (rounded up), and
  # its share bounds it as any job's does; its time limit grows by its plan over its share (mg_res_try). A job that must run alone (a rerun after its reservation
  # stopped it, or a timed run) always waits for its plan.
  if [ "${mg_cpu_at_plan:-}" = 1 ] && [ "$rcl" != light ] && [ "$mg_cpu_max" -gt "$need" ]; then
    if [ "$rcl" = heavy ] && [ "$mg_plan_class" = heavy ] && [ "$other" = 0 ] && [ "$mg_res_oldest" = "$$" ] \
      && { [ -n "$mg_res_oldest_train" ] || { [ -n "$limit" ] && [ "$ownpasses" -ge "$limit" ]; } \
        || mg_res_none_fits "$free" $((mg_res_budget - mrsv - (used - lused))); }; then
      atplan_waived=1
      need=$(( (mg_cpu_max + 1) / 2 )); [ "$need" -ge 2 ] || need=2
    else
      need=$mg_cpu_max
    fi
  fi
  # The memory reserve of the light jobs (mrsv, memguard.sh plan: SXIR_MEM_LIGHT_RESERVE_GB, default
  # SXIR_MEM_LIGHT_GB times SXIR_LIGHT_SLOTS): the heavy jobs together reserve at most the budget less the reserve,
  # even while it is idle, as with the CPU reserve. A light job reserves from the whole budget.
  # A light job that a heavy barrier would hold back passes it without counting a pass when it fits in both
  # reserves beside the light holders: its memory within the memory reserve (lused + its bytes <= mrsv, and the
  # budget), its threads within the CPU reserve. The barrier's job is heavy and can never take a reserved thread or
  # reserved memory, so the pass costs it nothing, whether it waits for threads or for memory. Holders of an older
  # copy of this file do not keep the memory reserve, so a heavy one may hold part of it; the budget check bounds
  # the pass then. The pass must not keep the barrier's job from ever starting, so it needs one of two things:
  # - The barrier's job can start within the heavy jobs' part: its memory (reserve/waitbytes/<pid>, written with
  #   its waiter record) is at most the budget less the reserve. An older copy plans a heavy job without history at
  #   the whole budget, or records no memory at all; such a job waits for a machine without reservations, which a
  #   stream of light jobs would never leave.
  # - The barrier's job waits for threads now: the heavy jobs' free threads are fewer than the threads it needs
  #   (reserve/waitcpu/<pid>; for a copy that records none, all of the heavy jobs' threads, so that any heavy holder
  #   with a thread counts). It cannot start before heavy holders end, and once their threads are free, this
  #   condition no longer holds: the light jobs then pass it only by the backfill rule below, which keeps its
  #   shadow time, so it starts once the light jobs that passed it end, whatever its memory.
  # Without either, the barrier is passed only by the backfill rule.
  if [ "$other" = 1 ] && [ "$bclass" = heavy ]; then
    { read -r bbytes < "$d/waitbytes/$bpid"; } 2>/dev/null || true
    case $bbytes in *[!0-9]*) bbytes= ;; esac
    { read -r bneed < "$d/waitcpu/$bpid"; } 2>/dev/null || true
    case $bneed in '' | *[!0-9]*) bneed=$((mg_cpu_total - rsv)) ;; esac
    hfree=$((mg_cpu_total - rsv - (cpus - lcpus)))
  fi
  if [ "$other" = 1 ] && [ "$rcl" = light ] && [ "$bclass" = heavy ] \
    && { { [ -n "$bbytes" ] && [ "$bbytes" -le $((mg_res_budget - mrsv)) ]; } || [ "$hfree" -lt "$bneed" ]; } \
    && [ $((lused + mg_res_bytes)) -le "$mrsv" ] && [ $((used + mg_res_bytes)) -le "$mg_res_budget" ] \
    && [ $((rsv - lcpus)) -ge "$need" ]; then
    inrsv=1
    want=$((rsv - lcpus)); [ "$want" -le "$mg_cpu_max" ] || want=$mg_cpu_max
  fi
  if [ $((used + mg_res_bytes)) -le "$mg_res_budget" ] && [ "$want" -ge "$need" ] \
    && { [ "$rcl" != heavy ] || [ $((used - lused + mg_res_bytes)) -le $((mg_res_budget - mrsv)) ]; }; then fits=1; fi
  # Backfill: a job that fits passes a heavy or light barrier of another job when it cannot delay the barrier's job
  # past its shadow time (mg_res_shadow), the time by which the deadlines of the holders free what the barrier's job
  # needs: when this job ends by then (its deadline, mg_res_end, is no later), or when the barrier's job fits at that
  # time beside this job too. Each job admitted so keeps the shadow time where it was, so the barrier's job starts by
  # it however many pass. With no shadow time (the barrier's job needs a holder without a known deadline to end), the job
  # passes unless it would take the barrier's job's slot (below): the wait of the barrier's job is then bounded by that holder's end and the longest deadline that was set
  # before it, past which the shadow time is known. While a landing train's job holds the barrier, every waiting job
  # of a train that came before this one is kept from delay or loss in place of the barrier's job alone, with the
  # threads of its plan, at its start planned in arrival order (mg_res_train_guard), and with a start unknown for any
  # of them no job passes. A light job in the reserve passes
  # without the rule (above); an exclusive job ignores the barrier. reserve/barrier.passes counts the passes, and
  # SXIR_MEM_BARRIER_BYPASS, when set, is the most there may be, except past a train's job, which the passes cannot delay. The queue slots count too (mg_res_slot_room): a job that passes may not take the slot
  # that the barrier's job needs in the same lane at its shadow time.
  if [ "$other" = 1 ] && [ "$inrsv" = 0 ] && [ "$mg_plan_class" != exclusive ] && [ "$fits" = 1 ] \
    && { [ "$bclass" = heavy ] || [ "$bclass" = light ]; } \
    && { [ -n "$mg_res_oldest_train" ] || [ -z "$limit" ] || [ "$bypassed" -lt "$limit" ]; }; then
    { read -r hb < "$d/waitbytes/$bpid"; } 2>/dev/null || true
    { read -r hn < "$d/waitcpu/$bpid"; } 2>/dev/null || true
    # A waiter of an older copy that records neither waits as the most its class may reserve.
    case $hb in '' | *[!0-9]*) hb=$mg_res_budget; [ "$bclass" = light ] || hb=$((mg_res_budget - mrsv)) ;; esac
    case $hn in '' | *[!0-9]*) hn=$mg_cpu_total; [ "$bclass" = light ] || hn=$((mg_cpu_total - rsv)) ;; esac
    mg_clock
    [ "$rcl" != light ] || addl=1
    if [ -n "$mg_res_oldest_train" ]; then
      # A train's job goes first, and so does every other job of a train that waits (mg_res_train_guard).
      mg_res_train_guard "$addl" || backfill=0
    else
      mg_res_shadow "$hb" "$hn" "$bclass"
      if [ -n "$mg_shadow" ]; then
        mg_res_end
        if { [ -z "$mg_end" ] || [ "$mg_end" -gt "$mg_shadow" ]; } \
          && ! mg_res_head_fits "$hb" "$hn" "$bclass" "$mg_res_bytes" "$want" "$addl" "$mg_shadow"; then
          backfill=0
        fi
      fi
    fi
    [ "$backfill" = 0 ] || mg_res_slot_room "$bpid" "$bclass" || backfill=0 mg_res_slot_short=1
  else
    backfill=0
  fi
  if [ "$other" = 1 ] && [ "$inrsv" = 0 ] && [ "$mg_plan_class" != exclusive ] && [ "$backfill" = 0 ]; then held=1; fi
}

# mg_res_try makes the reservation of this job: the planned memory (mg_res_bytes) when the live reservations
# leave room for it under the budget, and a CPU share (mg_cpu) of the threads that are free, at most the class
# maximum (mg_cpu_max), and at least 2 (1 when the CPU budget is 1). It returns 0 when the job holds the
# reservation (reserve/holders/<pid>: "<pid> <bytes> <threads> <tag> <class> <start>"), and 1 when it must
# wait, with the reason in mg_res_why. Memory and threads are checked together: a job that fits in memory
# but not in threads waits too.
#
# The barrier is the order that keeps a big job from starving, one order for every queue (testslot.sh,
# benchlock.sh and a direct gate run alike). A job that could start (its turn in its own queue is due) and
# does not fit registers as a memory waiter at its first refusal (reserve/waiters/<pid>, "<pid> <arrival>
# <class> <start>", the arrival numbered by reserve/arrival; reserve/waitbytes/<pid>, its memory reservation;
# reserve/waitcpu/<pid>, the threads it needs to be admitted), and
# the oldest live waiter by arrival holds the
# barrier, whichever queue it came from and however often it polls; reserve/barrier ("<pid> <start>") and
# reserve/barrier.state ("<pid> <class> <passes>") name it, and reserve/barrier.passes ("<pid> <passes>") counts the
# jobs that passed it (mg_res_sync). While a heavy or light job holds the barrier, a job that fits beside the
# reservations passes it when it cannot delay it past its shadow time (backfill, mg_res_judge): the barrier's job can
# start by the time the deadlines of the holders free what it needs (mg_res_shadow), a job of this file has a deadline
# (its admission plus its time limit, which its watch keeps: reserve/times/<pid>), and a job passes only when it ends by
# that time or the barrier's job still fits then beside it, memory, threads and the slot of its queue (mg_res_slot_room)
# alike. So small and short jobs keep the machine busy while a big
# one waits, however many they are, and none of them moves the time by which the big one starts. A light job that
# fits in the memory and CPU reserves of the light jobs passes a heavy barrier without the rule (the shadow time counts
# those reserves as held). SXIR_MEM_BARRIER_BYPASS, when set, is the most jobs that may pass a barrier in all (0 keeps
# the order strict). No job passes a barrier of a job that must run alone (alone: a rerun after its reservation stopped
# it; exclusive: a timed run, which must start on time). The barrier's wait is bounded: it waits at most until its
# shadow time when the job first took the barrier, which is the latest deadline of the holders then, and the moment a
# stopped job takes to end, and for the exclusive runs, which ignore it, and the jobs of a landing train, which go
# first. While a train's job holds the barrier, a job passes only when no waiting job of a train that came before it
# starts later than its planned start or gets less memory, fewer threads of its plan or no slot for it
# (mg_res_train_guard), and only with those starts known; SXIR_MEM_BARRIER_BYPASS does not bound those passes. A deadline is the time limit of the plan (hack/memguard.sh plan tlim: at most 8 hours unless SXIR_TIME_LIMIT
# declares a longer one), grown for a job first in line that starts with fewer threads than its plan, or the time a
# rerun has left; the watch of a job stops it at its deadline. A holder that records no deadline (one of an earlier
# copy of the scripts) counts as ending by its admission plus the longest limit of a plan (mg_res_assumed_end), which
# its own watch keeps in most cases (mg_res_assumed_end lists the others). One that outlives that leaves no shadow time while the
# barrier's job needs it to end, and jobs then pass as they fit and leave it its queue slot: the wait is bounded by
# that holder's end and the longest deadline of the jobs that passed before it. A later waiter never takes the barrier from it, and the next barrier starts at zero passes. A waiter
# that reserves, ends or dies leaves the order. An exclusive job (a timed run) does not wait
# for a barrier and does not count as a pass: it needs the machine alone, and the test slots it waits for
# stay closed while it is queued.
#
# A landing train goes first: a job of a train (mg_train: .agents/scripts/train.sh sets SXIR_TRAIN for its gate) takes its arrival from 1 to mg_train_last, after the live waiters of other trains, and every other job takes
# one above that. So a refused train job holds the barrier from its first refusal, ahead of the jobs that waited
# before it, which keep their order behind it; the jobs of one train, and the trains, are served in turn. It takes
# nothing from a holder. A job passes a train's barrier only when it takes nothing that a waiting job of a train
# would get by its start (mg_res_train_guard): their starts are planned in arrival order, each at the earliest time at
# which it delays none of the jobs before it (it fits beside the holders and those that run then, and again at each of
# their later starts before it ends, so a later one may start in a gap before an earlier one), and at each start
# before its own deadline the job fits beside the
# planned jobs that run then, together, with the threads of their plans and their slots, whatever
# SXIR_MEM_BARRIER_BYPASS; or it is a light job within the reserves of the light jobs, which a heavy train job cannot
# use; and an exclusive one ignores it. A train's job guards only the train jobs that came before it. While the start
# of any of them is not known (it needs a holder without a known deadline, or a job before it without a limit, to end) or
# one must run alone, no other job passes. A train's job that fits passes the barrier of a job of no train without
# counting. So the room beside a train's large jobs stays in use while they wait, and none of them starts later than
# its planned start or gets less for a pass.
#
# Earlier copies of this file count the passes of a barrier in reserve/barrier.state and let a fixed number pass. The
# queue's files change meaning here (reserve/barrier.state, slots/count, and the records of reserve/times, waitslot and
# waittime, slots/newq and benchlock-new), so the shared copy of the queue scripts switches to this one only once no job
# of an earlier copy is queued or running (machine-load.md, rollout); what follows bounds what a job of an earlier copy
# that still runs can do. reserve/barrier.state always holds mg_train_passes passes, more than any of their limits, so
# they let no job pass a barrier by their count, the reserves of the light jobs aside. Such a copy starts the barrier of
# a new job at zero passes when it is the first to see it, and may then let up to its limit pass without the shadow
# time, until a job of this file corrects the state (mg_res_sync, at each try under the lock): a waiter of testslot.sh
# or of a direct run that holds the barrier looks five times a second (mg_barrier_wait); one of benchlock.sh tries
# once a poll (BENCHLOCK_POLL seconds, default 20) and only while its queue lets it, and every other job of this file
# corrects the state at its own try. An earlier copy whose barrier's job plans at its threads
# (SXIR_CPU_AT_PLAN=1) reads those passes as used up and starts with half its plan. The earlier copies keep the holder
# records as they are, and do not read reserve/times; their holders have the deadline assumed for them here
# (mg_res_assumed_end).
#
# A barrier that an older copy of this file wrote (a live pid with no state and no waiter record of its own)
# is obeyed as it is, with no pass, until its job removes it; the waiters queue behind it in their order.
#
# A job that its reservation stopped reruns (mg_rerun_how) and, refused again, joins the order anew with a new
# arrival: its earlier place went when it reserved.
#
# Lock order: a job's queue lock (the claim flock of testslot.sh, benchlock.lock) is taken before the
# reservation lock, and nothing that waits is taken while the reservation lock is held. A waiter holds
# nothing, its queue turn included: testslot.sh and benchlock.sh do not rank a waiter that its reservation
# refused (an exclusive one aside, which ignores the barrier), so the jobs queued behind it, the barrier's job
# among them, still reach their reservation. The waits point only at the holders, which run to their end,
# and at the barrier's job, the oldest memory waiter, which waits only for the holders: no cycle.
#
# mg_res_try decides with the lock held. Its time under the lock does not grow with a ps per waiter (mg_res_snap), and
# a waiter that the barrier holds back does not come here at each poll (mg_res_held).
mg_res_try() {
  local d=$SXIR_MEM_DIR/reserve a n=$$ me=
  local used lused cpus lcpus other free want need fits bpid bclass bypassed inrsv mrsv rsv limit rcl held atplan_waived backfill mg_shadow mg_end mg_left
  mg_res_limits
  mg_res_lock
  mg_res_snap
  me=${mg_ps_start[$n]:-}
  [ -n "$me" ] || me=$(mg_lstart "$n")
  mg_res_usage locked
  # The barrier: an older copy's barrier as it is, else the oldest live waiter (mg_res_order).
  mg_res_order
  mg_res_judge
  if [ "$held" = 1 ]; then
    if [ "$fits" = 0 ]; then
      mg_res_why="a job that waits for memory or threads is first in line (its reservation comes before this one), and this job does not fit beside the reservations either"
    elif [ "$bclass" = alone ] || [ "$bclass" = exclusive ]; then
      mg_res_why="a job that must run alone ($bclass) is first in line, and no job passes it"
    elif [ -n "$mg_res_oldest_train" ] && [ -z "$mg_shadow" ]; then
      mg_res_why="a landing train's job is first in line, and a waiting job of a train needs a holder without a known deadline, or a train's job before it without a limit, to end, or must run alone, so no bound on its wait is known and no job passes it"
    elif [ -n "$mg_res_oldest_train" ] && [ "$mg_res_slot_short" != 1 ]; then
      a=none; [ -z "$mg_end" ] || a="in $((mg_end - mg_clock))s"
      mg_res_why="a landing train's job is first in line, a waiting job of a train can start in $((mg_shadow - mg_clock))s (its shadow time, with the train jobs before it planned first, in arrival order), and this job would still hold then what the jobs of trains that run then need together, memory, threads of their plans or a slot (its own deadline: $a)"
    elif [ "$bclass" != heavy ] && [ "$bclass" != light ]; then
      mg_res_why="a job that waits for memory or threads is first in line (its reservation comes before this one)"
    elif [ -z "$mg_res_oldest_train" ] && [ -n "$limit" ] && [ "$bypassed" -ge "$limit" ]; then
      mg_res_why="a job that waits for memory or threads is first in line, and $bypassed jobs passed it already, the most that may (SXIR_MEM_BARRIER_BYPASS)"
    elif [ "$mg_res_slot_short" = 1 ] && [ -z "$mg_shadow" ]; then
      mg_res_why="a job that waits for memory or threads is first in line and needs one of the $mg_hslot_n slots of the $mg_slot_lane lane, which this job and the $mg_slot_busy holders with a deadline would leave it none of once the holders without one end"
    elif [ "$mg_res_slot_short" = 1 ]; then
      mg_res_why="a job that waits for memory or threads is first in line and can start in $((mg_shadow - mg_clock))s (its shadow time), and it needs one of the $mg_hslot_n slots of the $mg_slot_lane lane then, which this job and the $mg_slot_busy holders that still hold then would leave it none of"
    else
      a=none; [ -z "$mg_end" ] || a="in $((mg_end - mg_clock))s"
      mg_res_why="a job that waits for memory or threads is first in line and can start in $((mg_shadow - mg_clock))s (its shadow time), once the holders whose deadlines come by then have ended, and this job would still hold what it needs then (its own deadline: $a)"
    fi
  elif [ "$fits" = 1 ]; then
    mg_cpu=$want
    # The share of a job admitted below its plan (mg_res_judge) is said, since it runs with fewer threads than the
    # plan of its step.
    # It runs longer on fewer threads, so its time limit grows by its plan over its share.
    if [ "$atplan_waived" = 1 ] && [ "$mg_cpu" -lt "$mg_cpu_max" ]; then
      mg_time_limit=$(( (mg_time_limit * mg_cpu_max + mg_cpu - 1) / mg_cpu ))
      echo "memguard: ${mg_tag:-job} is first in line and no job takes the threads that free up, so it starts with $mg_cpu of the $mg_cpu_max threads of its plan (SXIR_CPU_AT_PLAN=1), with a time limit of ${mg_time_limit}s for that share" >&2
    fi
    # The times of the holder (reserve/times/<pid>, "<admitted> <deadline> <start>", the deadline 0 for none) come
    # before its record, so that a look never reads the record of a holder of this file without its deadline. The
    # start (the process's lstart, which tells it from a later process of its pid) is the time the job entered the
    # queue, not the time it was admitted.
    mg_clock
    mg_res_end
    mkdir -p "$d/times" && printf '%s %s %s\n' "$mg_clock" "${mg_end:-0}" "$me" > "$d/times/.$n.tmp" \
      && mv -f "$d/times/.$n.tmp" "$d/times/$n" || mg_die "cannot write the times of the reservation"
    printf '%s %s %s %s %s %s\n' "$n" "$mg_res_bytes" "$mg_cpu" "${mg_tag// /_}" "$rcl" "$me" > "$d/holders/.$n.tmp" \
      && mv -f "$d/holders/.$n.tmp" "$d/holders/$n" || mg_die "cannot write the reservation"
    rm -f "$d/waiters/$n" "$d/waitbytes/$n" "$d/waitcpu/$n" "$d/waitslot/$n" "$d/waittime/$n"
    if [ "$other" = 1 ] && [ "$inrsv" = 0 ] && [ "$mg_plan_class" != exclusive ] && [ -z "$mg_res_legacy" ]; then
      printf '%s %s\n' "$bpid" $((bypassed + 1)) > "$d/barrier.passes.$n" && mv -f "$d/barrier.passes.$n" "$d/barrier.passes" \
        || mg_die "cannot count the pass of the barrier"
    fi
    mg_res_order
    mg_res_sync
    mg_res_unlock
    return 0
  else
    if [ $((used + mg_res_bytes)) -gt "$mg_res_budget" ]; then
      mg_res_why=$(awk -v u="$used" -v b="$mg_res_budget" -v r="$mg_res_bytes" 'BEGIN { printf "the reservations hold %.2f GB of the %.2f GB budget, and this job reserves %.2f GB", u / 2^30, b / 2^30, r / 2^30 }')
    elif [ "$rcl" = heavy ] && [ $((used - lused + mg_res_bytes)) -gt $((mg_res_budget - mrsv)) ]; then
      mg_res_why=$(awk -v u="$((used - lused))" -v b="$mg_res_budget" -v m="$mrsv" -v r="$mg_res_bytes" 'BEGIN { printf "the heavy reservations hold %.2f GB of the %.2f GB budget, of which %.2f GB are kept for light jobs (SXIR_MEM_LIGHT_RESERVE_GB), and this job reserves %.2f GB", u / 2^30, b / 2^30, m / 2^30, r / 2^30 }')
    else
      if [ "$rcl" = heavy ] && [ "$rsv" -gt 0 ]; then
        mg_res_why="the reservations hold $cpus of the $mg_cpu_total CPU threads, leaving $free to heavy jobs besides the $rsv kept for light jobs (SXIR_CPU_LIGHT_RESERVE), and this job needs at least $need"
      else
        mg_res_why="the reservations hold $cpus of the $mg_cpu_total CPU threads, leaving $free, and this job needs at least $need"
      fi
      if [ "$atplan_waived" = 1 ]; then
        mg_res_why="$mg_res_why, half the threads of its plan as the first job in line that no job takes threads from (SXIR_CPU_AT_PLAN=1)"
      elif [ "${mg_cpu_at_plan:-}" = 1 ]; then
        mg_res_why="$mg_res_why, the threads of its plan (SXIR_CPU_AT_PLAN=1)"
      fi
    fi
  fi
  mg_res_refused=1
  # A refused job records the threads it needs (reserve/waitcpu/<pid>), its queue slot (reserve/waitslot/<pid>, "<lane>
  # <slots> <start>", the start naming the process, since an earlier copy leaves the record of a dead waiter behind), the
  # time it has left and the threads of its plan (reserve/waittime/<pid>, "<seconds or none> <threads> <start>", which
  # the barrier's job reads for mg_res_none_fits) and its memory (reserve/waitbytes/<pid>) before
  # its waiter record, so that a waiter record of
  # this file always has its job's memory.
  mg_res_record waitcpu "$need"
  mg_res_record waitbytes "$mg_res_bytes"
  mg_res_record waitslot "${mg_slot_lane:-none} ${mg_slot_n:-0} $me"
  mg_clock
  mg_res_end
  mg_res_record waittime "${mg_left:-none} $mg_cpu_max $me"
  # A refused job keeps its place in the order from its first refusal.
  if [ ! -f "$d/waiters/$n" ]; then
    mkdir -p "$d/waiters" || mg_die "cannot create $d/waiters"
    if [ -n "$mg_train" ]; then
      # A train's job comes after the live waiters of the trains, and before every other.
      a=$((mg_res_newest_train + 1))
      [ "$a" -le "$mg_train_last" ] || a=$mg_train_last
    else
      # The next arrival comes after every live waiter's, even when reserve/arrival was lost or damaged.
      a=$(cat "$d/arrival" 2>/dev/null || true)
      case $a in '' | *[!0-9]*) a=0 ;; esac
      [ "$a" -ge "$mg_res_newest" ] || a=$mg_res_newest
      [ "$a" -ge "$mg_train_last" ] || a=$mg_train_last
      a=$((a + 1))
      printf '%s\n' "$a" > "$d/arrival.$n" && mv -f "$d/arrival.$n" "$d/arrival" || mg_die "cannot number the arrival"
    fi
    printf '%s %s %s %s\n' "$n" "$a" "$rcl" "$me" > "$d/waiters/.$n.tmp" \
      && mv -f "$d/waiters/.$n.tmp" "$d/waiters/$n" || mg_die "cannot record the waiter"
    mg_res_order
  fi
  mg_res_sync
  mg_res_unlock
  return 1
}

# mg_res_record DIR VALUE writes VALUE to reserve/DIR/<this pid>, unless it is there already.
mg_res_record() {
  local f=$SXIR_MEM_DIR/reserve/$1 v=
  { read -r v < "$f/$$"; } 2>/dev/null || true
  [ "$v" != "$2" ] || return 0
  mkdir -p "$f" && printf '%s\n' "$2" > "$f/.$$.tmp" && mv -f "$f/.$$.tmp" "$f/$$" || mg_die "cannot record $1 of the waiter"
}

# mg_res_order, under the reservation lock and after mg_res_snap, reads the order of the memory waiters: mg_res_oldest (and
# mg_res_oldest_class, mg_res_oldest_start, and mg_res_oldest_train, 1 for a train's job) is the live waiter of the lowest arrival, or empty, and
# mg_res_newest the highest arrival of a live waiter (0 when none), and mg_res_newest_train that of a train's
# (an arrival up to mg_train_last); dead waiters, zombies included
# (mg_ps_waiting), are removed, and stopped ones (mg_ps_stopped) are passed over with their records kept. mg_res_legacy is the pid of a live barrier that an older copy of this file wrote
# (no state and no waiter record of its pid), or empty; a dead barrier without a waiter is removed.
mg_res_order() {
  local d=$SXIR_MEM_DIR/reserve f wp wa wc ws oa= bp= bs= sp=
  mg_res_oldest= mg_res_oldest_class= mg_res_oldest_start= mg_res_legacy= mg_res_newest=0 mg_res_newest_train=0 mg_res_oldest_train=
  for f in "$d"/waiters/*; do
    [ -f "$f" ] || continue
    case ${f##*/} in .*) continue ;; esac
    wp= wa= wc= ws=
    read -r wp wa wc ws < "$f" || true
    case ${wa:-} in '' | *[!0-9]*) rm -f "$f"; continue ;; esac
    if [ -n "$wp" ] && mg_ps_waiting "$wp" "$ws"; then
      # A stopped waiter keeps its record and its place, but is out of the order until it runs again.
      ! mg_ps_stopped "$wp" || continue
      [ "$wa" -le "$mg_res_newest" ] || mg_res_newest=$wa
      [ "$wa" -gt "$mg_train_last" ] || [ "$wa" -le "$mg_res_newest_train" ] || mg_res_newest_train=$wa
      if [ -z "$oa" ] || [ "$wa" -lt "$oa" ]; then
        oa=$wa mg_res_oldest=$wp mg_res_oldest_class=$wc mg_res_oldest_start=$ws
      fi
    else
      rm -f "$f" "$d/waitbytes/${f##*/}" "$d/waitcpu/${f##*/}" "$d/waitslot/${f##*/}" "$d/waittime/${f##*/}"
    fi
  done
  [ -z "$oa" ] || [ "$oa" -gt "$mg_train_last" ] || mg_res_oldest_train=1
  { read -r bp bs < "$d/barrier"; } 2>/dev/null || true
  { read -r sp _ < "$d/barrier.state"; } 2>/dev/null || true
  if [ -n "${bp:-}" ] && [ "${sp:-}" != "$bp" ] && [ ! -f "$d/waiters/$bp" ]; then
    if mg_ps_waiting "$bp" "${bs:-}"; then
      # A stopped job of an older copy is not obeyed while it stays stopped; its file is left to it.
      mg_ps_stopped "$bp" || mg_res_legacy=$bp
    else
      rm -f "$d/barrier"
    fi
  fi
}

# mg_res_sync, under the reservation lock after mg_res_order, writes reserve/barrier, reserve/barrier.state and
# reserve/barrier.passes for the oldest waiter, or removes them when no job waits. A barrier of an older copy
# (mg_res_legacy) is left as it is. reserve/barrier.passes ("<pid> <passes>") counts the jobs that passed the barrier's
# job, from zero for a new one. reserve/barrier.state ("<pid> <class> <passes>") is what older copies of this file
# read: it always holds mg_train_passes passes, more than any limit of theirs, so that they let no job pass a barrier
# by their count of passes, which knows no shadow time. An older copy writes zero passes when it is the first to see a
# new barrier; this file restores the count at its next try under the lock: the barrier's job looks five times a second
# in testslot.sh and a direct run (mg_barrier_wait), once a poll of benchlock.sh while its queue lets it try, and any
# other job of this file restores it at its own try.
mg_res_sync() {
  local d=$SXIR_MEM_DIR/reserve bp= sp= sn= pp=
  [ -z "$mg_res_legacy" ] || return 0
  if [ -z "$mg_res_oldest" ]; then rm -f "$d/barrier" "$d/barrier.state" "$d/barrier.passes"; return 0; fi
  { read -r bp _ < "$d/barrier"; } 2>/dev/null || true
  { read -r sp _ sn < "$d/barrier.state"; } 2>/dev/null || true
  { read -r pp _ < "$d/barrier.passes"; } 2>/dev/null || true
  if [ "${pp:-}" != "$mg_res_oldest" ]; then
    printf '%s 0\n' "$mg_res_oldest" > "$d/barrier.passes.$$" && mv -f "$d/barrier.passes.$$" "$d/barrier.passes" \
      || mg_die "cannot write the passes of the barrier"
  fi
  if [ "${sp:-}" != "$mg_res_oldest" ] || [ "${sn:-}" != "$mg_train_passes" ]; then
    printf '%s %s %s\n' "$mg_res_oldest" "$mg_res_oldest_class" "$mg_train_passes" > "$d/barrier.state.$$" && mv -f "$d/barrier.state.$$" "$d/barrier.state" \
      || mg_die "cannot write the state of the barrier"
  fi
  if [ "${bp:-}" != "$mg_res_oldest" ]; then
    printf '%s %s\n' "$mg_res_oldest" "$mg_res_oldest_start" > "$d/barrier.$$" && mv -f "$d/barrier.$$" "$d/barrier" \
      || mg_die "cannot write the barrier"
  fi
}

# mg_res_mine: this job is a memory waiter and has the barrier, so the next reservation is due to it.
mg_res_mine() {
  local p=
  { read -r p _ < "$SXIR_MEM_DIR/reserve/barrier.state"; } 2>/dev/null || true
  [ "$p" = "$$" ]
}

# mg_res_held looks, without a lock, whether a try of this job would be refused for the barrier, and returns 0 when
# it would: the job then waits and takes no lock, so that the jobs that can start find the locks free however many
# wait. The look only ever decides to wait. Any doubt returns 1, and mg_res_try decides under the lock. The job waits
# when all of this holds:
# - it is a memory waiter already (its first refusal, which gives it its place, is under the lock; mg_res_refused tells
#   its record from one that a dead job with the same pid left);
# - reserve/barrier and reserve/barrier.state name one other job, a waiter that arrived before this one, so that the
#   order has an older job than this one;
# - that job's process exists and, read with one ps when the barrier changes and then every 5 seconds, is the recorded
#   one, neither a zombie nor stopped: the order passes over it otherwise;
# - the rule of mg_res_try holds this job back, over the holders whose pid exists.
# A look can be wrong for a moment, when it reads the records between two writes, and the next look, a second later,
# mends that. It can stay wrong only for a holder whose pid was reused or an older waiter that runs again after a stop; so
# each job tries under the lock at least every mg_look_max seconds, spread by its pid.
mg_look_max=60
mg_res_held() {
  local d=$SXIR_MEM_DIR/reserve a= p= wp= wa= wc= ws= bp= sp=
  local used lused cpus lcpus other free want need fits bpid bclass bypassed inrsv mrsv rsv limit rcl held atplan_waived backfill mg_shadow mg_end mg_left
  [ -n "$mg_res_refused" ] || return 1
  { read -r p a _ < "$d/waiters/$$"; } 2>/dev/null || true
  { read -r bp _ < "$d/barrier"; } 2>/dev/null || true
  { read -r sp _ < "$d/barrier.state"; } 2>/dev/null || true
  case $sp in '' | "$$" | *[!0-9]*) return 1 ;; esac
  [ "$bp" = "$sp" ] || return 1
  { read -r wp wa wc ws < "$d/waiters/$sp"; } 2>/dev/null || true
  case ${a:-x}${wa:-x} in *[!0-9]*) return 1 ;; esac
  [ "$wp" = "$sp" ] && [ "$wa" -lt "$a" ] && kill -0 "$sp" 2>/dev/null || return 1
  [ -n "$mg_look_try" ] || mg_look_try=$((SECONDS - $$ % mg_look_max))
  if [ $((SECONDS - mg_look_try)) -ge "$mg_look_max" ]; then mg_look_try=$SECONDS; return 1; fi
  mg_res_oldest=$sp mg_res_oldest_class=$wc mg_res_oldest_start=$ws mg_res_oldest_train= mg_res_legacy=
  [ "$wa" -gt "$mg_train_last" ] || mg_res_oldest_train=1
  # The processes of the barrier's job and of the waiters, read at most every 5 seconds: the job first in line must
  # still wait, and the guard of a train's jobs (mg_res_train_guard) reads which of the waiters still wait.
  if [ "$mg_look_pid" != "$sp" ] || [ $((SECONDS - mg_look_ps)) -ge 5 ]; then
    mg_look_pid=
    local f pids=("$sp")
    for f in "$d"/waiters/*; do
      [ -f "$f" ] || continue
      p=
      { read -r p _ < "$f"; } 2>/dev/null || true
      pids+=("$p")
    done
    mg_ps "${pids[@]}"
    mg_look_pid=$sp mg_look_ps=$SECONDS
  fi
  mg_ps_waiting "$sp" "$ws" && ! mg_ps_stopped "$sp" || return 1
  mg_res_limits
  mg_res_usage look
  mg_res_judge
  [ "$held" = 1 ]
}

# mg_barrier_wait waits a second between two polls of a waiting job. A job that holds the barrier (a train's job
# whatever it holds) looks at the state of its barrier five times meanwhile, and restores it when another copy of this
# file reset its passes (mg_res_sync).
mg_barrier_wait() {
  local i p c k
  if [ -z "$mg_train" ] && ! mg_res_mine; then sleep 1; return 0; fi
  for i in 1 2 3 4 5; do
    sleep 0.2
    p= c= k=
    { read -r p c k < "$SXIR_MEM_DIR/reserve/barrier.state"; } 2>/dev/null || true
    if [ "$p" = "$$" ] && [ "$k" != "$mg_train_passes" ]; then
      mg_res_lock
      mg_res_snap
      mg_res_order
      mg_res_sync
      mg_res_unlock
    fi
  done
}

# mg_res_wait waits, with nothing held, until mg_res_try makes the reservation (a job that is not queued
# in a queue of its own, as a direct gate run).
mg_res_wait() {
  local said=
  until ! mg_res_held && mg_res_try; do
    if [ -z "$said" ]; then echo "${0##*/}: waits for memory: $mg_res_why" >&2; said=1; fi
    mg_barrier_wait
  done
}

# mg_res_release drops this job's reservation and its place in the order of the memory waiters, and passes
# its barrier to the next waiter. A job that holds none is a no-op.
mg_res_release() {
  local d=${SXIR_MEM_DIR:-}/reserve
  [ -n "${SXIR_MEM_DIR:-}" ] && [ -d "$d" ] || return 0
  mg_res_lock
  rm -f "$d/holders/$$" "$d/times/$$" "$d/waiters/$$" "$d/waitbytes/$$" "$d/waitcpu/$$" "$d/waitslot/$$" "$d/waittime/$$"
  mg_res_snap
  mg_res_order
  mg_res_sync
  mg_res_unlock
}

# mg_history_note KEY BYTES [CLASS [BOUND]] notes a run of KEY that peaked at BYTES (reserve/history/<sha1 of KEY>:
# the line "<peak> <key>", then "class <class>", the class of the run whose peak it is, and "peak <bytes>/<class> ...",
# the peaks of the last 10 runs that the window holds, oldest first, each with the class it ran in). The first line's
# peak, which the reservation of
# the next run is planned from (hack/memguard.sh plan), is the largest of those 10, so that a peak of a run long ago
# (an old regression, a branch that has gone) ages out after 10 later runs instead of holding the reservation of every
# later run up. A run enters the window when it tells the command's peak: it ran to its end and exited 0, or its
# reservation stopped it, with the peak it reached, so that its rerun reserves more. Any other run (BOUND 1: it
# failed, ran past its time limit, or was stopped for the machine's budget) ended early, and its peak is only a lower
# bound of the command's: it enters the window only when it is above the window's largest, so that it can raise the
# plan and never lower it. Entering, it takes a place in the window as any run does, the oldest leaving a full one;
# being the largest, it is the peak that the window ages out last. A go test under the queue never takes its results from the test cache, since its
# -exec (hack/memguard.sh env) makes them uncacheable, so a complete run of one ran every test. A history without a
# peak line (an older copy of this file wrote it) starts the line with its peak, of the class of its class line, which
# ages out as any run's; a peak without a class (from before the classes were kept per run) has that class too. The
# class line is the class of the window's largest peak, the one the plan reads (the latest run of it when several
# share it), and follows it as it ages out; it lets the plan of a command without history sample the peaks of its own
# class only. A run without CLASS (an older caller) takes the class line's, and a history without a class line takes
# CLASS for it. A KEY of several lines is folded to one line, as mg_key writes it, since the history holds it on
# its first line.
mg_history_note() {
  local f tmp class=${3:-} key=${1//$'\n'/ } old=
  [ -n "${2:-}" ] && [ "$2" -gt 0 ] 2>/dev/null || return 0
  f=$SXIR_MEM_DIR/reserve/history/$(printf '%s' "$key" | shasum | cut -c1-40)
  mg_res_lock
  if [ "${4:-}" = 1 ] && [ -f "$f" ]; then
    { read -r old _ < "$f"; } 2>/dev/null || true
    case $old in '' | *[!0-9]*) old= ;; esac
    if [ -n "$old" ] && [ "$2" -le "$old" ]; then mg_res_unlock; return 0; fi
  fi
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
# and mg_rerun_bytes, and says so on stderr. The rerun reserves the peak that the stop put into the history,
# at least the reservation it passed, with the margin of a known command (hack/memguard.sh plan with
# SXIR_MEM_RERUN=<the bytes it passed>), in place of a declared reservation: mg_rerun_bytes. mg_rerun_class is
# "shared" when that is less than the most its class may reserve shared (the whole budget, or for a heavy job the
# budget less the memory reserve of the light jobs), so the rerun runs beside the other jobs instead of
# holding the barrier until the machine is free, and "alone" when it reaches that, which only the
# machine to itself gives. (A reservation of the whole budget is never stopped as a reservation: passing it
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
    echo "${0##*/}: $mg_job passed its reservation of $mg_cap_gb GB and was stopped (its peak is in the history): its peak with a margin needs more than a shared job of its class may reserve, so it reruns alone" >&2
  else
    mg_rerun_class=shared
    echo "${0##*/}: $mg_job passed its reservation of $mg_cap_gb GB and was stopped (its peak is in the history): it reruns shared, reserving $gb GB for that peak with a margin" >&2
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
# goes into its command's history (mg_history_note): into its window of peaks when the run completed or its
# reservation stopped it, and as a lower bound of the peak otherwise. A run that memguard did not stop notes the
# threads it kept busy on average, with the share it had (mg_history_cpu), for a run of at least a second, and its
# wall time (mg_history_wall).
mg_finish() {
  local rc=$1 wrc=0 why= ev= peak= st hc used= t1 ran bound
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
  # A run that ended early tells only a lower bound of the command's peak (mg_history_note): one that failed, ran past
  # its time limit or was stopped for the machine's budget. A run that its reservation stopped tells the peak it
  # reached, which its rerun plans from.
  bound=1
  if [ -z "$why$ev" ] && [ "$rc" = 0 ]; then bound=
  else case "$why$ev" in *"time limit exceeded"*) ;; *"memory reservation exceeded"*) bound= ;; esac
  fi
  [ -z "$peak" ] || mg_history_note "$mg_key" "$peak" "$hc" "$bound"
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
    unset SXIR_MEM_RERUN
    mg_res_wait
    # Each admission starts the run time anew; a rerun carries the time it has left (mg_time_carry).
    mg_deadline_begin || { mg_res_release; exit 77; }
    mg_setup "$tag"
    trap 'mg_res_release; exit 143' TERM INT HUP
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
