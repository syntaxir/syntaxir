package complexity

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
)

func TestBudgetDerivation(t *testing.T) {
	for _, c := range []struct {
		name, src string
		per       uint64
		// unproved marks a bound that depends on a count that has no proved constant: of a scanning
		// source, a repetition without an upper bound or the operators of an Operators Rule, of a
		// bounded scan, of a repetition whose walks keep records, of the growth activations of a
		// leader, or of values that grow with the input.
		unproved bool
	}{
		// "ab" counts its two bytes and an error, "c" one byte and an error; the start rule is
		// evaluated once, by the entry call (Lemma 10).
		{"literals", "@start\nrule main = \"ab\" \"c\" $$\n", 5, false},
		// A class counts four units and an error; the repetition, evaluated once for each position,
		// counts 6 activations for each position and 1 for each evaluation (Lemma 4).
		{"repetition", "@start\nrule main = [a-z]* $$\n", 5 * (6 + 1), true},
		// a, evaluated twice, holds a repetition: 6 + 2 = 8 iterations over both evaluations, each
		// "x" 2 and a suffix copy of the run site 1, and main 2 for its calls. Swapping the counts
		// for each position and each evaluation would give 1 + 6 * 2 = 13 iterations.
		{"repetition evaluated twice", "@start\nrule main = a a $$\nrule a = \"x\"*\n", 2 + (6+2)*(2+1), true},
		// A finite repetition is no scanning source: it counts its 3 iterations for each of the 2
		// evaluations of a, "x" 2 each, and main 2 for its calls.
		{"finite repetition", "@start\nrule main = a a $$\nrule a = \"x\" #repeat(3)\n", 2 + 2*3*2, false},
		// a is not memoized, so its two call sites evaluate it twice: main costs 2 for its two calls
		// and a costs 2 * 2 for its literal (Lemma 10).
		{"transient rule", "@start\nrule main = a a $$\nrule a = \"x\"\n", 6, false},
		// a is memoized, as it has a call and two call sites, and evaluated 3 times for each of its
		// 2 variants at each position (Lemma 3): 6 evaluations, each with a call of b, which is not
		// memoized and so is evaluated 6 times, "x" 2 each; main counts 2 calls and two literals.
		{"memoized rule", "@start\nrule main = a \"1\" a \"2\" $$\nrule a = b\nrule b = \"x\"\n", 3*2 + 3*2*2 + 2 + 2*2, false},
		// e leads a cycle of one rule, with a growth at each position in each of the 2 lookahead
		// states, 2 steps each, and the growth activations of a scanning source, 6 for each of the
		// 2 call places of the cycle's rule: main's call and e's left call. Each of the 16
		// evaluations is a step of a growth, 1, and counts its call and three literals, 7, and main
		// 1 for its call of e (Lemma 5).
		// The 6 growth activations have no proved constant, so the bound is unproved.
		{"left recursion", "@start\nrule main = e $$\nrule e = e \"+\" \"a\" / \"a\"\n", (2*2+6*2)*(1+7) + 1, true},
		// The start rule leads the cycle: its 2 call places are the entry call and its left call, so
		// again 2*2 + 6*2 = 16 evaluations, each a step, 1, with its left call and three literals, 7.
		{"start rule on a cycle", "@start\nrule main = main \"+\" \"a\" / \"a\"\n", (2*2 + 6*2) * (1 + 7), true},
		// An Operators Rule without a skip, of one level, evaluated once at each position: the
		// operand line is evaluated in each of the 13 + 39 * 6 = 247 heads, its "a" 2 units, and the
		// infix line in each of the 246 + 247 = 493 rounds, its "+" 2 units; e is not memoized and
		// main calls it once.
		{"operators", "@start\nrule main = e $$\nrule e = #operators { operand \"a\"; level add { infix left \"+\" } }\n", 1 + 247*2 + 493*2, true},
		// The same rule evaluated twice at each position, by two calls: 234 + 13 * 2 = 260 heads
		// and 468 + 25 * 2 = 518 rounds; main counts 2 calls and ",". Swapping the counts for each
		// position and each evaluation would give 13 + 234 * 2 heads.
		{"operators evaluated twice", "@start\nrule main = e \",\" e $$\nrule e = #operators { operand \"a\"; level add { infix left \"+\" } }\n", 2 + 2 + 260*2 + 518*2, true},
		// With a skip line, evaluated before each head and each round: 702 + 38 = 740 skips, " " 2
		// each, besides the 247 heads and 493 rounds.
		// e, called at two binding levels and memoized as it calls n from two call sites, is
		// evaluated 3 times for each level (Lemma 3), m = 6: 234 + 13 * 6 = 312 heads, each with the
		// call of n, which evaluates "a" (2), and 468 + 25 * 6 = 618 rounds, each with "+" and "*" (2
		// each); main counts 2 calls and ",". One level would give m = 3. The activations of the
		// operators that succeed are those of a scanning source, so the bound is unproved.
		{"operators at two binding levels", "@start\nrule main = e \",\" level(e, mul) $$\nrule e = #operators { operand n; level add { infix left \"+\" }; level mul { infix left \"*\" } }\nrule n = \"a\"\n", 2 + 2 + 312*(1+2) + 618*(2+2), true},
		{"operators with a skip", "@start\nrule main = e $$\nrule e = #operators { skip \" \"; operand \"a\"; level add { infix left \"+\" } }\n", 1 + 740*2 + 247*2 + 493*2, true},
		// The outer repetition, evaluated once at each position, counts 6 + 1 = 7 iterations, and the
		// inner one, evaluated in each of those, 6 + 7 = 13: "a" 2 * 7 and "b" 2 * 13. The inner
		// repetition is a run site, restarted by the outer one, whose suffix copies count 1 for each
		// of its 13 iterations.
		{"nested repetitions", "@start\nrule main = (\"a\" \"b\"*)* $$\n", 2*7 + 2*13 + 13, true},
		// "a" and ";" count 2 each, the recovery 2 (the error built, and the error charged again at a
		// take, Lemma 14), its skip a class under a repetition (4 + 1, 6 + 1 times) and ";" (2), and the
		// take at the store that ends the evaluation 1: 2 + 2 + 2 + 5 * 7 + 2 + 1.
		{"recovery", "@start\nrule main = (\"a\" \";\") #recover(skip=[^;]* \";\") $$\n", 2 + 2 + 2 + 5*7 + 2 + 1, true},
		// With a recovery, a call adds 1 for the list that it may record: main is 2 for the call and 1
		// for the take; a, evaluated once as main calls it once (Lemma 10), is "x" 2, the recovery 2,
		// its skip 5 * 7 + 2 and the take 1: 3 + 42.
		{"recovery with a call", "@start\nrule main = a $$\nrule a = (\"x\" #recover(skip=[^;]* \";\"))\n", 3 + 2 + 2 + 5*7 + 2 + 1, true},
		// The captures count nothing, nor does the action, which reads one and builds nothing: the
		// literals 2 + 2.
		{"captures and action", "@start\nrule main = x:\"a\" y:\"b\" => $x\n", 4, false},
		// The action builds a list of three elements, 3: the literals 2 + 2 and 3.
		{"values of an action", "@start\nrule main = x:\"a\" y:\"b\" => list(1, 2, 3)\n", 7, false},
	} {
		got := classifySource(t, c.src)
		if got.Class != ClassLinear {
			t.Fatalf("%s: class %v", c.name, got.Class)
		}
		if got.Budget == nil {
			t.Fatalf("%s: no budget", c.name)
		}
		t.Logf("%s: %+v", c.name, *got.Budget)
		if got.Budget.PerUnit != c.per || got.Budget.Fixed != c.per+budgetEntry || got.Budget.Unproved != c.unproved {
			t.Errorf("%s: budget %+v, want per unit %d, unproved %v", c.name, *got.Budget, c.per, c.unproved)
		}
	}
}

