#!/usr/bin/env bash
# Keep the tests within a machine-wide memory budget (internal/testing/memguard).
#
#	hack/memguard.sh env [timed]   build memguard and print the exports that wire it, for eval
#	hack/memguard.sh build         build memguard and print its path
#	hack/memguard.sh share N       print the exports for one of N parts of a wired job that run at once
#	hack/memguard.sh plan KEY CLASS
#	                               print the reservation of a job of the command KEY (see plan below)
#	hack/memguard.sh reset-history KEY...
#	                               forget the reservation history of each KEY (see reset-history below)
#
# env prints shell exports that make every go test and go run of the environment start its binaries
# through memguard (GOFLAGS -exec), which admits a binary only when the machine's guarded work (the
# ledger: test binaries and jobs, see hack/memguard-lib.sh) leaves room for it and stops the largest
# part when the sum passes the budget. It also caps the number of
# binaries and builds that go runs at once (GOFLAGS -p) by memory and by CPU, sets the share of the
# memory budget that becomes each binary's GOMEMLIMIT, and keeps -p times GOMAXPROCS within the CPU
# budget: each binary's GOMAXPROCS, and so its test -parallel, is the CPU budget over -p (or a lower
# GOMAXPROCS that the caller set). With timed, for a timed run, it sets -p 1 and gives the one binary
# the whole CPU budget, leaves GOMEMLIMIT alone, so that the run measures the product's own GC, and
# polls less often (every 250 ms per binary, every 2 s per job). The GOMEMLIMIT of a binary that exec starts
# is its share (over the procs) of the peak that the reservation SXIR_MEM_CAP_GB was planned for: the reservation less
# the margin of plan below, at least half of it. A Go heap whose live part is more than half its limit grows to the
# limit, so a limit at the reservation would let a binary fill it, put that into the history and reserve the margin
# on top the next time. From that share it takes what the job counts that GOMEMLIMIT does not bound: the binary's
# image (its file's size, the most its text and data can keep resident) and the go command that runs it (the
# footprint of exec's parent, measured as the binary starts). So the limit and those two add up to the share; a share
# too small for the two stops the job at its reservation, which reruns it with more. The children of a binary's tests
# (go builds, node) take slots that together hold at most half the binary's limit: a child gets its slot as its
# GOMEMLIMIT, and while it runs the binary lowers its own limit by the slot (internal/testing/childexec). A limit
# bounds one process: the processes under a child (the compiler under a go command) inherit the slot as theirs. The limits
# are soft, so they bound what a heap that fits them takes, not a live heap past them. The
# margin above the planned peak is for the runtime's soft limit, which the heap may overrun while the collector
# catches up, and for a live heap past the planned peak, which stops the job to rerun with more. An environment that is wired
# already (a nested call) is printed unchanged, except that a nested timed job drops the GOMEMLIMIT
# that the outer guard set. Settings:
#   SXIR_MEM_BUDGET_GB    the budget in GiB (default 44)
#   SXIR_MEM_CAP_GB       the job's reservation in GiB, at most the budget (default the budget): the job's
#                         own work is stopped above it, and its binaries and GOMEMLIMIT are planned within it
#   SXIR_MEM_DIR          the memory directory of the machine: the ledger, the reservations and the stops
#                         (default $SXIR_AGENT_STATE/mem, or ${TMPDIR:-/tmp}/sxir-mem-<uid> without
#                         SXIR_AGENT_STATE)
#   SXIR_MEM_BUILD_DIR    where memguard is built (default $SXIR_MEM_DIR/bin)
#   SXIR_MEM_RESERVE_GB   the reservation that plan gives a job that is not alone, in GiB, in place of its
#                         history or class default (run-gate.sh declares it for a heavy gate)
#   SXIR_MEM_PER_TEST_GB  the memory one test binary is planned with (default 4): go runs at most
#                         budget / this binaries at once
#   SXIR_MEM_PROCS        overrides that count (the -p and the GOMEMLIMIT share)
#   SXIR_CPU_BUDGET       the threads a job keeps busy at most, -p times GOMAXPROCS (default the
#                         number of CPUs; the jobs run at nice 10, so that the machine stays usable). A job
#                         that runs alone, a timed run among them, has at most the number of CPUs less 4,
#                         so that no single command takes every CPU and timed runs keep their GOMAXPROCS
#   SXIR_CPU_COUNT        the number of CPUs of the machine, in place of the system's count (the tests of
#                         the queue pin it, so that they size the same machine on any host)
#   SXIR_CPU_PER_TEST     the GOMAXPROCS one test binary is planned with (default 4): go runs at most
#                         SXIR_CPU_BUDGET / this binaries at once
# share N splits the CPU budget of an environment that env wired (it refuses any other) among N parts
# of a job that run at the same time, such as the steps of a gate group or the tags of
# hack/test-reference-tags.sh: each part gets the budget over N (at least 1) as its own SXIR_CPU_BUDGET,
# -p at most that over SXIR_CPU_PER_TEST and not above the whole's, and a GOMAXPROCS that keeps -p
# times GOMAXPROCS within the part and the parts' threads together within the whole's, so that a caller's
# lower GOMAXPROCS still counts. A part that splits again divides its own share. The memory side is
# unchanged: the ledger counts every binary of the parts.
# The binary is built from this checkout into SXIR_MEM_BUILD_DIR, named by the hash of its source and
# of the Go version, so that every checkout of a version shares one build. Every failure exits non-zero
# with the reason: a caller must not run its tests unguarded.
set -euo pipefail
die() { echo "memguard.sh: $*" >&2; exit 1; }
# mg_cpu_count prints the number of CPUs of the machine: SXIR_CPU_COUNT when set, else the system's count.
mg_cpu_count() {
	local n=${SXIR_CPU_COUNT:-}
	if [ -z "$n" ]; then
		n=$(getconf _NPROCESSORS_ONLN 2>&1) || die "cannot read the number of CPUs: getconf _NPROCESSORS_ONLN exited $?: $n"
	fi
	# A decimal count of at least 1 without a leading zero, as lib.sh sxir_cpu_count checks it: shell arithmetic
	# would read 010 as octal.
	case $n in '' | 0* | *[!0-9]*) die "SXIR_CPU_COUNT must be a decimal integer of at least 1, not '$n'" ;; esac
	echo "$n"
}
# cpu_alone N: the most threads that a job running alone takes on a machine of N CPUs, N less 4 and at least 1. A
# timed run takes them all as its GOMAXPROCS, so a change here makes new timings incomparable with the recorded ones.
cpu_alone() { if [ "$1" -gt 5 ]; then echo $(($1 - 4)); else echo 1; fi; }
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
mode=${1:-}
case $mode in env | build | share | plan | reset-history) ;; *) sed -n '2,/^set -/p' "$0" | sed '$d; s/^# \{0,1\}//; s/^#//' >&2; exit 2 ;; esac
q() { case $2 in *\'*) die "$1 holds a quote: '$2'" ;; esac; printf "export %s='%s'\n" "$1" "$2"; }
if [ "$mode" = share ]; then
	n=${2:-}
	case $n in '' | *[!0-9]* | 0) die "share takes the number of parts, a positive integer, not '$n'" ;; esac
	flags=${GOFLAGS:-}
	case " $flags " in *" -exec="*/memguard-*-exec" "*) ;; *) die "share needs an environment that hack/memguard.sh env wired (GOFLAGS: '$flags')" ;; esac
	cpu=${SXIR_CPU_BUDGET:-}
	case $cpu in '' | *[!0-9]* | 0) die "share needs SXIR_CPU_BUDGET from hack/memguard.sh env, not '$cpu'" ;; esac
	whole=1
	out=
	for f in $flags; do
		case $f in -p=*) whole=${f#-p=} ;; *) out="$out $f" ;; esac
	done
	case $whole in '' | *[!0-9]* | 0) die "GOFLAGS sets a bad -p: $flags" ;; esac
	gmp=${GOMAXPROCS:-$((cpu / whole))}
	case $gmp in '' | *[!0-9]* | 0) die "GOMAXPROCS must be a positive integer, not '$gmp'" ;; esac
	cpu_per=${SXIR_CPU_PER_TEST:-4}
	case $cpu_per in '' | *[!0-9]* | 0) die "SXIR_CPU_PER_TEST must be a positive integer, not '$cpu_per'" ;; esac
	part=$((cpu / n)); [ "$part" -ge 1 ] || part=1
	procs=$((part / cpu_per)); [ "$procs" -ge 1 ] || procs=1
	[ "$procs" -le "$whole" ] || procs=$whole
	g=$((part / procs))
	lim=$((gmp * whole / (n * procs))); [ "$lim" -ge 1 ] || lim=1
	[ "$g" -le "$lim" ] || g=$lim
	[ "$g" -ge 1 ] || g=1
	q GOFLAGS "${out# } -p=$procs"
	q GOMAXPROCS "$g"
	q SXIR_CPU_BUDGET "$part"
	exit 0
