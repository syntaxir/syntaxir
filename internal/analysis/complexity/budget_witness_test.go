package complexity_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// budgetWitness classifies src, which must be Linear with a budget, and returns the budget and the
// most compute units that a parse of in counts on the closure and the bytecode backends in either
// position unit, with the number of position units of in for that parse.
func budgetWitness(t *testing.T, src, in string) (budget *complexity.Budget, worst uint64) {
	t.Helper()
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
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

// TestBudgetThresholdKeyWitness checks the key of a threshold rule against a parse. word reads many
// variables in few predicates and calls no rule, and its repetition builds a list with a minimum of 1,
// which no record covers; each evaluation of it goes past the threshold, so its
// store counts one unit for each variable. The budget bounds it, and the mutant that counts the keys of
// the memoized rules only does not.
func TestBudgetThresholdKeyWitness(t *testing.T) {
	const preds, perPred, items = 16, 256, 40
	var vars, tests strings.Builder
	for i := range preds {
		names := make([]string, perPred)
		for j := range names {
			names[j] = fmt.Sprintf("v%d", i*perPred+j)
			fmt.Fprintf(&vars, "var %s bool\n", names[j])
		}
		fmt.Fprintf(&tests, "{!(%s)} ", strings.Join(names, " || "))
	}
	src := vars.String() + "@start\nrule main = item* $$\nrule item = word \";\"\nrule word = " + tests.String() + "([a-m] / [n-z])+\n"
	in := strings.Repeat(strings.Repeat("a", 16)+";", items)
	b, units := budgetWitness(t, src, in)
	if units < items*preds*perPred {
		t.Errorf("measured %d units, want the %d of the keys at least", units, items*preds*perPred)
	}
	if units > bound(b, len(in)) {
		t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, len(in)))
	}
	defer complexity.SetThresholdKeys(false)()
	mb, _ := budgetWitness(t, src, in)
	if units <= bound(mb, len(in)) {
		t.Errorf("the mutant budget %d*n+%d bounds the %d units: the witness does not tell it", mb.PerUnit, mb.Fixed, units)
	}
	t.Logf("measured %d units; budget %d*n+%d, mutant %d*n+%d", units, b.PerUnit, b.Fixed, mb.PerUnit, mb.Fixed)
}

// TestBudgetCoveredRuleWitness checks the budget of a grammar whose rule is covered by records and reads a
// variable (Rules Covered by Records in spec/runtime/parsing.md), so that it keeps no entry of its long
// evaluations. Every level of the nest e sets v after the level inside it has ended, so ws is called once
// for each level at the end of the nest, with 16 values of v. The class Linear shares no call of a rule
// that reads a variable, so what follows ws cannot fail and make a level walk the spaces again.
func TestBudgetCoveredRuleWitness(t *testing.T) {
	const values, nests = 16, 125
	var alts []string
	var letters strings.Builder
	for i := range values {
		alts = append(alts, fmt.Sprintf("\"%c\" e? {v := %d} ws", 'a'+i, i))
		letters.WriteByte(byte('a' + i))
	}
	src := "var v int\n@start\nrule main = e $$\nrule e = " + strings.Join(alts, " / ") +
		"\nrule ws = x:({v == 0} [ ])* {len($x) >= 0}\n"
	in := strings.Repeat(letters.String(), nests) + strings.Repeat(" ", 4000)
	b, units := budgetWitness(t, src, in)
	if b.Combinations < values {
		t.Errorf("the budget counts %d combinations, want the %d values of v at least", b.Combinations, values)
	}
	if units > bound(b, len(in)) {
		t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, len(in)))
	}
	t.Logf("measured %d units; budget %d*n+%d", units, b.PerUnit, b.Fixed)
}

