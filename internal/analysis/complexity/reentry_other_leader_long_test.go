//go:build sxir_long

package complexity_test

import (
	"context"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestReentryOtherLeaderScale measures grammars whose later alternative reaches a left call
// of another leader of the cycle after an alternative failed at the end of the input. In the
// first, the alternative "x" of R gives a seed after "x" S "z" failed, so the growth of S at each
// position covers the rest of x^n again. In the second, R grows from its seed "c" over the rest of
// the c at each position. The cost is quadratic on every backend, and the classifier does not
// classify the grammars linear. The third grammar differs from the first only in the seed "y" of
// R, which cannot begin as the unit does: it measures linear, and the classifier classifies it
// linear, since R begins as the unit only through its left call of S, which reads the growing
// result of S. Its parse of x^n fails at the end
// of the input, which a seed "y" would need; the cost of the failing parse is what is measured.
// In the fourth, the unit "x" S "z" is an alternative of M, which is no leader, and its later
// alternative R is a left call of a leader whose seed "x" matches what the unit examined; the
// cost is quadratic, as in the first.
func TestReentryOtherLeaderScale(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no compute limit")
	}
	for _, c := range []struct {
		name, src      string
		input          func(n int) string
		classLinear    bool
		measuredLinear bool
	}{
		{"another leader that can begin as the unit",
			"@start\nrule main = S $$\nrule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"x\" / R \"b\" / S\n",
			func(n int) string { return strings.Repeat("x", n) }, false, false},
		{"another leader whose growth covers what the unit examined",
			"@start\nrule main = S $$\nrule S = S \"c\" / \"c\" S \"b\" / R \"b\"\nrule R = R \"c\" / \"c\" / S \"b\"\n",
			func(n int) string { return strings.Repeat("c", n) + "b" }, false, false},
		{"another leader that begins as the unit only through the leader that grows",
			"@start\nrule main = S $$\nrule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"y\" / R \"b\" / S\n",
			func(n int) string { return strings.Repeat("x", n) }, true, true},
		{"a unit of a rule that is not a leader before another leader",
			"@start\nrule main = S $$\nrule S = S \"x\" / M / \"y\"\nrule M = \"x\" S \"z\" / R\nrule R = R \"b\" / \"x\" / M\n",
			func(n int) string { return strings.Repeat("x", n) }, false, false},
	} {
		g, err := enginetest.ParseGrammar(c.src)
		if err != nil {
			t.Fatal(err)
		}
		class, err := complexity.ClassifyComplexity(context.Background(), starttest.MarkAll(g), "main")
		if err != nil {
			t.Fatal(err)
		}
		if (class.Class == complexity.ClassLinear) != c.classLinear {
			t.Errorf("%s: class %v, want linear %v", c.name, class.Class, c.classLinear)
		}
		p, err := enginetest.Compile(starttest.MarkAll(g), "main")
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range complexitytest.Backends {
			s := complexitytest.Series{Sizes: []int{100, 200, 400}}
			for _, n := range s.Sizes {
				cost, err := complexitytest.StepsLenient(p, c.input(n), b, complexitytest.Cap)
				if err != nil {
					t.Fatalf("%s: %s: size %d: %v", c.name, complexitytest.BackendName(b), n, err)
				}
				s.Costs = append(s.Costs, cost)
				if cost.Capped {
					t.Fatalf("%s: %s: size %d: the parse reached the limit: %+v", c.name, complexitytest.BackendName(b), n, cost)
				}
			}
			t.Logf("%s: %s: costs %v (slopes %.2f)", c.name, complexitytest.BackendName(b), s.Costs, s.Slopes())
			if got := complexitytest.Classify(s); (got == complexitytest.Linear) != c.measuredLinear {
				t.Errorf("%s: %s: costs %v (slopes %.2f) measured %v, want linear %v", c.name, complexitytest.BackendName(b), s.Costs, s.Slopes(), got, c.measuredLinear)
			}
		}
	}
}
