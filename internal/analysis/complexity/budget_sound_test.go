package complexity_test

import (
	"fmt"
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
	// stream parses the input as a stream (ParseStream), where texts count the length of their
	// results.
	stream bool
}

// budgetRule spends 33 units on each evaluation and consumes one a: 32 calls of a rule that
// matches the empty literal, which counts nothing, and the a.
const budgetRule = "rule r = t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t \"a\"\nrule t = \"\"\n"

// budgetStreamTexts is a stream of words, each of whose values holds 40 texts of the word.
var budgetStreamTexts = func() string {
	var fields, values []string
	for i := range 40 {
		fields = append(fields, fmt.Sprintf("F%d string", i))
		values = append(values, fmt.Sprintf("F%d: text($s)", i))
	}
	return "type W = { " + strings.Join(fields, "; ") + " }\n@start\nrule main = xs:w* #stream $$ => $xs\nrule w W = s:\"a\"+ \" \" => W{" + strings.Join(values, ", ") + "}\n"
}()

var budgetSoundCases = []budgetSoundCase{
	// r is memoized and evaluated three times at each position: its twin inside a lookahead,
	// the rule with its value inside a lookahead whose predicate reads it, and the rule outside.
	{"variants of a memoized rule", "@start\nrule main = xs:(&r &(y:r {text($y) == \"a\"}) r)* $$ => $xs\n" + budgetRule,
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetBudgetVariants, false},
	// a is not memoized, and each outer iteration evaluates it at three positions before it fails
	// at the !, so a runs three times at each position.
	{"calls in a scanning source", "@start\nrule main = (a #repeat(3) \"!\" / \"y\")* $$\nrule a = t t t t t t t t t t t t t t t t \"y\"\nrule t = \"\"\n",
		func(n int) string { return strings.Repeat("y", n) },
		complexity.SetBudgetCallerCover, false},
	// The action builds four lists of n elements and joins them into one of 4n: 13 units for each
	// a, against the 1 for each evaluation of an action that the mutant counts.
	{"values of actions", "@start\nrule main []int = xs:\"a\"* $$ => concat(map($xs, (x) => 1), map($xs, (x) => 1), map($xs, (x) => 1), map($xs, (x) => 1))\n",
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetBudgetValues, false},
	// In a stream, each word takes the text of its 30 letters 40 times, into the fields of a struct,
	// which costs nothing itself: 40 units for each letter.
	{"texts in a stream", budgetStreamTexts,
		func(n int) string { return strings.Repeat(strings.Repeat("a", 30)+" ", max(n/31, 1)) },
		complexity.SetBudgetStreamText, true},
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
				opts := []engine.ParseOption{engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&units))}
				if c.stream {
					err = p.ParseStream(strings.NewReader(in), func(*value.Node) error { return nil }, opts...)
				} else {
					_, err = p.Parse(in, opts...)
				}
				if err != nil {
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

// budgetCountedCases are grammars whose bound must count a term of record 079 that no parse of the
// engine is known to need: the engine evaluates fewer parts or copies than the bound allows each
// parse, so leaving the term out keeps the units of these parses below the bound, and the mutant is
// caught by the bound alone. input gives the input of n bytes or more, as for budgetSoundCase.
var budgetCountedCases = []budgetSoundCase{
	// The parts of an Operators Rule count for each activation of its operators. An application
	// evaluates the action of its line, which builds a list of 40 elements.
	{"operator activations", "@start\nrule main = e:expr $$ => 1\nrule expr []int = #operators { operand \"a\" => list(1); level additive { infix left \"+\" => list(" +
		strings.Repeat("1,", 40) + ") } }\n",
		func(n int) string { return "a" + strings.Repeat("+a", n/2) },
		complexity.SetBudgetOperatorActivations, false},
	// The walks of the restartable run site of l, whose iterations have values, copy the suffixes of
	// the records they take.
	{"run-site copies", "@start\nrule main = ys:l* $$ => $ys\nrule l = xs:(\"ab\" / \"b\")+ \";\" => $xs\n",
		func(n int) string { return strings.Repeat("abb;", n/4+1) },
		complexity.SetBudgetRunSites, false},
}

// TestBudgetCountsTerms checks that the bound of each of budgetCountedCases is above the bound
// without its term, and that the parses on every backend stay within it.
func TestBudgetCountsTerms(t *testing.T) {
	for _, c := range budgetCountedCases {
		g, err := enginetest.ParseGrammar(c.src)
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
		if budgets[true].PerUnit <= budgets[false].PerUnit {
			t.Errorf("%s: bound %d*n+%d with the term, %d*n+%d without it: the term counts nothing", c.name,
				budgets[true].PerUnit, budgets[true].Fixed, budgets[false].PerUnit, budgets[false].Fixed)
		}
		if !state.BudgetControlsEnabled {
			continue
		}
		p, err := enginetest.Compile(starttest.MarkAll(g), "main")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, b := range complexitytest.Backends {
			for _, n := range budgetSoundSizes {
				in := c.input(n)
				var units uint64
				if _, err := p.Parse(in, engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&units))); err != nil {
					t.Fatalf("%s: %s: size %d: %v", c.name, complexitytest.BackendName(b), n, err)
				}
				if bound, _ := budgets[true].Units(uint64(len(in))); units > bound {
					t.Errorf("%s: %s: %d bytes: %d units, above the derived bound %d", c.name, complexitytest.BackendName(b), len(in), units, bound)
				}
			}
		}
	}
}
