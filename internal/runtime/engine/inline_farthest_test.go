//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// farthestCases are grammars whose errors depend on the farthest failure position where it is
// easy to get wrong: labels and @error inside and outside lookaheads, recoveries inside predicates,
// memo hits inside and outside lookaheads, labels whose inner failure is past their start, and left
// recursion with predicates.
var farthestCases = []chargeCase{
	{"label in a lookahead", "rule main = (&(w @error(message=\"word\")) w \" \" / \"#\" [0-9]+)* $$\nrule w = [a-z]+ \";\"",
		[]string{"ab; cd; ", "ab; c", "#12ab;", "ab;x", "", "#", "ab; #1 cd;"}},
	{"recovery in a not", "rule main = !s \"x\" [a-z]* / s+ $$\nrule s = ([a-z]+ \";\") #recover(skip=[^;]* \";\")",
		[]string{"xyz", "ab;cd;", "ab;1;cd;", "ab", "x;", "1;"}},
	{"memo hits in and out of a lookahead", "rule main = &(e \"!\") e \"!\" / e \"?\" $$\nrule e = \"(\" e \")\" / [0-9]+ @error(message=\"digits\")",
		[]string{"(1)!", "((2))?", "((2)", "(x)!", "1!?", ""}},
	{"label past its start", "rule main = ((\"ab\" \"c\") @error(message=\"abc\") / \"x\")+ $$",
		[]string{"abc", "abd", "abcab", "xx", "a", "abcx!"}},
	{"left recursion with predicates", "rule main = e $$\nrule e = e \"+\" t / t\nrule t = [0-9]+ !\"x\" / \"(\" e \")\"",
		[]string{"1+2", "1+2x", "(1+2)+3", "(1+", "1x", "1++2"}},
}

// farthestReport describes what err reports: the outcome, the positions of the errors, and the
// expected items and messages, which a parse that does not record expectations has none of.
func farthestReport(err error) (where, items string) {
	var list value.SyntaxErrors
	var one *value.SyntaxError
	var b, it strings.Builder
	add := func(e *value.SyntaxError) {
		fmt.Fprintf(&b, " %d:%d:%d", e.Pos, e.Line, e.Col)
		fmt.Fprintf(&it, " %q%q", e.Expected, e.Messages)
	}
	switch {
	case errors.As(err, &list):
		b.WriteString("recovered")
		for _, e := range list {
			add(e)
		}
	case errors.As(err, &one):
		b.WriteString("failed")
		add(one)
	case err != nil:
		return "other " + err.Error(), ""
	default:
		return "ok", ""
	}
	return b.String(), it.String()
}

// TestFarthestAcrossBackendsAndRecording compares the errors of every engine backend, in parses that
// record expectations and parses that do not, on the grammars of farthestCases and chargeCases: all
// backends report the same errors in each mode, and a parse that does not record expectations reports
// the positions of one that does, with no expected item and no message.
func TestFarthestAcrossBackendsAndRecording(t *testing.T) {
	t.Parallel()
	for _, c := range append(append([]chargeCase{}, farthestCases...), chargeCases...) {
		prog := mustCompile(t, c.grammar)
		for _, in := range c.inputs {
			var where [2]string
			for mode, rec := range []bool{false, true} {
				var refWhere, refItems string
				for i, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
					_, err := prog.ParseWith("", in, ParseOptions{Backend: b, Expectations: rec})
					w, items := farthestReport(err)
					if i == 0 {
						refWhere, refItems = w, items
						continue
					}
					if w != refWhere || items != refItems {
						t.Errorf("%s: %q, expectations %v: backend %v reports %s%s, the closure backend %s%s", c.name, in, rec, b, w, items, refWhere, refItems)
					}
				}
				if !rec && strings.Trim(refItems, " []\"") != "" {
					t.Errorf("%s: %q: a parse without expectations lists %s", c.name, in, refItems)
				}
				where[mode] = refWhere
			}
			if where[0] != where[1] {
				t.Errorf("%s: %q: without expectations %s, with them %s", c.name, in, where[0], where[1])
			}
		}
	}
}
