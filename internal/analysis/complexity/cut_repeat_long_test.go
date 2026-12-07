//go:build sxir_long

package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// TestCutRepeatGrows checks that the grammars of the "cuts" cases of the soundness suite, whose
// repetition a #cut in its element commits, cost a quadratic number of units on every backend, so
// that their class is not a precision of the classifier: the cost of 4n repeats is at least 12
// times that of n. Each input is n repeats of the unit and then the tail, on which the repetition
// fails after its cut at every start of the unit.
func TestCutRepeatGrows(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, g := range []struct{ name, src, head, unit, tail string }{
		{"repetition", "@start\nrule main = ((\"a\" #cut \"b\")+ / [ab])* $$\n", "", "ab", "a"},
		{"repetition without a minimum", "@start\nrule main = (([ab] #cut \"b\")* / [ab])* $$\n", "", "ab", "a"},
		{"called rule", "@start\nrule main = (R / [ab])* $$\nrule R = (\"a\" #cut \"b\")+\n", "", "ab", "a"},
		{"after a literal", "@start\nrule main = (R / [ab])* $$\nrule R = \"a\" ((\"b\" #cut \"a\")+ / \"c\")\n", "a", "ba", "b"},
	} {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			p, err := complexitytest.Compile(g.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				var cost [2]uint64
				for i, n := range []int{100, 400} {
					r, err := complexitytest.StepsLenient(p, g.head+strings.Repeat(g.unit, n)+g.tail, b, complexitytest.Cap)
					if err != nil {
						t.Fatal(err)
					}
					cost[i] = r.Steps
				}
				if float64(cost[1]) < 12*float64(cost[0]) {
					t.Errorf("%s: cost %d for 100 repeats and %d for 400, want at least 12 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
			}
		})
	}
}
