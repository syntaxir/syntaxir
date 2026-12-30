#!/usr/bin/env bash
# Run the validation levels of docs/development.md with one command, so that every contributor checks the same things.
#
#	hack/gate.sh [--base REV] [--keep-going] [--summary FILE] [--passes DIR] [--plan FILE] [--dry-run] LEVEL...
#
# Levels (several may be given; a step that two levels share runs once):
#   auto    the levels that the change since REV needs, as hack/gate-levels.sh chooses them (the classifier that the
#           landing train uses too): engine when it touches internal/runtime/, pkg/runtime/, internal/backend/ or
#           internal/testing/codegentest/ or a golden path (GATE_GOLDEN_PATHS), or when hack/affected-tests.sh reports go generate or alpha-parsers as
#           affected (a change of the generator or of a package it imports); otherwise code when any package is
#           affected or when a path outside docs/, spec/, site/ and README.md that affects no package changed; docs
#           beside either when docs/, spec/, site/ or README.md changed, and docs alone when nothing else applies. It
#           prints the levels and the reason, and chooses docs and engine when the changes or the affected packages
#           cannot be computed.
#   docs    go vet ./..., the check that every test that docs/design/proof-evidence.md names is declared, the check
#           that spec/proofs/lowering.md lists the steps of the compiler, the tests of the site module, and a site build
#           with its link check (without the WebAssembly binary, which the playground checks cover).
#   code    go build ./..., go vet ./..., go vet under each sxir_* build tag of the packages whose files the
#           tag selects or removes (hack/vet-tags.sh), and
#           go test of the packages that changed since REV and of every package that depends on them
#           (hack/affected-tests.sh, which uses go list), each of the longest packages ($GATE_HEAVY) in a step of
#           its own (test_steps).
#   engine  code, with the default-tier tests replaced by the same packages in the long tier (-tags sxir_long, which
#           includes the default tier) and, at the same time as those, hack/test-alpha-parsers.sh and
#           hack/test-reference-tags.sh, the last only when the affected packages include internal/runtime/engine,
#           internal/runtime/state or internal/runtime/document (the reference tags build the engine; it also fails
#           closed: it is planned when the affected packages cannot be computed); then go generate
#           ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog with a check that it changed
#           nothing.
#   full    only the long tier of the affected packages (the test-long steps that engine also plans, test_steps; a step
#           that two levels share runs once).
#   all     go test -tags sxir_long ./... (the whole tree, in the long tier), with the longest packages named first,
#           for a release; it replaces the affected-package test steps that engine and full plan.
#
# The gate runs what the change can affect and nothing more: the generate step only when the affected computation
# reports a generator, a generator input or a generated file, alpha-parsers only when it reports the generator, a grammar or a runtime
# library, the site steps only when docs/, spec/, site/ or README.md changed since REV. vet and build always run. A
# step that is left out is planned and recorded as "NAME skipped (REASON)", never silently. Every condition fails
# closed: when the affected packages or the changed files cannot be computed, the step runs, and the test steps then
# run every package.
#
# REV is the base of the change (default origin/main); the changed packages are those of REV..HEAD, so commit before
# running. Steps run in order and the gate stops at the first failure, so that a heavy step does not run after a
# failed one; --keep-going runs them all. The long-tier tests, alpha-parsers and reference-tags are independent and
# none of them changes the tree, so they run as one group at the same time: the tests in the foreground with their
# output as it comes, the others with their output printed under a heading when the group has ended. Every step of the
# group runs to its end, and a failure stops the gate after the group; each records its own seconds, so the seconds
# of a group overlap. GATE_PARALLEL=0 runs every step on its own. One line per step (name, exit code, seconds, run time) goes to the summary file
# (default: gate-summary.<pid>.txt in $TMPDIR) and is printed at the end. The exit status is non-zero if a step failed.
# --dry-run prints the steps and runs nothing.
#
# --passes DIR (run-gate.sh sets it in a landing train) records in DIR every step that ran, with its inputs, as soon as it
# ends, also in a gate that fails later, and does not run a step again whose recorded pass on another commit holds for
# this one: no path that changed in between is an input of the step. hack/gate-carry.py has the rule; hack/gate-inputs.txt
# lists the inputs, and a step that it does not decide runs. Such a step is listed as "NAME carried (passed on COMMIT in
# RUN)"; the landing checks the same rule again from the records. --plan FILE writes the plan for gate-carry.py: the name,
# the reason why it is left out, the environment, the packages and the command of each step, each ended by a NUL.
#
# Before the first step the gate checks what the planned steps need (hack/gate-env.sh: Go, Node, the alpha-parsers
# checkout), its own settings and, with --passes, that the tree has no uncommitted changes, and stops with status 2 and every problem that it found.
#
# For callers (scripts, lock wrappers): the gate never prompts and reads no standard input. Exit status 0: every step
# passed; 2: a usage error, before any step ran; otherwise the exit status of the first step that failed (the summary
# names it; 1 for a step that exited 1, 76 for a step that memory stopped, 77 for a step stopped at its time limit, which
# is reported as failed, never as skipped). The summary file has one
# tab-separated line per step, "NAME<TAB>exit N<TAB>Ss<TAB>ran Rs" for a step that ran (S the seconds from its start to its
# end, R the seconds its job ran, its queue waits left out, which its time limit counts), "NAME<TAB>skipped (REASON)" for one that
# was left out and "NAME<TAB>carried (passed on COMMIT in RUN)" for one whose earlier pass holds, in plan order; with a fail-fast stop the failed step is in the last step or group that ran.
#
# Memory: every go command of the gate starts its binaries through memguard (hack/memguard.sh env, unless the
# environment is wired already, as testslot.sh and benchlock.sh wire it), which keeps the machine's guarded work within
# SXIR_MEM_BUDGET_GB (default 44): a binary starts only when there is room for it, and when the sum passes the budget
# the largest part is stopped, a test binary with its goroutine stacks and "memory budget exceeded". go runs at most
# -p binaries at once (the budget over SXIR_MEM_PER_TEST_GB, default 4, and the CPU bound below). Each of the longest
# packages ($GATE_HEAVY) is a step of its own, and internal/backend/codegen/golang/print one step per shard of its tests
# (test_steps, affected_cmd), so that with a step wrapper no job holds the memory of another's packages, and each
# runs its one binary with the job's whole reservation and CPU share. A failure to set the guard up stops the gate with status 2. A gate run outside the queue
# scripts is a guarded job of its own (hack/memguard-lib.sh mg_run: the history of its command, or the whole budget when
# it has none; SXIR_MEM_CLASS=light plans a light job), waits until the reservation fits, runs under a watch that counts
# its other processes, and exits 76 when memory stops it. A gate with GATE_STEP_WRAP set (run-gate.sh) holds no memory
# itself: each step runs through that wrapper (benchlock.sh, or testslot.sh), as a job of its own with its own
# reservation (run_step), so the steps hold the budget only while they run and a step of another gate or a targeted
# test runs beside them while the reservations fit. fmt and selftest, which compile and run no test, are no jobs: the
# gate runs them itself, without waiting. Each such job is admitted only with the threads that its plan
# gives it (SXIR_CPU_AT_PLAN, run_step). The same environment keeps the gate within the CPU budget, SXIR_CPU_BUDGET (default the number of
# CPUs): -p times each binary's GOMAXPROCS stays within it, the steps of a group that run at the same time split it
# among them (hack/memguard.sh share), as the tags of hack/test-reference-tags.sh split their step's share, and a direct run's command runs at nice 10.
#
# The gate exports SXIR_MUTANTS_BASE (the base revision) for the tests that run mutants; see docs/development.md.
# GATE_PARALLEL (default 1; 0 disables) runs the group above at the same time.
# GATE_SHARDS (default 2; 1 disables) is the number of shards, each a step, of the tests of internal/backend/codegen/golang/print.
# GATE_REST_PROCS (default 3) is the number of test binaries at once (go test -p) of the step of the packages without a step
# of their own (test_steps).
# Environment: GATE_STEP_WRAP (benchlock.sh or testslot.sh) and GATE_STEP_TAG run the steps through that wrapper (run-gate.sh
# sets them; see run_step). GATE_NICE (default 0) is the nice(1) increment of every step, and GOMAXPROCS, GOFLAGS and the other Go
# variables pass through. GATE_SELFTEST_FAIL=1 adds a step that fails first, to show that the gate stops.
# GATE_AFFECTED_CMD replaces hack/affected-tests.sh (GATE_AFFECTED_CMD=false shows that a failed computation runs everything).
# The step commands are single-quoted on purpose: they expand when the step runs.
# shellcheck disable=SC2016,SC2028
set -euo pipefail

