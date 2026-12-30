package codegentest

import (
	"math/rand"
	"strings"
)

// FlagParityCases are grammars on which the optimizations that every route shares act (guards that
// skip alternatives, scans, runs of classes, text predicates, literals around the length compared in
// place and recovery) and memoized rules called both for their values and as value-free twins
// (TwinCases), with inputs at their edges and seeded random ones. The tests that turn an
// optimization off on the Node, recognizer and TypeScript routes compare the parsers with the engine
// on them.
func FlagParityCases() []Case {
	alphabet := append(strings.Split("abcdefghijklmnopqrstuvwxyz0123456789 _é日,!", ""), "\xff")
	cases := []Case{
		{Name: "guards", Src: "rule main = (word / num / ident / -\" \")* $$\nrule word = \"if\" / \"else\" / \"while\" / \"fn\"\nrule num = [0-9]+\nrule ident = [a-z] [a-z0-9_]*\n", Inputs: []string{"if else while fn", "if1 x9", "123 abc", "", "else9", "é"}},
		{Name: "scans", Src: "rule main = word (-[ ]* word)* -.* $$\nrule word = [a-z]+\n", Inputs: []string{"a b c", "abc   def  ", "a  b ~~~ tail", "", "a\xff"}},
		{Name: "class runs", Src: "rule main = (-([a-c] [d-f] [g-h] [0-9]) / -([x-z] [é] [日] \"!\") / -\" \")* $$\n", Inputs: []string{"adg1 xé日!", "adg", "", "adg1adg1"}},
		{Name: "text comparison", Src: "rule main = (x:[a-z]+ #atomic \",\" y:[a-z]+ #atomic {text($x) == text($y)} -\" \"?)* $$\n", Inputs: []string{"a,a", "ab,ab a,a", "a,b", ",", "é,é"}},
		{Name: "text dispatch", Src: "rule main = (x:[a-z]+ #atomic {text($x) == \"if\" || text($x) == \"fn\" || text($x) == \"do\"} -\" \"?)* $$\n", Inputs: []string{"if fn do", "if x", "", "do do"}},
		{Name: "literals", Src: "rule main = (l:lit / -\" \")* $$\nrule lit = \"a\" / \"ab\" / \"abc\" / \"abcd\" / \"abcde\" / \"日本\" / \"日本語日本語\"\n", Inputs: []string{"a ab abc abcd abcde", "abcdefg", "日本 日本語日本語", ""}},
		{Name: "recovery", Src: "rule main = (stmt #recover(skip=(![;] .)* \";\"))* $$\nrule stmt = [a-z]+ \";\" / \"(\" [0-9]+ \")\" \";\"\n", Inputs: []string{"ab;cd;", "a!;b;", "(1);x;", "(;", ""}},
		{Name: "twins of bodies", Src: TwinBodies, Inputs: TwinInputs},
		{Name: "twins of lines", Src: TwinLines, Inputs: TwinInputs},
		{Name: "twins of projections", Src: TwinProjections, Inputs: TwinInputs},
		{Name: "concat fusion", Src: ConcatFusion, Inputs: []string{"", ";;", "a;b;c", "a,b;a,bb;xy", "a;a,;x", "a,b,c;ab,c,d;xyz", "a;b;", "a,b;a;\xff"}},
		{Name: "failing parts of a fused concat", Src: ConcatFailures, Inputs: ConcatFailureInputs()},
	}
	rng := rand.New(rand.NewSource(5))
	for i := range cases {
		for range 60 {
			var b strings.Builder
			for range rng.Intn(12) {
				b.WriteString(alphabet[rng.Intn(len(alphabet))])
			}
			cases[i].Inputs = append(cases[i].Inputs, b.String())
		}
	}
	return cases
}

// ConcatFusion is a grammar whose actions and predicates call concat: with arguments that can be fused,
// nested and with a projected map among them, with a lambda that can fail with division by zero, and
// with an argument that cannot be fused.
const ConcatFusion = `rule main = p:proj ";" q:calc ";" r:pred $$ => concat(list($p), list($q), list($r))
rule proj = first:item rest:(-"," r:item)* => concat(list($first), map($rest, (e) => e.$r))
rule calc = first:item rest:(-"," r:item)* => concat(concat(list(len($first)), map($rest, (e) => 100 / len(e.$r))), list(len($rest)))
rule pred = xs:(c:[a-z])* {len(concat(list(1), map($xs, (e) => e.$c))) > 1} => concat(list(0), $xs)
rule item = [a-z]*
`

