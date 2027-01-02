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
//   - walks of run sites and skip runs that take records, or stop just before the site keeps any;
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
		// A stream whose element rule is a threshold rule that the stream calls once at each position.
		{Name: "stream of scan elements", Src: `@start
rule main = item* #stream !.
rule item = (&([a-z]* ";") [a-z])* ";"
`, Inputs: []string{"", "a;", "az;", "ab;cd;", "a;b;c;", "abc", "x;yz;", "xy;zw;u;"}},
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
	}
	cases = append(cases, thresholdCases()...)
	cases = append(cases, TakeCases()...)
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

// thresholdCases are grammars whose rule w is a threshold rule (spec/runtime/parsing.md, Threshold
// Entries) that the alternatives of main call from one start, with inputs whose evaluations of w end
// just below, at and past the threshold (16 position units) in characters of one to four bytes: an
// evaluation of 6 three-byte characters is 18 bytes long and not long, and one of 16 is. The edges
// are:
//   - a repetition under an attribute, of characters of each width;
//   - a repetition past the threshold whose only iteration is empty or fails, which is not long;
//   - a repetition inside a lookahead, and one whose rule fails after it;
//   - the skip of a #recover, one that matches without input among them, and the operands and
//     operator parts of an Operators Rule;
//   - rules whose value is the text of their match;
//   - rules that read a variable, whose calls at marked starts and stores count their key, one of
//     them behind a first terminal, where no alternative may be skipped on its guard;
//   - a #stream repetition at the start of a rule that calls no rule, which a stream parses at its
//     top call without entries and any other parse as an ordinary repetition.
func thresholdCases() []Case {
	long := strings.Repeat("a", 20)
	return []Case{
		{Name: "threshold rule, repetition", Src: `rule main = (w "x" / w "y" / w "z")* $$
rule w = (("a" / "é" / "あ" / "😀") @error("a letter"))*
`, Inputs: append(thresholdRuns([]string{"a", "é", "あ", "😀"}, "x", "z", "?"), "", "x", "zzz", "aéあ😀aéあ😀aéあ😀aéあ😀z", "\xffz", "aaaaaaaaaaaaaaaaaa\xffz")},
		{Name: "threshold rule, empty iteration", Src: `rule main = (w "x" / w "y" / w "z")* $$
rule w = "aaaaaaaaaaaaaaaaaa" ("b"? @error("a b"))* / "c" (&"d" @error("a d"))* / "e"+ ("f" @error("an f"))*
`, Inputs: []string{strings.Repeat("a", 18) + "z", strings.Repeat("a", 18) + "bz", strings.Repeat("a", 18) + "?", strings.Repeat("a", 18) + "b?",
			strings.Repeat("a", 18) + "bbz" + strings.Repeat("a", 18) + "z", "cz", "cdz", "c?", strings.Repeat("e", 20) + "z", strings.Repeat("e", 20) + "fz",
			strings.Repeat("e", 20) + "?", strings.Repeat("e", 15) + "fz", strings.Repeat("e", 15) + "z"}},
		{Name: "threshold rule, lookahead and failure", Src: `rule main = (w "x" / w "y" / v "a"* "z" / "a"+ "!")* $$
rule w = ("a" @error("an a"))* "q"+
rule v = &(("a" @error("an a"))* "z")
`, Inputs: thresholdRuns([]string{"a"}, "z", "!", "qx", "qqy", "?")},
		// Text rules, whose bodies run flat without a value where the rules have ends of their own
		// (the setting rule-ends): one that ends with its repetition, and one that can fail after it.
		{Name: "threshold rule, text", Src: `rule main = (w "x" / w "y" / v "x" / v "y" / w "z")* $$
rule w = (("a" @error("an a"))*) #atomic
rule v = (("a" @error("an a"))* "q") #atomic
`, Inputs: thresholdRuns([]string{"a"}, "x", "y", "z", "qx", "qy", "q?", "?")},
		{Name: "threshold rule, recovery", Src: `rule main = (w "x" / w "y" / w "z")* $$
rule w = "q" #recover(skip=[a]+)
`, Inputs: append(thresholdRuns([]string{"a"}, "x", "z", "?"), "qx", "qz", "q?", "qaz")},
		// A skip that matches without input recovers nothing: only one that consumed input is tested.
		{Name: "threshold rule, recovery with a nullable skip", Src: `rule main = (w "x" / w "y" / w "z" / [a-g]* "z")* $$
rule w = "aaaaaaaaaaaaaaaaaaaa" (("b" "q") #recover(skip="c"*)) / "d" "aaaaaaaaaaaaaaaaaaaa" (("b" "q") #recover(skip=[c]*)) / "e" "aaaaaaaaaaaaaaaaaaaa" (("b" "q") #recover(skip="c"?)) / "f" "aaaaaaaaaaaaaaaaaaaa" (("b" "q") #recover(skip="")) / "g" "aaaaaaaaaaaaaaaaaaaa" (("b" "q") #recover(skip=&"z"))
`, Inputs: prefixed([]string{"", "d", "e", "f", "g"}, []string{long + "z", long + "cz", long + "ccy", long + "bz", long + "bqz", long + "?", long + "z" + long + "cx"})},
		{Name: "threshold rule, Operators Rule", Src: `rule main = (e "x" / e "y" / e "z")* $$
rule e = #operators {
    operand [0-9]
    level { infix left "+" / "-" }
    level { prefix "-" }
    level { postfix "!" }
}
`, Inputs: []string{"1z", "1+2z", "1+2+3+4+5+6+7+8z", "1+2+3+4+5+6+7+8+9z", "1+2+3+4+5+6+7+8+9?", "--------1z", "----------------1z", "-----------------1y",
			"1!!!!!!!!!!!!!!z", "1!!!!!!!!!!!!!!!z", "1!!!!!!!!!!!!!!!!?", "1+z", "", "z", "1+2+3+4+5+6+7+8+9z1+2+3+4+5+6+7+8+9y",
			// An operator part is applied before its operand, which fails here.
			strings.Repeat("-", 15) + "z", strings.Repeat("-", 16) + "z", strings.Repeat("-", 17) + "z", strings.Repeat("-", 40) + "z", "1" + strings.Repeat("+", 20)}},
		{Name: "threshold rule, variable", Src: `var s string
rule main = h:head { s := text($h) } ";" (w "x" / w "y" / g "x" / g "y" / { s := "k" } w "z" / { s := "q" } w "!")* $$
rule head = [b-dq]* #atomic
rule w = { s != "q" } ("a" @error("an a"))*
rule g = "k" { s != "q" } ("a" @error("an a"))*
`, Inputs: prefixed([]string{";", "b;", "q;", "bcd;", ";k", "b;k", "q;k"}, thresholdRuns([]string{"a"}, "x", "y", "z", "!", "?"))},
		// Scan rules with an action, called for their value and as value-free twins: an alternative
		// that begins with one is evaluated and not skipped, since its long evaluation stores the
		// entry that the next alternatives take.
		{Name: "threshold rule, trivia with an action", Src: `rule main = (-count "a" / -count "b" / count "c" / count "d" / -constant "e" / constant "f" / way "g" / "x")* $$
rule way = -count "h"
rule count string = [ ]* => "k" + "l"
rule constant string = [ ]* => "k"
`, Inputs: append(thresholdRuns([]string{" "}, "a", "b", "c", "d", "e", "f", "hg", "x", "?"), "", "x")},
		// The walks of ScanBelowMinimumUnits and ScanPastBelowMinimum in a rule with an action, whose
		// entry answers the calls after the first long one.
		{Name: "threshold rule, below the minimum of a scan site", Src: `rule main = r "a" / r "b" / r "c" / r "d" / r "e"
rule r = t:[x] #repeat(100,) => len(text($t))
`, Inputs: []string{"", "x", strings.Repeat("x", 15), strings.Repeat("x", 16), strings.Repeat("x", 20), strings.Repeat("x", 99), strings.Repeat("x", 100) + "e", strings.Repeat("x", 120) + "b"}},
		{Name: "threshold rule, past a walk below the minimum", Src: `rule main = &(xs r "a") "x" / &(xs r "b") "x" / &(xs r "c") "x" / &(xs r "d") "x" / xs r "a" / xs r "b" / xs r "c" / xs r "d" / r "a" / r "b" / r "c" / r "d" / n:r "w" => $n
rule xs = "xxxxxxxxxxxx"
rule r = t:[x] #repeat(20,) => len(text($t))
`, Inputs: []string{strings.Repeat("x", 30) + "w", strings.Repeat("x", 30) + "a", strings.Repeat("x", 40) + "w", strings.Repeat("x", 19) + "w"}},
		{Name: "threshold rule, stream start", Src: `rule main = (([a-c] / "é") ";" @error("an item"))* #stream $$
`, Inputs: []string{"", "a;", "a;b;c;é;a;b;c;é;", strings.Repeat("a;", 7), strings.Repeat("a;", 8), strings.Repeat("é;", 9), strings.Repeat("a;", 30),
			strings.Repeat("a;", 8) + "?", strings.Repeat("a;", 30) + "a", "a"}},
		// The top call keeps no entry, and the repetition inside its element stops after the stream has
		// dropped the input from the start of the parse on.
		{Name: "threshold rule, stream start with a repetition inside", Src: `rule main = (([a-c] / "é")+ ";" @error("an item"))* #stream $$
`, Inputs: []string{"", "ab;", strings.Repeat("ab;", 5), strings.Repeat("ab;", 6), strings.Repeat("éa;", 9), strings.Repeat("é;", 40),
			strings.Repeat("ab;", 6) + "?", strings.Repeat("a", 20) + ";b;" + strings.Repeat("é", 20) + ";"}},
		// The alternatives of an element call w at one start, so its entries answer calls inside a
		// stream. An evaluation below the threshold stores none, and under threshold-store-all it
		// does, so the stream units of that control differ from the default ones
		// (TestStreamUnitsOfTheStoreAllControl).
		{Name: "threshold rule, stream elements", Src: `@start
rule main = item* #stream $$
rule item = w "x" / w "y" / w ";"
rule w = ("a" @error("an a"))*
`, Inputs: append(thresholdRuns([]string{"a"}, "x", ";", "?"), "", "aa;aay;", strings.Repeat("aaa;", 20))},
	}
}

// thresholdRuns are inputs that put a run of each of the units before each of the items, of 0, 1, 5,
// 6, 15, 16, 17 and 40 units, each run alone and the runs one after another.
func thresholdRuns(units []string, items ...string) []string {
	var ins []string
	for _, u := range units {
		for _, it := range items {
			var all strings.Builder
			for _, n := range []int{0, 1, 5, 6, 15, 16, 17, 40} {
				run := strings.Repeat(u, n) + it
				ins = append(ins, run)
				all.WriteString(run)
			}
			ins = append(ins, all.String())
		}
	}
	return ins
}

// prefixed returns each of the inputs after each of the heads.
func prefixed(heads, inputs []string) []string {
	var ins []string
	for _, h := range heads {
		for _, in := range inputs {
			ins = append(ins, h+in)
		}
	}
	return ins
}
