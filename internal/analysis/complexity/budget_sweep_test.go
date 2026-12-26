package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// budgetSweepCase is an action that uses the kinds of action expression in covers, over values
// whose sizes grow with the input.
type budgetSweepCase struct {
	name, src string
	input     func(n int) string
	covers    []string
}

var budgetSweepCases = []budgetSweepCase{
	{"len-string", "@start\nrule main = t:body $$ => len(text($t))\nrule body = \"a\"*\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:len"}},
	{"len-list", "@start\nrule main = xs:w* $$ => len($xs)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:len"}},
	{"text", "@start\nrule main = t:body $$ => text($t)\nrule body = \"a\"*\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:text"}},
	{"list", "@start\nrule main = xs:w* $$ => list($xs, $xs)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:list"}},
	{"concat", "@start\nrule main = xs:w* $$ => concat($xs, $xs, $xs)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:concat"}},
	{"map", "@start\nrule main = xs:w* $$ => map($xs, (x) => x + x + x)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:map", "local:param", "kind:Binary"}},
	{"filter", "@start\nrule main = xs:w* $$ => filter($xs, (x) => x == \"ab\")\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:filter"}},
	{"foldl", "@start\nrule main = xs:w* $$ => foldl(0, $xs, (acc, x) => acc + len(x))\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:foldl"}},
	{"foldr", "@start\nrule main = xs:w* $$ => foldr(0, $xs, (acc, x) => acc + len(x + x))\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"builtin:foldr"}},
	{"member-value-list", "@start\nrule main = xs:\"a\"* $$ => len(concat($xs.Value, $xs.Value, $xs.Value))\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"member:Value"}},
	{"member-value-string", "@start\nrule main = ws:w* $$ => $ws\nrule w int = s:\"a\" => len($s.Value + $s.Value + $s.Value)\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"member:Value"}},
	{"member-start", "@start\nrule main = t:body $$ => $t.Start + $t.End\nrule body = \"a\"*\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"member:Start", "member:End"}},
	{"member-field", "@start\nrule main = ps:(q:w)* $$ => map($ps, (p) => p.$q + p.$q)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"member:field"}},
	{"operators-locals", "@start\nrule main = \"a\" e:expr $$ => $e\nrule expr = #operators { operand \"a\" => \"a\"; level add { infix left \"+\" => list($lhs, $op, $rhs) } } => list($value, $value)\n", func(n int) string { return "aa" + strings.Repeat("+a", max(n/2, 1)) }, []string{"local:lhs", "local:rhs", "local:op", "local:value"}},
	{"convert", "type S = node[string]\n@start\nrule main = ws:w* $$ => $ws\nrule w int = t:\"a\" => len(S{$t}.Value + S{$t}.Value)\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"kind:Convert"}},
	{"cast", "@start\nrule main = xs:w* $$ => len(concat($xs.Value.([]_), $xs.Value.([]_)))\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"kind:Cast"}},
	{"tuple", "@start\nrule main = xs:w* $$ => len(concat(list(($xs, $xs))))\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"kind:Tuple"}},
	{"unary", "@start\nrule main = xs:w* $$ => -len($xs)\nrule w string = \"a\" => \"ab\"\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"kind:Unary"}},
	{"compare", "@start\nrule main = ws:w* $$ => $ws\nrule w bool = s:\"a\"+ => text($s) == text($s)\n", func(n int) string { return strings.Repeat("a", max(n, 1)) }, []string{"kind:Binary"}},
}

// removedNodeMembers are the node members that the checker rejects, which no action can use.
var removedNodeMembers = []string{"startPos", "endPos", "children"}

// TestBudgetSweepsActionExprs checks, for an action of each kind of action expression (each
// built-in, node member, projection, local, conversion, cast, tuple, unary and binary operation),
// that the derivation either gives no budget or a budget that the parses on every backend stay
// within: every kind is counted by the sizes of its values or fails closed, never counted as empty.
func TestBudgetSweepsActionExprs(t *testing.T) {
	covered := map[string]bool{}
	for _, c := range budgetSweepCases {
		for _, k := range c.covers {
			covered[k] = true
		}
	}
	var want []string
	for _, b := range check.BuiltinNames() {
		want = append(want, "builtin:"+b)
	}
	for m := range check.NodeMemberNames {
		if !strings.Contains(strings.Join(removedNodeMembers, " "), m) {
			want = append(want, "member:"+m)
		}
	}
	want = append(want, "member:field", "local:param", "local:lhs", "local:rhs", "local:op", "local:value",
		"kind:Convert", "kind:Cast", "kind:Tuple", "kind:Unary", "kind:Binary")
	for _, k := range want {
		if !covered[k] {
			t.Errorf("no case covers %s", k)
		}
	}
	for _, m := range removedNodeMembers {
		g, err := enginetest.ParseGrammar("@start\nrule main = t:\"a\" => $t." + m + "\n")
		if err == nil {
			_, err = enginetest.Compile(g, "main")
		}
		if err == nil {
			t.Errorf("the checker accepts the removed member %s, which needs a case", m)
		}
	}
	for _, c := range budgetSweepCases {
		g, err := enginetest.ParseGrammar(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := complexity.ClassifyComplexityControlled(g, "main", nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Budget == nil {
			t.Logf("%s: class %v, no budget", c.name, got.Class)
			continue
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
				if bound, _ := got.Budget.Units(uint64(len(in))); units > bound {
					t.Errorf("%s: %s: %d bytes: %d units, above the derived bound %d*n+%d", c.name, complexitytest.BackendName(b), len(in), units, got.Budget.PerUnit, got.Budget.Fixed)
				}
			}
		}
	}
}
