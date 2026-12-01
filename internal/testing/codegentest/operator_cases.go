package codegentest

import (
	"math/rand"
	"strings"
)

// OperatorCases are grammars of Operators Rules for the differential tests of design record 087
// (Operator Terminals and Selection) and the inputs at their edges. Each case holds operator lines
// whose operator is span-valued, the string node of its match, beside lines that are not: an operator
// with a capture, one that calls a rule, a sequence and an empty operator part. The long tier (go test
// -tags sxir_long) adds seeded random inputs.
//
// The edges are:
//   - operators that share a prefix, in both orders, where the first alternative of a line matches and
//     its right operand fails, and operators of several kinds at one level;
//   - span-valued operators of every form: literals, case-insensitive literals, classes, choices of
//     those and #atomic expressions, with and without a call of a rule inside the #atomic;
//   - actions that read the operator, actions that do not, whose span-valued operators build no node, and
//     a whole-rule action;
//   - a rule called inside an #atomic operator that may insert a missing token, which keeps its line
//     from being span-valued;
//   - variables bound in an operand and read by a predicate of an operator, and a cut in an operator;
//   - an empty operator part, nullable operands and level calls;
//   - nested activations of the rule inside the operators and the operands;
//   - an operator that may insert its text, settled at a position on one insertion path and applied
//     by an enclosing level on another.
func OperatorCases() []Case {
	cases := []Case{
		{Name: "overlapping operators", Src: `rule main = e:expr ws $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "(" e:expr ws ")"
    level { infix none "<=" / "<<" / "<" }
    level { infix left [&|] / "and" #ignorecase / ("x" "or") #atomic }
    level { infix left "+" / "-" }
    level { infix left "*" / "**" / ("/" "/"?) #atomic }
    level { prefix "-" / "~" / [!] }
    level { infix right "^" }
    level { postfix "!!" / "!" / "'" }
}
rule ws = [ \t]*
`, Inputs: []string{"1", "1<=2", "1<<2", "1<2", "1<=2<3", "1 and 2 AnD 3", "1&2|3", "1xor2", "1x2", "1**2", "1*2**3", "1//2/3",
			"-~!1", "1!!!", "1'", "1!'!!", "2^3^4", "-2^-3!", "1 <", "1 *", "", "(1+2)*3", "1+ +", "1 x", "1 AND", "1an", "((1)", "1<=<2"}},
		{Name: "operator values", Src: `package v
type Num = node[string]
type Bin = { L Expr; Op node[string]; R Expr }
type Un = { Op node[string]; X Expr }
type Expr ~ Num | Bin | Un
@start
rule main Expr = e:expr ws $$ => $e
rule expr Expr = #operators {
    skip ws
    operand num
    operand "(" e:expr ws ")" => $e
    level { infix left "or" #ignorecase / "||" => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix left [+\-] => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix left ("*" "*"?) #atomic / (digit "x") #atomic => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix left o:"%" => Bin{L: $lhs, Op: $o, R: $rhs} }
    level { prefix sign => Un{Op: $op, X: $rhs} }
    level { postfix "!" => Un{Op: $op, X: $lhs} }
}
rule num Num = ([0-9]+) #atomic
rule digit = [0-9]
rule sign Num = "-" / "+"
rule ws = [ \t]*
`, Inputs: []string{"1", "1+2", "1 OR 2 || 3", "1*2**3", "1 2x 3", "1%2%3", "-+1", "1!!", "-1!", "(1-2)*3", "1 or", "1 %", "1*", "", "1 3", "1 2"}},
		{Name: "whole-rule action", Src: `type E = { Root _ }
rule main = e:expr " "* $$
rule expr E = #operators {
    skip " "*
    operand ([0-9]+) #atomic
    operand "(" x:expr " "* ")" => $x
    level { infix left "+" / "-" }
    level { infix right ("*" / "/") #ignorecase }
} => E{Root: $value}
`, Inputs: []string{"1", "1+2-3", "1*2/3", "1 + 2 * 3", "(1 + 2) + 3", "1+", "+", ""}},
		{Name: "actions that ignore the operator", Src: `type P = { L _; R _ }
rule main = e:expr ws $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "(" e:expr ws ")" => $e
    level { infix left "+" / "-" => P{L: $lhs, R: $rhs} }
    level { infix right "*" / [/%] => $rhs }
    level { prefix "-" / "~" => $rhs }
    level { postfix "!" => $lhs }
    level { infix left "^" => P{L: $op, R: $rhs} }
}
rule ws = [ ]*
`, Inputs: []string{"1", "1+2-3", "1*2/3%4", "-~1", "1!!", "1^2^3", "-1!^2*3+4", "(1+2)!", "1+", "1 ^", "", "1 2"}},
		{Name: "missing tokens in operators", Src: `rule main = e:expr ";" #missing $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "(" e:expr ws ")" #missing
    level { infix left "+" / "-" }
    level { infix left (mulop) #atomic }
    level { infix left (cmp) #atomic }
}
rule mulop = "*" #missing / "/"
rule cmp = "<" / ">"
rule ws = [ ]*
`, Inputs: []string{"1;", "1+2*3;", "1 < 2;", "(1+2;", "1*;", "1", "", ";", "1 > 2 * 3;"}},
		{Name: "variables and cuts in operators", Src: `var depth int = 0
rule main = e:expr ws $$
rule expr = #operators {
    skip ws
    operand n:[0-9]+ { depth := len($n) }
    operand "(" e:expr ws ")"
    level { infix left "+" #cut / "-" }
    level { infix left "*" { depth < 3 } / "/" }
    level { prefix "-" }
}
rule ws = [ ]*
`, Inputs: []string{"1", "1+2", "1+", "1-", "1*2", "123*2", "1/2", "-1+-2", "1 + (2*3)", "", "(1+"}},
		{Name: "empty operators and nullable operands", Src: `rule main = e:expr $$
rule expr = #operators {
    operand [a-z]+
    operand "(" x:expr? ")"
    level { infix left "," / ";" }
    level { infix left _ }
    level { postfix "?" / "*" }
}
`, Inputs: []string{"a", "a,b", "a(b)", "a()", "()()", "a?*", "a b", "a(b,c)d", "", "(", "a,", "a,,b", ",a"}},
		{Name: "level calls and nested activations", Src: `rule main = e:expr ws $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "[" xs:level(expr, sum) ws "]"
    level sum { infix left "+" / "-" }
    level prod { infix left "*" / "/" }
    level { postfix "(" a:expr? ws ")" }
    level { prefix "-" }
}
rule ws = [ ]*
`, Inputs: []string{"1", "[1+2]*3", "1(2)(3+4)", "-1(-2)", "[1*2+3]", "1()", "[1", "1(", "", "[[1]]"}},
		// Under missing-token insertion, the level around the right operand of "*" in "x*x" applies the
		// "+" that the inner level settled at the end and refused, inserting it; its right operand then
		// inserts "x", and the round there may not insert "+" again on that path. With the cut, that
		// fails the expression; without it, the parse ends with both insertions.
		{Name: "insertions on the path of an operator", Src: OperatorInsertionPathGrammar(true), Inputs: operatorInsertionPathInputs},
		{Name: "insertions on the path of an operator without a cut", Src: OperatorInsertionPathGrammar(false), Inputs: operatorInsertionPathInputs},
	}
	// The quadratic inputs of the left operands that end in a failing operator, and deep nestings.
	for _, n := range []int{8, 40} {
		cases[0].Inputs = append(cases[0].Inputs, strings.Repeat("1+", n)+"1*", strings.Repeat("(", n)+"1"+strings.Repeat(")", n),
			strings.Repeat("-", n)+"1"+strings.Repeat("!", n))
		cases[1].Inputs = append(cases[1].Inputs, strings.Repeat("1 OR ", n)+"1", strings.Repeat("1**", n)+"1%")
	}
	if !allCases {
		return cases
	}
	alphabet := strings.Split("0123456789+-*/%^()<=&|!'~ xorAND,;?_[]", "")
	rng := rand.New(rand.NewSource(87))
	for i := range cases {
		for range 60 {
			var b strings.Builder
			for range rng.Intn(16) {
				b.WriteString(alphabet[rng.Intn(len(alphabet))])
			}
			cases[i].Inputs = append(cases[i].Inputs, b.String())
		}
	}
	return cases
}

// OperatorInsertionPathGrammar is the grammar of the operator cases whose low operator may insert its
// text, with a cut before it if cut is set. Parsed with missing tokens, "x*x" fails with the cut and
// succeeds with two insertions without it.
func OperatorInsertionPathGrammar(cut bool) string {
	op := `"+" #missing`
	if cut {
		op = `#cut "+" #missing`
	}
	return `@start
rule main = e !.
rule e = #operators {
    operand "x" #missing
    level lo { infix left ` + op + ` }
    level hi { infix left "*" }
}
`
}

var operatorInsertionPathInputs = []string{"x*x", "x+x", "x*x*x", "x*", "x+*x", "*x", "+", "", "xx"}