fi
budget=${SXIR_MEM_BUDGET_GB:-44}
case $budget in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_BUDGET_GB must be a positive number of GiB, not '$budget'" ;; esac
awk -v b="$budget" 'BEGIN { exit !(b > 0) }' || die "SXIR_MEM_BUDGET_GB must be positive, not '$budget'"
# The job's reservation (cap) is at most the budget: the binaries of a job are planned within it.
cap=${SXIR_MEM_CAP_GB:-$budget}
case $cap in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_CAP_GB must be a positive number of GiB, not '$cap'" ;; esac
awk -v b="$budget" -v c="$cap" 'BEGIN { exit !(c > 0 && c <= b) }' || die "SXIR_MEM_CAP_GB must be positive and at most SXIR_MEM_BUDGET_GB ($budget), not '$cap'"
if [ -n "${SXIR_MEM_DIR:-}" ]; then
	dir=$SXIR_MEM_DIR
elif [ -n "${SXIR_AGENT_STATE:-}" ]; then
	dir=$SXIR_AGENT_STATE/mem
else
	dir=${TMPDIR:-/tmp}; dir=${dir%/}/sxir-mem-$(id -u)
fi
case $dir in /*) ;; *) die "the ledger directory must be an absolute path, not '$dir'" ;; esac
case $dir in *[[:space:]\']*) die "the ledger directory '$dir' must not hold spaces or quotes: GOFLAGS splits at spaces" ;; esac
build=${SXIR_MEM_BUILD_DIR:-$dir/bin}
case $build in /*) ;; *) die "SXIR_MEM_BUILD_DIR must be an absolute path, not '$build'" ;; esac
case $build in *[[:space:]\']*) die "the build directory '$build' must not hold spaces or quotes: GOFLAGS splits at spaces" ;; esac
mkdir -p "$dir" "$build" || die "cannot create $dir and $build"

# reset-history KEY... forgets the reservation history of each KEY (the key that plan reads: a command as
# hack/memguard-lib.sh mg_key keys it, or a gate step's "gate:<step>" or "gate:<step>@<digest>", hack/gate.sh
# run_step), so that its next job plans as a command without history, and its history starts again from that job's
# peak. A history plans the largest peak of the command's last 10 runs, so a change that lowers a command's peak (a
# landing that makes a test package hold less memory) reaches its reservation at once only through this, and
# otherwise after 10 runs. It removes the history under the reservation lock, which a job takes to write its peak,
# and prints the peak it forgot, or that there was none. Reservations still follow the history: a job whose new peak
# passes the reservation of the default reruns with that peak, as any job does.
if [ "$mode" = reset-history ]; then
	shift
	[ $# -ge 1 ] || die "reset-history takes the keys whose history to forget"
	hdir=$dir/reserve/history
	mkdir -p "$hdir" || die "cannot create $hdir"
	exec 8>> "$dir/reserve/.lock" || die "cannot open $dir/reserve/.lock"
	perl -e 'use Fcntl ":flock"; open(my $f, ">&=", 8) or exit 2; flock($f, LOCK_EX) or exit 2' || die "cannot take $dir/reserve/.lock"
	for key in "$@"; do
		key=${key//$'\n'/ }
		[ -n "$key" ] || die "reset-history: an empty key names no history"
		f=$hdir/$(printf '%s' "$key" | shasum | cut -c1-40)
		if [ -f "$f" ]; then
			read -r old _ < "$f" || old=?
			rm -f "$f" || die "cannot remove the history of '$key' ($f)"
			echo "memguard.sh: forgot the history of '$key' (peak $old bytes)"
		else
			echo "memguard.sh: '$key' has no history"
		fi
	done
	exit 0
fi

# plan KEY CLASS prints the reservation of a job of the command KEY (hack/memguard-lib.sh mg_key), in the
# form "res=<bytes> cpumax=<threads> total=<threads> budget=<bytes> dir=<ledger> class=<class> lrsv=<bytes>
# tlim=<seconds>", which the scripts read;
# class is the class of the admission (light, heavy or alone): CLASS, except that a heavy command whose history
# shows it small (a peak under SXIR_MEM_SMALL_GB, default 2 GiB, and runs that plan at most 2 threads; no declared
# reservation and no rerun) is admitted as light, which the dispatcher's standing release covers (hack/memguard-lib.sh
# mg_q_released). A command without that history is never light by guess. lrsv is the memory reserve of the light jobs:
# SXIR_MEM_LIGHT_RESERVE_GB (default SXIR_MEM_LIGHT_GB), 0 when it is more than
# half the budget. It bounds the plan of one job admitted as heavy, at the budget less it: a heavy command without
# history reserves at most that, not the whole budget. Admission holds nothing back (mg_res_admit).
# The reservation
# history of KEY is SXIR_MEM_DIR/reserve/history/<sha1 of KEY>: "<peak bytes> <key>", the largest of the peaks of
# the command's last 10 runs, then "class <class>" (the class of the run whose peak it is; older histories have
# none), "cpu <used>/<share> ..." (the command's last runs: the threads each kept busy on average, in hundredths, and
# the threads it had) and "peak <bytes>/<class> ..." (the peaks of the last 10 runs that completed, each with its
# class), written by the jobs (mg_history_note, mg_history_cpu). CLASS is heavy (the default), light (SXIR_MEM_CLASS=light) or
# alone (a job that must run alone: a timed run, or the rerun of a stopped job whose peak needs more than its class may reserve shared).
#   known:   res = peak * 21/16 + 256 MiB, at most the budget. The 21/16 (a quarter, and 5% more)
#            covers the watch's one-second sampling and the run-to-run variation of a command; the
#            256 MiB covers the process start-up of a small job. A job that passes its reservation is stopped (a lower bound of its peak,
#            which the history does not note); it reruns shared with the reservation of that peak (rerun, below), and alone only
#            when that reservation reaches the most its class may reserve shared (the budget, less lrsv when heavy).
#   akin:    a command without history that names commits, when the history holds at least 3 commands of its class that
#            differ from it only in those commits (a word of 7 to 40 hexadecimal digits, with one of 0-9 and one of a-f): the
#            largest of their peaks with the margin of known. Runs of one script on other commits need about the same
#            memory, while the typical peak of all commands can be many times that. No floor: they are measured.
#            It keeps the class heavy, as a guess does. A gate and a gate step are never akin: a step's key
#            names the digest of its packages, which decide its peak.
#   unknown: any other command without history. heavy reserves the typical peak of its kind of command with the same margin, at least
#            SXIR_MEM_DEFAULT_FLOOR_GB (default 4 GiB): the SXIR_MEM_DEFAULT_PCT percentile (default 90) of
#            the peaks of the heavy commands in the history (light runs of a few tests and timed runs do
#            not count, nor histories without a class), of the gates (a key that runs hack/gate.sh) or of
#            the other commands, when the history holds at least SXIR_MEM_DEFAULT_SAMPLES (default 5) of
#            that kind, and the whole budget (less lrsv) when it holds fewer. A job that passes the default is stopped and reruns, as with
#            any reservation, and its first completed run becomes its history, so the default risks a
#            rerun, never the budget. light reserves the same percentile of the peaks of the light commands of its kind with
#            the margin, at least SXIR_MEM_LIGHT_GB (default 4 GiB), and SXIR_MEM_LIGHT_GB when the history
#            holds fewer than SXIR_MEM_DEFAULT_SAMPLES of them.
#   alone:   the whole budget (no reserve: an alone job runs with no other job).
#   declared: SXIR_MEM_RESERVE_GB, when it is set and the job is not alone, in place of the above, at most
#            the budget: a job whose memory is bounded by design (a gate, whose test binaries bound their
#            children) declares that bound, and a history from before the bound does not count. A job that
#            passes it is stopped and reruns, as with any reservation.
#   rerun:   SXIR_MEM_RERUN=<bytes>, set by the wrapper of a job that passed its reservation of <bytes>
#            (hack/memguard-lib.sh mg_rerun_how): the job plans as known from the larger of its history's
#            peak and <bytes>, which the stop shows it reached, in place of a declared reservation. Each
#            rerun so reserves more than the one it passed; when that reaches the most its class may reserve shared, the job
#            reruns alone instead, once.
# tlim is the job's time limit, in seconds of run time, the time it waits in the queue left out, its reruns
# included (hack/memguard-lib.sh mg_deadline_begin). It is SXIR_TIME_LIMIT when that is set (seconds,
# or with the unit s, m or h). Otherwise it is twice the longest of the command's last runs (the history's
# "wall <seconds> ..." line of the runs that ended by themselves, mg_history_wall), at least the floor of its kind
# and at most 8 hours. The longest run, not a percentile: with the go test cache, most runs of a command are
# cached and take seconds, and the run that must not be stopped is the uncached one. The floor covers a command
# whose recorded runs were all cached, or that has none: 30 minutes for a light or heavy job, 2 hours for a gate
# step (SXIR_MEM_KEY gate:<step>), 4 hours for a long-tier job (a gate step gate:test-long... or gate:test-all, or a command with
# sxir_long), for a job that runs alone (a timed run, which should declare its limit) and for a whole gate (a key that
# runs hack/gate.sh: a direct gate run, or one that run-gate.sh queues as one job; a gate whose steps are jobs of
# their own holds no reservation); SXIR_TIME_FLOOR_S, when set, is the floor of every kind. Every job that holds a
# reservation thus has a deadline, which queue-status.sh shows. The limit stops a hung job, and is not meant to stop a slow one: a run that stopped silently for longer
# than its limit is a hang, but a job's output says nothing of its progress (go test prints a package only when it
# ends), so only time can tell.
# cpumax is the most threads the job may take. Its class maximum, at most the total CPU budget, is heavy 12 (3
# binaries of GOMAXPROCS 4), light 4 and alone the number of CPUs less 4; a job admitted as heavy plans at most the total less the CPU
# reserve of the light jobs (SXIR_CPU_LIGHT_RESERVE, default 2, kept when that leaves at least 2). A heavy or light command whose history holds runs
# plans the 90th percentile (nearest rank) of the threads its runs kept busy, x, as the least share that keeps x
# with a tenth of a thread more below 9/10 busy, int((x + 0.1) / 0.9) + 1: the percentile already keeps the runs that
# needed more, so the plan adds only what keeps a run of about the same x from counting as held by its share (below),
# which would plan the class maximum next. The plan is thus a fixed point: a run like the last ones plans the same share again. It is at least 2 and
# at most the class maximum; a run that kept 9/10 of its share busy or more was held by its share, so it counts as
# the class maximum. The percentile, not the mean, keeps the runs that needed
# more. The memory reservation does not decide the CPUs: mg_res_admit gives a job min(cpumax, the free threads),
# and admits it only with at least 2 free threads; the job's -p and GOMAXPROCS are set within the threads it
# gets (env), so a share planned from the history bounds the job's parallelism too.
if [ "$mode" = plan ]; then
	# A key is one line, as mg_key writes it; a key of several lines from another caller is folded the same way,
	# so that it names the same history.
	key=${2-}; key=${key//$'\n'/ }; class=${3:-heavy}
	case $class in heavy | light | alone) ;; *) die "plan takes the class heavy, light or alone, not '$class'" ;; esac
	ncpu=$(mg_cpu_count) || exit 1
	total=${SXIR_CPU_BUDGET:-$ncpu}
	case $total in '' | *[!0-9-]*) die "SXIR_CPU_BUDGET must be a positive integer, not '$total'" ;; esac
	[ "$total" -ge 1 ] || total=1
	[ "$total" -le "$ncpu" ] || total=$ncpu
	most_alone=$(cpu_alone "$ncpu")
	light_gb=${SXIR_MEM_LIGHT_GB:-4}
	declared=${SXIR_MEM_RESERVE_GB:-}
	case $declared in '' ) ;; *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_RESERVE_GB must be a positive number of GiB, not '$declared'" ;; esac
	case $light_gb in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_LIGHT_GB must be a positive number of GiB, not '$light_gb'" ;; esac
	peak= runs= walls=
	if [ "$class" != alone ] && [ -n "$key" ]; then
		hist=$dir/reserve/history/$(printf '%s' "$key" | shasum | cut -c1-40)
		if [ -f "$hist" ]; then
			peak=$(awk 'NR == 1 { print $1; exit }' "$hist")
			runs=$(awk 'NR > 1 && $1 == "cpu" { $1 = ""; print; exit }' "$hist")
			walls=$(awk 'NR > 1 && $1 == "wall" { $1 = ""; print; exit }' "$hist")
		fi
		case $peak in '' | *[!0-9]*) peak= ;; esac
		# A gate step keyed by its packages ("gate:<step>@<digest>", hack/gate.sh run_step) that has no runs of its
		# own over this set plans its threads from the latest run of the step over any set: the threads a step keeps
		# busy follow its binaries more than its packages, and without it the plan would be the class maximum, which
		# a step admitted at its plan (SXIR_CPU_AT_PLAN=1) waits for whole. The latest run is the last on the cpu
		# line of the step's history written last.
		case $key in
		gate:*@*)
			if [ -z "$runs" ] && [ -d "$dir/reserve/history" ]; then
				# One awk reads the histories, newest first, and stops at the first of the step that has a cpu line. Its
				# early exit ends the pipe that feeds it the names: the status of the pipe is not the result, the output is.
				runs=$(cd "$dir/reserve/history" && ls -t 2>/dev/null | grep -E '^[0-9a-f]{40}$' |
					K=${key%%@*}@ awk '{
						f = $0; n = 0; m = 0; got = ""
						while ((getline line < f) > 0) {
							if (++n == 1) { k = line; sub(/^[0-9]+ /, "", k); m = (index(k, ENVIRON["K"]) == 1); if (!m) break; continue }
							split(line, w, " ")
							if (w[1] == "cpu" && w[2] != "") { got = line; sub(/.* /, "", got); break }
						}
						close(f)
						if (got != "") { print got; exit }
					}') || true
			fi
			;;
		esac
	fi
	rerun=${SXIR_MEM_RERUN:-}
	case $rerun in '' ) ;; *[!0-9]* | 0*) die "SXIR_MEM_RERUN must be the positive number of bytes of the reservation a job passed, not '$rerun'" ;; esac
	if [ -n "$rerun" ] && [ "$class" != alone ]; then
		declared=
		if [ -z "$peak" ] || [ "$peak" -lt "$rerun" ]; then peak=$rerun; fi
	fi
	# A command without history: akin, the largest peak of the commands of its class that differ from it only in the
	# commits they name (see akin above), or 0, and typical, the SXIR_MEM_DEFAULT_PCT percentile (nearest
	# rank) of the peaks of the commands of its class and kind in the history, a gate (hack/gate.sh) or any
	# other command, when the history holds at least SXIR_MEM_DEFAULT_SAMPLES of them; empty otherwise. The history files
	# are the 40-digit names; a "<name>.<pid>" is a history being written. The key reaches awk through the
	# environment, not -v: -v rejects a value with a newline and rewrites its backslash escapes, and a key is a
	# command, which may hold both.
	pct=${SXIR_MEM_DEFAULT_PCT:-90}
	case $pct in '' | *[!0-9]* | 0) die "SXIR_MEM_DEFAULT_PCT must be an integer from 1 to 100, not '$pct'" ;; esac
	[ "$pct" -le 100 ] || die "SXIR_MEM_DEFAULT_PCT must be an integer from 1 to 100, not '$pct'"
	samples=${SXIR_MEM_DEFAULT_SAMPLES:-5}
	case $samples in '' | *[!0-9]* | 0) die "SXIR_MEM_DEFAULT_SAMPLES must be a positive integer, not '$samples'" ;; esac
	floor_gb=${SXIR_MEM_DEFAULT_FLOOR_GB:-4}
	case $floor_gb in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_DEFAULT_FLOOR_GB must be a positive number of GiB, not '$floor_gb'" ;; esac
	akin= typical= peaks=
	if [ "$class" != alone ] && [ -z "$peak" ] && [ -d "$dir/reserve/history" ]; then
		peaks=$(find "$dir/reserve/history" -type f -name '[0-9a-f]*' ! -name '*.*' -exec awk -v C="$class" 'FNR == 1 { l = $0 } FNR == 2 && $1 == "class" && $2 == C { print l }' {} + 2>/dev/null | K=$key awk -v Q="$pct" -v S="$samples" '
			function kind(k) { return k ~ /gate\.sh( |$)/ ? "gate" : "other" }
			# script(k) is k with each commit it names replaced, or empty when it names none.
			function script(k,   w, c, i, s, named) {
				if (k ~ /^gate:/ || kind(k) == "gate") return ""
				c = split(k, w, " ")
				for (i = 1; i <= c; i++) {
					if (w[i] ~ /^[0-9a-f]+$/ && w[i] ~ /[0-9]/ && w[i] ~ /[a-f]/ && length(w[i]) >= 7 && length(w[i]) <= 40) { w[i] = "<commit>"; named = 1 }
					s = s " " w[i]
				}
				return named ? s : ""
			}
			BEGIN { want = kind(ENVIRON["K"]); mine = script(ENVIRON["K"]) }
			$1 ~ /^[0-9]+$/ {
				k = $0; sub(/^[0-9]+ /, "", k)
				if (kind(k) == want) v[n++] = $1 + 0
				if (mine != "" && script(k) == mine) { like++; if ($1 + 0 > most) most = $1 + 0 }
			}
			END {
				printf "%d ", (like >= 3 ? most : 0)
				if (n < S) exit
				for (i = 1; i < n; i++) { x = v[i]; for (j = i - 1; j >= 0 && v[j] > x; j--) v[j + 1] = v[j]; v[j + 1] = x }
				r = int((Q * n + 99) / 100); if (r < 1) r = 1
				printf "%d", v[r - 1]
			}') || peaks=
		read -r akin typical <<< "$peaks"
		[ "${akin:-0}" != 0 ] || akin=
	fi
	# The memory reservation is planned from the budget alone. The CPU maximum is a class limit: a heavy job
	# (and a gate) runs at most 3 binaries of GOMAXPROCS 4; a light job 4 threads; an alone job the whole
	# CPU budget. Below it, the command's runs plan its threads (see above). The share it gets is chosen at
	# admission, from the CPUs that are free then.
	# margin is the one margin of every planned peak (known, akin, typical and rerun): 21/16 of it plus 256 MiB.
	small_gb=${SXIR_MEM_SMALL_GB:-2}
	case $small_gb in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_SMALL_GB must be a positive number of GiB, not '$small_gb'" ;; esac
	lrsv_gb=${SXIR_MEM_LIGHT_RESERVE_GB:-$light_gb}
	case $lrsv_gb in '' | *[!0-9.]* | *.*.* | .*) die "SXIR_MEM_LIGHT_RESERVE_GB must be a number of GiB, not '$lrsv_gb'" ;; esac
	cpu_rsv=${SXIR_CPU_LIGHT_RESERVE:-2}
	case $cpu_rsv in '' | *[!0-9]*) die "SXIR_CPU_LIGHT_RESERVE must be a nonnegative integer, not '$cpu_rsv'" ;; esac
	read -r res cpumax eclass lrsv <<< "$(awk -v RS_="$cpu_rsv" -v B="$budget" -v P="$peak" -v L="$light_gb" -v D="$declared" -v A="$akin" -v Y="$typical" -v F="$floor_gb" -v C="$class" -v T="$total" -v R="$runs" -v RR="$rerun" -v SG="$small_gb" -v LR="$lrsv_gb" -v MA="$most_alone" '
	function margin(p) { return int(p * 21 / 16) + 256 * 2 ^ 20 }
	BEGIN {
		gib = 2 ^ 30; b = int(B * gib)
		if (C == "alone") r = b
		else if (D != "") { r = int(D * gib); if (r > b || r <= 0) r = b }
		else if (P != "") { r = margin(P); if (r > b) r = b }
		else if (A != "") { r = margin(A); if (r > b) r = b }
		else if (Y != "") { r = margin(Y); f = int((C == "light" ? L : F) * gib); if (r < f) r = f; if (r > b) r = b }
		else if (C == "light") { r = int(L * gib); if (r > b) r = b }
		else r = b
		m = C == "alone" ? MA : (C == "light" ? 4 : 12); if (m > T) m = T
		if (C != "alone") {
			n = 0
			k = split(R, w, " ")
			for (i = 1; i <= k; i++) {
				if (split(w[i], u, "/") != 2 || u[1] !~ /^[0-9]+$/ || u[2] !~ /^[0-9]+$/ || u[2] == 0) continue
				d[n++] = u[1] >= u[2] * 90 ? m * 100 : u[1] + 0
			}
			if (n > 0) {
				for (i = 1; i < n; i++) { x = d[i]; for (j = i - 1; j >= 0 && d[j] > x; j--) d[j + 1] = d[j]; d[j + 1] = x }
				q = int((90 * n + 99) / 100); if (q < 1) q = 1
				c = int((d[q - 1] + 10) / 90) + 1
				lo = T < 2 ? 1 : 2; if (c < lo) c = lo
				if (c < m) m = c
			}
		}
		# The class of the admission: a heavy command whose recorded history shows it small (a measured peak under
		# SXIR_MEM_SMALL_GB and runs that plan at most 2 threads), with no declared reservation and no rerun, is
		# admitted as light. Without that history it stays heavy.
		e = C
		if (C == "heavy" && D == "" && RR == "" && P != "" && P + 0 < SG * gib && n > 0 && m <= 2) e = "light"
		# The memory reserve of the light jobs, kept only when it is at most half the budget; a job admitted as heavy
		# plans at most the budget less it.
		lr = int(LR * gib); if (lr * 2 > b) lr = 0
		# The CPU reserve of the light jobs: a job admitted as heavy plans at most the CPU budget less it (when that
		# leaves at least 2).
		if (e == "heavy" && T - RS_ >= 2 && m > T - RS_) m = T - RS_
		if (e == "heavy" && r > b - lr) r = b - lr
		printf "%d %d %s %d", r, m, e, lr
	}')"
	# The time limit (see tlim above): declared, or from the longest of the command's runs within the floor and the
	# ceiling of its kind.
	tdecl=${SXIR_TIME_LIMIT:-}
	if [ -n "$tdecl" ]; then
		tnum=${tdecl%[smh]}
		case $tnum in '' | *[!0-9]* | 0*) die "SXIR_TIME_LIMIT must be a positive number of seconds, with s, m or h as its unit or none, not '$tdecl'" ;; esac
	fi
	tfloor=${SXIR_TIME_FLOOR_S:-}
	case $tfloor in *[!0-9]*) die "SXIR_TIME_FLOOR_S must be a number of seconds, not '$tfloor'" ;; esac
	tlim=$(K=$key awk -v D="$tdecl" -v C="$class" -v W="$walls" -v F="$tfloor" '
	BEGIN {
		if (D != "") { u = substr(D, length(D)); n = D + 0; t = u == "h" ? n * 3600 : (u == "m" ? n * 60 : n); printf "%d", t; exit }
		k = ENVIRON["K"]
		if (k ~ /^gate:test-(long|all)/ || k ~ /sxir_long/ || C == "alone" || (k !~ /^gate:/ && k ~ /gate\.sh( |$)/)) floor = 14400
		else if (k ~ /^gate:/) floor = 7200
		else floor = 1800
		if (F != "") floor = F + 0
		ceil = 28800; if (floor > ceil) ceil = floor
		m = 0
		c = split(W, w, " ")
		for (i = 1; i <= c; i++) if (w[i] ~ /^[0-9]+$/ && w[i] + 0 > m) m = w[i] + 0
		t = 2 * m; if (t < floor) t = floor; if (t > ceil) t = ceil
		printf "%d", t
	}')
	# %.17g prints a binary fraction of GiB exactly, so that SXIR_MEM_CAP_GB reads back the same bytes.
	printf 'res=%s cpumax=%s total=%s budget=%s dir=%s class=%s lrsv=%s tlim=%s\n' "$res" "$cpumax" "$total" "$(awk -v B="$budget" 'BEGIN { printf "%d", B * 2 ^ 30 }')" "$dir" "$eclass" "$lrsv" "$tlim"
	exit 0
fi

src=$root/internal/testing/memguard
[ -d "$src" ] || die "$src is missing"
hash=$({ cat "$src"/*.go; go env GOVERSION GOOS GOARCH; } | shasum | cut -c1-16) || die "cannot hash $src"
[ -n "$hash" ] || die "cannot hash $src"
bin=$build/memguard-$hash
if [ ! -x "$bin" ]; then
	tmp=$bin.tmp.$$
	(cd "$root" && GOFLAGS= CGO_ENABLED=0 go build -trimpath -o "$tmp" ./internal/testing/memguard) || { rm -f "$tmp"; die "cannot build memguard"; }
	mv -f "$tmp" "$bin" || die "cannot install $bin"
fi
# go test -exec takes one word: the link named -exec runs memguard exec.
if [ ! -x "$bin-exec" ]; then
	ln -f "$bin" "$bin-exec.$$" && mv -f "$bin-exec.$$" "$bin-exec" || die "cannot link $bin-exec"
fi
if [ "$mode" = build ]; then echo "$bin"; exit 0; fi

# timed_polls: a timed run polls less often, so that the guard takes less of the machine it measures:
# each binary every 250 ms and the job every 2 s.
timed_polls() {
	q SXIR_MEM_POLL_MS 250
	q SXIR_MEM_WATCH_MS 2000
}
# The tree of the working directory declares build flags for its go commands (hack/build-flags.sh).
flags=$("$root/hack/build-flags.sh" merge) || die "cannot take the build flags of the tree (above)"
case " $flags " in
*" -exec="*)
	# Wired already: a nested call keeps the outer guard, its share and its ledger.
	case " $flags " in *" -exec="*/memguard-*-exec" "*) ;; *) die "GOFLAGS sets another -exec: $flags" ;; esac
	q GOFLAGS "$flags"
	q SXIR_MEM_DIR "$dir"
	q SXIR_MEM_BUDGET_GB "$budget"
	q SXIR_MEM_CAP_GB "${SXIR_MEM_CAP_GB:-$budget}"
	q SXIR_MEM_PROCS "${SXIR_MEM_PROCS:-1}"
	q SXIR_MEM_SOFT "${SXIR_MEM_SOFT:-1}"
	q SXIR_MEM_BIN "${SXIR_MEM_BIN:-$bin}"
	if [ "${2:-}" = timed ]; then
		# A timed job inside a guarded binary drops the GOMEMLIMIT that the outer guard set.
		q SXIR_MEM_SOFT 0
		[ "${SXIR_MEM_GOMEMLIMIT_SET:-}" != 1 ] || echo "unset GOMEMLIMIT SXIR_MEM_GOMEMLIMIT_SET"
		timed_polls
	fi
	exit 0
	;;
