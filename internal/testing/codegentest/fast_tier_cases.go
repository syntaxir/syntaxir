package codegentest

import "strings"

// FastTierCase is a grammar of the tests of the fast tier's predicates, captures and streams (design
// record 098, stage F1), with the inputs to compare the fast tier with the exact tier and the engine
// on. Exact lists the constructs that keep the Recognize of its start rule exact-only, by their names
// in the analysis of the subset (internal/middleend/fastsubset, Construct), each once; none for an
// entry point that gets the fast tier.
type FastTierCase struct {
	Case
	Exact []string
}

// The names of the constructs of FastTierCase.Exact.
const (
	fastPredicate = "predicate outside the in-place fragment"
	fastBinding   = "binding"
	fastVariable  = "variable"
	fastCut       = "#cut"
	fastMissing   = "#missing"
	fastLeft      = "left recursion"
	fastOperators = "Operators Rule"
)

// FastTierCases returns the grammars of the fast tier's stage F1. They cover:
//   - predicates of the in-place fragment: texts, lengths of string nodes and list nodes, nil
//     tests, literal sets, integer arithmetic and comparisons;
//   - a false predicate that a construct absorbs while the parse succeeds, so that the restore of
//     capture offsets shows on an accepted input;
//   - texts longer than 4096 bytes, for the check after a sized event;
//   - len under CodePoints, where a string node's length leaves out its continuation bytes;
//   - len of a captured sequence, of a call of a rule whose body is a sequence, and of an #atomic
//     sequence, which give 2, 2 and 5 on "abcde" split as "ab" "cde": only the last is in place;
//   - len of a list node that a rule returns, whose iterations its caller does not count;
//   - len of a list node of a run site's walk that takes a record, which counts the elements of
//     the record;
//   - nil tests in the frames of the iterations of a repetition, each of which starts unset;
//   - captures whose value building runs an action, at depth or inline, which the fast tier cannot
//     hold as offsets, and an action outside every capture that a predicate reads, which it skips;
//   - a #stream grammar, whose batch entry point keeps the fast tier;
//   - the constructs outside the subset, which keep the entry point exact-only.
func FastTierCases() []FastTierCase {
	long := strings.Repeat("a", 5000)
	longE := strings.Repeat("é", 2500)
	return []FastTierCase{
		{Case: Case{Name: "end tag match", Src: `@start
rule main = "<" n:name ">" "</" e:name {text($e) == text($n)} ">" $$
rule name = [a-zA-Zé]+
`, Inputs: []string{"<a></a>", "<a></b>", "<a></A>", "<ab></a>", "<a></ab>", "<é></é>", "<é></e>", "<éa></éb>", "",
			"<" + long + "></" + long + ">", "<" + long + "></" + long + "b>", "<" + longE + "></" + longE + ">", "<" + longE + "></" + longE[:len(longE)-2] + "e>"}}},
		{Case: Case{Name: "absorbed false comparison", Src: `@start
rule main = (a:word "=" b:word {text($a) == text($b)} ";")? (word ("=" word)?)? {$a == nil || text($a) == "ok"} $$
rule word = [a-zé]+
`, Inputs: []string{"ab", "ab=cd", "ok=ok;", "ab=ab;", "ok=ok;x", "é=é;", "é=e", "ok=ko", "", "=", ";"}}},
		{Case: Case{Name: "absorbed in a loop and a choice", Src: `@start
rule main = (p:pair / w:word ";" {$w != nil})* $$
rule pair = a:word "=" b:word {text($a) != text($b)} ";"
rule word = [a-zé]+
`, Inputs: []string{"a=b;", "a=a;", "a=b;a=a;", "é=e;é;", "x;", "a=b;c=c;d=e;", "", "a=", "a"}}},
		{Case: Case{Name: "nil test in the frames of a repetition", Src: `@start
rule main = ps:(a:word ("=" b:word)? {$b == nil || text($b) != text($a)} ";")* $$
rule word = [a-zé]+
`, Inputs: []string{"x=z;z;", "x=y;", "x=x;", "x;y;", "x=y;z=z;", "é=e;é;", "", "x="}}},
		{Case: Case{Name: "len of a list node of a hot run site", Src: `@start
rule main = (l "y" / "x" l "z" / "xx" l "w" / "xxx" l "v" / "u")* $$
rule l = xs:x* {len($xs) >= 20}
rule x = "x"
`, Inputs: []string{"xxz", "u", "", strings.Repeat("x", 22) + "v", strings.Repeat("x", 23) + "v", strings.Repeat("x", 100) + "v",
			strings.Repeat("x", 100) + "w", strings.Repeat("x", 100) + "y", strings.Repeat("x", 100) + "vu" + strings.Repeat("x", 90) + "w"}}},
		{Case: Case{Name: "len of a string node under CodePoints", Src: `@start
rule main = w:word {len($w) == 3} ("," v:word {len($v) >= 2})* $$
rule word = ([a-zé]+) #atomic
`, Inputs: []string{"abc", "éab", "ééé", "ab", "éa", "abcd", "abc,abc", "abc,éé", "éab,ab", "abc,é", "abc,éa", "ééé,a", ""}}},
		{Case: Case{Name: "len of a list node of a rule", Src: `@start
rule main = w:word {len($w) == 3} $$
rule word = [a-zé]+
`, Inputs: []string{"abc", "éab", "ab", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "len of a list node", Src: `@start
rule main = xs:"a"* ys:("b" / "é")* {len($xs) % 2 == 0 && len($ys) == len($xs) / 2} $$
`, Inputs: []string{"", "aa", "aab", "aaé", "aaaab", "aaaabé", "a", "ab", "aaaaéé", "b"}}},
		{Case: Case{Name: "len of an atomic sequence", Src: `@start
rule main = x:(("ab" "cde") #atomic) {len($x) == 5} $$
`, Inputs: []string{"abcde", "abcd", ""}}},
		{Case: Case{Name: "len of a string node through calls", Src: `@start
rule main = x:a {len($x) == 2} y:c {len($y) == 1} $$
rule a = b
rule b = ("x" "é") #atomic
rule c = "z"
`, Inputs: []string{"xéz", "xz", "xé", ""}}},
		{Case: Case{Name: "len of a captured sequence", Src: `@start
rule main = x:("ab" "cde") {len($x) == 2} $$
`, Inputs: []string{"abcde", "abcd", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "len of a call of a sequence rule", Src: `@start
rule main = x:s {len($x) == 2} $$
rule s = "ab" "cde"
`, Inputs: []string{"abcde", "abcd", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "literal set", Src: `@start
rule main = "<?" t:name {text($t) != "xml" && text($t) != "xmL" && text($t) != "XML"} " " ("y" / n:name {text($n) == "a" || text($n) == "bc" || text($n) == "é"}) "?>" $$
rule name = [a-zA-Zé]+
`, Inputs: []string{"<?xml y?>", "<?xmL y?>", "<?XML y?>", "<?Xml y?>", "<?xmlx y?>", "<?xm y?>", "<?x y?>", "<?é a?>", "<?é bc?>", "<?é é?>", "<?é b?>", "<?é bcd?>", "<?" + long + " y?>"}}},
		{Case: Case{Name: "integer arithmetic", Src: `@start
rule main = xs:"a"* ys:"b"* {len($xs) * 2 - 1 < len($ys) + 3 && -len($xs) <= 0 && len($ys) / 2 >= 1 && !(len($xs) > 3)} $$
`, Inputs: []string{"bb", "abb", "aabbb", "aaabbbbb", "aaaabbbbbbbbb", "b", "", "aaab"}}},
		{Case: Case{Name: "capture with an action at depth", Src: `@start
rule main = x:outer {text($x) == "ab"} $$
rule outer = inner
rule inner = s:"ab" => $s
`, Inputs: []string{"ab", "a", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "capture with an inline action", Src: `@start
rule main = x:(s:"ab" => $s) {text($x) == "ab"} $$
`, Inputs: []string{"ab", "a", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "action outside the captures read", Src: `@start
rule main = x:word {text($x) != "no"} r:other $$ => $r
rule other = s:"!" => $s
rule word = [a-z]+
`, Inputs: []string{"ab!", "no!", "ab", ""}}},
		{Case: Case{Name: "stream batch entry", Src: `@start
rule main = rs:rec* #stream $$ => $rs
rule rec = !$$ w:[a-zé]* {len($w) < 4} "\n"
`, Inputs: []string{"", "\n", "ab\n", "abc\nééé\n", "abcd\n", "ab\nabcd\n", "ab", "éééé\n"}}},
		{Case: Case{Name: "predicate outside the fragment", Src: `@start
rule main = x:word {text($x) + "a" == "aba"} $$
rule word = [a-z]+
`, Inputs: []string{"ab", "a", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "division by a capture", Src: `@start
rule main = x:"a"* {len($x) / len($x) == 1} $$
`, Inputs: []string{"a", ""}}, Exact: []string{fastPredicate}},
		{Case: Case{Name: "binding", Src: `var n int
@start
rule main = {n := 1} x:"a" {n == 1} $$
`, Inputs: []string{"a", ""}}, Exact: []string{fastBinding, fastVariable, fastPredicate}},
		{Case: Case{Name: "cut", Src: `@start
rule main = "a" #cut x:"b" {text($x) == "b"} $$ / "c" $$
`, Inputs: []string{"ab", "c", "a"}}, Exact: []string{fastCut}},
		{Case: Case{Name: "missing literal", Src: `@start
rule main = x:"a" {text($x) == "a"} semi $$
rule semi = ";" #missing
`, Inputs: []string{"a;", "a"}}, Exact: []string{fastMissing}},
		{Case: Case{Name: "left recursion", Src: CalcLR, Inputs: calcInputs}, Exact: []string{fastLeft}},
		{Case: Case{Name: "Operators Rule", Src: CalcOps, Inputs: calcInputs}, Exact: []string{fastOperators}},
	}
}
