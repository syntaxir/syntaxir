package codegentest

import "strings"

// FrameLiveCases are grammars whose capture frames stay live across calls on the paths where a frame
// given back too early would be read later: the carry of an Operators Rule activation and the
// operator parts that fail, the growth of left recursion, recovery, and actions that read their
// captures after the calls that took and gave back frames of their own. The parsers built against
// LibFramePoison fail on such a read.
func FrameLiveCases() []Case {
	return []Case{
		{Name: "operators carry and failed parts", Src: `type B = { L _; Op _; R _ }
@start
rule main = e $$
rule e = #operators {
    operand atom
    level add { infix left o:"+" => B{L: $lhs, Op: $o, R: $rhs} }
    level mul { infix left o:"*" => B{L: $lhs, Op: $o, R: $rhs} }
    level pow { infix right o:"**" => B{L: $lhs, Op: $o, R: $rhs} }
    level neg { prefix "-" }
}
rule atom = num / group
rule num = [0-9]+ #atomic
rule group = "(" x:e ")" => $x
`, Inputs: []string{"", "1", "-1+-2+3", "1*2**3", "1**2*3", "2*-3+4", "(1+2)*-(3)", "1+", "1**", "-", "1*+2"}},
		{Name: "left recursion growth", Src: `type Bin = { L _; Op string; R _ }
rule main = s:sum $$ => $s
rule sum = add / term
rule add = l:sum o:("+" / "-") r:term => Bin{L: $l, Op: text($o), R: $r}
rule term = mul / atom
rule mul = l:term o:"*" r:atom => Bin{L: $l, Op: text($o), R: $r}
rule atom = num / group
rule num = [0-9]+ #atomic
rule group = "(" s:sum ")" => $s
`, Inputs: []string{"", "1", "1+2", "1+2*3-4", "(1+2)*3", "1*(2-3)*4+5", "1+", "(1", "1*2*"}},
		{Name: "recovery", Src: `type S = { N _; V _ }
rule main = (s:stmt #recover(skip=(![;] .)* ";") -" "*)* $$
rule stmt = n:name "=" v:list ";" {text($n) != "x"} => S{N: $n, V: $v}
rule list = l:list "," x:atom / x:atom
rule atom = d:[0-9]+ #atomic / n:name
rule name = [a-z]+ #atomic
`, Inputs: []string{"", "a=1;", "a=1,b,c; x=2; b=;c=3;", "a=(;b=1;", "=1;", "a=1", "x=1;x=2;y=3,4;"}},
		{Name: "actions read captures after calls", Src: `type P = { A string; B string; N int }
rule main = xs:(p:pair -" "*)* $$ => map($xs, (x) => x.$p)
rule pair = a:word "=" b:word ("!" word)? => P{A: $a, B: $b, N: len($a) + len($b)}
rule word string = w:[a-z]+ #atomic => text($w)
`, Inputs: []string{"", "a=b", "ab=cd ef=g!h", "a=", "a=b=c", "abc=d!e f=g"}},
	}
}

// FrameLiveMissingCases are grammars of FrameLiveCases's kind that insert missing tokens, inside left
// recursion and before the actions that read the captures.
func FrameLiveMissingCases() []Case {
	return []Case{
		{Name: "missing tokens", Src: `type P = { K _; V _ }
type Add = { L _; R _ }
rule main = pair* $$
rule pair = k:key "=" v:sum ";" #missing => P{K: $k, V: $v}
rule key = [a-z]+ #atomic
rule sum = add / num
rule add = l:sum "+" r:num => Add{L: $l, R: $r}
rule num = [0-9]+ #atomic
`, Inputs: []string{"", "a=1;", "a=1", "a=1+2b=3;", "a=1+2;b=3", "a=+;", "a=1+2+3"}},
	}
}

// FrameLiveStreamCases are #stream grammars whose elements call rules that take and give back frames,
// with left recursion and recovery, so that a commit gives back frames beside the calls that do.
func FrameLiveStreamCases() []Case {
	return []Case{
		{Name: "stream with calls", Src: `type Rec = { K _; V _ }
type Add = { L _; R _ }
rule main = ^^ header items:record* #stream $$
rule header = "#records\n"
rule record = ^ r:entry #recover(skip=[^\n]* "\n")
rule entry = k:key "=" v:sum "\n" => Rec{K: $k, V: $v}
rule key = [a-z]+ #atomic
rule sum = add / num
rule add = l:sum "+" r:num => Add{L: $l, R: $r}
rule num = [0-9]+ #atomic
`, Inputs: []string{"#records\n", "#records\na=1\nbc=2+3\n", "#records\nx\nb=1+2+3\n", "#records\n" + strings.Repeat("ab=1+2\nz\n", 40), "#records\na=1"}},
	}
}
