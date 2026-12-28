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
	const linear, poly = complexity.ClassLinear, complexity.ClassPoly
	// r nests n levels around a list of n elements, whose value every level passes on.
	nested := func(action string) string {
		return "@start\nrule main = r $$\nrule r = (\"(\" v:r " + action + ") / (b:\"b\"* => $b)\n"
	}
	nestedInput := func(n int) string { return strings.Repeat("(", n) + strings.Repeat("b", n) }
	two := func(n int) string { return strings.Repeat("b", n) + ";" + strings.Repeat("a", n) }
	one := func(n int) string { return strings.Repeat("a", n) }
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

// TestVisitClasses checks that the visits of a fold count as copies of the elements of its
// list, and that a grammar whose visits add up to at most a constant times
// the input stays linear.
func TestVisitClasses(t *testing.T) {
	for _, g := range visitCases() {
		t.Run(g.name, func(t *testing.T) {
			if c := visitClass(t, g.src); c.Class != g.class {
				t.Errorf("class %v, want %v\ncauses %v\nreasons %v\n%s", c.Class, g.class, c.Causes, c.Reasons, g.src)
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
