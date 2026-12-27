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
	// delta is, for a case of budgetCountedCases, the units for each position that the term adds
	// to the bound.
	delta uint64
}

// budgetRule spends 33 units on each evaluation and consumes one a: 32 calls of a rule that
// matches the empty literal, which counts nothing, and the a.
const budgetRule = "rule r = t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t t \"a\"\nrule t = \"\"\n"

// budgetStreamTexts is a stream of words, each of whose values holds 100 texts of the word.
var budgetStreamTexts = func() string {
	var fields, values []string
	for i := range 100 {
		fields = append(fields, fmt.Sprintf("F%d string", i))
		values = append(values, fmt.Sprintf("F%d: text($s)", i))
	}
	return "type W = { " + strings.Join(fields, "; ") + " }\n@start\nrule main = xs:w* #stream $$ => $xs\nrule w W = s:\"a\"+ \" \" => W{" + strings.Join(values, ", ") + "}\n"
}()

// budgetGrowthSource is a grammar whose leader e grows at each x by one step after its seed, and
// fails a step after it, at each y in a lookahead and outside it: the seed calls f, which matches
// the empty literal, calls times before it fails at the q.
func budgetGrowthSource(calls int) string {
	return "@start\nrule main = (&(e e \"y\") e e \"y\")* $$\nrule e = " + strings.Repeat("f ", calls) + "\"q\" / e \"x\" / \"\"\nrule f = \"\"\n"
}

var budgetSoundCases = []budgetSoundCase{
	// A growth with a successful growth activations takes at most a + 2 steps; the growths of e at
	// the x and at the y of each xy, in both lookahead states, take 5 steps for every two
	// positions, and each step evaluates the calls of f before the q.
	{"steps of growths", budgetGrowthSource(120),
		func(n int) string { return strings.Repeat("xy", max(n/2, 1)) },
		complexity.SetBudgetGrowthSteps, false, 0},
	{"steps of growths with a shorter seed", budgetGrowthSource(80),
		func(n int) string { return strings.Repeat("xy", max(n/2, 1)) },
		complexity.SetBudgetGrowthSteps, false, 0},
	// r is memoized and evaluated three times at each position: its twin inside a lookahead,
	// the rule with its value inside a lookahead whose predicate reads it, and the rule outside.
	{"variants of a memoized rule", "@start\nrule main = xs:(&r &(y:r {text($y) == \"a\"}) r)* $$ => $xs\n" + budgetRule,
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetMemoCount, false, 0},
	// a is not memoized, and each outer iteration evaluates it at three positions before it fails
	// at the !, so a and its 32 calls of t run three times at each position.
	{"calls in a scanning source", "@start\nrule main = (a #repeat(3) \"!\" / \"y\")* $$\nrule a = " + strings.Repeat("t ", 32) + "\"y\"\nrule t = \"\"\n",
		func(n int) string { return strings.Repeat("y", n) },
		complexity.SetBudgetCallerCover, false, 0},
	// The action builds eight lists of n elements and joins them into one of 8n: 25 units for each
	// a, against the 1 for each evaluation of an action that the mutant counts.
	{"values of actions", "@start\nrule main []int = xs:\"a\"* $$ => concat(" + strings.Repeat("map($xs, (x) => 1), ", 7) + "map($xs, (x) => 1))\n",
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetActionCharges, false, 0},
	// The value of the node of a repetition is its list, of which concat builds 40 copies: 40 units
	// for each a, and 40 for len, which is free of a list.
	{"values of node members", "@start\nrule main = xs:\"a\"* $$ => len(concat(" + strings.Repeat("$xs.Value, ", 39) + "$xs.Value))\n",
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetActionCharges, false, 0},
	// The value of a string node is its string, of which + builds 2 to 40 bytes for each a.
	{"strings of node members", "@start\nrule main = ws:w* $$ => $ws\nrule w int = s:\"a\" => len(" + strings.Repeat("$s.Value + ", 39) + "$s.Value)\n",
		func(n int) string { return strings.Repeat("a", n) },
		complexity.SetActionCharges, false, 0},
	// In a stream, each word takes the text of its 30 letters 100 times, into the fields of a
	// struct, which costs nothing itself: 100 units for each letter.
	{"texts in a stream", budgetStreamTexts,
		func(n int) string { return strings.Repeat(strings.Repeat("a", 30)+" ", max(n/31, 1)) },
		complexity.SetActionCharges, true, 0},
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
					err = p.ParseStream(strings.NewReader(in), func(value.Node) error { return nil }, opts...)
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
	// evaluates the action of its line, which builds a list of 40 elements. With the term, the
	// operand line counts 247 evaluations of its "a" (2) and of its action (1), and the infix line
	// 493 of its "+" (2) and 246 of its action (40); without it, one each:
	// 246*2 + 246*1 + 492*2 + 245*40.
	{"operator activations", "@start\nrule main = e:expr $$ => 1\nrule expr []int = #operators { operand \"a\" => list(1); level additive { infix left \"+\" => list(" +
		strings.Repeat("1,", 40) + ") } }\n",
		func(n int) string { return "a" + strings.Repeat("+a", n/2) },
		complexity.SetBudgetOperatorActivations, false, 246*2 + 246*1 + 492*2 + 245*40},
	// The walks of the restartable run site of l, whose iterations have values, copy the suffixes of
	// the records they take: 1 for each iteration of the repetition, 6 for each position and 1 for
	// each of the 6 + 1 evaluations of l that the repetition of main counts.
	{"run-site copies", "@start\nrule main = ys:l* $$ => $ys\nrule l = xs:(\"ab\" / \"b\")+ \";\" => $xs\n",
		func(n int) string { return strings.Repeat("abb;", n/4+1) },
		complexity.SetBudgetRunSites, false, 1 * (6 + 1*(6+1))},
	// The alternatives of s are committing by the word "let" !id, of length 3, which the growths of
	// the leader e count once for each growth: 3 more steps for each position in each of the 2
	// lookahead states, each a step (1) that evaluates the call of e (1) and its "x" (2).
	{"committing words in growths", "@start\nrule main = s* $$\nrule s = e \"let\" !id [a-z]* \";\" / e !kw [a-z]+ \".\"\n" +
		"rule e = e \"x\" / \"\"\nrule kw = \"let\" !id\nrule id = [a-z]\n",
		func(n int) string { return strings.Repeat("xlet;xab.", n/9+1) },
		complexity.SetBudgetCommittingWord, false, 2 * 3 * 4},
	// The same with the word "λλλ" of 3 code points and 6 bytes: a word counts its length in bytes,
	// which is at least its length in code points, so the bound holds for both position units.
	{"committing words of more bytes than code points", "@start\nrule main = s* $$\nrule s = e \"λλλ\" !id [a-zλ]* \";\" / e !kw [a-zλ]+ \".\"\n" +
		"rule e = e \"x\" / \"\"\nrule kw = \"λλλ\" !id\nrule id = [a-zλ]\n",
		func(n int) string { return strings.Repeat("xλλλ;xab.", n/12+1) },
		complexity.SetBudgetCommittingWord, false, 2 * 6 * 4},
}

// TestBudgetCountsTerms checks that the bound of each of budgetCountedCases is the bound without
// its term plus exactly the units of the term, and that the parses on every backend stay within it.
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
		if budgets[true].PerUnit != budgets[false].PerUnit+c.delta {
			t.Errorf("%s: bound %d*n+%d with the term, %d*n+%d without it, want %d more for each position", c.name,
				budgets[true].PerUnit, budgets[true].Fixed, budgets[false].PerUnit, budgets[false].Fixed, c.delta)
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
