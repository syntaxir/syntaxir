package engine

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestRecycledSeedInsertsNothing checks that a result stored in the memo entry of a replaced seed does
// not insert the tokens of that seed when the memo answers with it, on every backend, in both units:
// a Document within its limit parses as a parse from scratch does, where the tokens of the seed would
// pass the limit, and a parse from scratch counts no unit for them.
func TestRecycledSeedInsertsNothing(t *testing.T) {
	t.Parallel()
	cases := codegentest.RecycledSeedCases()
	document, scratch := cases[0], cases[1]
	backends := []Backend{Closure, Bytecode, BytecodeIterative}
	units := []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes}
	prog := mustCompile(t, document.Src)
	for _, b := range backends {
		for _, u := range units {
			for _, limit := range []int{8, 9, 10, 64} {
				o := ParseOptions{Backend: b, Unit: u, Expectations: true, MissingTokens: limit}
				if _, err := prog.ParseWith("main", document.Inputs[0], o); fmt.Sprint(err) != `1:4: syntax error: expected "(", "a"` {
					t.Errorf("%v %v limit %d: the parse from scratch returns %v", b, u, limit, err)
				}
				o.Tune = state.Tuning{MinRec: 1}
				for _, d := range documentInsertionDifferences(t, prog, document.Inputs, o) {
					t.Errorf("%v %v limit %d: %s", b, u, limit, d)
				}
			}
		}
	}
	if !state.BudgetControlsEnabled {
		return
	}
	prog = mustCompile(t, scratch.Src)
	for _, b := range backends {
		for _, u := range units {
			var count uint64
			prog.ParseWith("main", scratch.Inputs[0], ParseOptions{Backend: b, Unit: u, Expectations: true, MissingTokens: 5000, ComputeReport: &count})
			if count != 107 {
				t.Errorf("%v %v: the parse of %q counts %d units, want 107", b, u, scratch.Inputs[0], count)
			}
		}
	}
}
