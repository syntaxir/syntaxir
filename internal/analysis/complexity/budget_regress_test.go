package complexity_test

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// budgetCoveredCases are grammars whose parses an earlier derivation of the bound did not cover.
// Each must have a bound, and its parses must stay within it on every backend.
var budgetCoveredCases = []struct {
	name, src string
	sizes     []int
	input     func(n int) string
}{
	// Each level of e tries ws once in each of the six alternatives of its suffix. On the input of
	// opening parentheses and then spaces every try after the first one fails after ws, so the bound
	// must count ws once for each alternative and not once for each level.
	{"a scan in each alternative", "@start\nrule main = e $$\n" +
		"rule e = \"(\" e? (ws \")\" / ws \"]\" / ws \"}\" / ws \">\" / ws \"!\" / ws \"?\")?\nrule ws = [ ]*\n",
		[]int{10, 100, 1000},
		func(n int) string { return strings.Repeat("(", max(n/2, 1)) + strings.Repeat(" ", max(n/2, 1)) }},
	// A and B fail at their last literal at every position, so each position walks the bounded
	// repetitions of A and B again. Their upper bounds exceed the input, so the bound must take
	// each upper bound as a factor, once for A and once more for B inside it.
	{"upper bounds of nested repetitions", "@start\nrule main = (A / \"a\")* $$\n" +
		"rule A = (B / \"a\") #repeat(0, 1000000) \"c\"\nrule B = \"a\" #repeat(0, 1000000) \"d\"\n",
		[]int{10, 100, 300},
		func(n int) string { return strings.Repeat("a", n) }},
}

// TestBudgetCoversRegressions holds the parses of budgetCoveredCases to their derived bounds.
func TestBudgetCoversRegressions(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	for _, c := range budgetCoveredCases {
		g, err := enginetest.ParseGrammar(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		g = starttest.MarkAll(g)
		p, err := enginetest.Compile(g, "main")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := complexity.ClassifyComplexityControlled(g, "main", nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Budget == nil {
			t.Fatalf("%s: class %v, no bound", c.name, got.Class)
		}
		for _, b := range complexitytest.Backends {
			for _, n := range c.sizes {
				in := c.input(n)
				var units uint64
				// The input of the first case is not a match: its parses end in a syntax error, which the
				// bound covers as it covers a match.
				_, err := p.Parse(in, engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&units)))
				var se *value.SyntaxError
				if err != nil && !errors.As(err, &se) {
					t.Fatalf("%s: %s: size %d: %v", c.name, complexitytest.BackendName(b), n, err)
				}
				bound, ok := got.Budget.Units(uint64(len(in)))
				t.Logf("%s: %s: %d bytes: %d units, bound %d (%v)", c.name, complexitytest.BackendName(b), len(in), units, bound, ok)
				if !ok {
					t.Fatalf("%s: %d bytes: the bound %d*n+%d overflows", c.name, len(in), got.Budget.PerUnit, got.Budget.Fixed)
				}
				if units > bound {
					t.Errorf("%s: %s: %d bytes: %d units, above the derived bound %d*n+%d", c.name, complexitytest.BackendName(b), len(in), units, got.Budget.PerUnit, got.Budget.Fixed)
				}
			}
		}
	}
}
