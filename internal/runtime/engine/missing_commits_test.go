//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the insertions at a commit (spec/runtime/parsing.md#reader-input,
// spec/runtime/streaming.md#missing-tokens): a commit of a stream or reader parse with #missing
// insertion drops the insertions on the path before the commit point with their records, and keeps
// the attempts, so that the parse holds what the window holds while its outcome, values, errors and
// units are those of the parse that keeps them (state.CommitKeepInsertions).

// insertingStream is a stream each of whose elements inserts the missing ";".
const insertingStream = "rule main = xs:item* #stream \"!\"\nrule item = [a-z] \";\" #missing"

// insertingChoice commits in its first alternative, which inserts in each item, and backtracks below
// the commit points to its later alternative when the first fails at the end.
const insertingChoice = "rule main = \"a\" xs:item* \"!\" / \"b\" item\nrule item = [a-z] \";\" #missing"

var commitBackends = []Backend{Closure, Bytecode, BytecodeIterative}

// streamInserting runs the stream parse of in, with a diagnostic tail of one error, so that the
// stream holds no element and no error that it committed, and returns its elements and error.
func streamInserting(prog *Program, in string, o ParseOptions) (string, error) {
	var elems strings.Builder
	o.DiagnosticLimit, o.DiagnosticLimitSet = 1, true
	err := prog.ParseStreamWith("main", strings.NewReader(in), func(n value.Node) error {
		fmt.Fprintf(&elems, "%v;", n)
		return nil
	}, o)
	return elems.String(), err
}

// fitsMemory reports whether the stream of in stays within the memory limit mem.
func fitsMemory(prog *Program, in string, o ParseOptions, mem uint64) bool {
	o.Limits = runtime.Limits{Compute: runtime.Unlimited, Memory: mem}
	_, err := streamInserting(prog, in, o)
	var limit *runtime.LimitError
	return !errors.As(err, &limit)
}

// leastMemory returns the least memory limit within which the stream of in runs.
func leastMemory(t *testing.T, prog *Program, in string, o ParseOptions) uint64 {
	t.Helper()
	lo, hi := uint64(1), uint64(1)<<30
	if !fitsMemory(prog, in, o, hi) {
		t.Fatalf("the stream of %d units needs more than %d bytes", len(in), hi)
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		if fitsMemory(prog, in, o, mid) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

// TestCommitDropsInsertionsMemory checks that a long stream that inserts in every element holds a
// bounded memory: eight times the elements need less than half again the memory, and the mutant
// that keeps the insertions needs more.
func TestCommitDropsInsertionsMemory(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, insertingStream, 1)
	short, long := "a"+strings.Repeat("b", 1000)+"!", "a"+strings.Repeat("b", 8000)+"!"
	for _, b := range commitBackends {
		o := ParseOptions{Backend: b, MissingTokens: 10000}
		small, large := leastMemory(t, prog, short, o), leastMemory(t, prog, long, o)
		if 2*large > 3*small {
			t.Errorf("%v: %d elements need %d bytes, %d need %d", b, 1001, small, 8001, large)
		}
		o.Tune.CommitMut = state.CommitKeepInsertions
		if kept := leastMemory(t, prog, long, o); 2*kept <= 3*small {
			t.Errorf("%v: the mutant that keeps the insertions needs %d bytes for %d elements, %d for %d", b, kept, 8001, small, 1001)
		}
	}
}

// TestCommitDropsInsertionsResults checks that dropping the insertions at commits changes no result:
// the streams and the reader parses, with the attempts that the limit counts, a backtrack below the
// commit points, and a limit that stops the parse, give what the parse that keeps the insertions
// gives, values, errors and units alike, and what the parse of the string gives.
func TestCommitDropsInsertionsResults(t *testing.T) {
	t.Parallel()
	stream, _ := compileReaderCommits(t, insertingStream, 1)
	choice, _ := compileReaderCommits(t, insertingChoice, 1)
	long := strings.Repeat("b", 3000)
	for _, b := range commitBackends {
		for _, limit := range []int{5000, 2000} {
			o := ParseOptions{Backend: b, MissingTokens: limit, Expectations: true}
			kept := o
			kept.Tune.CommitMut = state.CommitKeepInsertions
			for _, in := range []string{"a" + long + "!", "a" + long + "?", "ab;c" + long + "!"} {
				var u, ku runtime.ComputeReport
				o.ComputeReport, kept.ComputeReport = &u, &ku
				got, err := streamInserting(stream, in, o)
				want, werr := streamInserting(stream, in, kept)
				if got != want || fmt.Sprint(err) != fmt.Sprint(werr) || u != ku {
					t.Errorf("%v limit %d stream %q...: %d units, %.200v, kept %d units, %.200v", b, limit, in[:6], u, err, ku, werr)
				}
			}
			for _, in := range []string{"a" + long + "!", "a" + long + "?", "a" + long + "bz", "b" + "c"} {
				var u, ku, su runtime.ComputeReport
				o.ComputeReport, kept.ComputeReport = &u, &ku
				n, err := choice.ParseReaderWith("main", &budgetStreamReader{chunks: chunks(in, 3)}, o)
				kn, kerr := choice.ParseReaderWith("main", &budgetStreamReader{chunks: chunks(in, 3)}, kept)
				so := o
				so.ComputeReport = &su
				sn, serr := choice.ParseWith("main", in, so)
				got, want, str := codegentest.ResultJSON(n, err), codegentest.ResultJSON(kn, kerr), codegentest.ResultJSON(sn, serr)
				if got != want || u != ku || got != str || u.Units != su.Units {
					t.Errorf("%v limit %d reader %q...: %d units, %.200s; kept %d units, %.200s; string %d units, %.200s", b, limit, in[:2], u, got, ku, want, su, str)
				}
			}
		}
	}
}
