package codegentest

import (
	"fmt"
	"strings"
)

// OperatorDispatchCases are grammars of Operators Rules for the differential tests of the dispatch
// tables of design record 087 (the setting operator-dispatch) and the inputs at the edges of a table.
// A parse must make the same values, errors, units and examined input with the tables and without
// them.
//
// The edges are:
//   - a next character that is ASCII, one that is not, a byte that is not valid UTF-8, and the end of
//     the input, before and after trivia, where a table decides only on the first two;
//   - lines that begin with a literal, a case-insensitive literal, a class, a negated class, a class
//     with characters that are not ASCII, a literal that is not ASCII, a choice of those, a capture and
//     an #atomic sequence, which a table can leave out;
//   - lines that begin with a call of a rule, a predicate or an empty literal, and a choice with such
//     an alternative, which every row holds;
//   - a line with a cut after its first terminal, and operators that share their first character;
//   - a list in which no line has a first terminal, which has no table, lists of prefix operators with
//     and without one, a list of 64 operators, whose last operator is the last bit of a row, and a
//     list of 65, which has no table.
func OperatorDispatchCases() []Case {
	cases := []Case{
		{Name: "dispatch edges", Src: `rule main = e:expr ws $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "(" e:expr ws ")"
    level { infix left "é" / "+" }
    level { infix left [a-c] / [^x-z0-9 ()é!?'\[\]<=+*~-] }
    level { infix none "<=" / "<" / "and" #ignorecase }
    level { infix left "*" #cut "*" }
    level { infix right ("*" "/") #atomic / o:"%" }
    level { prefix "-" / [λ-ω] / "~" }
    level { postfix "!" / &"?" "?" }
    level { postfix "'" / sub "]" }
    level { postfix "É" #ignorecase / [x-zß] }
}
rule sub = "[" [0-9]*
rule ws = [ \t]*
`, Inputs: []string{"", "1", "1 ", "1+2", "1é2", "1 é 2", "1+", "1+ ", "1é", "1 é ", "1λ", "1😀2", "1\xff2", "1\xc3", "1 \xe2\x82 2",
			"1a2", "1c2b3", "1d2", "1#2", "1@2@3", "1<=2", "1<2", "1 and 2", "1 AND 2", "1 An", "1**2", "1*2", "1*/2", "1%2%3", "1*/2*/3",
			"-1", "λ1", "ω-~1", "~", "-", "λ", "1!", "1?", "1!?", "1'", "1[]", "1[23]'", "1[", "1É", "1é", "1x", "1ß", "1zyx", "1 x !",
			"(1+2)é3", "(1", "1)", "1 2", "é", "1+é", "1<=<2", "1=2", "1~2"}},
		{Name: "no first terminals", Src: `rule main = e:expr $$
rule expr = #operators {
    operand [0-9]
    level { infix left plus }
    level { infix left &[*x] . }
    level { prefix "" "-" }
    level { postfix ("!" / bang) }
}
rule plus = "+"
rule bang = "?"
`, Inputs: []string{"", "1", "1+2", "1*2", "1x2+3", "-1", "--1!", "1?", "1!?", "1é", "1+", "1 "}},
	}
	for _, n := range []int{64, 65} {
		var b strings.Builder
		b.WriteString("rule main = e:expr $$\nrule expr = #operators {\n    operand [0-9]\n")
		for k := range n {
			fmt.Fprintf(&b, "    level { infix left \"%c%c\" }\n", 'a'+k/8, 'a'+k%8)
		}
		// A prefix operator, in a list of its own with a table.
		b.WriteString("    level { prefix \"-\" }\n}\n")
		last := string([]byte{'a' + byte((n-1)/8), 'a' + byte((n-1)%8)})
		cases = append(cases, Case{Name: fmt.Sprint(n, " operators"), Src: b.String(),
			Inputs: []string{"1", "1aa2", "1" + last + "2", "1aa2" + last + "3ha4", "1" + last, "1a", "1h", "1é2", "1" + last[:1], "-1" + last + "-2", "1-2", ""}})
	}
	return cases
}
