package codegentest

import (
	"math/rand"
	"strings"
)

// EqualUnitsCases are the grammars of the differential tests of design record 083 (Fewer
// Evaluations at Equal Units): the calculator in its left-recursive and Operators Rule forms, on
// which the mechanisms of the record act, and grammars at the edges of their conditions, where a
// mechanism must refuse or fall back. Each case has inputs at its edges. The long tier (go test -tags
// sxir_long) adds seeded random inputs and deeper nestings.
//
// The edges are:
//   - a chain of trivia through a memoized rule (Mechanism A refuses it);
//   - a chain through a capture, with a terminal choice, and with an #ignorecase terminal;
//   - a shared leading call of a memoized rule whose memoization is deferred (Mechanism B);
//   - a nullable leader, and a leader that the declaration order moves to the intermediary rule
//     (Mechanism C refuses both);
//   - an intermediary rule called from elsewhere, and growths of one cycle nested at a position
//     (Mechanism C refuses or falls back);
//   - a growth inside a context of growths;
//   - nestings deep enough to meet the nesting limit of the reference parses.
func EqualUnitsCases() []Case {
	cases := []Case{
		{Name: "calculator, left recursion", Src: CalcLR, Inputs: calcInputs},
		{Name: "calculator, Operators Rule", Src: CalcOps, Inputs: calcInputs},
		{Name: "memoized trivia chain", Src: `rule main = u:unary (";" v:unary)* other? ws $$
rule unary = neg / atom
rule neg = ws ("-" / "+") unary
rule atom = ws [0-9]+
rule bang = neg "!"
rule other = "?" bang
rule ws = [ ]*
`, Inputs: []string{"1", " -1", "- - 2;+3", "-", "--", " ", "", "1;", "-x", "1?-2!", "?-!"}},
		{Name: "trivia chain through captures", Src: `rule main = u:unary ws $$
rule unary = n:neg / p:primary
rule neg = ws op:(o:"-" / "+") x:unary
rule primary = ws d:[0-9]+
rule ws = [ \t]*
`, Inputs: []string{"1", " -\t+1", "-", "  ", "", "- -", "\t\t9", "-a"}},
		{Name: "ignorecase trivia terminal", Src: `rule main = u:unary ws $$
rule unary = neg / primary
rule neg = ws ("not" / "NO" / [!~]) #ignorecase ws unary
rule primary = ws [a-z]+
rule ws = [ ]*
`, Inputs: []string{"x", "not x", "NOT  No x", "!~x", "n", "nox", " nOt", "", "!"}},
		{Name: "shared leading call", Src: `rule main = p:power (";" q:power)* $$
rule power = pow / primary
rule pow = l:primary ws op:"^" r:power
rule primary = ws n:[0-9]+ / ws "(" e:power ws ")"
rule ws = [ ]*
`, Inputs: []string{"1", "1^2", "1 ^ 2^3", "(1^2)^3;4", "1^", "^1", "", "(1", "1;2^3"}},
		{Name: "nullable leader", Src: `rule main = e:expr $$
rule expr = add / term
rule add = l:expr "+" r:term
rule term = [0-9]*
`, Inputs: []string{"", "1", "1+2", "+", "++", "1++2", "+1"}},
		{Name: "leader by declaration order", Src: `rule main = e:expr $$
rule add = l:expr ws "+" r:term
rule expr = add / term
rule term = ws [0-9]+
rule ws = [ ]*
`, Inputs: []string{"1", "1+2", "1 + 2 +3", "+", "1+", "", " 1"}},
		{Name: "intermediary called elsewhere", Src: `rule main = e:expr ws $$ / "=" a:add $$
rule expr = add / term
rule add = l:expr ws "+" r:term
rule term = ws [0-9]+
rule ws = [ ]*
`, Inputs: []string{"1", "1+2+3", "=1+2", "=1", "=", "1+", ""}},
		{Name: "nested growths of one cycle", Src: `rule main = e:expr $$
rule expr = add / sub / term
rule add = l:expr "+" r:term
rule sub = l:expr "-" r:term
rule term = "(" e:expr ")" / [0-9]
`, Inputs: []string{"1", "1+2-3", "(1-2)+3", "((1))", "1-", "(", "", "1+(2-(3+4))-5"}},
		{Name: "growth in a context", Src: `rule main = c:C $$
rule A = C "+" / "n"
rule C = "(" C ")" "y" / "(" C ")" "z" / A
`, Inputs: []string{"n", "n+", "(n)y", "(n+)z+", "((n)y)z", "(n", "", "n++"}},
	}
	// Nestings toward the nesting limit of the reference parses.
	depths := []int{20}
	if allCases {
		depths = []int{50, 400, 2000}
	}
	for _, n := range depths {
		cases[0].Inputs = append(cases[0].Inputs, strings.Repeat("(", n)+"1"+strings.Repeat(")", n), strings.Repeat("-", n)+"1")
		cases[1].Inputs = append(cases[1].Inputs, strings.Repeat("(", n)+"1"+strings.Repeat(")", n), strings.Repeat("-", n)+"1")
	}
	if !allCases {
		return cases
	}
	alphabet := strings.Split("0123456789+-*/%^()  \t.;=!?xnN", "")
	rng := rand.New(rand.NewSource(83))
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

// calcInputs are inputs of CalcLR and CalcOps: every operator, unary chains, exponents with signed
// operands, trivia in every place, and inputs that fail at each kind of item.
var calcInputs = []string{
	"1", "1+2*3", "1 - 2 - 3", "2^3^4", "-1^-2", "- -1", "+-+1", "(1+2)*-3", " 1 * ( 2 + 3 ) % 4 / 5 ",
	"1.5*2.25", "1+", "+", "", "(", "((1)", "1)", "1 ^", "1^-", "x", "1 x", "\t1\n+\r2", "1..2", "1.",
}

// CalcLR is examples/calculator/calc_lr.sxir: arithmetic with a left-recursive rule for each
// precedence level.
const CalcLR = `package calc
type Number = node[string]
type Binary = {
    Left  Expr
    Op    node[string]
    Right Expr
}
type Unary = {
    Op node[string]
    X  Expr
}
type Expr ~ Number | Binary | Unary
@start
rule main Expr = e:expr ws $$ => $e
rule expr Expr = add / term
rule add Expr = l:expr ws op:("+" / "-") #atomic r:term => Binary{Left: $l, Op: $op, Right: $r}
rule term Expr = mul / unary
rule mul Expr = l:term ws op:("*" / "/" / "%") #atomic r:unary => Binary{Left: $l, Op: $op, Right: $r}
rule unary Expr = neg / power
rule neg Expr = ws op:("-" / "+") #atomic x:unary => Unary{Op: $op, X: $x}
rule power Expr = pow / primary
rule pow Expr = l:primary ws op:"^" r:unary => Binary{Left: $l, Op: $op, Right: $r}
rule primary Expr = ws p:(number / group) => $p
rule group Expr = "(" e:expr ws ")" => $e
rule number Number = ([0-9]+ ("." [0-9]+)?) #atomic
rule ws = [ \t\r\n]*
`

// CalcOps is examples/calculator/calc.sxir: the language of CalcLR as an Operators Rule.
const CalcOps = `package calc
type Number = node[string]
type Binary = {
    Left  Expr
    Op    node[string]
    Right Expr
}
type Unary = {
    Op node[string]
    X  Expr
}
type Expr ~ Number | Binary | Unary
@start
rule main Expr = e:expr ws $$ => $e
rule expr Expr = #operators {
    skip ws
    operand number
    operand "(" e:expr ws ")" => $e
    level { infix left "+" / "-" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "*" / "/" / "%" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { prefix "-" / "+" => Unary{Op: $op, X: $rhs} }
    level { infix right "^" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
}
rule number Number = ([0-9]+ ("." [0-9]+)?) #atomic
rule ws = [ \t\r\n]*
`
