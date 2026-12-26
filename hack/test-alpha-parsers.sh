#!/bin/sh
# Run the tests of the alpha-parsers checkout against this working tree.
#
# alpha-parsers (syntaxir.dev/alpha-parsers) holds the ready-made parsers, generated from the grammars of
# testdata/grammars/, which are the source of truth: the script first checks that every grammar, every sample
# input and duckdb/inspect.go of the checkout equals this tree's copy and that its generator options are those of
# testdata/grammars/generate.txt, and fails when one differs. It is a separate repository, so a change of the generator or the engine is checked
# against it from a checkout next to this one, joined by a go.work file:
#
#	hack/test-alpha-parsers.sh [--check | go test arguments]
#
# $SXIR_ALPHA_PARSERS names the checkout (default: ../alpha-parsers). The script fails when there is no checkout:
# a check that is skipped without notice hides a stale checkout. SXIR_ALPHA_PARSERS=skip skips it on purpose.
# hack/sync-alpha-parsers.sh brings a stale checkout up to date. The script tests the tree it is run from.
# --check stops after the comparison of the checkout with this tree: hack/gate-env.sh runs it before a gate starts.
set -u
. "$(dirname "$0")/alpha-parsers-common.sh" || exit 1
alpha_setup
# Sync check: the options of generate.go against testdata/grammars/generate.txt, and testdata/grammars/<n>/ here against <n>/ (grammar, duckdb/inspect.go) and <n>/testdata/ (inputs) there.
bad=0
alpha_options_drift || bad=1
for d in "$root"/testdata/grammars/*/; do
	n=$(basename "$d")
	for f in "$d"*.sxir "$d"inspect.go; do
		[ -f "$f" ] || continue
		cmp -s "$f" "$dir/$n/$(basename "$f")" || { echo "alpha-parsers: $n/$(basename "$f") differs from testdata/grammars/$n" >&2; bad=1; }
	done
	for f in "$d"*.txt; do
		[ -f "$f" ] || continue
		cmp -s "$f" "$dir/$n/testdata/$(basename "$f")" || { echo "alpha-parsers: $n/testdata/$(basename "$f") differs from testdata/grammars/$n" >&2; bad=1; }
	done
	for f in "$dir/$n/testdata/"*.txt; do
		[ -f "$f" ] || continue
		[ -f "$d$(basename "$f")" ] || { echo "alpha-parsers: $n/testdata/$(basename "$f") is not in testdata/grammars/$n" >&2; bad=1; }
	done
done
[ "$bad" = 0 ] || { echo "alpha-parsers: run hack/sync-alpha-parsers.sh to copy and regenerate; the options of generate.go are edited by hand (testdata/grammars is the source of truth)" >&2; exit 1; }
[ "${1:-}" != --check ] || exit 0
(
	cd "$dir" || exit 1
	# The corpus tests read the standard library's sources under runtime.GOROOT, which is empty in a binary built
	# with -trimpath unless GOROOT is set, and skip without them. The test cache does not see that variable, so
	# -count=1 keeps a result from being taken from a run that had other sources, or none.
	GOROOT=$(GOWORK="$work/go.work" go env GOROOT) || exit 1
	[ -f "$GOROOT/src/go/parser/parser.go" ] || { echo "alpha-parsers: no standard library sources under '$GOROOT/src'; its corpus tests would skip" >&2; exit 1; }
	export GOROOT
	GOWORK="$work/go.work" ./test.sh -count=1 "$@"
) || exit 1
# The documentation's programs that use the ready-made parsers.
cd "$root/site" && SXIR_ALPHA_PARSERS="$dir" go test -count=1 -run '^TestReadyMadeParserExamples$' .
