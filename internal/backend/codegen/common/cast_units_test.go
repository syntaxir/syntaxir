package common_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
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