// TestBudgetMeasuredConstructs checks the budget of a Linear grammar with an action for each
// construct whose evaluations or values the derivation counts in a way of its own: left recursion,
// a rule with a value-free twin whose value an action reads, a capture in a lookahead, a #stream
// and a #recover. Each input is parsed on both backends, as a whole, cut in the middle and, for the
// #stream grammar, as a stream too. The whole input matches, so that its actions run.
func TestBudgetMeasuredConstructs(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	const n = 400
	for _, c := range []struct{ name, src, in string }{
		{"left recursion", "@start\nrule main = v:e $$ => $v\nrule e = (e \"+\" r:t => list(text($r) + text($r), 1, 2)) / (r:t => list(text($r), 1))\nrule t = [a-z]\n",
			"a" + strings.Repeat("+a", n)},
		{"twin", "@start\nrule main = item* $$\nrule item = &(x:r) (-r \"!\")? y:r => text($y) + text($y)\nrule r = w \"-\"?\nrule w = z:[a-z] => text($z) + text($z)\n",
			strings.Repeat("a-", n)},
		{"lookahead capture", "@start\nrule main = item* $$\nrule item = &(x:([a-z] [a-z]?)) y:[a-z] => (text($x) + text($x)) + text($y)\n",
			strings.Repeat("a", n)},
		{"stream", "@start\nrule main = xs:item* #stream $$\nrule item = x:[a-z]+ \";\" => text($x) + text($x) + text($x)\n",
			strings.Repeat("abcdefg;", n)},
		{"casts", "@start\nrule main = xs:item* $$ => map($xs, (e) => (e, list(e, e, e)).((node[[]node[string]], []node[[]node[string]])))\nrule item = x:\"a\"* \";\" => $x.(node[[]node[string]])\n",
			strings.Repeat("aaaaaaaa;", n)},
		{"recovery", "@start\nrule main = line* $$\nrule line = (item \";\") #recover(skip=[^;]* \";\")\nrule item = x:[a-z] => text($x) + text($x) + text($x)\n",
			strings.Repeat("a;b1;", n)},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := enginetest.ParseGrammar(c.src)
			if err != nil {
				t.Fatal(err)
			}
			cl, err := complexity.ClassifyComplexity(context.Background(), g, "")
			if err != nil {
				t.Fatal(err)
			}
			if cl.Class != complexity.ClassLinear || cl.Budget == nil {
				t.Fatalf("class %v, budget %v (%s); want a Linear grammar with a budget", cl.Class, cl.Budget, cl.NoBudget)
			}
			p, err := enginetest.CompileSource(c.src, "")
			if err != nil {
				t.Fatal(err)
			}
			worst := 0.0
			for _, in := range []string{c.in, c.in[:len(c.in)/2], c.in[:len(c.in)/2] + "?"} {
				for _, b := range []engine.Backend{engine.Closure, engine.Bytecode} {
					for _, stream := range []bool{false, true} {
						if stream && c.name != "stream" {
							continue
						}
						var units uint64
						opts := []engine.ParseOption{engine.WithBackend(b), engine.Use(sxirruntime.WithComputeReport(&units),
							sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited}))}
						var err error
						if stream {
							err = p.ParseStream(strings.NewReader(in), func(value.Node) error { return nil }, opts...)
						} else {
							_, err = p.Parse(in, opts...)
						}
						if in == c.in && err != nil && c.name != "recovery" {
							t.Errorf("backend %v, stream %v: %v", b, stream, err)
						}
						if units == 0 {
							t.Fatalf("backend %v, stream %v: no units counted", b, stream)
						}
						if limit := bound(cl.Budget, len(in)); units > limit {
							t.Errorf("backend %v, stream %v: %d units over the budget %d*%d+%d = %d",
								b, stream, units, cl.Budget.PerUnit, len(in), cl.Budget.Fixed, limit)
						}
						worst = max(worst, float64(units)/float64(bound(cl.Budget, len(in))))
					}
				}
			}
			t.Logf("budget %d*n+%d, largest units/bound %.3f", cl.Budget.PerUnit, cl.Budget.Fixed, worst)
		})
	}
}
