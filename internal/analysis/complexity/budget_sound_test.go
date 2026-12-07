package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// budgetSoundSizes are the input sizes at which the soundness tests of the derived budget measure.
var budgetSoundSizes = []int{10, 100, 1000}

// budgetSoundCase is a grammar whose parses count more units than a derivation that leaves out
// one term of record 079 bounds. set turns that term on and off; the grammar must keep its
// parses within the derived bound with the term, and exceed the bound without it, or it would not
// witness the term.
type budgetSoundCase struct {
	name, src string
	input     func(n int) string
	set       func(bool) func()
}

// budgetRule spends 33 units on each evaluation and consumes one a: 32 calls of a rule that
// matches the empty literal, which counts nothing, and the a.
const budgetRule = "rule r = t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t \"a\"\nrule t = \"\"\n"

var budgetSoundCases = []budgetSoundCase{
	// Each application of an operator is an activation of the operators, one for each operand,
	// and evaluates the action of its line, which builds a list of 40 elements.
	{"operator actions", "@start\nrule main = e:expr $$ => 1\nrule expr []int = #operators { operand \"a\" => list(1); level additive { infix left \"+\" => list(" +
		strings.Repeat("1,", 40) + ") } }\n",
		func(n int) string { return "a" + strings.Repeat("+a", n/2) },
		complexity.SetBudgetOperatorActivations},
	// r is memoized and evaluated three times at each position: its twin inside a lookahead,
	// the rule with its value inside a lookahead whose predicate reads it, and the rule outside.
	{"variants of a memoized rule", "@start\nrule main = xs:(&r &(y:r {text($y) == \"a\"}) r)* $$ => $xs\n" + budgetRule,
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetBudgetVariants},
	// a is not memoized, and each outer iteration evaluates it at three positions before it fails
	// at the !, so a runs three times at each position.
	{"calls in a scanning source", "@start\nrule main = (a #repeat(3) \"!\" / \"y\")* $$\nrule a = t t t t t t t t t t t t t t t t \"y\"\nrule t = \"\"\n",
		func(n int) string { return strings.Repeat("y", n) },
		complexity.SetBudgetCallerCover},
}

// TestBudgetSoundCounterexamples measures the units of each case on every backend and holds them
// to the derived bound, and holds the bound of the mutant that leaves out the term of the case
// below them at some size.
func TestBudgetSoundCounterexamples(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	for _, c := range budgetSoundCases {
		g, err := enginetest.ParseGrammar(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		g = starttest.MarkAll(g)
		p, err := enginetest.Compile(g, "main")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		budgets := map[bool]*complexity.Budget{}
		for _, on := range []bool{true, false} {
			restore := c.set(on)
			got, err := complexity.ClassifyComplexityControlled(g, "main", nil)
			restore()
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if got.Class != complexity.ClassLinear || got.Budget == nil {
				t.Fatalf("%s (term on %v): class %v, budget %v", c.name, on, got.Class, got.Budget)
			}
			budgets[on] = got.Budget
		}
		exceeded := false
		for _, b := range complexitytest.Backends {
			for _, n := range budgetSoundSizes {
				in := c.input(n)
				var units uint64
				if _, err := p.Parse(in, engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&units))); err != nil {
					t.Fatalf("%s: %s: size %d: %v", c.name, complexitytest.BackendName(b), n, err)
				}
				bound, _ := budgets[true].Units(uint64(len(in)))
				mutant, _ := budgets[false].Units(uint64(len(in)))
				t.Logf("%s: %s: %d bytes: %d units, bound %d, without the term %d", c.name, complexitytest.BackendName(b), len(in), units, bound, mutant)
				if units > bound {
					t.Errorf("%s: %s: %d bytes: %d units, above the derived bound %d*n+%d", c.name, complexitytest.BackendName(b), len(in), units, budgets[true].PerUnit, budgets[true].Fixed)
				}
				exceeded = exceeded || units > mutant
			}
		}
		if !exceeded {
			t.Errorf("%s: no parse exceeds the bound %d*n+%d without the term, so the case does not witness it", c.name, budgets[false].PerUnit, budgets[false].Fixed)
		}
	}
}
