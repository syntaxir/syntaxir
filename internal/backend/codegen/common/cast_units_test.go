package common_test

import (
	"context"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// castUnitsGrammar casts lists and tuples in predicates, so that a cast that fails lets the parse go
// on, and in the value of the start rule:
//
//   - list casts a list whose elements all fit, and part one whose first number does not;
//   - any casts to a list of any elements, which examines none;
//   - join tries a list type that does not fit before one that does;
//   - tuple and nested cast a tuple and a list of lists that the action makes, whose inner elements
//     count too, and short a list of two types that the action makes;
//   - raise casts in an action, where a cast that fails ends the parse.
const castUnitsGrammar = `type Num = { Text string }
type R = { N int }
rule main R = xs:(item " "?)* $$ => R{N: len($xs)}
rule item = list / part / any / join / tuple / nested / short / raise
rule list = "L" xs:letter* {len($xs.(node[[]node[string]])) >= 0}
rule part = "P" xs:(letter / num)* ({len($xs.(node[[]node[string]])) >= 0} "!" / "?")
rule any = "A" xs:letter* {len($xs.(node[[]_])) >= 0}
rule join = "J" xs:letter* {len(map($xs, (x) => text(x)).([]int | []string)) >= 0}
rule tuple = "T" xs:letter* {len((1, $xs).((int, node[[]node[string]]))) == 2}
rule nested = "N" xs:letter* {len(list($xs, $xs).([]node[[]node[string]])) == 2}
rule short = "S" x:letter ({len(list($x, 1).([]node[string])) == 2} "!" / "?")
rule raise = "E" xs:(letter / num)* => $xs.(node[[]node[string]])
rule letter = [a-z]
rule num Num = x:[0-9] => Num{Text: text($x)}`

// TestCastUnitsAgree checks that a cast counts one unit for each element of a list or a tuple that it
// examines (spec/runtime/parsing.md, Compute Units) in the engine, generated Go and generated
// TypeScript, node and typed parses alike, up to the first element that does not fit, and that a
// compute limit stops a cast between two elements.
func TestCastUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	actionUnitsAgree(t, "castunits", castUnitsGrammar, []string{
		"L", "Lab", "Labcdefgh", "P!", "Pab!", "Pab1cd?", "P1abcd?", "Pabcd1?", "Aabcdefgh", "Jabcd", "J",
		"Tabcd", "Nabcd", "N", "Sa?", "Eabcd", "E1abcd", "Eab1cd", "Eabcd1", "Lab Pa1? Jab Tab Nab Aab", "?", "",
		"L" + strings.Repeat("a", 1000), "N" + strings.Repeat("a", 1000),
	})
}

// castJoinGrammar returns a grammar whose start rule casts a list of letters that ends in a point to a
// join of 63 list types. Each of them takes the letters and not the point, so that the cast examines
// the whole list once for each, before the last alternative, a list of any elements, takes it.
func castJoinGrammar() string {
	others := []string{"int", "string", "bool", "T", "U", "V"}
	var alts strings.Builder
	for set := 1; set < 1<<len(others); set++ {
		alts.WriteString("[](node[string]")
		for i, o := range others {
			if set>>i&1 != 0 {
				alts.WriteString(" | " + o)
			}
		}
		alts.WriteString(") | ")
	}
	return `type T = { X node[_] }
type U = { X node[_] }
type V = { X node[_] }
type Point = { X node[_] }
@start
rule main = xs:(letter / point)* $$ => map($xs, (e) => e).(` + alts.String() + `[]_)
rule letter = [a-z]
rule point Point = x:"." => Point{X: $x}
`
}

// TestCastJoinUnitsWithinBudget checks that a cast to a join counts the elements that each alternative
// it tries examines, in the engine, generated Go and generated TypeScript alike, and that the budget
// of the classification bounds these units. A budget that leaves out the alternatives of a join is
// below them on these inputs.
func TestCastJoinUnitsWithinBudget(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	src := castJoinGrammar()
	inputs := []string{".", strings.Repeat("a", 10) + ".", strings.Repeat("a", 100) + "."}
	actionUnitsAgree(t, "castjoin", src, inputs)

	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexity(context.Background(), g, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Class != complexity.ClassLinear || c.Budget == nil {
		t.Fatalf("class %v, budget %v (%s), want a linear grammar with a budget", c.Class, c.Budget, c.NoBudget)
	}
	prog, err := entry.Compile(g, entry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		var used sxirruntime.ComputeReport
		if _, err := prog.ParseWith("main", in, engine.ParseOptions{ComputeReport: &used}); err != nil {
			t.Fatal(err)
		}
		n := uint64(len(in))
		if each := 63 * n; used.Units < each {
			t.Errorf("%d characters: %d units, want at least %d for the alternatives of the join", n, used.Units, each)
		}
		if limit := c.Budget.PerUnit*n + c.Budget.Fixed; used.Units > limit {
			t.Errorf("%d characters: %d units over the budget of %d", n, used.Units, limit)
		}
	}
}