esac
# The CPU budget: the threads a job may keep busy, -p times each binary's GOMAXPROCS.
ncpu=$(mg_cpu_count) || exit 1
cpu=${SXIR_CPU_BUDGET:-$ncpu}
case $cpu in '' | *[!0-9-]*) die "SXIR_CPU_BUDGET must be a positive integer, not '$cpu'" ;; esac
[ "$cpu" -ge 1 ] || cpu=1
[ "$cpu" -le "$ncpu" ] || cpu=$ncpu
cpu_per=${SXIR_CPU_PER_TEST:-4}
case $cpu_per in '' | *[!0-9]* | 0) die "SXIR_CPU_PER_TEST must be a positive integer, not '$cpu_per'" ;; esac
case ${GOMAXPROCS:-1} in '' | *[!0-9]* | 0) die "GOMAXPROCS must be a positive integer, not '$GOMAXPROCS'" ;; esac
if [ "${2:-}" = timed ]; then
	# A timed run measures one binary at a time with the threads of a job that runs alone.
	procs=1 soft=0
	most_alone=$(cpu_alone "$ncpu")
	[ "$cpu" -le "$most_alone" ] || cpu=$most_alone
	timed_polls
else
	soft=1
	procs=${SXIR_MEM_PROCS:-}
	if [ -z "$procs" ]; then
		per=${SXIR_MEM_PER_TEST_GB:-4}
		case $per in '' | *[!0-9]* | 0) die "SXIR_MEM_PER_TEST_GB must be a positive integer, not '$per'" ;; esac
		procs=$(awk -v b="$cap" -v p="$per" 'BEGIN { n = int(b / p); print (n < 1 ? 1 : n) }')
		byc=$((cpu / cpu_per)); [ "$byc" -ge 1 ] || byc=1
		[ "$byc" -ge "$procs" ] || procs=$byc
	fi
	case $procs in '' | *[!0-9]* | 0) die "SXIR_MEM_PROCS must be a positive integer, not '$procs'" ;; esac
fi
[ "$procs" -le "$cpu" ] || procs=$cpu
gmp=$((cpu / procs))
[ -z "${GOMAXPROCS:-}" ] || [ "$GOMAXPROCS" -ge "$gmp" ] || gmp=$GOMAXPROCS
flags="$flags -exec=$bin-exec -p=$procs"
q GOFLAGS "${flags# }"
q GOMAXPROCS "$gmp"
q SXIR_CPU_BUDGET "$cpu"
q SXIR_MEM_DIR "$dir"
q SXIR_MEM_BUDGET_GB "$budget"
q SXIR_MEM_CAP_GB "$cap"
q SXIR_MEM_PROCS "$procs"
q SXIR_MEM_SOFT "$soft"
q SXIR_MEM_BIN "$bin"
