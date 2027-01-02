package codegentest

import (
	"slices"
	"strings"
)

// FastTierCase is a grammar of the tests of the fast tier's predicates, captures, streams and left
// recursion (design record 098, stages F1 and F2), with the inputs to compare the fast tier with the
// exact tier on, and the exact tier with the engine. Exact lists the constructs that keep the
// Recognize of its start rule exact-only, by their names in the analysis of the subset
// (internal/middleend/fastsubset, Construct), each once; none for an entry point that gets the fast
// tier.
type FastTierCase struct {
	Case
	Exact []string
	// Depths are Depth limits under which both tiers also decide each input.
	Depths []int
	// BeyondOracle are the inputs of the case that the reference evaluator (examinedref) cannot
	// evaluate within its bound.
	BeyondOracle []BeyondOracle
}

// BeyondOracle is an input of a case beyond the reference evaluator, with the result that the
// grammar gives for it: whether the start rule matches, and where the match ends, in code points.
// Why says why the evaluator does not reach it.
type BeyondOracle struct {
	Input   string
	Matched bool
	End     int
	Why     string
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

// ThresholdFastCase returns the case of threshold rules of FastTierCases.
func ThresholdFastCase() FastTierCase {
	in := []string{"", "x", "#", "#x", "\"", "\"\"?", "0", "0!1", "abcdefghijklmnop!", "abcdefghijklmnop?", "abcdefghijklmnop1!abcdefghijklmnop1?abcdefghijklmnop1."}
	for _, n := range []int{1, 7, 8, 14, 15, 16, 17, 33, 70} {
		a, e, d := strings.Repeat("a", n), strings.Repeat("é", n), strings.Repeat("7", n)
		in = append(in, "#"+a+";", "#"+a+":#"+e+":", "#"+a+".#"+e+".", "#"+a+",", "#"+e+"a,#"+a+"é;", "#"+a, "#"+e+"?",
			"\""+a+"\"!", "\""+e+"\"?", "\""+a+"\\\""+e+"\".", "\""+a, "\""+e+"\\",
			d+"!", d+"?", d+".", "("+a+">", "("+e+">", "("+a+"<("+a+"]", "("+e+"]", "("+a, "abcdefghijklmnop"+d+"?", "abcdefghijklmnop"+d+".")
	}
	return FastTierCase{Case: Case{Name: "threshold entries", Src: `@start
rule main = ("#" (i ";" / i ":" / &i i "." / i "," / i "?") / s "!" / s "?" / s "." / d "!" / d "?" / d "." / b "1" / b "]" / b / g "!" / g "?" / f "!" / f "?" / f ".")* $$
rule i = t:[a-zé]+ => $t
rule s = "\"" t:([^"\\] / "\\" .)* "\"" => $t
rule d = t:[0-9]* &[!?.] => $t
rule b = "(" c ">"? "]"? "<"?
rule c = t:([a-z] / "é")+ => $t
rule f = "abcdefghijklmnop" t:[0-9]* => $t
rule g = "abcdefghijklmnop" t:([0-9] / "é")+ => $t
`, Inputs: in}}
}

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
//   - memoized rules that fail after a scan, past which the next alternative must not begin;
//   - calls that fail after they consumed input, as the last of a memoized rule's body, after which the
//     next alternative begins at its own position, and in rules on a cycle of calls, which leave the
//     nesting count that they entered;
//   - calls of rules that only scan a class, before a character that is no member, in ASCII and past
//     it, before a member, in walks around the hot span and at the end of the input;
//   - scan loops that take runs of ASCII characters at once, of classes with many and with few of them, with
//     and without characters past ASCII, with runs below, at and past the hot span, at sites that turn hot;
//   - alternatives that a guard skips and that would call memoized rules in a chain, with a plain rule
//     between two of them, so that the first, second and third skip at one position record, look up
//     and store their calls;
//   - the same inside a lookahead and after it, so that a skipped call outside finds an entry that was
//     stored inside, which does not answer it;
//   - calls that never fail as an alternative, or as the operand of a negative lookahead, so that no
//     input reaches the alternatives or the elements after them, which scan and test on their own;
//   - rules that one call calls, among them rules that never fail or never match, in choices, options,
//     sequences and lookaheads, rules on cycles of calls, rules that ignore case, a memoized rule and the
//     start rule, so that what no path reaches leaves no local that nothing reads;
//   - threshold rules, which call no rule and whose long evaluations are stored: called again at one start by
//     other alternatives and inside a lookahead, with walks around the threshold in bytes and in characters,
//     with failures after a long walk, with a repetition that matched nothing far from the start, and called by
//     one call only, whose caller is called again;
//   - a #stream grammar, whose batch entry point keeps the fast tier;
//   - the constructs outside the subset, which keep the entry point exact-only.
//
// FastGrowthCases holds those of left recursion.
func FastTierCases() []FastTierCase {
	long := strings.Repeat("a", 5000)
	longE := strings.Repeat("é", 2500)
	return []FastTierCase{
		ThresholdFastCase(),
		{Case: Case{Name: "memoized failures after a scan", Src: `@start
rule main = (a ";" / a ":" / b ";" / b ":" / c ";" / c ":" / [;: ])* $$
rule a = ws "x"
rule b = ws "y"
rule c = ws "z"
rule ws = [ ]*
`, Inputs: []string{"   ", "   z:", "x;y: z;", "  q", ""}}},
		{Case: Case{Name: "failed calls", Src: `@start
rule main = (a ";" / a ":" / b ";" / b ":" / n ";" / n "." / [-;:.()xyz])* $$
rule a = "-" c
rule b = "-" "-" c
rule c = "x" "y"
rule n = "(" n ")" / "z"
`, Inputs: []string{"", "-x", "-xz", "-xy;", "-xy.", "--x:", "--xy:-x--x", "((z", "((z))", "((z));", "(((z))((z;", "((((((x"}}},
		{Case: Case{Name: "empty scans", Src: `@start
rule main = (w "x" / w "y" / "(" t ";" / "[" t t ";" / "é")* w $$
rule w = [ ]*
rule t = [^;]*
`, Inputs: []string{"", " ", "x", " x", "  y x", "xyxy ", "(;", "(a;", "(é;", "(\xff;", "[;", "[é;", "[a;x(;", "(", "[a",
			strings.Repeat(" ", 15) + "yx", strings.Repeat(" ", 16) + "yx", strings.Repeat(" ", 40) + "y", "(" + strings.Repeat("b", 40) + ";"}}},
		{Case: Case{Name: "characters read as bytes", Src: `@start
rule main = (n / w / c / "<" m ">")* $$
rule n = [0-9]+ ("." [0-9]+)?
rule w = [a-z] [a-z0-9_]* "!"?
rule c = "(" ([+\-] "x" / [*/] "y" / [%] / [^()] "z") ")"
rule m = &[a-z] [^>0-9] !["] [0-9]? [^<>]*
`, Inputs: []string{"", "0", "12.5", "12.", "12.é", "é", "a", "a_9!", "aé", "a\xff", "!", "(+x)", "(-x)", "(*y)", "(/y)", "(%)", "(+)", "(", "(é",
			"(éz)", "(\xffz)", "(\xc1\xa1z)", "(az)", "(a)", "()", "<a>", "<a7>", "<a7é>", "<é>", "<a\">", "<a", "<", "<\x80>", "<a\x80>",
			strings.Repeat("7", 40) + "." + strings.Repeat("8", 16), strings.Repeat("a", 40) + "é", "<b" + strings.Repeat("é", 40) + ">"}}},
		{Case: Case{Name: "stretches of scan loops", Src: `@start
rule main = ("=" s ";" / "=" s ":" / "=" s "." / "<" t ";" / "<" t ":" / "<" t "." / "(" u ";" / "(" u ":" / "(" u "."
	/ "#" v ";" / "#" v ":" / "#" v "." / "'" q "'" / "\"" r "\"" / "+" w ";" / "+" w ".")* $$
rule s = [^;:.<>]*
rule t = [a-zé]*
rule u = [a-zA-Z]*
rule v = [0-9]*
rule q = ([^'!]+ / "!" e)*
rule r = ([a-zé]+ / "!" e)*
rule e = [a-z'"] / "(" e ")"
rule w = [0-9é]*
`, Inputs: []string{"", "=;", "=ab.", "=aéb.", "=\xff.", "<ab.", "<aéb.", "<aöb.", "<é\x80.", "(ab.", "(aéb.", "#12.", "#1é.", "'ab!'é!xc'", "'a\xffb", "'é",
			"=" + strings.Repeat("a", 14) + ".=" + strings.Repeat("a", 15) + ".=" + strings.Repeat("a", 16) + ".=" + strings.Repeat("a", 17) + ".",
			strings.Repeat("="+strings.Repeat("a", 40)+".", 4), strings.Repeat("="+strings.Repeat("aé", 12)+".", 4), strings.Repeat("="+strings.Repeat("é", 20)+".", 4),
			strings.Repeat("<"+strings.Repeat("b", 40)+".", 4), strings.Repeat("<"+strings.Repeat("bé", 12)+".", 4), "<" + strings.Repeat("b", 20) + "ö.",
			strings.Repeat("("+strings.Repeat("c", 40)+".", 4), "(" + strings.Repeat("c", 20) + "é.",
			strings.Repeat("#"+strings.Repeat("7", 40)+".", 4), "#" + strings.Repeat("7", 16) + ".#" + strings.Repeat("7", 17) + ".", "#" + strings.Repeat("7", 20) + "é.",
			"'" + strings.Repeat("d", 300) + "!'" + strings.Repeat("é", 30) + strings.Repeat("d", 30) + "'",
			"\"abéc!xd\"", "\"aöb\"", "\"é\xffb\"", "+12é3.", strings.Repeat("+"+strings.Repeat("7", 20)+"é"+strings.Repeat("8", 20)+".", 3), "+" + strings.Repeat("7", 20) + "ö.",
			"\"" + strings.Repeat("d", 300) + "!(a)" + strings.Repeat("é", 30) + "\""}}},
		{Case: Case{Name: "rules called once", Src: `@start
rule main = (a "!" / "-" !b "x" / "[" c "]" / "<" l ">" / n)* $$
rule a = "a" d? "b"*
rule d = "d" e ";" / "d" [0-9]+
rule e = [a-z]* ":" [0-9]*
rule b = "xx" f
rule f = "y" / "z" "w"
rule c = (g ",")* g?
rule g = "g" h
rule h = [a-z]* ("." [0-9]+)?
rule l = " "* ("#" [^>]*)?
rule n = "(" o ")"
rule o = n / "q" r
rule r = "r"? s*
rule s = "s" ("," o)?
`, Inputs: []string{"", "a!", "ad!", "ad7!", "ad7bb!", "adxy:12;b!", "adxy:12!", "adxy;!", "ad:;!", "-x", "-xxy", "-xxz", "-xxzw", "-xxx", "[]", "[g]",
			"[g,]", "[gab.5,g.7]", "[gab.,g]", "[g.é]", "<>", "<  >", "< #é>", "<#", "(q)", "((q))", "(((q", "(qr)", "(qss,q)", "(qs,(qrs))", "((q)", "((((((((q))))))))",
			"[g" + strings.Repeat("a", 40) + ".5,g" + strings.Repeat("b", 15) + ",gb]", "ad" + strings.Repeat("8", 40) + "!ad9!", "<" + strings.Repeat(" ", 20) + "><" + strings.Repeat(" ", 3) + ">"}}},
		{Case: Case{Name: "a rule called once that never fails, in a choice", Src: `@start
rule main = ("(" b ")")* $$
rule b = m / [ab]+ "c"
rule m = "x"?
`, Inputs: []string{"", "a", "x", "()", "(a)", "(ab)", "(abc)", "(x)", "(b)", "(d)", "( )", "( a)", "(é)", "(\xff)", "(aac)", "(q)"}}},
		{Case: Case{Name: "a rule called once that never matches", Src: `@start
rule main = ("(" b ")" / "a")* $$
rule b = m [ab]+ "c" / "d"
rule m = !w "a"
rule w = [ ]*
`, Inputs: []string{"", "a", "x", "()", "(a)", "(ab)", "(abc)", "(x)", "(b)", "(d)", "( )", "( a)", "(é)", "(\xff)", "(aac)", "(q)"}}},
		{Case: Case{Name: "rules called once that never fail, in an option and in lookaheads", Src: `@start
rule main = ("(" b ")" / "a")* $$
rule b = !m [ab]+ "c" / k? "d" / &j [a-z]*
rule m = "x"*
rule k = "q"?
rule j = "z"? "y"?
`, Inputs: []string{"", "a", "x", "()", "(a)", "(ab)", "(abc)", "(x)", "(b)", "(d)", "( )", "( a)", "(é)", "(\xff)", "(aac)", "(q)", "(qd)"}}},
		{Case: Case{Name: "a rule called once whose captures have the names of the printer", Src: `@start
rule main = ("(" b ")" / "a")* $$
rule b = run:k n:k left:k {text($run) != text($n) && text($left) != "c"} fail:m matched:m {text($fail) != text($matched)}
rule k = (([abc]) #atomic)
rule m = (([a-zé]) #atomic)
`, Inputs: []string{"", "a", "x", "()", "(a)", "(ab)", "(abc)", "(x)", "(b)", "(d)", "( )", "( a)", "(é)", "(\xff)", "(aac)", "(q)", "(abaxy)", "(abcxy)", "(aaaxy)", "(abaxx)", "(abaéx)", "(abaéé)"}}},
		{Case: Case{Name: "rules called once on cycles of calls", Src: `@start
rule main = ("<" p ">" / o "!" / o "?")* $$
rule p = q
rule q = "(" r? ")" / [0-9]+
rule r = s ("," [a-zé]*)?
rule s = o
rule o = "[" t "]" / "x"
rule t = q / o
`, Inputs: []string{"", "<()>", "<(x)>", "<([x]," + strings.Repeat("a", 40) + ")>", "[[[x]]]?", "[[()]]!", "[[" + strings.Repeat("[", 9) + "x" + strings.Repeat("]", 9) + "]]?", "<(x,aéa)>", "<(x"}}, Depths: []int{1, 2, 3, 4, 6, 9}},
		{Case: Case{Name: "rules called once that ignore case", Src: `@start
rule main = (k [a-z]* ";" / j)* $$
rule k = ("select" / "k"i) #ignorecase
rule j = "from"i [A-Za-z]* "."
`, Inputs: []string{"", "SeLectab;", "K;", "\u212a;", "kſ;", "FROMabc.", "fromé.", "From" + strings.Repeat("Z", 40) + "."}}},
		{Case: Case{Name: "an optional rule of arguments called once", Src: `@start
rule main = "f(" args? ")" $$
rule args = (e ("," e)*)?
rule e = [a-z]+
`, Inputs: []string{"f()", "f(a,b)", "f(a", ""}}},
		{Case: Case{Name: "an optional rule of a sign called once", Src: `@start
rule main = (sign? num ";")* $$
rule sign = "-"?
rule num = [0-9]+
`, Inputs: []string{"", "1;", "-1;", "--1;"}}},
		{Case: Case{Name: "an alternative after a rule called once that never fails", Src: `@start
rule main = "{" (items / other) "}" $$
rule items = (e ";")*
rule e = [a-z]+
rule other = e "=" e
`, Inputs: []string{"{}", "{a;b;}", "{a=b}"}}},
		{Case: Case{Name: "a rule called once that never fails, in a sequence", Src: `@start
rule main = (sign num ";" / num "!")* $$
rule sign = "-"?
rule num = [0-9]+
`, Inputs: []string{"", "1;", "-1;", "--1;", "1!"}}},
		{Case: Case{Name: "a memoized rule that one reached call calls", Src: `@start
rule main = (w / a "!")* "-" a ";" $$
rule w = [ ]*
rule a = "x" b "y"
rule b = "z" / "w"
`, Inputs: []string{"", "-xzy;", "  -xwy;", "xzy!-xzy;", "-xy;", "-xzy", "-xzy;é"}}},
		{Case: Case{Name: "rules called once with one outcome, in lookaheads and choices", Src: `@start
rule main = (!n "a" / "b" !f "c" / "d" &n "e" / f / "g" (n / "h") / [a-gxy!])* $$
rule n = "x"? "y"?
rule f = !o "z"
rule o = "x"? "y"? "z"?
`, Inputs: []string{"", "a", "bc", "b", "de", "dxye", "dxy", "z", "xz", "gh", "gxy", "g", "abc!"}}},
		{Case: Case{Name: "a leader whose step no path reaches", Src: `@start
rule main = ("<" a ">")* $$
rule a = e / a "+" "x"
rule e = "x"? "y"?
`, Inputs: []string{"", "<>", "<x>", "<xy+x>", "<+x>", "<z>", "<x"}}},
		{Case: Case{Name: "a start rule that one call calls, of a rule with two calls", Src: `@start
rule main = "(" a ")" / "[" a "]" / "x"
rule a = "-" main
`, Inputs: []string{"", "x", "(-x)", "[-(-x)]", "[-(-x]", "(-[-", "(x)"}}},
		{Case: Case{Name: "a start rule that calls itself once", Src: `@start
rule main = "(" main ")" / m
rule m = "x" [0-9]*
`, Inputs: []string{"", "x", "x12", "(x)", "(((x3)))", "((x)", "(x))", "((("}}},
		{Case: Case{Name: "skipped calls of memoized rules", Src: `@start
rule main = (p "!" / d / p "?" / s / p "." / q "," / s / q ";" / s)* $$
rule p = o "a"
rule o = q "b"
rule q = "x" e
rule e = [y]*
rule d = [0-4]
rule s = [5-9]
`, Inputs: []string{"", "7", "3", "1789", "xba!", "xyba?7", "xba.9", "x,", "xy;8x;", "9x", "77777xyyba."}}},
		{Case: Case{Name: "skipped calls inside and outside a lookahead", Src: `@start
rule main = (&(p "!" / p "?" / p ";" / [0-9]) [0-9] "z" / p "." / p "," / p ":" / [0-9])* $$
rule p = o "a"
rule o = q "b"
rule q = "x" "y"
`, Inputs: []string{"", "7", "7z", "77z7", "xyba.", "xyba,7z", "xyba:xyba.", "xyb", "xyba!", "7xyba,8z9"}}},
		{Case: Case{Name: "alternatives after an empty scan", Src: `@start
rule main = ("(" b ")")* $$
rule b = w / [ab]+ "c"
rule w = [ ]*
`, Inputs: []string{"", "()", "( )", "(  )()", "(a)", "(abc)", "(é)", "("}}},
		{Case: Case{Name: "alternatives after two empty scans", Src: `@start
rule main = ("(" b ")")* $$
rule b = w w / [ab]+ "c"
rule w = [ ]*
`, Inputs: []string{"", "()", "( )", "(  )()", "(a)", "(abc)", "("}}},
		{Case: Case{Name: "alternatives around an empty scan", Src: `@start
rule main = ("(" b ")")* $$
rule b = [ab]+ "c" / w / "x" [cd]+
rule w = [ ]*
`, Inputs: []string{"", "()", "( )", "(abc)(ac)", "(ab)", "(xcd)", "(a", "("}}},
		{Case: Case{Name: "elements after a lookahead that never holds", Src: `@start
rule main = ("(" b ")")* $$
rule b = !w [ab]+ "c" / "d"
rule w = [ ]*
`, Inputs: []string{"", "(d)", "(d)(d)", "(abc)", "( d)", "()", "("}}},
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
		{Case: Case{Name: "Operators Rule", Src: CalcOps, Inputs: calcInputs}, Exact: []string{fastOperators}},
	}
}

// FastGrowthCases returns the grammars of the growth of left-recursion leaders in the fast tier (design
// record 098, stage F2). They cover:
//   - the calculator, whose two leaders have step rules with captures and call one another, with
//     chains of each operator, runs of blanks that turn its scan site hot, and nested parentheses;
//   - the inline form, step rules, and both in one leader;
//   - step alternatives whose suffixes share a first byte and whose suffixes do not;
//   - a base alternative that calls a memoized rule, and one that walks a scan site that turns hot,
//     which each step evaluates again, at the units of the memo and of the site's record;
//   - a base alternative that begins with a threshold rule (design record 097), whose evaluations end
//     short of the threshold, at it and past it, in blanks and in comments, and which the first step,
//     the last step and a second base alternative evaluate at one position;
//   - a base alternative before the step alternative, whose steps make no left call;
//   - a suffix that succeeds empty, which ends the growth at a step that matches;
//   - a right operand and a base alternative that call the leader at a later position;
//   - calls of a leader at one position inside and outside a lookahead;
//   - lookaheads in the body of a leader, after its left call and before a base alternative, and in
//     that of a step rule, where the lookahead calls the leader at a later position;
//   - a leader that is the start rule;
//   - leaders that are not eligible: two leaders on one cycle, hidden left recursion, a predicate in a
//     step rule, a nullable leader and a step rule that is a start rule; and cuts, which are outside
//     the subset wherever they are.
//
// Every input is valid UTF-8, so that a position in code points tells whether a match of the reference
// evaluator ends at the end of the input. Only the match of the leader that is the start rule may end
// before it: the other start rules end with $$.
func FastGrowthCases() []FastTierCase {
	// nested returns the sum of 1 and 2 nested in the given number of parentheses. The reference
	// evaluator keeps no memo, so its evaluations grow about eightfold with each level: 272,456 at
	// depth 3, 2,181,192 at depth 4 (about 0.1 s) and 17,451,080 at depth 5, and depth 8 is far past
	// its bound of 20,000,000. It takes depth 4; depth 8 compares the tiers and the engine with the
	// result written here.
	nested := func(depth int) string {
		return strings.Repeat("(", depth) + "1" + strings.Repeat("+2)", depth)
	}
	calc := slices.Concat(calcInputs, []string{
		"1" + strings.Repeat("+2", 12), "1" + strings.Repeat("*2", 12), "1" + strings.Repeat("-2*3", 6), "2" + strings.Repeat("^2", 8),
		nested(4), nested(8), "(1+2)*(3-4)/(5%6)", "1+2)", "(1+2", "1+2*", "1*2+",
		"1" + strings.Repeat(" ", 16) + "+" + strings.Repeat(" ", 17) + "2" + strings.Repeat(" ", 15) + "*" + strings.Repeat(" ", 16) + "3",
	})
	return []FastTierCase{
		{Case: Case{Name: "left recursion", Src: CalcLR, Inputs: calc}, BeyondOracle: []BeyondOracle{
			{Input: nested(8), Matched: true, End: 33, Why: "the reference evaluator passes its bound at this depth"},
		}},
		{Case: Case{Name: "growth: inline", Src: `@start
rule main = a $$
rule a = a "x" / "y"
`, Inputs: []string{"y", "yx", "yxxxx", "y" + strings.Repeat("x", 40), "", "x", "yy", "yxy"}}},
		{Case: Case{Name: "growth: step rules", Src: `@start
rule main = a $$
rule a = b / c / "y"
rule b = a "x"
rule c = l:a "z" r:[0-9]+
`, Inputs: []string{"y", "yx", "yz1", "yxz12xx", "yz1z2z3", "", "yz", "z1", "yxz"}}},
		{Case: Case{Name: "growth: inline and a step rule", Src: `@start
rule main = a $$
rule a = l:a "x" / b / "y"
rule b = a "z"
`, Inputs: []string{"y", "yx", "yz", "yxzzx", "", "yw", "zx"}}},
		{Case: Case{Name: "growth: suffixes that share a first byte", Src: `@start
rule main = a $$
rule a = a "+=" n / a "++" / a "+" n / a "-" n / a "é" / n
rule n = [0-9]+
`, Inputs: []string{"1", "1+=2", "1++", "1+2", "1-2", "1é", "1+=2++-3+4é++", "1++2", "1+", "1-", "1=", "", "+1"}}},
		{Case: Case{Name: "growth: memoized base alternative", Src: `@start
rule main = sum $$
rule sum = add / neg
rule add = sum "+" neg
rule neg = "-" neg / "-" "(" sum ")" / prim "!" / prim
rule prim = "(" sum ")" / [0-9]+
`, Inputs: []string{"1", "1+2", "1!+2!", "--1+-2", "-(1+2)+3", "((1+2)!+3)+-(4)", "(1", "1+", "", "-", "-(1", "1+2)"}}},
		{Case: Case{Name: "growth: base alternative over a hot scan site", Src: `@start
rule main = a $$
rule a = a "+" t / ws "n" / ws "m" / ws "k"
rule t = ws "n" / ws "k"
rule ws = [ ]*
`, Inputs: []string{"n", "m", " k", strings.Repeat(" ", 15) + "k", strings.Repeat(" ", 16) + "k", strings.Repeat(" ", 17) + "k+n",
			strings.Repeat(" ", 40) + "m+n+k", strings.Repeat(" ", 40) + "k+" + strings.Repeat(" ", 40) + "k+" + strings.Repeat(" ", 16) + "n",
			strings.Repeat(" ", 40) + "x", "n+", "", "+n"}}},
		{Case: Case{Name: "growth: base alternative over a threshold rule", Src: `@start
rule main = a $$
rule a = a "+" t / ws "n" / ws "m"
rule t = ws "n" / ws "k"
rule ws = ([ ] / "#" [^\n]* "\n")*
`, Inputs: []string{"n", "m", "n+n", " #\nm+k", strings.Repeat(" ", 15) + "m+n", strings.Repeat(" ", 16) + "m+n", strings.Repeat(" ", 17) + "m+n",
			"#" + strings.Repeat("c", 13) + "\nm+k", "#" + strings.Repeat("c", 14) + "\nm+k", "#" + strings.Repeat("c", 15) + "\nm+k",
			"  # " + strings.Repeat("é", 8) + "\n  m+ #" + strings.Repeat("c", 40) + "\n k+n", strings.Repeat(" #c\n", 12) + "m" + strings.Repeat("+"+strings.Repeat(" ", 20)+"k", 5),
			strings.Repeat(" ", 40) + "x", strings.Repeat(" ", 40) + "m+", "#" + strings.Repeat("c", 40), strings.Repeat(" ", 40), "", "+n"}}},
		{Case: Case{Name: "growth: base alternative first", Src: `@start
rule main = a ";" $$
rule a = "y" / a "x"
`, Inputs: []string{"y;", "yx;", "", "x;", "y"}}},
		{Case: Case{Name: "growth: suffix that matches empty", Src: `@start
rule main = a $$
rule a = a "x"? / "y"
`, Inputs: []string{"y", "yx", "yxxx", "", "x", "yxz"}}},
		{Case: Case{Name: "growth: the leader at a later position", Src: `@start
rule main = a $$
rule a = a "+" a / "(" a ")" / "[" a "]" / "n"
`, Inputs: []string{"n", "n+n", "n+n+n+n", "(n)", "((n+n)+[n])+n", "[(n)]+n+(n)", "(n", "n+", "", "(n]", "[n+(n+n]"}}},
		{Case: Case{Name: "growth: inside and outside a lookahead", Src: `@start
rule main = (&a a ";" / a "!" / &(a "?") a "?" / !(a ".") "-")* $$
rule a = a "x" / "y"
`, Inputs: []string{"", "y;", "yx!", "yxx?", "-", "y;yx!yxx?-", "yxxx?" + "yxxx;", "y", "y.", "yx", "-y"}}},
		{Case: Case{Name: "growth: lookaheads in the bodies", Src: `@start
rule main = a "xz"? $$
rule a = a !"xz" "x" / b / &"y" "y"
rule b = a &("+" a) "+" a
`, Inputs: []string{"y", "yx", "yxxx", "yxz", "yxxxz", "y+y", "yx+yxx+y", "yxx+yxz", "", "x", "xz", "y+", "y+x", "yxzx", "yz"}}},
		{Case: Case{Name: "growth: start rule", Src: `@start
rule main = main "x" / "y"
`, Inputs: []string{"y", "yx", "yxxx", "", "x", "yy", "yxy"}}},
		{Case: Case{Name: "two leaders on one cycle", Src: `@start
rule main = a $$
rule a = b "x" / c "z" / "y"
rule b = a "w" / c "v"
rule c = b "u" / "t"
`, Inputs: []string{"y", "tz", "ywx", "tvx", "tvuz", "tvuvx", "ywuz", "", "t", "yw"}}, Exact: []string{fastLeft}},
		{Case: Case{Name: "hidden left recursion", Src: `@start
rule main = a $$
rule a = "-"? a "x" / "-" a / "y"
`, Inputs: []string{"y", "yx", "yxxx", "-y", "-yx", "--yxx", "", "-", "x", "-x", "yy"}}, Exact: []string{fastLeft}},
		{Case: Case{Name: "predicate in a step rule", Src: `@start
rule main = a $$
rule a = b / "y"
rule b = a "+" r:[a-z]+ {text($r) != "no"}
`, Inputs: []string{"y", "y+a", "y+a+bc", "y+no", "", "y+"}}, Exact: []string{fastLeft}},
		{Case: Case{Name: "nullable leader", Src: `@start
rule main = a $$
rule a = a "+" t / t
rule t = [0-9]*
`, Inputs: []string{"", "1", "1+2", "+", "1++2", "+1", "x"}}, Exact: []string{fastLeft}},
		{Case: Case{Name: "step rule that is a start rule", Src: `@start(default)
rule main = a $$
rule a = b / "y"
@start
rule b = a "x"
`, Inputs: []string{"y", "yx", "yxx", "", "x"}}, Exact: []string{fastLeft}},
		{Case: Case{Name: "cut in a step rule", Src: `@start
rule main = a $$
rule a = b / "y"
rule b = a "+" #cut "y"
`, Inputs: []string{"y", "y+y", "y+y+y", "y+", "", "y+x"}}, Exact: []string{fastCut}},
		{Case: Case{Name: "cut that commits the leader's choice", Src: `@start
rule main = a $$
rule a = a "+" #cut "y" / "y"
`, Inputs: []string{"y", "y+y", "y+y+y", "y+", "", "y+x"}}, Exact: []string{fastCut}},
	}
}
