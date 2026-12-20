package codegentest

import "strings"

// FastTierCase is a grammar of the tests of the fast tier's predicates, captures and streams (design
// record 098, stage F1), with the inputs to compare the fast tier with the exact tier on, and the
// exact tier with the engine. Exact lists the constructs that keep the Recognize of its start rule exact-only, by their names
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
//   - len, text and nil tests of a rule whose value is converted to a named node type;
//   - len of a list node of a run site's walk that takes a record, which counts the elements of
//     the record;
//   - nil tests in the frames of the iterations of a repetition, each of which starts unset, also
//     of a projected repetition, whose projection a recognizer does not build;
//   - nil tests of captures that matched empty, a list node and an #atomic string node, which are
//     not nil;
//   - a capture set inside a lookahead and read after it;
//   - restores of the captures of an outer frame after nested repetition frames, at a failure that
//     a choice absorbs, and at a mark nested in another;
//   - texts of captures over invalid UTF-8, which hold U+FFFD for each invalid byte, compared with
//     each other and with literals;
//   - len of a list node of a hot one-character scan site, which several alternatives walk from
//     one start, with walks of 15, 16 and 17 characters, walks that take a record and walks of
//     exactly 16 characters that turn a site hot for the longer walks after them;
//   - captures whose value building runs an action, at depth or inline, which the fast tier cannot
//     hold as offsets, and an action outside every capture that a predicate reads, which it skips;
//   - memoized rules that fail after a scan, whose memo entries hold the position where the
//     failure ended, past the scan, as the exact tier's do;
//   - a #stream grammar, whose batch entry point keeps the fast tier;
//   - the constructs outside the subset, which keep the entry point exact-only.
func FastTierCases() []FastTierCase {
	long := strings.Repeat("a", 5000)
	longE := strings.Repeat("é", 2500)
	return []FastTierCase{
		{Case: Case{Name: "memoized failures after a scan", Src: `@start
rule main = (a ";" / a ":" / b ";" / b ":" / c ";" / c ":" / [;: ])* $$
rule a = ws "x"
rule b = ws "y"
rule c = ws "z"
rule ws = [ ]*
`, Inputs: []string{"   ", "   z:", "x;y: z;", "  q", ""}}},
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
		{Case: Case{Name: "nil test in the frame of a projected repetition", Src: `@start
rule main = ps:(a:word ("=" b:word)? {$b == nil || text($b) != text($a)} ";")* $$ => map($ps, (p) => p.$a)
rule word = [a-zé]+
`, Inputs: []string{"x=y;y;", "x=y;", "x=x;", "x;y;", "a=b;b;", "a=b;c=c;", "é=e;é;", ""}}},
		{Case: Case{Name: "nil test of an empty match", Src: `@start
rule main = xs:"a"* {$xs != nil} y:(("b"*) #atomic) {$y != nil} $$
`, Inputs: []string{"", "a", "b", "ab", "aabb", "ba"}}},
		{Case: Case{Name: "capture in a lookahead", Src: `@start
rule main = &(x:word) word ("=" y:word {text($y) == text($x)})? ";" $$
rule word = [a-zé]+
`, Inputs: []string{"ab;", "ab=ab;", "ab=a;", "é=é;", "é=e;", ";", ""}}},
		{Case: Case{Name: "restore after nested repetition frames", Src: `@start
rule main = (a:word ":" (b:word "=" (e:word {text($e) != "q"} "+")* d:word {text($b) != text($d)} ",")* "!" / c:word ":" (word "=" (word "+")* word ",")* ";") {$a == nil || text($a) != "z"} $$
rule word = [a-z]+
`, Inputs: []string{"z:y=x,!", "z:y=x,;", "a:y=x,!", "z:y=q+x,;", "z:y=y,;", "z:y=p+x,y=x,!", "z:y=p+x,y=x,;", "z:;", "z:!", ""}}},
		{Case: Case{Name: "restore at a nested mark", Src: `@start
rule main = (a:word "=" ("+" b:word)? {text($a) == "k" || $b != nil} ";" / word "!")* $$
rule word = [a-z]+
`, Inputs: []string{"k=;", "k=+b;", "x=;", "x=+b;", "k=;x!k=+y;", ""}}},
		{Case: Case{Name: "invalid UTF-8 in a compared capture", Src: `@start
rule main = "<" n:name ">" "</" e:name {text($e) == text($n)} ">" ("!" k:name {text($k) == "\uFFFD" || text($k) == "a"})? $$
rule name = [^<>/!]+
`, Inputs: []string{"<\xff></\uFFFD>", "<\uFFFD></\xff>", "<\xff></\xff>", "<a\xffb></a\uFFFDb>", "<\xff></x>", "<\xc3></\xc3>", "<\xc3></\uFFFD>",
			"<é></\xc3\xa9>", "<\xc3\xa9></\xc3>", "<a></a>!\xff", "<a></a>!\uFFFD", "<a></a>!a", "<a></a>!\xffa", "<a></b>"}}},
		{Case: Case{Name: "len of a list node of a hot scan site", Src: `@start
rule main = (l "q" / l "z" / l "w" / l "v" / m "a" / m "b" / m "c" / "u")* $$
rule l = xs:[x]* {len($xs) >= 20}
rule m = ys:[y]* {len($ys) >= 0}
`, Inputs: []string{"", "u", strings.Repeat("x", 15) + "v", strings.Repeat("x", 16) + "v", strings.Repeat("x", 17) + "w", strings.Repeat("x", 16) + "q",
			strings.Repeat("x", 19) + "v", strings.Repeat("x", 20) + "v", strings.Repeat("x", 21) + "w", strings.Repeat("x", 100) + "v", strings.Repeat("x", 100) + "q",
			strings.Repeat("x", 40) + "vu" + strings.Repeat("x", 40) + "w", strings.Repeat("x", 16) + "vu" + strings.Repeat("x", 30) + "v",
			// Walks of exactly 16 characters turn m's site hot, which the walks of the next
			// iteration show.
			strings.Repeat("y", 16) + "c" + strings.Repeat("y", 20) + "c", strings.Repeat("y", 16) + "b" + strings.Repeat("y", 30) + "a",
			strings.Repeat("y", 15) + "c" + strings.Repeat("y", 20) + "c", strings.Repeat("y", 17) + "c" + strings.Repeat("y", 20) + "b"}}},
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
		{Case: Case{Name: "rule of a named node type", Src: `type N = node[string]
@start
rule main = w:word {len($w) == 2} "," (v:word / "-") {$v == nil || text($v) != text($w)} $$
rule word N = ([a-zé]+) #atomic
`, Inputs: []string{"ab,-", "éa,-", "abc,-", "ab,cd", "ab,ab", "éa,éa", "éa,é", "ab", ""}}},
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
