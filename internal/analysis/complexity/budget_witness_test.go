package complexity_test

import (
	"context"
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

// TestBudgetBindingWitness checks the charge of a binding against a parse: a repetition that binds a
// string of 100 letters in each iteration counts them each time. The budget bounds the units, and the
// mutant that charges a binding one unit does not.
func TestBudgetBindingWitness(t *testing.T) {
	const n = 1000
	src := "var v string = \"\"\n@start\nrule main = ({v := \"" + strings.Repeat("a", 100) + "\"} \"x\")* $$\n"
	in := strings.Repeat("x", n)
	b, units := budgetWitness(t, src, in)
	if units < 100*n {
		t.Errorf("measured %d units, want 100 for each of the %d bindings", units, n)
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

// TestBudgetKeyWitness checks the charge of a key that holds a string of 1,000 letters against a parse:
// the key of a call of a memoized rule, which each item counts for each alternative that calls it; the key
// of a left-recursive rule, which each growth step counts for the call of the rule in its body; and the
// key of a walk of a run site, which a walk counts when it starts, or, if its element binds a variable of
// the key, at each lookup of a record. The run site counts keys once its walks have gone over 64
// characters again, which the first item of 300 makes them do. Each later item is walked three times: each
// walk counts the key at its start, and with an element that binds a variable the second walk, which
// records, looks up each of the 51 positions of its item and the third the first one. The budget bounds
// the units, and the mutant that counts one unit for each variable of a key does not.
func TestBudgetKeyWitness(t *testing.T) {
	long := strings.Repeat("a", 1000)
	for _, c := range []struct {
		name, src, in string
		least         uint64
	}{
		{"memo key", "var v string = \"" + long + "\"\n@start\nrule main = item* ({v := \"b\"} \"y\")? $$\n" +
			"rule item = a \"1\" / a \"2\"\nrule a = {v != \"\"} b\nrule b = \"x\"\n",
			strings.Repeat("x2", 500), 2 * 1002 * 500},
		{"walk key", "var v string = \"" + long + "\"\n@start\nrule main = (r \"!\" / r \"?\" / r \";\")* $$\nrule r = (\"x\" {v != \"\"})*\n",
			strings.Repeat("x", 300) + ";" + strings.Repeat("x;", 400), 3 * 1001 * 400},
		{"memo key of twenty alternatives", "var v string = \"" + long + "\"\n@start\nrule main = item* $$\nrule item = " +
			callsBefore("abcdefghijklmnopqrst") + "\nrule a = {v != \"\"} b\nrule b = \"x\"\n",
			strings.Repeat("xt", 500), 20 * 1002 * 500},
		{"left recursion", "var v string = \"" + long + "\"\n@start\nrule main = e $$\nrule e = e \"+\" t / {v != \"\"} t\nrule t = \"x\"\n",
			"x" + strings.Repeat("+x", 500), 1002 * 500},
		{"walk key that the element binds", "var v string = \"" + long + "\"\nvar w int = 0\n@start\n" +
			"rule main = (r \"!\" / r \"?\" / r \";\")* $$\nrule r = (\"x\" {v != \"\"} {w == 0} {w := 0})*\n",
			strings.Repeat("x", 300) + ";" + strings.Repeat(strings.Repeat("x", 50)+";", 20), 52 * 1002 * 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := len(c.in)
			b, units := budgetWitness(t, c.src, c.in)
			if units < c.least {
				t.Errorf("measured %d units, want at least %d for the keys", units, c.least)
			}
			if units > bound(b, n) {
				t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, n))
			}
			defer complexity.SetKeyBytes(false)()
			mb, _ := budgetWitness(t, c.src, c.in)
			if units <= bound(mb, n) {
				t.Errorf("the mutant budget %d*n+%d bounds the %d units: the witness does not tell it", mb.PerUnit, mb.Fixed, units)
			}
		})
	}
}

// callsBefore returns a choice with one alternative for each letter, a call of a and then the letter.
func callsBefore(letters string) string {
	var alts []string
	for _, l := range letters {
		alts = append(alts, "a \""+string(l)+"\"")
	}
	return strings.Join(alts, " / ")
}

// TestBudgetWrittenWitness checks that the budget counts the events of the rules as written: an item
// tries its alternatives in order and calls a in each, which the cost view factors into one call. The
// budget bounds the units, and the mutant that counts the events of the view does not, with a string of
// 1,000 letters in the key of a and without a string.
func TestBudgetWrittenWitness(t *testing.T) {
	for _, c := range []struct {
		name, decl, letters string
		least               uint64
	}{
		{"string key", "var v string = \"" + strings.Repeat("a", 1000) + "\"\n", "abcdefghijklmnopqrst", 20 * 1002 * 500},
		{"int key", "var v int = 1\n", "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ01234567", 60 * 2 * 500},
	} {
		t.Run(c.name, func(t *testing.T) {
			guard := "{v != \"\"}"
			if strings.HasPrefix(c.decl, "var v int") {
				guard = "{v != 0}"
			}
			src := c.decl + "@start\nrule main = item* $$\nrule item = " + callsBefore(c.letters) + "\nrule a = " + guard + " b\nrule b = \"x\"\n"
			in := strings.Repeat("x"+c.letters[len(c.letters)-1:], 500)
			n := len(in)
			b, units := budgetWitness(t, src, in)
			if units < c.least {
				t.Errorf("measured %d units, want at least %d for the calls", units, c.least)
			}
			if units > bound(b, n) {
				t.Errorf("measured %d units over the budget %d*n+%d = %d", units, b.PerUnit, b.Fixed, bound(b, n))
			}
			defer complexity.SetWrittenBodies(false)()
			mb, _ := budgetWitness(t, src, in)
			if units <= bound(mb, n) {
				t.Errorf("the mutant budget %d*n+%d bounds the %d units: the witness does not tell it", mb.PerUnit, mb.Fixed, units)
			}
			t.Logf("measured %d units; budget %d*n+%d, mutant %d*n+%d", units, b.PerUnit, b.Fixed, mb.PerUnit, mb.Fixed)
		})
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