// ConcatFailures is a grammar whose actions divide by the length of each word of a list, so that an empty word
// fails the action after the elements before it. The letter that the input begins with selects the action:
// the function of a map that is all of a concat (M), that follows a list (L) and that is inside a nested
// concat (N), which makes a list for each element (E) or maps the list again (I), the function of a filter
// whose list a map reads (F), and an element of a list after a map that has succeeded (T) and after a map of
// a projected capture (P).
const ConcatFailures = `@start
rule main = "M" m / "L" l / "N" n / "E" e / "I" i / "F" f / "T" t / "P" p
rule m = xs:(w:word -",")* $$ => concat(map($xs, (x) => 1 / len(x.$w)))
rule l = xs:(w:word -",")* $$ => concat(list(1, 2), map($xs, (x) => 1 / len(x.$w)), list(3))
rule n = xs:(w:word -",")* $$ => concat(list(0), concat(list(1, 2), map($xs, (x) => 1 / len(x.$w))), list(3))
rule e = xs:(w:word -",")* $$ => concat(map($xs, (x) => concat(list(1), list(1 / len(x.$w)))))
rule i = xs:(w:word -",")* $$ => concat(map($xs, (x) => concat(map($xs, (y) => len(x.$w) / len(y.$w)))))
rule f = xs:(w:word -",")* $$ => concat(map(filter($xs, (x) => 1 / len(x.$w) < 2), (x) => len(x.$w)))
rule t = xs:(w:word -",")* y:word $$ => concat(map($xs, (x) => len(x.$w)), list(1, 1 / len($y)))
rule p = xs:(w:word -",")* y:word $$ => concat(list(1), map($xs, (x) => x.$w), list(1 / len($y)))
rule word = [a-z]*
`

// ConcatFailureInputs returns the inputs of ConcatFailures: for each action, lists without an empty word and
// lists whose first, middle or last word is empty.
func ConcatFailureInputs() []string {
	var out []string
	for _, action := range strings.Split("MLNEIFTP", "") {
		for _, words := range []string{"", "a,", "a,b,", ",", "a,,", "a,b,,", "a,,b,", ",a,b,", "a,b,c,,dd,e,", "a,b,c"} {
			out = append(out, action+words)
		}
	}
	return out
}

// ConcatStops are grammars whose action is a fused concat, for parses that a Memory limit ends while the action
// gathers the elements: a list of a hundred numbers, and a map whose function makes a list for each letter.
// The letters that the first captures take the chunk of pointers that the lists of its action use.
var ConcatStops = struct{ List, Map string }{
	List: "@start\nrule main = xs:(w:[a-z])* $$ => concat(list(len($xs)" + strings.Repeat(", 7", 99) + "))\n",
	Map:  "@start\nrule main = xs:(w:[a-z])* $$ => concat(map($xs, (x) => list(1, x.$w)))\n",
}

// TwinBodies, TwinLines and TwinProjections are grammars whose rule n, memoized, is called at one
// position for its value by two alternatives that fail after it, and then, by the third, from the
// body of a rule with an action (TwinBodies), from an operand line of an Operators Rule with an action
// (TwinLines) or from the element of a projected repetition (TwinProjections), whose calls outside
// captures evaluate value-free twins (Evaluations of Rules in spec/runtime/parsing.md). The twin has
// memo entries of its own, so the third call is no memo hit: a build that called the valued rule
// there would count fewer units and report other Document statistics on TwinInputs.
const (
	TwinBodies = "rule main string = c:(a / b / p) $$ => $c\n" + twinAlternatives +
		"rule p string = n => \"p\"\n" + twinRules
	TwinLines = "rule main string = c:(a / b / e) $$ => $c\n" + twinAlternatives +
		"rule e string = #operators {\n    operand n => \"n\"\n    level { infix left \"+\" => $lhs + $rhs }\n}\n" + twinRules
	TwinProjections = "rule main = c:(a / b / p) $$\n" + twinAlternatives +
		"rule p = xs:(n r:m)* => map($xs, (e) => e.$r)\nrule m = \"\"\n" + twinRules
	twinAlternatives = "rule a string = v:n \"!\" => text($v)\nrule b string = v:n \"?\" => text($v)\n"
	twinRules        = "rule n = [0-9]+ ws\nrule ws = [ ]*\n"
)

// TwinInputs are inputs of TwinBodies, TwinLines and TwinProjections that take each of the three alternatives, and
// inputs on which the parse fails.
var TwinInputs = []string{"12 ", "1", "1!", "2?", "1+2", "", "x", "1 1"}
