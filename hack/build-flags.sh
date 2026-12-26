#!/usr/bin/env bash
# The build flags that a tree declares for its go commands, in its hack/goflags (flags separated by
# blanks or newlines, # starting a comment). A tree without the file declares none.
#
#	hack/build-flags.sh declared [DIR]   print the flags of the tree of DIR (default .), on one line
#	hack/build-flags.sh merge [DIR]      print the GOFLAGS of go env with those of them added whose flag
#	                                     they do not set
#
# The tree of DIR is the git worktree that holds it. A DIR outside a worktree, or in a worktree of another
# module than syntaxir.dev/sxir, declares no flags. The
# job's wiring (hack/memguard.sh env) and hack/gate.sh add them, so that every go command of a job
# uses the flags of the tree it runs in. It exits 2 on a file that it cannot take: a word that is no
# flag, or -exec or -p, which the job's wiring sets.
set -uo pipefail
usage() { sed -n '2,/^set /p' "$0" | sed '$d; s/^# \{0,1\}//' >&2; exit 2; }
[ $# -ge 1 ] && [ $# -le 2 ] || usage
mode=$1
case $mode in declared | merge) ;; *) usage ;; esac
dir=${2:-.}
[ -d "$dir" ] || { echo "build-flags: $dir is no directory" >&2; exit 2; }
declared=
if top=$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null) && grep -qx 'module syntaxir.dev/sxir' "$top/go.mod" 2>/dev/null && [ -f "$top/hack/goflags" ]; then
	words=$(sed 's/#.*//' "$top/hack/goflags") || { echo "build-flags: cannot read $top/hack/goflags" >&2; exit 2; }
	set -f
	for w in $words; do
		case $w in
		-exec | -exec=* | -p | -p=*) echo "build-flags: $top/hack/goflags: $w: the job's wiring sets -exec and -p" >&2; exit 2 ;;
		-*[\"\'\\]*) echo "build-flags: $top/hack/goflags: $w: a flag holds no quote or backslash" >&2; exit 2 ;;
		-?*) declared="${declared:+$declared }$w" ;;
		*) echo "build-flags: $top/hack/goflags: $w: not a flag" >&2; exit 2 ;;
		esac
	done
fi
if [ "$mode" = declared ]; then
	[ -z "$declared" ] || printf '%s\n' "$declared"
	exit 0
fi
# The caller's flags: $GOFLAGS, or else what go env -w set, which a $GOFLAGS set below would hide. A declared
# flag that the caller sets, to any value, stays as the caller has it.
base=${GOFLAGS:-}
[ -n "$base" ] || base=$(go env GOFLAGS 2>/dev/null) || base=
out=$base
set -f
for w in $declared; do
	name=${w%%=*}
	name=${name#-}
	name=${name#-}
	held=
	for o in $base; do
		o=${o%%=*}
		o=${o#-}
		[ "${o#-}" != "$name" ] || held=1
	done
	[ -n "$held" ] || out="${out:+$out }$w"
done
printf '%s\n' "$out"
