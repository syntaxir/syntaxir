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

// TestBudgetBindingCharge checks the charge of a binding of a string variable: the bytes of the value
// that it binds, besides those that its expression builds, and nothing for a variable of another type.
// Each grammar has two values of its variable, so only the charge of the binding tells them apart.
func TestBudgetBindingCharge(t *testing.T) {
	per := func(decl, bound string) uint64 {
		t.Helper()
		got := classifySource(t, "var v "+decl+"\n@start\nrule main = ({v := "+bound+"} \"x\")* $$\n")
		if got.Class != ClassLinear || got.Budget == nil {
			t.Fatalf("%s: class %v, budget %v (%s)", bound, got.Class, got.Budget, got.NoBudget)
		}
		return got.Budget.PerUnit
	}
	none := per(`string = "z"`, `""`)
	three := per(`string = "z"`, `"abc"`)
	if three <= none || (three-none)%3 != 0 {
		t.Fatalf("per unit %d with a binding of three bytes, %d with one of none", three, none)
	}
	each := (three - none) / 3
	for _, c := range []struct {
		decl, bound string
		units       uint64
	}{
		{`string = "z"`, `"abcdef"`, 6},
		{`string = "z"`, `"é"`, 2},
		// Three bytes built, and the three of the binding.
		{`string = "z"`, `"ab" + "c"`, 6},
		{`int = 0`, `7`, 0},
		{`bool = false`, `true`, 0},
	} {
		if got := per(c.decl, c.bound); got != none+c.units*each {
			t.Errorf("{v := %s}: per unit %d, want %d + %d * %d", c.bound, got, none, c.units, each)
		}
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
	// A cast counts the elements that it examines: 2 per byte and 1 more for a list of xs, whose
	// elements have a byte or more each, none for a list of any elements, three times as many for a list
	// of lists of two elements, and 2 for a tuple, beside what making the value counts. A join counts
	// every alternative, as each can be tried.
	for _, c := range []struct {
		action string
		per    uint64
	}{
		{"$xs", 3 * 17},
		{"$xs.(node[[]node[_]])", 3 * (17 + 1 + 2)},
		{"$xs.(node[[]_])", 3 * 17},
		{"map($xs, (e) => list(e.$x, e.$x))", 87},
		{"map($xs, (e) => list(e.$x, e.$x)).([][]node[string])", 87 + 3*3*(1+2)},
		{"map($xs, (e) => e.$x)", 69},
		{"map($xs, (e) => e.$x).([]int | []node[string])", 69 + 2*3*(1+2)},
		{"($xs, 1)", 3 * (17 + 2)},
		{"($xs, 1).((node[[]node[_]], int))", 3 * (17 + 2 + 2 + 1 + 2)},
	} {
		got := classifySource(t, "@start\nrule main = xs:(x:[a-z] \",\")* $$ => "+c.action+"\n")
		if got.Budget == nil || got.Budget.PerUnit != c.per {
			t.Errorf("%s: budget %+v (%s), want per unit %d", c.action, got.Budget, got.NoBudget, c.per)
		}
	}
	// A character of four bytes, which a negated class can match, makes W 4.
	got = classifySource(t, "@start\nrule main = a:[^\"]* $$ => text($a) + text($a)\n")
	if want := uint64(3 * (11 + 2*4*2)); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("negated: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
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
	// Called from outside the recursion, the list of l has at most one element more than the bytes
	// of l: main visits each element (2) and builds a list of 3 for it, so the element that no byte
	// pays for adds 5 to each of its three evaluations, besides 2 * 5 for each byte and its body (the
	// capture 1 and the call 1); l, with an action and so one variant, counts "(" 2, the capture 1,
	// the call 1 twice for its repetition and ")" 2 three times.
	got = classifySource(t, "@start\nrule main = v:l $$ => map($v, (e) => list(1, 2, 3))\nrule l = \"(\" xs:l* \")\" => $xs\n")
	if want := uint64(3*(2+5+2*5) + 3*7); got.Budget == nil || got.Budget.PerUnit != want {
		t.Errorf("list of a recursion: budget %+v (%s), want per unit %d", got.Budget, got.NoBudget, want)
	}
	// A value that holds the lists of the levels below again has no size: no budget, and the
	// class stays Linear.
	got = classifySource(t, "@start\nrule main = v:e $$ => map($v, (x) => concat(x))\nrule e = \"(\" xs:e* \")\" => map($xs, (y) => y)\n")
	if got.Class != ClassLinear || got.Budget != nil || !strings.Contains(got.NoBudget, "map($v, (x) => concat(x))") {
		t.Errorf("class %v, budget %+v, reason %q", got.Class, got.Budget, got.NoBudget)
	}
}

// TestBudgetBindingLevels checks l(r), the binding levels of the calls of a memoized rule. e is an
// Operators Rule, so it has one variant, and its body counts "+" 2, "*" 2 and the call of n 1; n,
// a class of 5, is evaluated once for each evaluation of e. main calls e twice: at one level e
// counts 3 * 5 and n 3 * 5, besides the 4 of main three times; at two levels both count twice.
// As the start rule, e is also called by the entry call, which has no level: called at a tighter
// level inside its operand, it counts two levels, and n ("(" 2, the call 1, ")" 2 and the class 5)
// counts 3 * 10 for each.
func TestBudgetBindingLevels(t *testing.T) {
	ops := "rule e = #operators {\n operand n\n level sum { infix left \"+\" }\n level prod { infix left \"*\" }\n}\n"
	for _, c := range []struct {
		name, src string
		per       uint64
	}{
		{"one level", "@start\nrule main = level(e, sum) \",\" level(e, sum) $$\n" + ops + "rule n = [0-9]\n", 12 + 15 + 15},
		{"two levels", "@start\nrule main = level(e, sum) \",\" level(e, prod) $$\n" + ops + "rule n = [0-9]\n", 12 + 2*(15+15)},
		{"start at its own level", "@start\n" + ops + "rule n = \"(\" level(e, sum) \")\" / [0-9]\n", 15 + 30},
		{"start at a tighter level", "@start\n" + ops + "rule n = \"(\" level(e, prod) \")\" / [0-9]\n", 2 * (15 + 30)},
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

// TestBudgetVariants checks V(r), the variants of a memoized rule. main calls a twice and counts
// 6 three times; a calls b, which counts "x" 2 once for each evaluation of a. A rule a that can
// have a twin is evaluated 3 times for each of its 2 variants; with an action, as an Operators Rule
// (its body counts "+" 2 more) or with a #stream it has one variant. A rule on a left-recursion
// cycle of one rule has one variant and counts 3 * (1 + 1) evaluations (its body: the calls of a
// and b twice and "+" 2), and b, called twice in it, 2 * 6.
func TestBudgetVariants(t *testing.T) {
	for _, c := range []struct {
		name, a string
		per     uint64
	}{
		{"twin", "b", 18 + 6*1 + 6*2},
		{"action", "b => 1", 18 + 3*1 + 3*2},
		{"operators", "#operators {\n operand b\n level s { infix left \"+\" }\n}", 18 + 3*3 + 3*2},
		{"repetition", "b*", 18 + 6*2 + 6*2},
		{"stream", "b* #stream", 18 + 3*2 + 3*2},
		{"left recursion", "a \"+\" b / b", 18 + 6*5 + 12*2},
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
// has no size form, even when, as here, the lists are those of one repetition or a constant list.
// And an action that builds a list from a capture outside its elements, or reads one in a lambda,
// can build more than linearly: the class of such a grammar is not Linear, so it has no budget.
func TestBudgetListsWithoutSize(t *testing.T) {
	for _, src := range []string{
		"@start\nrule main = xs:(x:[a-z] \";\")* $$ => map(concat($xs, $xs), (e) => text(e.$x) + \"!\")\n",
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
