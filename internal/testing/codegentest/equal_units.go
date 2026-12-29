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
//   - trivia that the alternative itself begins with, with no call before the scan rule;
//   - a chain of three calls whose run has invalid bytes, ends the input or is empty, and a trivia
//     rule whose value the parse builds (Mechanism A refuses it);
//   - trivia rules with an action, which counts units or ends the parse with an error (Mechanism A
//     refuses them), and actions of the other rules on the way, which never run;
//   - runs of trivia around the hot span of their scan site, before several failing alternatives,
//     whose skips must walk the site as the scan does (its records and state), also beside
//     lookaheads that walk the same site first, and through a chain of calls;
//   - walks of a scan site that build a value and fall short of a minimum above the hot span;
//   - a shared leading call of a memoized rule whose memoization is deferred (Mechanism B);
//   - a nullable leader, and a leader that the declaration order moves to the intermediary rule
//     (Mechanism C refuses both);
//   - an intermediary rule called from elsewhere, and growths of one cycle nested at a position
//     (Mechanism C refuses or falls back);
//   - a growth inside a context of growths;
//   - walks of one scan site that build a value after walks that do not, which turn it hot together;
//   - walks of a scan site from the positions inside one run, in rising and in falling order and
//     inside a lookahead, which take stride records, over characters of one to three units and
//     over invalid bytes;
//   - nestings deep enough to meet the nesting limit of the reference parses.
func EqualUnitsCases() []Case {
	cases := []Case{
		{Name: "calculator, left recursion", Src: CalcLR, Inputs: calcInputs},
		{Name: "calculator, Operators Rule", Src: CalcOps, Inputs: calcInputs},
		{Name: "memoized trivia chain", Src: `package c
type N = node[string]
@start
rule main N = u:unary (";" v:unary)* other? ws $$ => $u
rule unary N = neg / atom
rule neg N = ws ("-" / "+") x:unary => $x
rule atom N = ws d:(([0-9]+) #atomic) => $d
rule bang N = n:neg "!" => $n
rule other N = "?" b:bang => $b
rule ws = [ ]*
`, Inputs: []string{"1", " -1", "- - 2;+3", "-", "--", " ", "", "1;", "-x", "1?-2!", "?-!"}},
		{Name: "trivia chain through captures", Src: `package a
type N = node[string]
@start
rule main N = u:unary ws $$ => $u
rule unary N = x:(neg / primary) => $x
rule neg N = ws op:("-" / "+") #atomic x:unary => $op
rule primary N = ws d:(([0-9]+) #atomic) => $d
rule ws = [ \t]*
`, Inputs: []string{"1", " -\t+1", "-", "  ", "", "- -", "\t\t9", "-a"}},
		{Name: "ignorecase trivia terminal", Src: `package b
type N = node[string]
@start
rule main N = u:unary ws $$ => $u
rule unary N = neg / primary
rule neg N = ws ("not" / "NO" / [!~]) #ignorecase ws x:unary => $x
rule primary N = ws w:(([a-z]+) #atomic) => $w
rule ws = [ ]*
`, Inputs: []string{"x", "not x", "NOT  No x", "!~x", "n", "nox", " nOt", "", "!"}},
		{Name: "long trivia chain", Src: `package long
type Num = node[string]
@start
rule main Num = u:unary sp $$ => $u
rule unary Num = sign / atom
rule sign Num = pre
rule pre Num = sp ("-" / [+~]) x:unary => $x
rule atom Num = sp p:(number / group) => $p
rule group Num = "(" e:unary sp ")" => $e
rule number Num = ([0-9]+) #atomic
rule sp = [^a-z0-9()+~\-]*
`, Inputs: append([]string{"1", "-1", " \xff-1", "\xff", "  ", "", "-", "~+-1", "( -1 )", "x", "-x", "1 \xff", "\xff\xfe~2"},
			hotRuns("-", "1", "x")...)},
		{Name: "trivia at a hot scan site", Src: `rule main = (ws "a" / ws "b" / ws "c" / ws "d" / ws "e")* ws $$
rule ws = [ ]*
`, Inputs: hotRuns("e", "a", "c", "x")},
		// Walks from one start that build a value and fall short of a minimum above the hot span: the
		// first two turn the site hot, the third stores its record and the later ones take it.
		{Name: "walks of a scan site below its minimum", Src: ScanBelowMinimumUnits, Inputs: []string{"", "x", strings.Repeat("x", 15), strings.Repeat("x", 16), strings.Repeat("x", 20), strings.Repeat("x", 99), strings.Repeat("x", 100) + "e", strings.Repeat("x", 120) + "b"}},
		// A walk of r from an earlier start after walks that fell short of the minimum: it must build
		// its own elements, though those walks left records that it passes.
		{Name: "a walk past the record of one below the minimum", Src: ScanPastBelowMinimum, Inputs: []string{strings.Repeat("x", 30) + "w", strings.Repeat("x", 30) + "a", strings.Repeat("x", 40) + "w", strings.Repeat("x", 19) + "w"}},
		{Name: "a walk through the record of one below the minimum", Src: ScanThroughBelowMinimum, Inputs: []string{strings.Repeat("x", 33) + "w", strings.Repeat("x", 32) + "w", strings.Repeat("x", 34) + "w", strings.Repeat("x", 33) + "a"}},
		// Input in place: characters of one to four bytes and invalid bytes, in literals, classes, any
		// character, case-folded literals and trivia, whose units are characters in code points and
		// bytes in Bytes, at a scan site whose hot span counts characters. The discarded choice of op
		// is matched as one terminal program, with literals and a class after the first character of
		// an alternative, and the discarded classes after "#" as one run, in the typed parse of
		// generated Go.
		{Name: "multi-byte input", Src: `rule main = (ws "é" "x" / ws "日本語です" / ws "Ünïcödé" #ignorecase / ws "ß" #ignorecase / ws word / ws num / ws "→" . / ws "«" [^»]* "»" / ws kw / ws -op / ws "#" -([α-ω] [à-ÿ] [0-9]))* ws $$
rule kw = ("αβγ" / "αβδ") [0-9]
rule word = [a-zà-ÿ]+
rule num = [0-9]+ ("," [0-9]+)*
rule ws = [ \u3000\t]*
rule op = "→→" / "←" / "⇒" / "≤" / "≥" / "≠" / "∧" / "∨" / "¬" / "∀" / "∃" / "∈" / "∉" / "⊂" / [α-ω] "′"? / "😀" / "§" [α-ω]?
`, Inputs: append([]string{"", "é", "éx", "é x", "日本語です", "日本語", "ÜNÏCÖDÉ", "ünïcödé ß SS ss", "→é", "→\xff", "→",
			"«a日\xffb»", "«»", "«", "αβγ1 αβδ2", "αβδ", "àbcÿ ab1,2", "\xff", "a\xffb", "\xef\xbf\xbd", "é\xff→x",
			"\u3000\u3000é", "𝄞", "→𝄞", "«𝄞\xf0\x9d»", "x\xe6\x97", "\xc0\xaf",
			"→→ ≤≥≠ ∀∃", "α′β 😀§", "⊂\xff", "≤\u3000⇒", "#αé5 #ωÿ0", "#αé", "#αa5", "#\xff", "§α §", "§\xff"},
			multiByteRuns("é", "x", "→𝄞", "≤")...)},
		{Name: "scan site walked with and without values", Src: `rule main = (-(r) "a" / -(r) "b" / x:r "c" / y:r "d" / z:r "e")* $$
rule r = xs:[ ]* => $xs
`, Inputs: hotRuns("e", "d", "b", "x")},
		{Name: "trivia beside lookaheads", Src: `rule main = (&(ws "x") ws "a" / &(ws "y") ws "b" / ws "c" / ws "d" / ws "f" / &(ws "e") ws "e")* ws $$
rule ws = [ ]*
`, Inputs: hotRuns("e", "f", "a", "b", "z")},
		{Name: "trivia beside negative lookaheads", Src: `rule main = (!(ws "q") ws "a" / !(ws "r") ws "b" / ws "c" / &(ws "p") ws "d" / ws "e")* ws $$
rule ws = [ ]*
`, Inputs: append(hotRuns("e", "d", "b", "q"), " r", strings.Repeat(" ", 20)+"r")},
		{Name: "trivia in the alternative", Src: `package d
type N = node[string]
@start
rule main N = u:unary sp $$ => $u
rule unary N = sign* x:atom => $x
rule sign = sp ("-" / [+~]) / sp "!"
rule atom N = sp d:(([0-9]+) #atomic) => $d
rule sp = [ ]*
`, Inputs: []string{"1", "-1", " - !1", "  ", "", "-", "~+!-1", "x", " -x", "! ", "!x"}},
		{Name: "trivia rule with a value", Src: `rule main = u:unary sp $$
rule unary = sign / atom
rule sign = pre
rule pre = sp ("-" / [+~]) unary
rule atom = sp ([0-9]+ / "(" unary sp ")")
rule sp = [ ]*
`, Inputs: []string{"1", "-1", " -1", "  ", "", "-", "~+-1", "( -1 )", "x"}},
		{Name: "failing action of a trivia rule", Src: `rule main = (fail "a" / fail "b" / "x")* $$
rule fail int = [ ]* => 1 / 0
`, Inputs: []string{"", "x", "a", " b", "z"}},
		{Name: "trivia rules with actions", Src: `rule main = (count "c" / constant "d" / way / ws "e" / "y" fail "a" / "x")* $$
rule way int = ws "f" => 1 / 0
rule fail int = [ ]* => 1 / 0
rule count string = [ ]* => "k" + "l"
rule constant string = [ ]* => "k"
rule ws = [ ]*
`, Inputs: []string{"", "x", "c", " d", "e  e", "x" + strings.Repeat(" ", 20) + "e", "f", " c", "z", "y", "xy a"}},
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
		{Name: "stride records from inside a run", Src: `rule main = (r "!" / r "?" / [ab日é])* $$
rule r = [ab日é]*
`, Inputs: strideRuns("a", "日", "é", "ab日", "aé")},
		{Name: "stride records in a lookahead", Src: `rule main = ([ab日] !(r "!"))* r "?"? $$
rule r = [ab日]*
`, Inputs: strideRuns("a", "日", "ab日")},
		{Name: "stride records from descending starts", Src: `rule main = x:r / [ab日!?]* $$
rule r = [ab日] y:r "?" / x:w "!"
rule w = xs:[ab日]*
`, Inputs: strideRuns("a", "日", "ab日")},
		{Name: "stride records over invalid bytes", Src: `rule main = (r "?" / [^?])* $$
rule r = [^!]*
`, Inputs: append(strideRuns("\xff", "z\xe2\x82", "é\xff"), strings.Repeat("z", 50)+"\xe2\x82", strings.Repeat("\xe2\x82", 45)+"!zzz", strings.Repeat("z\xe2\x82", 30)+"\xf0\x9f\x98")},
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
	strings.Repeat(" ", 20) + "-" + strings.Repeat(" ", 17) + "1" + strings.Repeat(" ", 16) + "*" + strings.Repeat("\t", 30) + "2",
	"1" + strings.Repeat(" ", 40) + "x",
}

// hotRuns are inputs that put a run of spaces around the hot span of scan sites (16) before each
// of the items: as long as it less one, as long, one longer and far longer, each run alone, the
// runs one after another, and a short run then a long one before the same item, so that the skips
// of the failing alternatives before the item walk the site cold, warm it, store and hit records.
func hotRuns(items ...string) []string {
	var ins []string
	for _, it := range items {
		var all strings.Builder
		for _, n := range []int{15, 16, 17, 40} {
			run := strings.Repeat(" ", n) + it
			ins = append(ins, run)
			all.WriteString(run)
		}
		ins = append(ins, all.String(), " "+it+strings.Repeat(" ", 20)+it)
	}
	return ins
}

// strideRuns are inputs with runs of each of the items long enough for walks of a scan site to pass
// several stride positions (16 position units apart) after their hot span: a run of 33 and one of
// 90 repetitions alone, then ended by "!" and by "?", and two runs with a "?" between them, so that
// walks from the positions inside a run take the records of the crossings that the walks before
// them passed, in runs whose characters take one to three units of either position unit.
func strideRuns(items ...string) []string {
	var ins []string
	for _, it := range items {
		for _, n := range []int{33, 90} {
			run := strings.Repeat(it, n)
			ins = append(ins, run, run+"!", run+"?", run+"?"+run+"!")
		}
	}
	return ins
}

// multiByteRuns are inputs that put a run of ideographic spaces (three bytes each) before each of
// the items, of 5, 6, 15, 16, 17, 22, 63, 64 and 65 characters: a run of 6 is 18 bytes, past the
// hot span of scan sites (16) in bytes but not in characters, and a run of 22 is 66 bytes, past the
// hot span of run sites (64) in bytes but not in characters.
func multiByteRuns(items ...string) []string {
	var ins []string
	for _, it := range items {
		var all strings.Builder
		for _, n := range []int{5, 6, 15, 16, 17, 22, 63, 64, 65} {
			run := strings.Repeat("\u3000", n) + it
			ins = append(ins, run)
			all.WriteString(run)
		}
		ins = append(ins, all.String())
	}
	return ins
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

// NestingLimitInputs are inputs of the calculators and the long trivia chain of EqualUnitsCases that
// nest signs, each followed by trivia, from none to past the depth limit (each sign nests at least two
// recursive rules), so that the guard through trivia of the innermost alternative is tested below the
// limit, at it and one past it.
func NestingLimitInputs(limit int) []string {
	var ins []string
	for n := 0; n <= limit/2+1; n++ {
		ins = append(ins, strings.Repeat("- ", n)+"1", strings.Repeat("-", n)+" x", strings.Repeat(" -", n)+" ")
	}
	return ins
}

// TriviaGuardWorkCases are the grammars of the tests of the work of guards through trivia, whose
// parses evaluate a guard over one long run again and again: Input returns the input for the size n.
// The way of a guard ends in a scan rule that builds no value, so the rules are under a discard, where
// a parse that builds a tree has the guards too.
// The characters of the runs are not ASCII, so that a generated parser reads each of them through its
// library.
var TriviaGuardWorkCases = []struct {
	Name, Src string
	Input     func(n int) string
}{
	{"one start, once for each level of a nest", "rule main = -e \"é\" -ws $$\nrule e = \"(\" e? c\nrule c = ws \")\" / !\")\"\nrule ws = [é]*",
		func(n int) string { return strings.Repeat("(", n) + strings.Repeat("é", n) }},
	{"every start of a run", "rule main = -((a / \"é\")*) $$\nrule a = x \"c\"\nrule x = [é]*",
		func(n int) string { return strings.Repeat("é", n) }},
}