base=origin/main
keep=0
dry=0
summary=
passes=
plan=
levels=()
while [ $# -gt 0 ]; do
	case $1 in
	--base) [ $# -ge 2 ] || { echo "gate: --base needs a revision" >&2; exit 2; }; base=$2; shift 2 ;;
	--summary) [ $# -ge 2 ] || { echo "gate: --summary needs a file" >&2; exit 2; }; summary=$2; shift 2 ;;
	--passes) [ $# -ge 2 ] || { echo "gate: --passes needs a directory" >&2; exit 2; }; passes=$2; shift 2 ;;
	--plan) [ $# -ge 2 ] || { echo "gate: --plan needs a file" >&2; exit 2; }; plan=$2; shift 2 ;;
	--keep-going) keep=1; shift ;;
	--dry-run) dry=1; shift ;;
	-h | --help) sed -n '2,/^set -/p' "$0" | sed '$d; s/^# \{0,1\}//'; exit 0 ;;
	auto | docs | code | engine | full | all) levels+=("$1"); shift ;;
	*) echo "gate: unknown argument $1 (levels: auto docs code engine full all)" >&2; exit 2 ;;
	esac
done
[ ${#levels[@]} -gt 0 ] || { echo "usage: hack/gate.sh [--base REV] [--keep-going] [--summary FILE] [--passes DIR] [--plan FILE] [--dry-run] auto|docs|code|engine|full|all..." >&2; exit 2; }

[ -z "$summary" ] || case $summary in /*) ;; *) summary=$PWD/$summary ;; esac
[ -z "$passes" ] || case $passes in /*) ;; *) passes=$PWD/$passes ;; esac
[ -z "$plan" ] || case $plan in /*) ;; *) plan=$PWD/$plan ;; esac
root=$(git rev-parse --show-toplevel)
cd "$root"
# The tree's build flags (hack/goflags) apply to every go command of the gate, the steps outside the queue included.
if [ -f "$root/hack/goflags" ]; then
	GOFLAGS=$("$root/hack/build-flags.sh" merge "$root") || { echo "gate: cannot take the build flags of the tree (above)" >&2; exit 2; }
	export GOFLAGS
fi
# shellcheck source=gate-levels.sh
. "$root/hack/gate-levels.sh"
nice_n=${GATE_NICE:-0}
# GATE_STEP_WRAP (benchlock.sh or testslot.sh, set by run-gate.sh) runs the steps through that wrapper, each as a job of
# its own (see run_step below); GATE_STEP_TAG names the steps' jobs.
wrap=${GATE_STEP_WRAP:-}
wrap_tag=${GATE_STEP_TAG:-gate}
[ -n "$summary" ] || summary=${TMPDIR:-/tmp}/gate-summary.$$.txt

names=()
descs=()
cmds=()
besides=()
envs=()
pkgsof=()
keysof=()
# The problems of the gate's settings (test_steps), reported with those of the environment before the first step.
problems=()
# step NAME DESCRIPTION COMMAND [beside] [ENV] [PACKAGES]: append a step unless one of that name is already planned. COMMAND runs
# through bash -c in the root of the tree, so it may be a shell fragment. A step marked beside runs concurrently with
# the planned steps next to it that are marked too (see the run loop below). ENV, words NAME=VALUE, is the environment
# of the step's job: a step wrapper is started with it (run_step), so that it plans the job. PACKAGES are the packages
# whose tests are all that the step runs, for hack/gate-carry.py; none for any other step, which is never carried.
# KEY is the step's reservation history key (run_step), "gate:NAME" when none is given.
step() {
	local n
	for n in ${names[@]+"${names[@]}"}; do [ "$n" = "$1" ] && return 0; done
	names+=("$1")
	descs+=("$2")
	cmds+=("$3")
	besides+=("$([ "${4:-}" = beside ] && echo 1 || echo 0)")
	envs+=("${5:-}")
	pkgsof+=("${6:-}")
	keysof+=("${7:-gate:$1}")
}

# The packages whose tests take longest, longest first. In the test steps of the code, engine and full levels each of
# these that is affected runs as a step of its own (test_steps), and internal/backend/codegen/golang/print, the first,
# in GATE_SHARDS steps. In the test-all step of the all level only the order changes: go test starts the test runs of
# its packages in the order of its arguments, at most -p at a time, so a long package named late starts after the
# short ones and ends the run alone; naming these first lets them overlap with each other and with the rest. A package
# that no longer exists makes go test fail, so the list cannot go stale silently.
export GATE_HEAVY='syntaxir.dev/sxir/internal/backend/codegen/golang/print syntaxir.dev/sxir/internal/backend/codegen/common syntaxir.dev/sxir/internal/backend/codegen/typescript/print syntaxir.dev/sxir/internal/runtime/engine syntaxir.dev/sxir/internal/testing/archtest syntaxir.dev/sxir/internal/frontend/parser syntaxir.dev/sxir/pkg/runtime/libgo syntaxir.dev/sxir/internal/analysis/complexity syntaxir.dev/sxir/spec/language syntaxir.dev/sxir/internal/testing/complexitytest'

# affected_cmd GO-TEST-ARGS PART [OWN]: go test over the packages of the changes since $GATE_BASE and their reverse
# dependencies, split into parts that the gate plans as steps of their own (test_steps), so that with a step wrapper
# each part is a job with its own reservation and CPU share (run_step): the queue admits each with the memory and the
# threads that its own history plans, runs them side by side while they fit and one after the other otherwise, and no
# job holds the memory of another's packages. PART is one of:
#   pkg PKG     the tests of one package of $GATE_HEAVY other than internal/backend/codegen/golang/print;
#   shard K N   shard K of N of internal/backend/codegen/golang/print, the longest package: the top-level tests (Test,
#               Fuzz and Example functions, from go test -list), every N-th one from the K-th in sorted order; N 1 is
#               the package unsharded;
#   rest        every other affected package, with OWN, the packages that have steps of their own, left out; the
#               gate leaves the step out when the affected packages are known and all of them have steps of their own.
# The gate plans the pkg and shard parts only for affected packages (failing closed: when the affected packages
# cannot be computed, every one of them is planned), so these parts run their package without asking again. The rest
# part computes the affected packages when it runs and fails closed: when they cannot be computed it runs every
# package of the module except those of OWN. A shard fails closed too: when its test list fails or is empty, it runs
# the whole package, so that no test is left out whatever the other shards do; the shards of one tree list the same
# tests, so that otherwise every test runs in exactly one shard. A shard runs at most GATE_SHARD_CHILD_BUILDS
# (default 2) go or node children at once (SXIR_TEST_CHILD_BUILDS, internal/testing/childexec): its tests compile
# generated parsers, one package per child, so that a shard stays near its own memory plus two compiles, about 6 GB.
affected_cmd() {
	local tpl
	IFS= read -r -d '' tpl <<'EOS' || true
args='@ARGS@'
set -- @PART@
own='@OWN@'
case $1 in
pkg) echo "gate: affected $2"; exec go test -count=1 $args "$2" ;;
shard)
	shardpkg=syntaxir.dev/sxir/internal/backend/codegen/golang/print
	k=$2 n=$3
	echo "gate: affected $shardpkg"
	[ "$n" -gt 1 ] || exec go test -count=1 $args "$shardpkg"
	list=$(go test $args -list . "$shardpkg" 2>/dev/null | grep -E "^(Test|Fuzz|Example)" | LC_ALL=C sort || true)
	if [ -z "$list" ]; then
		echo "gate: no test list for $shardpkg; shard $k runs the whole package" >&2
		exec go test -count=1 $args "$shardpkg"
	fi
	part=$(printf "%s\n" "$list" | awk -v k="$k" -v s="$n" "NR % s == k")
	total=$(printf "%s\n" "$list" | grep -c .)
	if [ -z "$part" ]; then echo "gate: $shardpkg: shard $k of $n has none of its $total tests"; exit 0; fi
	echo "gate: $shardpkg: shard $k of $n, $(printf "%s\n" "$part" | grep -c .) of $total tests"
	re="^($(printf "%s\n" "$part" | paste -sd"|" -))\$"
	SXIR_TEST_CHILD_BUILDS=${GATE_SHARD_CHILD_BUILDS:-2} exec go test -count=1 $args -run "$re" "$shardpkg"
	;;
esac
if raw=$("${GATE_AFFECTED_CMD:-hack/affected-tests.sh}" "$GATE_BASE" HEAD); then
	# grep exits with 1 when it keeps no line; any other failure must not pass for an empty list.
	pkgs=$(printf "%s\n" "$raw" | { grep -v "^#" || [ $? = 1 ]; }) || { echo "gate: cannot read the affected packages" >&2; exit 1; }
else
	echo "gate: the affected packages could not be computed; testing every package" >&2
	# go list takes the build tags of the run (and none of its test flags), so that a package that builds only
	# under them is listed.
	lt=
	set -- $args
	while [ $# -gt 0 ]; do case $1 in -tags) lt="-tags ${2:-}"; shift ;; -tags=*) lt=$1 ;; esac; shift; done
	pkgs=$(go list $lt ./...) || { echo "gate: go list ./... failed" >&2; exit 1; }
fi
[ -z "$own" ] || pkgs=$(printf "%s\n" "$pkgs" | { grep -Fvx -f <(printf "%s\n" $own) || [ $? = 1 ]; }) || { echo "gate: cannot tell the packages without a step of their own" >&2; exit 1; }
[ -n "$pkgs" ] || { echo "gate: no package without a step of its own affected since $GATE_BASE"; exit 0; }
echo "$pkgs" | sed "s/^/gate: affected /"
exec go test -count=1 $args $pkgs
EOS
	tpl=${tpl//@ARGS@/$1}
	tpl=${tpl//@OWN@/${3:-}}
	printf '%s' "${tpl//@PART@/$2}"
}
# snap hashes the tracked changes and the untracked files, to see that a step left the tree as it found it.
snap_def='snap() { { git diff HEAD --binary; git ls-files -o --exclude-standard -z | xargs -0 shasum 2>/dev/null || true; } | shasum; }'

[ "${GATE_SELFTEST_FAIL:-0}" != 1 ] || step selftest 'a step that fails (GATE_SELFTEST_FAIL)' false

# What a change affects, computed once and only when a conditional step asks. Every answer fails closed: when the
# affected packages or the changed files cannot be computed, a step is planned. aff_has_pkg PKG..., aff_has_marker NAME
# (a "# NAME" line of hack/affected-tests.sh) and docs_changed succeed when the step has to run.
# has_line, the loading and the auto choice are those of hack/gate-levels.sh, which the landing train uses too.
aff_state=
aff_raw=
chg_state=
chg=
affected_load() {
	[ -z "$aff_state" ] || return 0
	gate_levels_load "$base"
}
aff_has_pkg() { # aff_has_pkg PATH...: one of the module-relative packages is affected
	affected_load
	[ "$aff_state" = ok ] || return 0
	local p
	for p in "$@"; do has_line "$aff_raw" -x "syntaxir.dev/sxir/$p" && return 0; done
	return 1
}
aff_has_marker() { affected_load; [ "$aff_state" = ok ] || return 0; has_line "$aff_raw" -x "# $1"; }
docs_changed() { affected_load; [ "$chg_state" = ok ] || return 0; has_line "$chg" -E "$GATE_DOCS_PATHS"; }
# skipstep NAME REASON: a step that the gate leaves out, listed in the plan and the summary as "NAME skipped (REASON)".
skipstep() { step "$1" "skipped ($2)" ":skip:$2"; }

want() { local l; for l in "${levels[@]}"; do [ "$l" = "$1" ] && return 0; done; return 1; }

# auto (see the header): it replaces itself in the levels by the levels it chooses.
if want auto; then
	affected_load
	gate_levels_choose
	rest=()
	for l in "${levels[@]}"; do [ "$l" = auto ] || rest+=("$l"); done
	levels=(${rest[@]+"${rest[@]}"} "${gate_levels[@]}")
	echo "gate: auto chose ${gate_levels[*]} ($gate_levels_why)" >&2
fi

# engine, full and all run only in a landing train (SXIR_TRAIN, its name, which train.sh sets) or on CI (CI, which
# GitHub Actions sets); a dry run only lists the steps. .agents/scripts/run-gate.sh refuses them the same way.
if [ "$dry" = 0 ] && [ -z "${SXIR_TRAIN:-}" ] && [ -z "${CI:-}" ]; then
	for l in "${levels[@]}"; do
		case $l in
		engine | full | all)
			echo "gate: level $l runs only in a landing train (train.sh sets SXIR_TRAIN): gate a lane at docs or code; the long tier runs once per train, on GitHub Actions (train.sh gate and train.sh actions), and train.sh land requires it" >&2
			exit 2
			;;
		esac
	done
fi

if want docs; then
	step vet 'go vet ./...' 'go vet ./...'
	# The package of the checks is no package that a documentation change affects, so the level names its tests.
	step proof-evidence 'go test ./internal/testing/archtest, only the test names of the proof evidence page and the steps of the lowering proof' 'go test -count=1 -run "^(TestProofEvidenceNames|TestProofLoweringSteps)" ./internal/testing/archtest'
	if docs_changed; then
		step site-test 'cd site && go test ./...' 'cd site && go test -count=1 ./...'
		step site-build 'site/build.sh -wasm=false (builds into a temporary directory, checks links)' 'out=$(cd -P "$(mktemp -d "${TMPDIR:-/tmp}/gate-site.XXXXXX")" && pwd) && trap "rm -rf \"$out\"" EXIT && site/build.sh -out "$out/dist" -wasm=false'
	else
		skipstep site-test "no change under docs/, spec/, site/ or README.md since $base"
		skipstep site-build "no change under docs/, spec/, site/ or README.md since $base"
	fi
fi
# test_steps NAME WHAT GO-TEST-ARGS plans the test steps of a level, all marked beside, so that they run as one group
# (affected_cmd): NAME-print, or NAME-print.K for each of GATE_SHARDS (default 2) shards K, for
# internal/backend/codegen/golang/print; NAME.PATH for every other package of $GATE_HEAVY, PATH being its path in the
# module with dots for slashes; and NAME for every other affected package. A package of $GATE_HEAVY that is not
# affected has its steps listed as skipped. A step of one package runs one test binary: its job runs it at -p 1
# (SXIR_MEM_PROCS=1), so that the binary's GOMAXPROCS and GOMEMLIMIT are the job's whole CPU share and planned peak.
# The NAME step runs many small binaries at -p GATE_REST_PROCS (default 3, the heavy class's binaries), whatever its
# reservation: planned by memory (the reservation over 4 GiB a binary), a step whose history was measured at -p 1 would
# plan -p 1 again and run its packages one after another. A binary past the reservation stops the step, which reruns
# with more, as with any reservation.
# print_tests DIR prints the digest of the test list of the package in DIR (relative to the module root): the first 12
# hexadecimal digits of the SHA-1 of the names of the top-level tests, fuzz targets and examples that its test files
# declare, sorted, one to a line. It reads the files, not go test -list, which would build the test binary while the
# gate is only planning: a list that a build tag changes has the same digest on the trees that share the files, as
# its shards then run the same tests.
print_tests() {
	{ grep -h -o -E '^func (Test|Fuzz|Example)[A-Za-z0-9_]*' "$1"/*_test.go 2>/dev/null || true; } | sed 's/^func //' \
		| LC_ALL=C sort -u | shasum | cut -c1-12
}

# The shards of internal/backend/codegen/golang/print take every N-th test of the tree's sorted test list, so the tests
# a shard runs differ from tree to tree: their history is keyed by the shard and a digest of that list (print_tests),
# "gate:<step>@<digest>", so that the peak of a shard of one list plans only a shard of that list.
test_steps() {
	local rest_procs=${GATE_REST_PROCS:-3}
	case $rest_procs in '' | *[!0-9]* | 0) problems+=("GATE_REST_PROCS must be a positive integer, not '$rest_procs'"); rest_procs=3 ;; esac
	local name=$1 what=$2 args=$3 h rel own= shards k rest= rest_known=1 tl
	for h in $GATE_HEAVY; do
		rel=${h#syntaxir.dev/sxir/}
		if [ "$rel" = internal/backend/codegen/golang/print ]; then
			shards=${GATE_SHARDS:-2}
			case $shards in '' | *[!0-9]* | 0) problems+=("GATE_SHARDS must be a positive integer, not '$shards'"); shards=2 ;; esac
			if aff_has_pkg "$rel"; then
				own="$own $h"
				tl=$(print_tests "$rel")
				if [ "$shards" = 1 ]; then
					step "$name-print" "$what of $rel" "$(affected_cmd "$args" "shard 0 1")" beside SXIR_MEM_PROCS=1 "$h" "gate:$name-print@$tl"
				else
					k=0
					while [ "$k" -lt "$shards" ]; do
						step "$name-print.$k" "$what of $rel, shard $k of $shards" "$(affected_cmd "$args" "shard $k $shards")" beside SXIR_MEM_PROCS=1 "$h" "gate:$name-print.$k@$tl"
						k=$((k + 1))
					done
				fi
			elif [ "$shards" = 1 ]; then
				skipstep "$name-print" "$rel is not affected since $base"
			else
				k=0
				while [ "$k" -lt "$shards" ]; do skipstep "$name-print.$k" "$rel is not affected since $base"; k=$((k + 1)); done
			fi
		elif aff_has_pkg "$rel"; then
			own="$own $h"
			step "$name.${rel//\//.}" "$what of $rel" "$(affected_cmd "$args" "pkg $h")" beside SXIR_MEM_PROCS=1 "$h"
		else
			skipstep "$name.${rel//\//.}" "$rel is not affected since $base"
		fi
	done
	affected_load
	if [ "$aff_state" = ok ]; then
		# grep exits with 1 when it keeps no line; any other failure leaves the packages of this step unknown.
		rest=$(printf '%s\n' "$aff_raw" | { grep -v '^#' || [ $? = 1 ]; } | { grep -Fvx -f <(printf '%s\n' ${own:-none}) || [ $? = 1 ]; } | tr '\n' ' ') || rest='' rest_known=0
	fi
	if [ "$aff_state" = ok ] && [ "$rest_known" = 1 ]; then
		# Every affected package has a step of its own (a change to the queue scripts affects archtest alone): the step
		# would queue for a reservation only to test nothing.
		if [ -z "${rest// /}" ]; then
			skipstep "$name" "no affected package is without a step of its own"
			return 0
		fi
	fi
	# The packages of this step change from gate to gate, and its peak with them, so its history is keyed by the
	# step and its packages (run_step): the peak of a run over other packages measures another job. When the affected
	# packages cannot be computed the step tests every package, under a key of its own.
	local key="gate:$name@all"
	if [ "$aff_state" = ok ] && [ "$rest_known" = 1 ]; then
		key="gate:$name@$(printf '%s\n' $rest | LC_ALL=C sort -u | shasum | cut -c1-12)"
	fi
	step "$name" "$what of the affected packages without a step of their own" "$(affected_cmd "$args" rest "${own# }")" beside "SXIR_MEM_PROCS=$rest_procs" "$rest" "$key"
}

if want code || want engine; then
	# Runs outside the queue (run_step), so it bounds itself: gofmt reads files in parallel up to GOMAXPROCS. It fails when
	# a file is listed, and also when git or gofmt fails, which may list none.
	step fmt 'gofmt -l over every tracked Go file (none may be listed)' 'files=$(set -o pipefail; git ls-files -z "*.go" | GOMAXPROCS=2 xargs -0 -r gofmt -l) && [ -z "$files" ] || { printf "%s\n" "$files"; false; }'
	step build 'go build ./...' 'go build ./...'
	step vet 'go vet ./...' 'go vet ./...'
	step vet-tags 'hack/vet-tags.sh (go vet under each sxir_* build tag of the packages it constrains)' hack/vet-tags.sh
	if ! want engine && ! want full && ! want all; then
		test_steps test 'go test' '-timeout 45m'
	fi
fi
if want engine || want full || want all; then
	if want all; then
		step test-all 'go test -tags sxir_long ./... (the whole tree, the longest packages first)' 'go test -count=1 -tags sxir_long -timeout 90m $GATE_HEAVY ./...' beside
	else
		test_steps test-long 'go test -tags sxir_long' '-tags sxir_long -timeout 90m'
	fi
fi
if want engine || want all; then
	if aff_has_marker alpha; then
		step alpha-parsers 'hack/test-alpha-parsers.sh' hack/test-alpha-parsers.sh beside
	else
		skipstep alpha-parsers "neither the generator, a grammar nor a runtime library is affected since $base"
	fi
	if aff_has_pkg internal/runtime/engine internal/runtime/state internal/runtime/document; then
		step reference-tags 'hack/test-reference-tags.sh (tags 4 at a time)' hack/test-reference-tags.sh beside
	else
		skipstep reference-tags "internal/runtime/engine, internal/runtime/state and internal/runtime/document are not affected since $base"
	fi
	if aff_has_marker generate; then
		step generate 'go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog; the tree must not change' "$snap_def"'
before=$(snap)
go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog
[ "$(snap)" = "$before" ] || { echo "gate: go generate changed the tree; commit the regenerated files" >&2; git status --short >&2; exit 1; }'
	else
		skipstep generate "no generator, generator input or generated file is affected since $base"
	fi
fi

# isskip I: step I does not run, because it was left out (skipstep) or because an earlier pass of it holds; whyskip says
# which, as the summary does.
isskip() { case ${cmds[$1]} in :skip:* | :carry:*) return 0 ;; esac; return 1; }
whyskip() { case ${cmds[$1]} in :skip:*) echo "skipped (${cmds[$1]#:skip:})" ;; *) echo "carried (${cmds[$1]#:carry:})" ;; esac; }
# write_plan FILE: the plan for hack/gate-carry.py (--plan in the header).
write_plan() {
	local k=0 skipped cmd
	while [ "$k" -lt "${#names[@]}" ]; do
		skipped= cmd=${cmds[$k]}
		if isskip "$k"; then skipped=${cmd#:skip:} cmd=; fi
		printf '%s\0' "${names[$k]}" "$skipped" "${envs[$k]}" "${pkgsof[$k]}" "$cmd"
		k=$((k + 1))
	done >"$1"
}
# group_end I: the index after the group that starts at step I. The steps marked beside that are next to each other in
# the plan (steps left out in between do not separate them) form one group; GATE_PARALLEL=0 makes every step its own.
group_end() {
	local j=$(($1 + 1))
	if [ "${GATE_PARALLEL:-1}" != 0 ] && [ "${besides[$1]}" = 1 ]; then
		while [ "$j" -lt "${#names[@]}" ] && { [ "${besides[$j]}" = 1 ] || isskip "$j"; }; do j=$((j + 1)); done
	fi
	echo "$j"
}

if [ "$dry" = 1 ] && [ ${#problems[@]} -gt 0 ]; then printf 'gate: %s\n' "${problems[@]}" >&2; exit 2; fi
[ -z "$plan" ] || write_plan "$plan"
if [ "$dry" = 1 ]; then
	[ -z "$plan" ] || exit 0
	echo "gate: base $base; steps:"
	i=0
	for n in "${names[@]}"; do printf '  %-15s %s\n' "$n" "${descs[$i]}"; i=$((i + 1)); done
	i=0
	while [ "$i" -lt "${#names[@]}" ]; do
		j=$(group_end "$i")
		run=
		k=$i
		while [ "$k" -lt "$j" ]; do isskip "$k" || run="$run ${names[$k]}"; k=$((k + 1)); done
		case $run in *" "*" "*) echo "gate: these steps run at the same time:$run" ;; esac
		i=$j
	done
	case " ${names[*]} " in *" test"* | *" test-long "* | *" test-all "*) echo "gate: affected packages since $base:"; "${GATE_AFFECTED_CMD:-hack/affected-tests.sh}" "$base" HEAD | sed 's/^/  /' ;; esac
	i=0
	for n in "${names[@]}"; do
		case $n in *-print.0) isskip "$i" || echo "gate: internal/backend/codegen/golang/print runs in ${GATE_SHARDS:-2} shards of its tests (go test -list), each a step of its own" ;; esac
		i=$((i + 1))
	done
	exit 0
fi

git rev-parse --verify --quiet "$base^{commit}" >/dev/null || { echo "gate: base $base is not a revision" >&2; exit 2; }
# What the planned steps need, with the problems of the settings above, all reported at once.
needs=(go)
[ -z "$passes" ] || needs+=(python3)
i=0
while [ "$i" -lt "${#names[@]}" ]; do
	if ! isskip "$i"; then
		case ${names[$i]} in
		test | test[-.]* | site-test | reference-tags) needs+=(node) ;;
		alpha-parsers) needs+=(node alpha-parsers) ;;
		esac
	fi
	i=$((i + 1))
done
# A pass holds for a commit, so a train's gate does not start on a tree that differs from its commit.
[ -z "$passes" ] || [ -z "$(git status --porcelain)" ] || problems+=("the tree has uncommitted changes, so no pass can be recorded (--passes): commit or remove them")
bash "$root/hack/gate-env.sh" "${needs[@]}" || problems+=("the environment is not ready for the planned steps (hack/gate-env.sh above)")
if [ ${#problems[@]} -gt 0 ]; then printf 'gate: %s\n' "${problems[@]}" >&2; echo "gate: no step ran" >&2; exit 2; fi
# With a step wrapper the gate holds no memory: each step is admitted with its own reservation (run_step).
if [ -z "$wrap" ]; then
if [ -z "${SXIR_MEM_JOB:-}" ]; then
	# A run outside the queue scripts is a guarded job of its own (hack/memguard-lib.sh): it reserves memory and waits
	# until the reservation fits, runs in a process group of its own under a watch, and exits 76 when memory stops it.
	# shellcheck source=memguard-lib.sh
	. "$root/hack/memguard-lib.sh"
	again=(--base "$base" --summary "$summary")
	[ -z "$passes" ] || again+=(--passes "$passes")
	[ "$keep" = 0 ] || again+=(--keep-going)
	mg_run gate bash "$root/hack/gate.sh" "${again[@]}" "${levels[@]}"
fi
memenv=$(hack/memguard.sh env) || { echo "gate: the memory guard could not be set up (hack/memguard.sh env failed above); the gate does not run unguarded" >&2; exit 2; }
eval "$memenv"
echo "gate: memory budget ${SXIR_MEM_BUDGET_GB} GB, at most ${SXIR_MEM_PROCS} test binaries per go command (GOFLAGS: $GOFLAGS)" >&2
fi
if [ -n "$(git status --porcelain)" ]; then echo "gate: warning: the tree has uncommitted changes; the changed packages are those of $base..HEAD" >&2; fi
# The commits checked, so that the log of a gate says which revision it passed or failed.
checked="$(git rev-parse HEAD) against base $base ($(git rev-parse "$base^{commit}"))"
echo "gate: checking $checked"
: >"$summary"
# A group of steps (group_end) runs the first step in the foreground, with its output as it comes, the others at the same time with their
# output kept in a file and printed under a heading when the group has ended. Each step of a group records its own
# exit code and seconds, so the seconds of a group overlap. Every step of a group runs to its end; a failure stops the
# gate after the group.
gdir=$(mktemp -d "${TMPDIR:-/tmp}/gate-steps.XXXXXX")
# The passes of earlier gates (--passes): the steps whose pass holds for this commit are not run. The environment that the
# steps inherit is compared, so this comes after the settings of the memory guard and before the exports below.
run_dir=
if [ -n "$passes" ]; then
	write_plan "$gdir/plan"
	python3 -I hack/gate-carry.py start --passes "$passes" --plan "$gdir/plan" --name "${SXIR_TRAIN:-gate}" --base "$base" --levels "${levels[*]}" >"$gdir/carried" ||
		{ echo "gate: the passes in $passes cannot be read or written (hack/gate-carry.py above)" >&2; exit 2; }
	{
		IFS= read -r run_dir
		while IFS=$'\t' read -r n from at; do
			i=0
			while [ "$i" -lt "${#names[@]}" ]; do
				[ "${names[$i]}" != "$n" ] || cmds[$i]=":carry:passed on ${at:0:9} in $from"
				i=$((i + 1))
			done
		done
	} <"$gdir/carried"
	[ -d "$run_dir" ] || { echo "gate: hack/gate-carry.py opened no record" >&2; exit 2; }
fi
export GATE_BASE=$base
# Mutant runners skip when what they depend on is unchanged since the base (internal/testing/mutanttest).
export SXIR_MUTANTS_BASE=$base
# begin_step NAME: mark that a step starts. Without the mark a killed gate could hide that the step failed, so the step does
# not run then, and counts as failed.
begin_step() {
	[ -z "$run_dir" ] || python3 -I hack/gate-carry.py begin --run "$run_dir" --step "$1"
}
# record_step NAME EXIT SECONDS: record a step that ran. A landing needs the record, so the loss of one is an error.
record_step() {
	[ -z "$run_dir" ] || python3 -I hack/gate-carry.py record --run "$run_dir" --step "$1" --exit "$2" --seconds "$3"
}
# run_step NAME CMD [ENV [RAN [KEY]]] runs one step (RAN: the file that the step's job adds its run times to): directly at GATE_NICE, within the CPU share of its group (share), or, with a
# step wrapper, as a job of its own (except the steps that run directly, see below): benchlock.sh in the shared class (heavy steps) or testslot.sh, each with the
# step's memory class (light for the short steps named in run_step, heavy otherwise), the gate's nice level and ENV
# (the step's environment, see step). Each job reserves the peak of its own step, so the steps of a gate hold the
# machine only for their own runs, and it is admitted only with the threads that its plan gives it
# (SXIR_CPU_AT_PLAN=1, hack/memguard-lib.sh mg_res_admit): a step keeps the share it was admitted with for its whole
# run, so a long step admitted with the few threads that happened to be free would run far longer than planned, and
# it waits for its threads instead. The reservation history of a step is keyed by what it runs (SXIR_MEM_KEY KEY, of
# step), not by its command: a step runs the same command at every level that plans it, and its command text
# changes whenever this script is edited, which would start the step's history over. A step of fixed packages is keyed
# by its name, "gate:<step>"; a shard of print by its name and the digest of the tree's test list (test_steps); the step of the other affected packages (test_steps), whose packages differ from gate to
# gate, by its name and a digest of its packages, "gate:<step>@<digest>", so that the peak of one set of packages
# plans only a run of that set. Each gate reserves the peak and the threads that the step reached in the gates before
# it over the same packages.
run_step() {
	local n=$1 c=$2 mc=heavy k=${5:-gate:$1} e=() ran=${4:-}
	# Without a wrapper every step runs here. With one, so do the steps that only read files (fmt) or do nothing
	# (selftest), with no compiler and no test binary: they end sooner than a job would be admitted.
	case $wrap:$n in :* | *:fmt | *:selftest) nice -n "$nice_n" bash -c "$share$c"; return ;; esac
	# The light steps, by name: short steps, which the dispatcher's standing release of light jobs covers
	# (hack/memguard-lib.sh mg_q_released). Every other step is heavy unless its recorded history shows it small
	# (hack/memguard.sh plan).
	case $n in build | vet | vet-tags | proof-evidence | site-test | site-build | generate | test.internal.testing.archtest | test-long.internal.testing.archtest) mc=light ;; esac
	# shellcheck disable=SC2206 # ENV is words NAME=VALUE without blanks (step)
	[ -z "${3:-}" ] || e=($3)
	case $wrap in
	*/benchlock.sh) env ${e[@]+"${e[@]}"} SXIR_TIME_REPORT="$ran" SXIR_CPU_AT_PLAN=1 SXIR_MEM_KEY=$k SXIR_CPU_NICE=$nice_n SXIR_MEM_CLASS=$mc BENCHLOCK_CLASS=shared "$wrap" "$wrap_tag.$n" bash -c "$c" ;;
	*/testslot.sh) env ${e[@]+"${e[@]}"} SXIR_TIME_REPORT="$ran" SXIR_CPU_AT_PLAN=1 SXIR_MEM_KEY=$k SXIR_CPU_NICE=$nice_n SXIR_MEM_CLASS=$mc "$wrap" bash -c "$c" ;;
	*) echo "gate: GATE_STEP_WRAP must be benchlock.sh or testslot.sh, not $wrap" >&2; return 2 ;;
	esac
}
# shellcheck disable=SC2329 # killtree runs from the trap.
# On an interrupt, stop the steps that run in the background (and their children, which ignore SIGINT as background
# commands of a non-interactive shell do) before exiting.
killtree() { local c; for c in $(pgrep -P "$1" 2>/dev/null); do killtree "$c"; done; kill -TERM "$1" 2>/dev/null || true; }
bg_pids=()
trap 'for p in ${bg_pids[@]+"${bg_pids[@]}"}; do killtree "$p"; done; rm -rf "$gdir"; exit 130' INT TERM
trap 'rm -rf "$gdir"' EXIT
failed=0
total=${#names[@]}
i=0
while [ "$i" -lt "$total" ]; do
	j=$(group_end "$i")
	lead=
	bg_pids=()
	others=
	# The steps of a group split the CPU budget among them (hack/memguard.sh share), so that the group as a
	# whole stays within it.
	parts=0
	k=$i
	while [ "$k" -lt "$j" ]; do isskip "$k" || parts=$((parts + 1)); k=$((k + 1)); done
	share=
	if [ "$parts" -gt 1 ] && [ -z "$wrap" ]; then
		share=$(hack/memguard.sh share "$parts") || { echo "gate: the CPU budget could not be split among the $parts steps of the group" >&2; exit 2; }
		share="$share"$'\n'
	fi
	k=$i
	while [ "$k" -lt "$j" ]; do
		if isskip "$k"; then
			echo "gate: ${names[$k]} $(whyskip "$k")" >&2
		elif [ -z "$lead" ]; then
			lead=$k
		else
			others="$others ${names[$k]}"
			( s=$SECONDS; r=0; { begin_step "${names[$k]}" && run_step "${names[$k]}" "${cmds[$k]}" "${envs[$k]}" "$gdir/$k.ran" "${keysof[$k]}"; } >"$gdir/$k.out" 2>&1 || r=$?; s=$((SECONDS - s)); echo "$r $s" >"$gdir/$k.rc"; record_step "${names[$k]}" "$r" "$s" || : >"$gdir/unrecorded" ) &
			bg_pids+=("$!")
		fi
		k=$((k + 1))
	done
	if [ -n "$lead" ]; then
		if [ -n "$others" ]; then echo "gate: == ${names[$lead]} (beside:$others)" >&2; else echo "gate: == ${names[$lead]}" >&2; fi
		start=$SECONDS
		rc=0
		{ begin_step "${names[$lead]}" && run_step "${names[$lead]}" "${cmds[$lead]}" "${envs[$lead]}" "$gdir/$lead.ran" "${keysof[$lead]}"; } || rc=$?
		start=$((SECONDS - start))
		echo "$rc $start" >"$gdir/$lead.rc"
		record_step "${names[$lead]}" "$rc" "$start" || : >"$gdir/unrecorded"
		for p in ${bg_pids[@]+"${bg_pids[@]}"}; do wait "$p" || true; done
		bg_pids=()
	fi
	stop=0
	k=$i
	while [ "$k" -lt "$j" ]; do
		n=${names[$k]}
		if isskip "$k"; then
			printf '%s\t%s\n' "$n" "$(whyskip "$k")" >>"$summary"
			k=$((k + 1))
			continue
		fi
		if [ "$k" != "$lead" ]; then
			echo "gate: == $n (output; it ran beside ${names[$lead]})" >&2
			cat "$gdir/$k.out" 2>/dev/null || true
		fi
		read -r rc secs <"$gdir/$k.rc" 2>/dev/null || { rc=1; secs=0; echo "gate: $n left no exit status" >&2; }
		# The run time net of queue waits: what the step's job ran, each of its runs (hack/memguard-lib.sh
		# SXIR_TIME_REPORT); a step without a wrapper waits for nothing.
		ran=$secs
		[ ! -s "$gdir/$k.ran" ] || ran=$(awk '{ s += $1 } END { printf "%d", s }' "$gdir/$k.ran")
		printf '%s\texit %d\t%ds\tran %ds\n' "$n" "$rc" "$secs" "$ran" >>"$summary"
		if [ "$rc" -ne 0 ]; then
			# The gate exits with the status of its first failed step, so that a step's own status reaches the caller
			# (76 when memory stopped the step, 77 when its time limit did; see run-gate.sh).
			[ "$failed" != 0 ] || failed=$rc
			[ "$keep" = 1 ] || { echo "gate: $n failed (exit $rc); stopping" >&2; stop=1; }
		fi
		k=$((k + 1))
	done
	[ "$stop" = 0 ] || break
	i=$j
done
if [ -e "$gdir/unrecorded" ]; then
	echo "gate: a step that ran is not recorded in $run_dir, which a landing needs" >&2
	[ "$failed" != 0 ] || failed=1
fi
echo "gate: summary ($summary):"
cat "$summary"
[ "$(git rev-parse HEAD)" = "${checked%% *}" ] || echo "gate: warning: HEAD moved to $(git rev-parse HEAD) during the run" >&2
if [ "$failed" = 0 ]; then echo "gate: ok at $checked"; else echo "gate: FAILED at $checked"; fi
exit "$failed"
