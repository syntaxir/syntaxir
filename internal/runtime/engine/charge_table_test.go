//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// chargeTableUnits holds the compute units of some of the charge cases, worked out by hand from the
// events of spec/runtime/parsing.md#compute-units, one total for each input of the case. In these
// cases the events are the calls, the entry into main included, the position units that terminals
// advance over, again after backtracking and inside lookaheads, and the syntax error of a failed
// parse, one unit each. The inputs are ASCII, so both position units give the same totals.
var chargeTableUnits = map[string][]uint64{
	// The literal that fails at the end advances over nothing.
	"literal":          {1 + 8, 1 + 4 + 1, 1 + 1, 1 + 1},
	"class repetition": {1 + 3, 1, 1 + 3 + 1},
	// The first alternative advances over the characters before it fails its minimum.
	"class sequence":      {1 + 3 + 3, 1 + 7, 1 + 2 + 2 + 1},
	"choice of sequences": {1 + 2, 1 + 1 + 2, 1 + 1 + 1 + 1},
	"repeat or class":     {1 + 3 + 3, 1 + 8, 1 + 3 + 3 + 1},
	// item is memoized with an empty key, which counts nothing. An item that is a word makes two calls,
	// and one that is not a word makes three.
	"rules": {1 + (2 + 2) + 1 + (3 + 2) + 1 + (2 + 1), 1 + (2 + 2) + 1 + 3 + 1, 1 + (3 + 1)},
	// The repetition ends where its own lookahead advances over the x; &"x" and "x" advance over it again.
	"lookahead": {1 + 3 + 1 + 1 + 1, 1 + 3 + 1},
}

// TestChargeTable checks the units of the reference backend against chargeTableUnits, in both
// position units, so that every backend, which the agreement tests compare with the closure
// backend, is held to the units of the grammar and not to those of one backend.
func TestChargeTable(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range chargeCases {
		want, ok := chargeTableUnits[c.name]
		if !ok {
			continue
		}
		if len(want) != len(c.inputs) {
			t.Fatalf("%s: %d totals for %d inputs", c.name, len(want), len(c.inputs))
		}
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%v", c.name, unit), func(t *testing.T) {
				t.Parallel()
				ref := engineChargeBackends(t, c.grammar, unit)[0]
				for i, in := range c.inputs {
					if got := chargeTotal(ref.run, in); got != want[i] {
						reportChargeDivergence(t, c.name, "table", fmt.Sprintf("input %d (%d bytes): %s %d, table %d", i, len(in), ref.name, got, want[i]))
					}
				}
			})
		}
	}
}
