package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/parser"
)

// visitCase is a grammar whose actions or predicates visit the elements of a list. One of a class
// other than linear is linear without the rule of hook, and costs about n^2 on input(n). A control
// has no hook, is linear and costs about n.
type visitCase struct {
	name, src string
	class     complexity.ComplexityClass
	hook      string
	input     func(int) string
}

// visitCases returns the grammars of TestVisitClasses, TestVisitMutants and TestVisitScale.
func visitCases() []visitCase {
	const linear, poly, unknown = complexity.ClassLinear, complexity.ClassPoly, complexity.ClassUnknown
	// r nests n levels around a list of n elements, whose value every level passes on.
	nested := func(action string) string {
		return "@start\nrule main = r $$\nrule r = (\"(\" v:r " + action + ") / (b:\"b\"* => $b)\n"
	}
	nestedInput := func(n int) string { return strings.Repeat("(", n) + strings.Repeat("b", n) }
	two := func(n int) string { return strings.Repeat("b", n) + ";" + strings.Repeat("a", n) }
	one := func(n int) string { return strings.Repeat("a", n) }
	// The elements of $x hold a list that holds itself once for each of its elements.
	largeNodes := func(typ string) string {
		return "@start\nrule main = x:((y:d \";\")*) => $x.(" + typ + ")\nrule d = l:\"a\"* => map($l, (e) => $l)\n"
	}
	largeInput := func(n int) string { return strings.Repeat("a", n) + ";" }
	const list = "node[[]node[string]]"
	return []visitCase{
		// Every level of a recursion visits the list that the levels pass on.
		{name: "foldl on each level of a right recursion", src: nested("=> foldl($v, $v, (a, e) => a)"),
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "foldr on each level of a right recursion", src: nested("=> foldr($v, $v, (a, e) => a)"),
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "foldl in a predicate on each level", src: nested("{foldl(0, $v, (a, e) => a + 1) >= 0} => $v"),
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "foldr in a predicate on each level", src: nested("{foldr(0, $v, (a, e) => a + 1) >= 0} => $v"),
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "fold over a field that every level passes on",
			src: "type T = { L node[[]node[string]]; N int }\n@start\nrule main = e $$\nrule e T = p / l\n" +
				"rule p T = \"(\" x:e {foldl(0, $x.L, (a, c) => a + 1) != -1} \")\" => T{L: $x.L, N: 0}\n" +
				"rule l T = y:\"a\"* => T{L: $y, N: 0}\n",
			class: poly, hook: "foldVisits", input: func(n int) string {
				return strings.Repeat("(", n) + strings.Repeat("a", n) + strings.Repeat(")", n)
			}},
		{name: "fold over an element that is the list of the recursion",
			src: "@start\nrule main = r $$\nrule r = (\"(\" v:r {foldl(0, $v[0], (a, e) => a + 1) >= 0} => $v)" +
				" / (b:(\"b\"*) => list($b))\n",
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "fold over the left operand of each operator",
			src: "@start\nrule main = e $$\nrule e = #operators {\n    operand b:\"b\"* \";\" => $b\n" +
				"    level sum { infix left \"+\" => foldl($lhs, $lhs, (a, x) => a) }\n}\n",
			class: poly, hook: "foldVisits", input: func(n int) string {
				return strings.Repeat("b", n) + ";" + strings.Repeat("+;", n)
			}},
		{name: "fold in the lambda of a call over a bounded list",
			src:   nested("{foldl(0, list(1, 2), (s, q) => foldl(s, $v, (a, e) => a + 1)) >= 0} => $v"),
			class: poly, hook: "foldVisits", input: nestedInput},
		{name: "fold over a converted list", src: "type W = " + list + "\n" + nested("=> foldl($v, W{$v}, (a, e) => a)"),
			class: poly, hook: "foldVisits", input: nestedInput},
		// A conversion holds what it converts, for the visits as for the other copying operations.
		{name: "conversion of the list of a fold", src: "type W = " + list + "\n" + nested("=> foldl($v, W{$v}, (a, e) => a)"),
			class: poly, hook: "convertSize", input: nestedInput},
		{name: "conversion of a node whose text is copied",
			src:   "type W = " + list + "\n" + nested("=> foldl($v, list(text(W{$v}) + \"z\"), (a, e) => a)"),
			class: poly, hook: "convertSize", input: nestedInput},
		// A step costs at least a constant though the lambda copies nothing and the accumulator is
		// no int.
		{name: "fold that copies nothing inside a map",
			src:   "@start\nrule main = l:\"b\"* \";\" x:\"a\"* => len(map($l, (q) => foldl($x, $x, (a, e) => a)))\n",
			class: poly, hook: "foldStepFloor", input: two},
		// A cast to a type with a list type in it examines each element.
		{name: "cast on each level", src: nested("=> $v.(" + list + ")"),
			class: poly, hook: "castVisits", input: nestedInput},
		{name: "cast to an optional list on each level", src: nested("=> $v.(*" + list + ")"),
			class: poly, hook: "castVisits", input: nestedInput},
		{name: "cast to a join with a list on each level",
			src: "@start\nrule main = r:r $$\nrule r = (\",\" a:r {len($a.([]int | " + list + ")) >= 0} => $a) / (xs:letter* => $xs)\n" +
				"rule letter = [a-z]\n",
			class: poly, hook: "castVisits", input: func(n int) string { return strings.Repeat(",", n) + strings.Repeat("a", n) }},
		{name: "cast to a tuple of a list on each level", src: nested("=> foldl($v, list(($v, 1).((" + list + ", int))), (a, e) => a)"),
			class: poly, hook: "castVisits", input: nestedInput},
		{name: "cast of an outside list inside a map",
			src:   "@start\nrule main = l:\"b\"* \";\" x:\"a\"* => len(map($l, (q) => $x.(" + list + ")))\n",
			class: unknown, hook: "castVisits", input: two},
		{name: "cast of a fold accumulator",
			src:   "@start\nrule main = l:\"b\"* \";\" x:\"a\"* => foldl($x, $l, (a, q) => a.(" + list + "))\n",
			class: poly, hook: "castVisits", input: two},
		{name: "cast of a list that holds one list many times",
			src:   "@start\nrule main = l:\"b\"* \";\" x:\"a\"* => len(map($l, (q) => $x).([]" + list + "))\n",
			class: poly, hook: "castVisits", input: two},
		// No lambda copies anything here, and the operand of the cast, outside the lambdas or inside
		// one, has more elements than the input, or a number of them that the classifier does not know.
		{name: "cast of a list that holds itself once for each element",
			src:   "@start\nrule main = l:\"a\"* => map($l, (e) => $l).([]" + list + ")\n",
			class: poly, hook: "castVisits", input: one},
		{name: "cast of a list that holds a value of no known size many times",
			src: "@start\nrule main = l:\"b\"* \";\" v:r => len(map($l, (q) => $v).([]" + list + "))\n" +
				"rule r = (\"(\" v:r => list($v, $v)) / (x:\"a\"* => $x)\n",
			class: unknown, hook: "castVisits", input: two},
		{name: "cast inside a map of a list that holds itself once for each element",
			src:   "@start\nrule main = xs:(l:\"a\"* \";\")* => len(map($xs, (e) => map(e.$l, (z) => e.$l).([]" + list + ")))\n",
			class: poly, hook: "castVisits", input: func(n int) string { return strings.Repeat("a", n) + ";" }},
		{name: "cast inside a map of a list that holds a value of no known size many times",
			src: "@start\nrule main = xs:(l:\"b\"* \",\" v:r \";\")* => len(map($xs, (e) => map(e.$l, (z) => e.$v).([]" + list + ")))\n" +
				"rule r = (\"(\" v:r => list($v, $v)) / (x:\"a\"* => $x)\n",
			class: unknown, hook: "castVisits",
			input: func(n int) string { return strings.Repeat("b", n) + "," + strings.Repeat("a", n) + ";" }},
		// The value of a call that no capture names is a member of the node, and counts in its size.
		{name: "cast of a node with the value of a call",
			src: "@start\nrule main = x:(r \";\") => $x.(node[([]" + list + ", _)])\n" +
				"rule r = l:\"a\"* => map($l, (e) => $l)\n",
			class: poly, hook: "castVisits", input: func(n int) string { return strings.Repeat("a", n) + ";" }},

		// Controls: the visits add up to at most a constant times the input.
		{name: "list passed on without a visit", src: nested("=> $v"), class: linear, input: nestedInput},
		{name: "fold over a list built once", src: "@start\nrule main = x:\"a\"* => foldl($x, $x, (a, e) => a)\n",
			class: linear, input: one},
		{name: "fold from the list of the recursion over a bounded list",
			src: nested("=> foldl($v, list(1, 2), (a, e) => a)"), class: linear, input: nestedInput},
		{name: "fold over the own list of each level",
			src:   "@start\nrule main = r $$\nrule r = (\"(\" v:r x:\"a\"* \")\" => foldl($v, $x, (a, e) => a)) / \"n\"\n",
			class: linear, input: func(n int) string { return strings.Repeat("(", n) + "n" + strings.Repeat("aa)", n) }},
		{name: "left-associative chain of a recursion",
			src: "type B = { L _; R _ }\n@start\nrule main = s $$\n" +
				"rule s = l:t rest:(\"+\" r:t)* => foldl($l, $rest, (a, e) => B{L: a, R: e.$r})\n" +
				"rule t = \"n\" / (\"(\" v:s \")\" => $v)\n",
			class: linear, input: func(n int) string {
				return strings.Repeat("(", n) + "n" + strings.Repeat(")+n", n)
			}},
		{name: "fold over the own elements of an outer fold",
			src:   "@start\nrule main = xs:(x:\"a\"+ \";\")* => foldl(0, $xs, (s, e) => foldl(s, e.$x, (a, f) => a + 1))\n",
			class: linear, input: func(n int) string { return strings.Repeat("aaa;", n) }},
		{name: "fold in a predicate over the elements of each level",
			src:   "@start\nrule main = e $$\nrule e = \"(\" xs:e* {foldl(0, $xs, (a, x) => a + 1) >= 0} \")\" / \"b\"\n",
			class: linear, input: func(n int) string { return strings.Repeat("(", n) + "b" + strings.Repeat("b)", n) }},
		{name: "fold over the own element of a map",
			src:   "@start\nrule main = xs:(x:\"a\"+ \";\")* => len(map($xs, (e) => foldl(e.$x, e.$x, (a, f) => a)))\n",
			class: linear, input: func(n int) string { return strings.Repeat("aaa;", n) }},
		{name: "cast of a list built once", src: "@start\nrule main = x:\"a\"* => $x.(" + list + ")\n",
			class: linear, input: one},
		// A cast to an optional, a node or a join of a list type whose elements have no list type in
		// them examines the elements of the list alone, whatever the elements hold.
		{name: "cast to an optional node of a list of large nodes", src: largeNodes("*node[[]node[_]]"),
			class: linear, input: largeInput},
		{name: "cast to a node of a list of large nodes", src: largeNodes("node[[]node[_]]"),
			class: linear, input: largeInput},
		{name: "cast to a join with a node of a list of large nodes", src: largeNodes("node[[]node[_]] | int"),
			class: linear, input: largeInput},
		{name: "cast to a list of any elements on each level", src: nested("=> $v.(node[[]_])"),
			class: linear, input: nestedInput},
		{name: "cast to a named node type on each level",
			src:   "type W = " + list + "\n@start\nrule main = r $$\nrule r = (\"(\" v:r => $v.(W)) / (b:\"b\"* => W{$b})\n",
			class: linear, input: nestedInput},
	}
}