// TestBudgetTwoLeaders checks that a Linear grammar whose left-recursion cycle has two leaders, S
// and R, has no budget: the proof counts the growths that such a cycle nests by constants that it
// does not state.
func TestBudgetTwoLeaders(t *testing.T) {
	got := classifySource(t, "@start\nrule main = S $$\nrule S = S \"w\" / R \"z\"\nrule R = (R \"b\" / \"c\") / S \"y\"\n")
	if got.Class != ClassLinear || got.Budget != nil {
		t.Errorf("class %v, budget %v, want a Linear grammar without a budget", got.Class, got.Budget)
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

// TestBudgetActionCharges checks the charge of actions (record 079, The Charge of an Action). In
// each grammar main, the start rule, is evaluated once at a position, by the entry call, and its
// body is a class (5) under a repetition, a scanning source of 6 + 1 activations: 35 in all. The
// constant of a charge counts once, at the place of the action; an activation of the class reads
// 1 byte, so a charge of a for each byte of read input adds 7 * a, the activations of a source at
// that place.
func TestBudgetActionCharges(t *testing.T) {
	for _, c := range []struct {
		name, action string
		per          uint64
	}{
		// Each + builds the string of its operands: 2 bytes per byte of input.
		{"join", "text($a) + text($a)", 35 + 7*2},
		// A join from the left builds the inner string again: 2 + 3 bytes per byte.
		{"left join", "(text($a) + text($a)) + text($a)", 35 + 7*5},
		// A list of two elements builds 2, whatever the input.
		{"list", "list($a, $a)", 35 + 2},
		// A comparison of two strings examines the bytes of one of them.
		{"comparison", "text($a) == text($a)", 35 + 7*1},
		// len of a string counts its bytes.
		{"len", "len(text($a))", 35 + 7*1},
		// text is free outside a stream.
		{"text", "text($a)", 35},
	} {
		got := classifySource(t, "@start\nrule main = a:[a-z]* $$ => "+c.action+"\n")
		if got.Budget == nil || got.Budget.PerUnit != c.per {
			t.Errorf("%s: budget %+v (%s), want per unit %d", c.name, got.Budget, got.NoBudget, c.per)
		}
	}
	// map over the list of a repetition visits 2 per element and builds an element of 1 + the byte
	// of x, which the grammar bounds: a list of at most one element more than the activations u
	// of the repetition gives 4 * (u + 1), so the constant 4 counts once and 4 for each activation,
	// 7 times; the body is the class (5) and "," (2), 7 times for the repetition.
	got := classifySource(t, "@start\nrule main = xs:(x:[a-z] \",\")* $$ => map($xs, (e) => text(e.$x) + \"!\")\n")
	if want := uint64(7*7 + 4 + 7*4); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("map: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// A list joined from two lists holds an element twice, but an element that the grammar bounds
	// has a constant charge: 2 * (u + 1) elements joined, each visited (2) and built as 2 bytes,
	// 10 * (u + 1); the body is the class (5) and ";" (2), 7 times.
	got = classifySource(t, "@start\nrule main = xs:(x:[a-z] \";\")* $$ => map(concat($xs, $xs), (e) => text(e.$x) + \"!\")\n")
	if want := uint64(7*7 + 10 + 7*10); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("joined list: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// An activation of a negated class, which can match a character of four bytes, reads 4 bytes.
	got = classifySource(t, "@start\nrule main = a:[^\"]* $$ => text($a) + text($a)\n")
	if want := uint64(35 + 7*4*2); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("negated: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// An activation of a class with a character of two bytes reads 2.
	got = classifySource(t, "@start\nrule main = a:[a-zé]* $$ => text($a) + text($a)\n")
	if want := uint64(35 + 7*2*2); got.Budget == nil || got.Budget.PerUnit != want {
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
	// Called from outside the recursion, the list of l has at most one element more than the bytes
	// of l: main visits each element (2) and builds a list of 3 for it, so the element that no byte
	// pays for adds 5 to its one evaluation, besides 7 * 5 for the bytes and its body, the call 1; l,
	// with an action and so one variant, is evaluated 3 times and counts "(" 2 and ")" 2 for each,
	// and in its repetition, a run site of 6 + 3 iterations, the call 1 and the suffix copy 1.
	got = classifySource(t, "@start\nrule main = v:l $$ => map($v, (e) => list(1, 2, 3))\nrule l = \"(\" xs:l* \")\" => $xs\n")
	if want := uint64(1 + 5 + 7*5 + 3*4 + 9*2); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("list of a recursion: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// A value that holds the lists of the levels below again has no size: no budget, and the
	// class stays Linear.
	got = classifySource(t, "@start\nrule main = v:e $$ => map($v, (x) => concat(x))\nrule e = \"(\" xs:e* \")\" => map($xs, (y) => y)\n")
	if got.Class != ClassLinear || got.Budget != nil || !strings.Contains(got.NoBudget, "map($v, (x) => concat(x))") {
		t.Errorf("class %v, budget %+v, reason %q", got.Class, got.Budget, got.NoBudget)
	}
}

// TestBudgetBindingLevels checks L(r), the binding levels of the calls of a memoized rule. e is an
// Operators Rule, so it has one variant and m = 3 evaluations for each level. Its m evaluations
// evaluate the operand line 13 * m + 234 times, which counts the call of n 1 and evaluates n, and
// each of the two infix lines, of 2, 25 * m + 468 times (record 079, the lines of an Operators
// Rule). main, evaluated once, counts 4. With n a class of 5, e and n count 6 * (13 * m + 234) +
// 4 * (25 * m + 468): 3,810 at one level and 4,344 at two. As the start rule, e is also called by
// the entry call, which has no level: called at a tighter level inside its operand, it counts two
// levels; n is then "(" 2, the call 1, ")" 2 and the class 5, and e and n count 11 * (13 * m + 234)
// + 4 * (25 * m + 468).
func TestBudgetBindingLevels(t *testing.T) {
	ops := "rule e = #operators {\n operand n\n level sum { infix left \"+\" }\n level prod { infix left \"*\" }\n}\n"
	for _, c := range []struct {
		name, src string
		per       uint64
	}{
		{"one level", "@start\nrule main = level(e, sum) \",\" level(e, sum) $$\n" + ops + "rule n = [0-9]\n", 4 + 6*(13*3+234) + 4*(25*3+468)},
		{"two levels", "@start\nrule main = level(e, sum) \",\" level(e, prod) $$\n" + ops + "rule n = [0-9]\n", 4 + 6*(13*6+234) + 4*(25*6+468)},
		{"start at its own level", "@start\n" + ops + "rule n = \"(\" level(e, sum) \")\" / [0-9]\n", 11*(13*3+234) + 4*(25*3+468)},
		{"start at a tighter level", "@start\n" + ops + "rule n = \"(\" level(e, prod) \")\" / [0-9]\n", 11*(13*6+234) + 4*(25*6+468)},
	} {
		got := classifySource(t, c.src)
		if !got.Memoized["e"] && c.name[:5] != "start" {
			t.Errorf("%s: e is not memoized", c.name)
		}
		if got.Budget == nil || got.Budget.PerUnit != c.per {
			t.Errorf("%s: budget %+v (%s), want per unit %d", c.name, got.Budget, got.NoBudget, c.per)
		}
	}
}

// TestBudgetVariants checks V(r), the variants of a memoized rule. main, evaluated once, calls a
// twice and counts 6; a calls b, which counts "x" 2 once for each evaluation of a place that calls
// it. A rule a that can have a twin is evaluated 3 times for each of its 2 variants; with an
// action, as an Operators Rule or with a #stream it has one variant and 3 evaluations. A
// repetition in a counts its body 6 + m times for the m evaluations of a. The 3 evaluations of
// the Operators Rule evaluate its operand line, the call of b, 13 * 3 + 234 times and its infix
// line, of 2, 25 * 3 + 468 times. The leader of a left-recursion cycle counts its growth steps,
// 2 for each of its 2 growths and 6 for each of the 3 places that call it, 22; its body counts the
// calls of a and b twice and "+" 2, and 1 for the step, and b, called twice in it, 2 * 22
// evaluations.
func TestBudgetVariants(t *testing.T) {
	for _, c := range []struct {
		name, a string
		per     uint64
	}{
		{"twin", "b", 6 + 6*1 + 6*2},
		{"action", "b => 1", 6 + 3*1 + 3*2},
		{"operators", "#operators {\n operand b\n level s { infix left \"+\" }\n}", 6 + 273*1 + 543*2 + 273*2},
		{"repetition", "b*", 6 + 12*1 + 12*2},
		{"stream", "b* #stream", 6 + 9*1 + 9*2},
		{"left recursion", "a \"+\" b / b", 6 + 22*(1+5) + 44*2},
	} {
		got := classifySource(t, "@start\nrule main = a \"1\" a \"2\" $$\nrule a = "+c.a+"\nrule b = \"x\"\n")
		if !got.Memoized["a"] {
			t.Errorf("%s: a is not memoized", c.name)
		}
		if got.Budget == nil || got.Budget.PerUnit != c.per {
			t.Errorf("%s: budget %+v (%s), want per unit %d", c.name, got.Budget, got.NoBudget, c.per)
		}
	}
}

// TestBudgetListsWithoutSize checks the values whose elements the derivation does not bound one by
// one. A list joined from two lists may hold an element twice, so a charge for each element of it
// that grows with the input has no size form, even when, as here, the lists are those of one
// repetition or a constant list.
// And an action that builds a list from a capture outside its elements, or reads one in a lambda,
// can build more than linearly: the class of such a grammar is not Linear, so it has no budget.
func TestBudgetListsWithoutSize(t *testing.T) {
	for _, src := range []string{
		"@start\nrule main = xs:(x:[a-z]+ \";\")* $$ => map(concat($xs, $xs), (e) => text(e.$x) + \"!\")\n",
		"@start\nrule main = v:p $$ => map($v, (s) => text(s) + \"!\")\nrule p = xs:(x:[a-z]+ \";\")* => concat($xs, list(\"a\"))\n",
	} {
		got := classifySource(t, src)
		if got.Class != ClassLinear || got.Budget != nil || !strings.Contains(got.NoBudget, "reads a value with no size") {
			t.Errorf("%q: class %v, budget %+v, reason %q", src, got.Class, got.Budget, got.NoBudget)
		}
	}
	for _, src := range []string{
		"@start\nrule main = a:[a-z]* \",\" xs:(x:[a-z] \";\")* $$ => map($xs, (e) => text($a) + text(e.$x))\n",
		"@start\nrule main = a:[a-z]* \",\" xs:(x:[a-z] \";\")* $$ => map(map($xs, (e) => $a), (s) => text(s) + \"!\")\n",
		"@start\nrule main = v:p $$ => map($v, (s) => text(s) + \"!\")\nrule p = a:[a-z]* \",\" xs:(x:[a-z] \";\")* => map($xs, (e) => $a)\n",
		"@start\nrule main = xs:(x:[a-z]+ ys:(\".\" [a-z])* \";\")* $$ => map(map($xs, (e) => map(e.$ys, (y) => e.$x)), (l) => map(l, (s) => text(s) + \"!\"))\n",
		"@start\nrule main = v:l $$ => $v\nrule l = \"(\" xs:l* \")\" => map($xs, (e) => map(e, (y) => 1))\n",
	} {
		got := classifySource(t, src)
		if got.Class == ClassLinear || got.Budget != nil {
			t.Errorf("%q: class %v, budget %+v", src, got.Class, got.Budget)
		}
	}
}

// TestRelabelNestedElement checks that a value keeps no size for the elements of its lists whose
// terms count for the element of an enclosing list. In map($xs, (e) => list(e, e)) the result of
// the lambda at level 1 is a list whose elements have the size of e, a term of level 1. Relabeled
// to the element of the outer list, that term would count once for each element of the inner list,
// so the elements get no size, at any depth, and a charge for each of them no budget. The size of
// the inner list itself counts once for each element, and terms of other levels stay.
func TestRelabelNestedElement(t *testing.T) {
	const inner = 1
	e := uniformVal(termForm(inner, nil, 1))
	for _, c := range []struct {
		name string
		elem func(*aval) *aval // the part of the result that holds e
		v    *aval
	}{
		{"element", func(v *aval) *aval { return v.elem }, &aval{size: termForm(inner, nil, 2), elem: e}},
		{"element of an element", func(v *aval) *aval { return v.elem.elem }, &aval{size: termForm(inner, nil, 2), elem: &aval{size: constForm(2), elem: e}}},
		{"field of an element", func(v *aval) *aval { return v.elem.fields["x"] }, &aval{size: termForm(inner, nil, 2), elem: &aval{size: constForm(2), fields: map[string]*aval{"x": e}}}},
	} {
		got := c.v.relabelVal(inner, relLevel)
		if el := c.elem(got); !el.size.inf || !el.text.inf || !el.deep.inf {
			t.Errorf("%s: relabeled to the element of the outer list: %+v, want no size", c.name, el)
		}
		if charge := sumEach(c.elem(got).size, constForm(2), inner); !charge.inf {
			t.Errorf("%s: a charge for each element is %+v, want no bound", c.name, charge)
		}
		if got.size.inf || !got.size.hasLevel(relLevel) || got.size.hasLevel(inner) {
			t.Errorf("%s: the size of the list is %+v, want a term for each element", c.name, got.size)
		}
		if el := c.elem(c.v.relabelVal(inner, 0)); el.size.inf || !el.size.hasLevel(inner) {
			t.Errorf("%s: relabeled to an enclosing level: %+v, want its terms kept", c.name, el.size)
		}
	}
	outer := &aval{size: constForm(2), elem: uniformVal(termForm(0, nil, 1))}
	if el := outer.relabelVal(inner, relLevel).elem; el.size.inf || !el.size.hasLevel(0) {
		t.Errorf("an element of another level: %+v, want its terms kept", el.size)
	}
}

// TestBudgetEntryKey checks the key of the entry call: a start rule that the parse memoizes and
// that reads a variable counts its key at the entry call, 1 for the variable, besides the entry
// call and the final error. The grammars differ in the predicate that reads v alone, which counts
// nothing itself: a parse of "((x))" counts 10 units without it and 13 with it, one more for
// each of the entry call and the two calls of main.
func TestBudgetEntryKey(t *testing.T) {
	plain := classifySource(t, "@start\nrule main = \"(\" main \")\" / a a\nrule a = \"x\"?\n")
	keyed := classifySource(t, "var v int = 0\n@start\nrule main = {v == 0} (\"(\" main \")\" / a a)\nrule a = \"x\"?\n")
	if plain.Budget == nil || keyed.Budget == nil {
		t.Fatalf("budgets %v %v, classes %v %v", plain.Budget, keyed.Budget, plain.Class, keyed.Class)
	}
	if got := plain.Budget.Fixed - plain.Budget.PerUnit; got != budgetEntry {
		t.Errorf("plain: fixed %d over per unit %d, want %d more", plain.Budget.Fixed, plain.Budget.PerUnit, budgetEntry)
	}
	if got := keyed.Budget.Fixed - keyed.Budget.PerUnit; got != budgetEntry+1 {
		t.Errorf("keyed: fixed %d over per unit %d, want %d more", keyed.Budget.Fixed, keyed.Budget.PerUnit, budgetEntry+1)
	}
}

// TestBudgetMemberKey checks the term of the memo key of a rule of a left-recursion cycle other
// than its leader: the parse memoizes such a rule at the calls outside the growths of its cycle
// and counts its key there, so the bound counts the key at each call of the rule. The grammar has
// the cycle of e and m, with e its leader, n reading the variable v, which m reads through its
// callees, and two calls of m in main, which are outside the growths. Per unit of K the key adds
// 1 at each call of m: the 2 in main, evaluated once, and the left call in e, at each evaluation
// of the body of e.
func TestBudgetMemberKey(t *testing.T) {
	src := "var v int = 0\n@start\nrule main = {v := 1} m \";\" m $$\nrule e = m \"+\" n / n\nrule m = e \"!\"\nrule n = {v == 1} \"x\"\n"
	with := classifySource(t, src)
	budgetMemberKeysOn = false
	without := classifySource(t, src)
	budgetMemberKeysOn = true
	if with.Budget == nil || without.Budget == nil {
		t.Fatalf("budgets %v %v, classes %v %v", with.Budget, without.Budget, with.Class, without.Class)
	}
	if with.Memoized["m"] {
		t.Fatalf("m is memoized at every call: %v", with.Memoized)
	}
	if with.Budget.PerUnit < without.Budget.PerUnit+2*uint64(with.Combinations) {
		t.Errorf("per unit %d with the keys of m, %d without, K = %d: want at least 2 more for each unit of K",
			with.Budget.PerUnit, without.Budget.PerUnit, with.Combinations)
	}
	t.Logf("with %+v, without %+v", with.Budget, without.Budget)
}

// TestBudgetUnproved checks which counts leave the bound conditional. Every scanning source does,
// in whatever rule it stands: the proof shows its cover under an open step in a rule that calls
// a rule, and states no constant for it in another. So does a repetition whose walks keep
// records, a repetition that the classification bounds as a scan, the successful activations of
// the call that starts the growth of a leader, and an action whose units grow with the input. A
// grammar without a source is proved, with an action whose values have a constant size or that
// reads a match whose length the grammar bounds.
func TestBudgetUnproved(t *testing.T) {
	const operators = "rule e = #operators { operand n; level add { infix left \"+\" }; level mul { infix left \"*\" } }\nrule n = \"a\"\n"
	const nested = "rule a any = \"(\" main \")\"\n"
	for _, c := range []struct {
		name, src string
		// noSites classifies with the run sites and the scan sites disabled, so that a repetition
		// keeps no records and the case shows another cause alone.
		noSites  bool
		unproved bool
	}{
		{"source in a calling rule", "@start\nrule main = e \",\" level(e, mul) $$\n" + operators, false, true},
		{"run site in a calling rule", "@start\nrule main = (a / \"a\")* $$\n" + nested, false, true},
		{"repetition without records in a calling rule", "@start\nrule main = (a / \"a\")* $$\n" + nested, true, true},
		{"bounded scan", "@start\nrule main = a* $$\nrule a = \"x\" b\nrule b = \"y\"\n", false, true},
		{"source in a leaf rule", "@start\nrule main = a a $$\nrule a = [a-z]*\n", false, true},
		{"growth of a leader", "@start\nrule main = e $$\nrule e = e \"+\" n / n\nrule n = \"x\"\n", false, true},
		// The action walks and copies a list with an element for each iteration, in a rule that
		// calls a rule: without records, nothing but its values marks the bound.
		{"values that grow with the input", "@start\nrule main []int = xs:(a / \"a\")* $$ => concat(map($xs, (x) => 1), map($xs, (x) => 1))\n" + nested, true, true},
		{"values of a constant size beside a source", "@start\nrule main []int = e \",\" level(e, mul) $$ => list(1, 2, 3)\n" + operators, false, true},
		{"no source", "@start\nrule main = a \",\" a $$\nrule a = \"x\" b\nrule b = \"y\"\n", false, false},
		{"values of a constant size", "@start\nrule main []int = a \",\" a $$ => list(1, 2, 3)\nrule a = \"x\"\n", false, false},
		{"a bounded match read by an action", "@start\nrule main = x:\"abc\" y:[a-z] #repeat(3) $$ => text($x) + text($x) + text($y)\n", false, false},
	} {
		sw := corepass.SiteSwitches{NoRunSites: c.noSites}
		got := classifySourceWith(t, c.src, sw)
		if got.Class != ClassLinear || got.Budget == nil || got.Budget.Unproved != c.unproved {
			t.Errorf("%s: class %v, budget %+v, want unproved %v", c.name, got.Class, got.Budget, c.unproved)
		}
	}
}
