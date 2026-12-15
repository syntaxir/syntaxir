#!/usr/bin/env bash
# The levels of hack/gate.sh that a change needs, and whether a gate run at some levels covers a level: the one
# classifier of the gate (its auto level) and of the landing train (.agents/scripts/train.sh, for its default levels
# and for the check before it lands).
#
#	hack/gate-levels.sh [--base REV]              print the levels that REV..HEAD needs, on one line
#	hack/gate-levels.sh --covers LEVEL HAVE...    exit 0 when a gate run at the levels HAVE covers LEVEL, 1 otherwise
#
# The levels a change needs, as AGENTS.md and docs/development.md choose them: engine when it touches a path of
# GATE_ENGINE_PATHS (hack/gate-paths.sh: internal/runtime/, pkg/runtime/, internal/backend/,
# internal/testing/codegentest/) or of GATE_GOLDEN_PATHS (the sources of golden files and the generators, whose goldens
# only the long tier pins), or when hack/affected-tests.sh reports go generate or alpha-parsers as affected (a
# change of the generator or of a package it imports); otherwise code when any package is affected, and also when a
# path outside GATE_DOCS_PATHS that affects no package changed (such as a workflow: the choice fails closed); docs
# beside either when a path of GATE_DOCS_PATHS changed, and docs alone when nothing else applies. A rename counts as
# a delete and an add, so a file moved out of a path still counts as a change of it. When the changed files or the
# affected packages cannot be computed, the choice fails closed to docs and engine. The first form prints the
# levels on standard output and "gate-levels: LEVELS (REASON)" on standard error; REV defaults to origin/main.
#
# A gate run covers a level when it ran every step that the level plans (see hack/gate.sh): each level covers itself,
# engine covers code (the same steps, with the affected packages tested in the long tier, which includes the default
# tier) and full (the long tier of the affected packages), and all covers full (the long tier of the whole tree).
# all does not cover code or engine: it plans neither fmt, build nor vet-tags.
#
# Sourced by hack/gate.sh, which uses its functions (gate_levels_load, gate_levels_choose, has_line) with the same
# state; run, it computes that state itself in the repository of the working directory. GATE_AFFECTED_CMD replaces
# hack/affected-tests.sh, as in hack/gate.sh.

# shellcheck source=gate-paths.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gate-paths.sh"

# has_line TEXT GREP-ARGS...: grep -q over TEXT, fed from a here-string rather than a pipe. Under pipefail a pipe into
# grep -q fails with SIGPIPE when grep stops reading before the writer is done (a long change list), which would read
# as "no match" and skip a step; and grep's own errors (status 2 and up) count as a match, so detection fails closed.
has_line() { local text=$1 rc=0; shift; grep -q "$@" <<<"$text" || rc=$?; [ "$rc" != 1 ]; }

# gate_levels_load BASE: the changes of BASE..HEAD (chg, with chg_state ok or failed) and the affected packages and
# markers of hack/affected-tests.sh (aff_raw, with aff_state), from the root of the repository.
gate_levels_load() {
	if aff_raw=$("${GATE_AFFECTED_CMD:-hack/affected-tests.sh}" "$1" HEAD 2>/dev/null); then aff_state=ok; else aff_state=failed; fi
	if chg=$(git diff --no-renames --name-only "$1" HEAD 2>/dev/null); then chg_state=ok; else chg_state=failed; fi
}

# gate_levels_choose: the levels that the loaded change needs (the array gate_levels) and the reason
# (gate_levels_why).
gate_levels_choose() {
	gate_levels=()
	if [ "$aff_state" != ok ] || [ "$chg_state" != ok ]; then
		gate_levels=(docs engine)
		gate_levels_why='the changes or the affected packages could not be computed'
		return 0
	fi
	if has_line "$chg" -E "$GATE_DOCS_PATHS"; then gate_levels+=(docs); fi
	if has_line "$chg" -E "$GATE_ENGINE_PATHS"; then
		gate_levels+=(engine)
		gate_levels_why='a change under internal/runtime/, pkg/runtime/, internal/backend/ or internal/testing/codegentest/'
	elif has_line "$chg" -E "$GATE_GOLDEN_PATHS"; then
		gate_levels+=(engine)
		gate_levels_why='a change of a golden path (GATE_GOLDEN_PATHS), whose goldens the long tier pins'
	elif has_line "$aff_raw" -x -e '# generate' -e '# alpha'; then
		gate_levels+=(engine)
		gate_levels_why='generation or alpha-parsers is affected'
	elif has_line "$aff_raw" '^[^#]'; then
		gate_levels+=(code)
		gate_levels_why='packages are affected'
	elif [ -n "$chg" ] && has_line "$chg" -v -E "$GATE_DOCS_PATHS"; then
		gate_levels+=(code)
		gate_levels_why='a change outside docs/, spec/, site/ and README.md affects no package'
	else
		gate_levels_why='no package is affected'
	fi
	[ ${#gate_levels[@]} -gt 0 ] || gate_levels=(docs)
}

# gate_level_covers LEVEL HAVE...: a gate run at the levels HAVE covers LEVEL (see the header).
gate_level_covers() {
	local need=$1 l
	shift
	for l in "$@"; do
		[ "$l" = "$need" ] && return 0
		case $need:$l in code:engine | full:engine | full:all) return 0 ;; esac
	done
	return 1
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	set -euo pipefail
	usage() { sed -n '2,/^$/p' "$0" | sed '$d; s/^# \{0,1\}//' >&2; exit 2; }
	case ${1:-} in
	-h | --help) usage ;;
	--covers)
		[ $# -ge 3 ] || usage
		shift
		gate_level_covers "$@" && exit 0
		exit 1
		;;
	esac
	base=origin/main
	while [ $# -gt 0 ]; do
		case $1 in
		--base) [ $# -ge 2 ] || usage; base=$2; shift 2 ;;
		*) usage ;;
		esac
	done
	cd "$(git rev-parse --show-toplevel)"
	gate_levels_load "$base"
	gate_levels_choose
	echo "gate-levels: ${gate_levels[*]} ($gate_levels_why)" >&2
	echo "${gate_levels[*]}"
fi
