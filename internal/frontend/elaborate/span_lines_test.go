package elaborate_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSpanValuedLines checks which operator lines of the Operators Rules of the differential corpus
// of design record 087 the build makes span-valued (setting operator-terminals), by the index of the
// operator in its rule: every line whose operator is a literal, a class, a choice of those or an
// #atomic expression, and no line with a capture, a call outside #atomic, a sequence, an empty
// operator part, or an #atomic call of a rule that can insert a token. A span-valued line builds no
// value, and no operand line or skip line is span-valued.
//
// A span-valued line whose action does not read $op leaves its operator unused (core.OpLine.OpUnused),
// and no other line does.
func TestSpanValuedLines(t *testing.T) {
	// unused lists the operators whose lines leave the operator unused, where there are any.
	unused := map[string][]int{
		"actions that ignore the operator": {0, 1, 2, 3},
	}
	want := map[string][]int{
		"overlapping operators": {0, 1, 2, 3, 4, 5, 6},
		// The capture of "%" and the call of sign keep their lines; digit inside #atomic inserts nothing.
		"operator values":                  {0, 1, 2, 5},
		"whole-rule action":                {0, 1},
		"actions that ignore the operator": {0, 1, 2, 3, 4},
		// mulop can insert a missing "*".
		"missing tokens in operators": {0, 2},
		// The cut and the predicate make sequences.
		"variables and cuts in operators": {2},
		// The empty operator part is no terminal.
		"empty operators and nullable operands": {0, 2},
		// The postfix call holds a capture of a nested activation.
		"level calls and nested activations": {0, 1, 3},
		// A literal that may insert its text, alone or after a cut, builds its value.
		"insertions on the path of an operator":               {1},
		"insertions on the path of an operator without a cut": {1},
	}
	for _, c := range codegentest.OperatorCases() {
		w, ok := want[c.Name]
		if !ok {
			t.Fatalf("no expectation for %s", c.Name)
		}
		m, err := elaborate.CoreFrom(coreProgram(t, c.Src), false)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var got, gotUnused []int
		for _, r := range m.Rules {
			if r == nil {
				continue
			}
			core.Walk(r.Body, func(n core.Node) {
				o, ok := n.(*core.OperatorsRule)
				if !ok {
					return
				}
				for i, op := range o.Ops {
					if op.Line.Span {
						got = append(got, i)
						if op.Line.Want || len(op.Line.Scope) > 0 {
							t.Errorf("%s: span-valued operator %d builds a value or has a scope", c.Name, i)
						}
					}
					if op.Line.OpUnused {
						gotUnused = append(gotUnused, i)
					}
				}
				for _, l := range o.Operands {
					if l.Span {
						t.Errorf("%s: a span-valued operand line", c.Name)
					}
				}
				if o.Skip != nil && o.Skip.Span {
					t.Errorf("%s: a span-valued skip line", c.Name)
				}
			})
		}
		if !slices.Equal(got, w) {
			t.Errorf("%s: span-valued operators %v, want %v", c.Name, got, w)
		}
		if !slices.Equal(gotUnused, unused[c.Name]) {
			t.Errorf("%s: operators left unused %v, want %v", c.Name, gotUnused, unused[c.Name])
		}
	}
}
