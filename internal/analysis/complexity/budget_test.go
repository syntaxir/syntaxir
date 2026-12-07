package complexity

import "testing"

func TestBudgetDerivation(t *testing.T) {
	for _, c := range []struct {
		name, src string
		per       uint64
	}{
		// "ab" counts its two bytes and an error, "c" one byte and an error; the start rule is
		// evaluated once, by the entry call (Lemma 10).
		{"literals", "@start\nrule main = \"ab\" \"c\" $$\n", 5},
		// A class counts four units and an error; the repetition, evaluated once for each position,
		// counts 6 activations for each position and 1 for each evaluation (Lemma 4).
		{"repetition", "@start\nrule main = [a-z]* $$\n", 5 * (6 + 1)},
		// a is not memoized, so its two call sites evaluate it twice: main costs 2 for its two calls
		// and a costs 2 * 2 for its literal (Lemma 10).
		{"transient rule", "@start\nrule main = a a $$\nrule a = \"x\"\n", 6},
		// e leads a cycle of one rule, with a growth at each position in each of the 2 lookahead
		// states: 2 steps for each growth, and its growth activations as those of a scanning source
		// evaluated once for each growth, 6 + 2. Each of the 12 evaluations counts its call and three
		// literals, 7, and main 1 for its call of e (Lemma 5).
		{"left recursion", "@start\nrule main = e $$\nrule e = e \"+\" \"a\" / \"a\"\n", (2*2+6+2)*7 + 1},
		// An Operators Rule without a skip, of one level, evaluated once at each position: the
		// operand line is evaluated in each of the 13 + 39 * 6 = 247 heads, its "a" 2 units, and the
		// infix line in each of the 246 + 247 = 493 rounds, its "+" 2 units; e is not memoized and
		// main calls it once.
		{"operators", "@start\nrule main = e $$\nrule e = #operators { operand \"a\"; level add { infix left \"+\" } }\n", 1 + 247*2 + 493*2},
		// The outer repetition, evaluated once at each position, counts 6 + 1 = 7 iterations, and the
		// inner one, evaluated in each of those, 6 + 7 = 13: "a" 2 * 7 and "b" 2 * 13. The inner
		// repetition is a run site, restarted by the outer one, whose suffix copies count 1 for each
		// of its 13 iterations.
		{"nested repetitions", "@start\nrule main = (\"a\" \"b\"*)* $$\n", 2*7 + 2*13 + 13},
		// "a" and ";" count 2 each, the recovery 2 (the error built, and the error charged again at a
		// take, Lemma 14), its skip a class under a repetition (4 + 1, 6 + 1 times) and ";" (2), and the
		// take at the store that ends the evaluation 1: 2 + 2 + 2 + 5 * 7 + 2 + 1.
		{"recovery", "@start\nrule main = (\"a\" \";\") #recover(skip=[^;]* \";\") $$\n", 2 + 2 + 2 + 5*7 + 2 + 1},
		// With a recovery, a call adds 1 for the list that it may record: main is 2 for the call and 1
		// for the take; a, evaluated once as main calls it once (Lemma 10), is "x" 2, the recovery 2,
		// its skip 5 * 7 + 2 and the take 1: 3 + 42.
		{"recovery with a call", "@start\nrule main = a $$\nrule a = (\"x\" #recover(skip=[^;]* \";\"))\n", 3 + 2 + 2 + 5*7 + 2 + 1},
		// The captures count nothing, nor does the action, which reads one and builds nothing: the
		// literals 2 + 2.
		{"captures and action", "@start\nrule main = x:\"a\" y:\"b\" => $x\n", 4},
		// The action builds a list of three elements, 3: the literals 2 + 2 and 3.
		{"values of an action", "@start\nrule main = x:\"a\" y:\"b\" => list(1, 2, 3)\n", 7},
	} {
		got := classifySource(t, c.src)
		if got.Class != ClassLinear {
			t.Fatalf("%s: class %v", c.name, got.Class)
		}
		if got.Budget == nil {
			t.Fatalf("%s: no budget", c.name)
		}
		t.Logf("%s: %+v", c.name, *got.Budget)
		if got.Budget.PerUnit != c.per || got.Budget.Fixed != c.per+budgetEntry {
			t.Errorf("%s: budget %+v, want per unit %d", c.name, *got.Budget, c.per)
		}
	}
}

func TestBudgetOnlyForLinear(t *testing.T) {
	for _, src := range []string{
		"@start\nrule main = ( \"a\"* \"b\" / \"a\" )* $$\n", // polynomial
	} {
		got := classifySource(t, src)
		if got.Class == ClassLinear || got.Budget != nil {
			t.Errorf("class %v, budget %v", got.Class, got.Budget)
		}
	}
}

// TestBudgetCombinations checks that the bound includes K, the number of combinations of the
// values of the variables with finite values: main counts its call, and a, which it calls once, its
// literal, 3 for each of the K = 2 combinations. The predicates build no values and count nothing.
func TestBudgetCombinations(t *testing.T) {
	got := classifySource(t, "var v int = 0\n@start\nrule main = {v := 1} a $$\nrule a = {v == 1} \"x\"\n")
	if got.Class != ClassLinear || got.Budget == nil || got.Combinations != 2 || got.Budget.Combinations != 2 ||
		got.Budget.PerUnit != 6 || got.Budget.Fixed != 8 {
		t.Errorf("class %v, K %d, budget %+v", got.Class, got.Combinations, got.Budget)
	}
}

func TestBudgetUnits(t *testing.T) {
	b := Budget{PerUnit: 20, Fixed: 22}
	if u, ok := b.Units(10); !ok || u != 222 {
		t.Errorf("Units(10) = %d, %v", u, ok)
	}
	if _, ok := b.Units(1 << 63); ok {
		t.Error("Units(2^63) fits a counter")
	}
}

// TestBudgetMemoKey checks the term of the memo key: a rule that reads a variable and that the
// memo answers adds one unit for each call of it, besides the two predicates that read and bind
// the variable. Both grammars have one start rule that calls a twice, and a that calls b; a is
// memoized because it has a call and two call sites, and evaluated 3 times for each of its two
// variants (Lemma 3). Per unit of K the key adds 1 at each of the 2 sites in main, which is
// evaluated once; the predicates build no values and count nothing.
func TestBudgetMemoKey(t *testing.T) {
	plain := classifySource(t, "@start\nrule main = a \"1\" a \"2\" $$\nrule a = b\nrule b = \"x\"\n")
	keyed := classifySource(t, "var v int = 0\n@start\nrule main = {v := 1} a \"1\" a \"2\" $$\nrule a = {v == 1} b\nrule b = \"x\"\n")
	if plain.Budget == nil || keyed.Budget == nil {
		t.Fatalf("budgets %v %v, classes %v %v", plain.Budget, keyed.Budget, plain.Class, keyed.Class)
	}
	if !plain.Memoized["a"] || !keyed.Memoized["a"] {
		t.Fatalf("a is not memoized: %v %v", plain.Memoized, keyed.Memoized)
	}
	if want := plain.Budget.PerUnit + 2; keyed.Budget.PerUnit != want*uint64(keyed.Combinations) {
		t.Errorf("keyed per unit %d with K = %d, want %d times K (plain %d)", keyed.Budget.PerUnit, keyed.Combinations, want, plain.Budget.PerUnit)
	}
}
