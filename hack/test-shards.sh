#!/usr/bin/env bash
# Split the tests of the root module into shards that run on their own, for the matrix jobs of the CI workflow.
#
#	hack/test-shards.sh plan COUNT [TAGS]                  print the units of each shard
#	hack/test-shards.sh run INDEX COUNT [TAGS] [-- FLAGS]  run the units of shard INDEX (1..COUNT) with go test FLAGS
#
# A unit is a package with test files under the build tags TAGS (a comma-separated list, as go's -tags takes it;
# empty for none), or one part of such a package. The weights in hack/test-shards.txt give each heavy package its
# expected minutes and the number of parts it splits into; every other package weighs DEFAULT_MINUTES (below) and
# stays whole. The units go to the shards by longest weight first, each to the shard with the least weight so far
# (the lowest index on a tie), so the plan depends only on the package list and the table: every job of a run
# computes the same plan from the same commit, and every unit lands in exactly one shard.
#
# Part J of K of a package runs the J-th of every K top-level tests, examples and fuzz targets of the package in
# name order (go test -list), selected with -run: the parts of a package together run each of them once. A part
# that selects none runs nothing.
#
# run runs the whole packages of the shard in one go test and each part in a go test of its own, goes on after a
# failure, and exits 1 when any of them failed. FLAGS go to every go test, after -tags.
set -uo pipefail
# A direct run builds with the tree's flags too, as the gate and the queue do (hack/build-flags.sh).
GOFLAGS=$("$(dirname "$0")/build-flags.sh" merge "$(dirname "$0")/..") || exit 2
export GOFLAGS
cd "$(dirname "$0")/.." || exit 1
DEFAULT_MINUTES=1
die() { echo "test-shards: $*" >&2; exit 2; }
posint() { case $1 in '' | *[!0-9]* | 0*) return 1 ;; esac; }

# packages TAGS: the directories (./path) of the packages with test files under TAGS, sorted.
packages() {
	go list -tags "$1" -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./... | sed "s#^$PWD#.#; /^$/d" | LC_ALL=C sort
}

# plan COUNT TAGS: lines "<shard> <package> <part> <parts>", every unit once, in shard order.
plan() {
	local pk
	pk=$(packages "$2") || die "go list failed"
	[ -n "$pk" ] || die "no package has tests"
	printf '%s\n' "$pk" | awk -v n="$1" -v def="$DEFAULT_MINUTES" '
		FNR == NR {
			if ($0 ~ /^[[:space:]]*(#|$)/) next
			if (NF != 3 || $2 !~ /^[0-9]+$/ || $3 !~ /^[1-9][0-9]*$/) { print "test-shards: bad line in hack/test-shards.txt: " $0 > "/dev/stderr"; bad = 1; exit 2 }
			w[$1] = $2; k[$1] = $3; next
		}
		{
			p = $0; seen[p] = 1
			parts = (p in k) ? k[p] : 1; min = (p in w) ? w[p] : def
			for (j = 1; j <= parts; j++) { u++; up[u] = p; uj[u] = j; uk[u] = parts; uw[u] = min / parts }
		}
		END {
			if (bad) exit 2
			for (p in k) if (!(p in seen)) { print "test-shards: hack/test-shards.txt names " p ", which has no tests" > "/dev/stderr"; exit 2 }
			# Longest first; ties by package and part, so that the order is total.
			for (a = 2; a <= u; a++) for (b = a; b > 1 && before(b, b - 1); b--) swap(b, b - 1)
			for (i = 1; i <= n; i++) load[i] = 0
			for (a = 1; a <= u; a++) {
				best = 1
				for (i = 2; i <= n; i++) if (load[i] < load[best]) best = i
				load[best] += uw[a]; shard[a] = best
			}
			for (i = 1; i <= n; i++) for (a = 1; a <= u; a++) if (shard[a] == i) print i, up[a], uj[a], uk[a]
		}
		function before(x, y) {
			if (uw[x] != uw[y]) return uw[x] > uw[y]
			if (up[x] != up[y]) return up[x] < up[y]
			return uj[x] < uj[y]
		}
		function swap(x, y,   t) {
			t = up[x]; up[x] = up[y]; up[y] = t; t = uj[x]; uj[x] = uj[y]; uj[y] = t
			t = uk[x]; uk[x] = uk[y]; uk[y] = t; t = uw[x]; uw[x] = uw[y]; uw[y] = t
		}' hack/test-shards.txt -
}

# selected TAGS PACKAGE PART PARTS: the -run pattern of the part, or nothing when it selects no test.
selected() {
	local names
	names=$(go test -tags "$1" -list . "$2" | grep -E '^(Test|Example|Fuzz)' | LC_ALL=C sort) || { echo "test-shards: cannot list the tests of $2" >&2; return 1; }
	printf '%s\n' "$names" | awk -v j="$3" -v k="$4" 'NF && (NR - 1) % k == j - 1 { s = s (s == "" ? "" : "|") $0 } END { if (s != "") print "^(" s ")$" }'
}

[ $# -ge 1 ] || die "usage: test-shards.sh plan COUNT [TAGS] | run INDEX COUNT [TAGS] [-- FLAGS]"
cmd=$1; shift
case $cmd in
plan)
	[ $# -ge 1 ] && [ $# -le 2 ] || die "usage: test-shards.sh plan COUNT [TAGS]"
	posint "$1" || die "COUNT must be a positive integer, not '$1'"
	plan "$1" "${2:-}" | awk '{ u = $2 ($4 > 1 ? "#" $3 "/" $4 : ""); s[$1] = s[$1] " " u } END { for (i in s) print "shard " i ":" s[i] }' | LC_ALL=C sort -n -k2
	;;
run)
	[ $# -ge 2 ] || die "usage: test-shards.sh run INDEX COUNT [TAGS] [-- FLAGS]"
	index=$1 count=$2; shift 2
	posint "$count" || die "COUNT must be a positive integer, not '$count'"
	posint "$index" && [ "$index" -le "$count" ] || die "INDEX must be in 1..$count, not '$index'"
	tags=
	if [ $# -gt 0 ] && [ "$1" != -- ]; then tags=$1; shift; fi
	[ $# -eq 0 ] || { [ "$1" = -- ] || die "the go test flags follow --"; shift; }
	units=$(plan "$count" "$tags") || exit 2
	whole=() fail=0
	while read -r s p j k; do
		[ "$s" = "$index" ] || continue
		if [ "$k" = 1 ]; then whole+=("$p"); fi
	done <<< "$units"
	echo "test-shards: shard $index of $count${tags:+ (tags $tags)}:"
	awk -v i="$index" '$1 == i { print "  " $2 ($4 > 1 ? " part " $3 " of " $4 : "") }' <<< "$units"
	if [ ${#whole[@]} -gt 0 ]; then
		go test -tags "$tags" "$@" "${whole[@]}" || fail=1
	fi
	while read -r s p j k; do
		[ "$s" = "$index" ] && [ "$k" != 1 ] || continue
		pat=$(selected "$tags" "$p" "$j" "$k") || { fail=1; continue; }
		if [ -z "$pat" ]; then echo "test-shards: $p part $j of $k selects no test"; continue; fi
		echo "test-shards: $p part $j of $k"
		go test -tags "$tags" "$@" -run "$pat" "$p" || fail=1
	done <<< "$units"
	exit "$fail"
	;;
*) die "unknown command $cmd" ;;
esac
