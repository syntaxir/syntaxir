package complexity

import (
	"strings"
	"testing"
)

func TestBudgetDerivation(t *testing.T) {
	for _, c := range []struct {
		name, src string
		per       uint64
	}{
		// "ab" counts its two bytes and an error, "c" one byte and an error; the start rule is
		// evaluated three times at a position (Lemma 3), and no call evaluates a twin of it.
		{"literals", "@start\nrule main = \"ab\" \"c\" $$\n", 15},
		// A class counts four units and an error; the repetition covers each position twice.
		{"repetition", "@start\nrule main = [a-z]* $$\n", 30},
		// a is not memoized, so its two call sites evaluate it three times each: main costs 3 * 2
		// for its two calls and a costs 6 * 2 for its literal (Lemma 10).
		{"transient rule", "@start\nrule main = a a $$\nrule a = \"x\"\n", 18},
		// e is in a cycle of one rule, so it is evaluated 3 * (1 + 1) times: 6 * 7 for its call and
		// three literals, and 3 * 1 for the call of e in main (Lemma 5).
		{"left recursion", "@start\nrule main = e $$\nrule e = e \"+\" \"a\" / \"a\"\n", 45},
		// The inner repetition counts its body twice, and the outer one its body twice, the inner
		// repetition's body included: (2 + 2 + 2 + 2 + 2) * 3.
		{"nested repetitions", "@start\nrule main = (\"a\" \"b\"*)* $$\n", 30},
		// "a" and ";" count 2 each, the recovery 2 (the error built, and the error charged again at a
		// take, Lemma 14), its skip a class under a repetition (4 + 1, twice) and ";" (2), and the
		// take at the store that ends the evaluation 1: 2 + 2 + 2 + 10 + 2 + 1, evaluated three
		// times.
		{"recovery", "@start\nrule main = (\"a\" \";\") #recover(skip=[^;]* \";\") $$\n", 57},
		// With a recovery, a call adds 1 for the list that it may record: main is 2 for the call and 1
		// for the take, evaluated three times; a is "x" 2, the recovery 2, its skip 12 and the take 1,
		// evaluated three times, as main evaluates it three times and calls it once (Lemma 10):
		// 9 + 51.
		{"recovery with a call", "@start\nrule main = a $$\nrule a = (\"x\" #recover(skip=[^;]* \";\"))\n", 60},
		// Two captures and two literals: 1 + 2 + 1 + 2, evaluated three times. The action returns
		// a capture and builds nothing, so its charge is 0.
		{"captures and action", "@start\nrule main = x:\"a\" y:\"b\" => x\n", 18},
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
// values of the variables with finite values.
func TestBudgetCombinations(t *testing.T) {
	got := classifySource(t, "var v int = 0\n@start\nrule main = {v := 1} a $$\nrule a = {v == 1} \"x\"\n")
	if got.Class != ClassLinear || got.Budget == nil || got.Combinations != 2 || got.Budget.Combinations != 2 ||
		got.Budget.PerUnit != 30 || got.Budget.Fixed != 32 {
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
// memoized because it has a call and two call sites. Per unit of K the key adds
// 2 sites * 3 evaluations of main = 6, the predicate in main 1 * 3 = 3 and the one in a 1 * 6 = 6,
// as a, which can have a value-free twin, counts three evaluations for each of two variants.
func TestBudgetMemoKey(t *testing.T) {
	plain := classifySource(t, "@start\nrule main = a \"1\" a \"2\" $$\nrule a = b\nrule b = \"x\"\n")
	keyed := classifySource(t, "var v int = 0\n@start\nrule main = {v := 1} a \"1\" a \"2\" $$\nrule a = {v == 1} b\nrule b = \"x\"\n")
	if plain.Budget == nil || keyed.Budget == nil {
		t.Fatalf("budgets %v %v, classes %v %v", plain.Budget, keyed.Budget, plain.Class, keyed.Class)
	}
	if !plain.Memoized["a"] || !keyed.Memoized["a"] {
		t.Fatalf("a is not memoized: %v %v", plain.Memoized, keyed.Memoized)
	}
	if want := plain.Budget.PerUnit + 15; keyed.Budget.PerUnit != want*uint64(keyed.Combinations) {
		t.Errorf("keyed per unit %d with K = %d, want %d times K (plain %d)", keyed.Budget.PerUnit, keyed.Combinations, want, plain.Budget.PerUnit)
	}
}

// TestBudgetActionCharges checks the charge of actions (record 079, The Charge of an Action). In
// each grammar main is evaluated three times at a position, and its body is a capture (1) of a
// class under a repetition (5, twice), 11 in all; W is 1, so a charge of a per byte of read input
// adds 2 * a.
func TestBudgetActionCharges(t *testing.T) {
	for _, c := range []struct {
		name, action string
		per          uint64
	}{
		// Each + builds the string of its operands: 2 bytes per byte of input.
		{"join", "text($a) + text($a)", 3 * (11 + 2*2)},
		// A join from the left builds the inner string again: 2 + 3 bytes per byte.
		{"left join", "(text($a) + text($a)) + text($a)", 3 * (11 + 2*5)},
		// A list of two elements builds 2, whatever the input.
		{"list", "list($a, $a)", 3 * (11 + 2)},
		// A comparison of two strings examines the bytes of one of them.
		{"comparison", "text($a) == text($a)", 3 * (11 + 2*1)},
		// len of a string counts its bytes.
		{"len", "len(text($a))", 3 * (11 + 2*1)},
		// text is free outside a stream.
		{"text", "text($a)", 3 * 11},
	} {
		got := classifySource(t, "@start\nrule main = a:[a-z]* $$ => "+c.action+"\n")
		if got.Budget == nil || got.Budget.PerUnit != c.per {
			t.Errorf("%s: budget %+v (%s), want per unit %d", c.name, got.Budget, got.NoBudget, c.per)
		}
	}
	// map over the list of a repetition visits 2 per element and builds an element of 1 + the bytes
	// of x: a list of at most one element more than its bytes gives 2(u + 1) + u + (u + 1), so the
	// constant 3 counts once for each evaluation and 4 per byte; the body is the capture of xs (1),
	// and the capture of x (1), the class (5) and "," (2) twice for the repetition: 1 + 8 + 8.
	got := classifySource(t, "@start\nrule main = xs:(x:[a-z] \",\")* $$ => map($xs, (e) => text(e.$x) + \"!\")\n")
	if want := uint64(3 * (17 + 3 + 2*4)); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("map: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// A character of two bytes makes W 2.
	got = classifySource(t, "@start\nrule main = a:[a-zé]* $$ => text($a) + text($a)\n")
	if want := uint64(3 * (11 + 2*2*2)); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("wide: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
}

// TestBudgetActionOnRecursion checks the charge of an action that reads the lists of a recursion:
// the list of a repetition that calls the rule has an element for each iteration, which the
// charge of the iteration counts, and a level reads the value of the level below once.
func TestBudgetActionOnRecursion(t *testing.T) {
	got := classifySource(t, "@start\nrule main = v:l $$ => $v\nrule l = \"(\" xs:l* \")\" => concat($xs)\n")
	if got.Class != ClassLinear || got.Budget == nil {
		t.Fatalf("class %v, budget %+v (%s)", got.Class, got.Budget, got.NoBudget)
	}
	// A value that holds the lists of the levels below again has no size: no budget, and the
	// class stays Linear.
	got = classifySource(t, "@start\nrule main = v:e $$ => map($v, (x) => concat(x))\nrule e = \"(\" xs:e* \")\" => map($xs, (y) => y)\n")
	if got.Class != ClassLinear || got.Budget != nil || !strings.Contains(got.NoBudget, "map($v, (x) => concat(x))") {
		t.Errorf("class %v, budget %+v, reason %q", got.Class, got.Budget, got.NoBudget)
	}
}
