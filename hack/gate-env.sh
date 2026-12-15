#!/usr/bin/env bash
# Check what the steps of a gate need before the first one starts, so that a long gate does not fail hours later on a
# missing tool. hack/gate.sh runs it with the needs of the steps that it planned:
#
#	hack/gate-env.sh NEED...
#
#   go             go runs, and is at least the version of go.mod (a development build of Go counts as new enough)
#   python3        python3 runs
#   node           node of Node.js 22.18 or later (the TypeScript and playground tests), unless SKIP_NODE=1 skips them
#   alpha-parsers  a checkout ($SXIR_ALPHA_PARSERS, default ../alpha-parsers) without uncommitted changes, whose grammars,
#                  sample inputs and generator options are those of this tree (hack/test-alpha-parsers.sh --check). In a
#                  landing train (SXIR_TRAIN) SXIR_ALPHA_PARSERS=skip is refused: the train must test the parsers.
#
# It prints every problem, not only the first, and exits 1 when there is one.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
bad=0
problem() { echo "gate-env: $*" >&2; bad=1; }
# at_least HAVE WANT: the dotted version HAVE is not older than WANT.
at_least() { awk -v h="$1" -v w="$2" 'BEGIN { split(h, a, "."); split(w, b, "."); for (i = 1; i <= 3; i++) if (a[i] + 0 != b[i] + 0) exit a[i] + 0 < b[i] + 0 }'; }
check() {
	local v want dir out
	case $1 in
	go)
		v=$(go env GOVERSION 2>/dev/null) && [ -n "$v" ] || { problem "go is not on PATH or does not run"; return; }
		want=$(sed -n 's/^go //p' go.mod 2>/dev/null)
		case $v in devel*) return ;; esac
		v=${v#go}
		[ -z "$want" ] || at_least "${v%%[!0-9.]*}" "$want" || problem "go $v is older than go $want, which go.mod needs"
		;;
	python3) python3 -I -c 'import sys; sys.exit(sys.version_info < (3, 9))' 2>/dev/null || problem "python3 3.9 or later is not on PATH" ;;
	node)
		[ "${SKIP_NODE:-}" != 1 ] || return 0
		v=$(node -p 'process.versions.node' 2>/dev/null) && [ -n "$v" ] ||
			{ problem "node is not on PATH or does not run: the TypeScript and playground tests need Node.js 22.18 or later (SKIP_NODE=1 skips them)"; return; }
		at_least "$v" 22.18 || problem "node $v is older than Node.js 22.18, which the TypeScript and playground tests need (SKIP_NODE=1 skips them)"
		;;
	alpha-parsers)
		if [ "${SXIR_ALPHA_PARSERS:-}" = skip ]; then
			[ -z "${SXIR_TRAIN:-}" ] || problem "SXIR_ALPHA_PARSERS=skip in a landing train: name a checkout of alpha-parsers"
			return
		fi
		dir=${SXIR_ALPHA_PARSERS:-../alpha-parsers}
		out=$(hack/test-alpha-parsers.sh --check 2>&1) || problem "the alpha-parsers checkout $dir does not fit this tree:"$'\n'"$out"
		[ -d "$dir" ] || return
		if ! out=$(git -C "$dir" status --porcelain 2>&1); then
			problem "the alpha-parsers checkout $dir is no git checkout: $out"
		elif [ -n "$out" ]; then
			problem "the alpha-parsers checkout $dir has uncommitted changes:"$'\n'"$out"
		fi
		;;
	*) problem "unknown need $1" ;;
	esac
}
seen=" "
for need in "$@"; do
	case $seen in *" $need "*) continue ;; esac
	seen="$seen$need "
	check "$need"
done
exit "$bad"