// visitClass classifies the grammar src.
func visitClass(t *testing.T, src string) *complexity.Complexity {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexityControlled(g, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestVisitClasses checks that the visits of a fold and the checks of a cast count as copies of the
// elements of their list, and that a grammar whose visits add up to at most a constant times the
// input stays linear.
func TestVisitClasses(t *testing.T) {
	for _, g := range visitCases() {
		t.Run(g.name, func(t *testing.T) {
			if c := visitClass(t, g.src); c.Class != g.class {
				t.Errorf("class %v, want %v\ncauses %v\nreasons %v\n%s", c.Class, g.class, c.Causes, c.Reasons, g.src)
			}
		})
	}
}

// TestCastStepDegree checks that the degree of a fold counts what a cast examines on each step: the
// accumulator holds a list of the input once more after each step, so a cast that examines the lists
// in it costs n^2 on a step, though the copy of the accumulator costs only n.
func TestCastStepDegree(t *testing.T) {
	c := visitClass(t, "@start\nrule main = l:\"b\"* \";\" x:\"a\"* => len(foldl(list(), $l, (acc, q) => concat(acc, list($x)).([]node[[]node[string]])))\n")
	if got := max(c.Degree, c.WitnessedDegree); got != 3 {
		t.Errorf("class %v, degree %d, want 3\ncauses %v", c.Class, got, c.Causes)
	}
}

// TestCastNodeDegree checks the size degree of values that no capture names: the size of a node
// counts the list of a repetition in it, and not only the values of the calls in the repetition, and
// a rule of a recursion that has no action holds the value of its call on the recursion once.
func TestCastNodeDegree(t *testing.T) {
	for _, g := range []struct{ name, src string }{
		{"repetition in a node", "@start\nrule main = x:(r* \";\") => $x.(node[(node[[][]node[[]node[string]]], _)])\n" +
			"rule r = l:\"a\"+ \",\" => map($l, (e) => $l)\n"},
		{"recursion without an action", "@start\nrule main = x:r => $x.([]node[[]node[string]])\n" +
			"rule r = \"(\" r \")\" / d\nrule d = l:\"a\"* => map($l, (e) => $l)\n"},
		// The value of the call holds n^2 elements on each level, and a cast on each examines them.
		{"cast on each level of a recursion", "@start\nrule main = v:r => 0\n" +
			"rule r = (\",\" v:r {len($v.([]node[[]node[string]])) >= 0} => $v) / (x:d \";\" => $x)\n" +
			"rule d = l:\"a\"* => map($l, (e) => $l)\n"},
	} {
		t.Run(g.name, func(t *testing.T) {
			c := visitClass(t, g.src)
			if got := max(c.Degree, c.WitnessedDegree); c.Class != complexity.ClassPoly || got != 3 {
				t.Errorf("class %v, degree %d, want polynomial of degree 3\ncauses %v\nreasons %v", c.Class, got, c.Causes, c.Reasons)
			}
		})
	}
}

// TestVisitMutants checks that each refusal of TestVisitClasses depends on the rule of its hook:
// without the rule the grammar is classified linear. The hooks are package variables, so the test
// does not run in parallel.
func TestVisitMutants(t *testing.T) {
	for _, g := range visitCases() {
		if g.hook == "" {
			continue
		}
		t.Run(g.name, func(t *testing.T) {
			defer complexity.SetVisitRule(g.hook, false)()
			if c := visitClass(t, g.src); c.Class != complexity.ClassLinear {
				t.Errorf("without %s: class %v, want linear\ncauses %v\nreasons %v", g.hook, c.Class, c.Causes, c.Reasons)
			}
		})
	}
}
