package complexity_test

import (
	"context"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// budgetWitness classifies src, which must be Linear with a budget, and returns the budget and the
// most compute units that a parse of in counts on the closure and the bytecode backends in either
// position unit, with the number of position units of in for that parse.
func budgetWitness(t *testing.T, src, in string) (budget *complexity.Budget, worst uint64) {
	t.Helper()
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexity(context.Background(), g, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Class != complexity.ClassLinear || c.Budget == nil {
		t.Fatalf("class %v, budget %v (%s); want a Linear grammar with a budget", c.Class, c.Budget, c.NoBudget)
	}
	p, err := enginetest.CompileSource(src, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			var n uint64
			p.Parse(in, engine.WithBackend(b), engine.Use(sxirruntime.WithUnit(unit), sxirruntime.WithComputeReport(&n),
				sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited})))
			if n == 0 {
				t.Fatalf("backend %v, unit %v: no units counted", b, unit)
			}
			worst = max(worst, n)
		}
	}
	return c.Budget, worst
}

// bound is the budget b for an input of n position units.
func bound(b *complexity.Budget, n int) uint64 { return b.PerUnit*uint64(n) + b.Fixed }

// TestBudgetActionWitness checks the charge of an action against a parse: an action that joins
// the text of its capture 40 times from the left builds 1 + 2 + ... + 40 times the input, less the
// first operand, which the Compute Units count byte by byte (820,001 units on 1,000 letters). The
// budget bounds it, and the mutant that charges 1 for each action does not.
func TestBudgetActionWitness(t *testing.T) {
	const n = 1000
	src := "@start\nrule main = a:[a-z]* $$ => " + strings.TrimSuffix(strings.Repeat("text($a) + ", 40), " + ") + "\n"
	in := strings.Repeat("a", n)
	b, units := budgetWitness(t, src, in)
	if units != 820001 {
		t.Errorf("measured %d units, want 820001", units)
	}
	if units > bound(b, n) {
		t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, n))
	}
	defer complexity.SetActionCharges(false)()
	mb, _ := budgetWitness(t, src, in)
	if units <= bound(mb, n) {
		t.Errorf("the mutant budget %d*n+%d bounds the %d units: the witness does not tell it", mb.PerUnit, mb.Fixed, units)
	}
}

// TestBudgetMemoWitness checks the evaluations of a memoized rule against a parse. r is called at
// each position of item in a lookahead with a capture, in a lookahead without one, after both
// (the twin, a discarded call) and in an optional capture that fails after r: its key is evaluated
// three times for each of its two variants, as Lemma 3 allows, each time examining 100 letters
// ahead. The budget bounds it, and the mutant that counts two evaluations of a memoized rule does
// not.
func TestBudgetMemoWitness(t *testing.T) {
	const n = 1000
	ahead := strings.Repeat("a", 100)
	src := "@start\nrule main = item* [b]? $$\nrule item = &(x:r) &r (y:r \"!\")? (-r \"!\")? -r => 1\n" +
		"rule r = \"a\" &\"" + ahead + "\" s\nrule s = \"\"\n"
	in := strings.Repeat("a", n)
	b, units := budgetWitness(t, src, in)
	if units > bound(b, n) {
		t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, n))
	}
	defer complexity.SetMemoCount(false)()
	mb, _ := budgetWitness(t, src, in)
	if units <= bound(mb, n) {
		t.Errorf("the mutant budget %d*n+%d bounds the %d units: the witness does not tell it", mb.PerUnit, mb.Fixed, units)
	}
	t.Logf("measured %d units; budget %d*n+%d, mutant %d*n+%d", units, b.PerUnit, b.Fixed, mb.PerUnit, mb.Fixed)
}
