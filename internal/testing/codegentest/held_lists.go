package codegentest

import "strings"

// HeldListCases returns grammars whose actions read the list of a repetition only as the list of a map,
// in a concat, in a struct or alone, so that the setting direct-lists holds the elements on the
// working stack until the rule ends (core.HeldSlots). They hold lists in rules that call themselves,
// under backtracking points that fail after the loop, beside other loops, in a rule that recovers, in a
// left-recursive rule and under an action that fails. The inputs match, fail at each place that leaves a list
// held, and hold empty lists and lists longer than the stack begins with.
func HeldListCases() []Case {
	long := "a" + strings.Repeat(",b", 300)
	return []Case{
		{Name: "held lists", Src: `rule main = l:list $$ => $l
rule list = "(" first:item rest:(-"," r:item)* ")" => concat(list($first), map($rest, (e) => e.$r))
rule item = list / [a-z]
`, Inputs: []string{"", "(a)", "(a,b)", "(a,b,(c,d,(e),f),g)", "((((a,b),c),d),e)", "(a,b", "(a,b,)", "(a,(b,c),(d,e", "(a,(b,c),(d,e)x", "(" + long + ")",
			"(a,b,(" + long + "),c)", strings.Repeat("(a,b,", 40) + "(c)" + strings.Repeat(",d)", 40), "(a,b)\xff"}},
		{Name: "held lists that backtrack", Src: `rule main = (l:line ";")* $$
rule line = "<" (xs:item* "!" / xs:item* "?" ys:pair* "." / xs:(item item)* "#") (zs:item* ":")? tail? => concat(map($xs, (x) => x), map($zs, (z) => list(z)), map($ys, (y) => y.$b))
rule pair = "," b:item
rule tail = item* "%"
rule item = [a-z]
`, Inputs: []string{"", "<!;", "<ab!;", "<ab?.;", "<ab?,c,d.;", "<ab?,c,d;", "<abcd#;", "<abc#;", "<ab!cd:;", "<ab!cd;", "<ab!cd%;", "<ab!cd:ef%;", "<ab?,c.de:;<x!;<y#;", "<ab", "<ab!cd:;<" + strings.Repeat("ab", 200) + "#c:;"}},
		{Name: "held lists beside loops", Src: `rule main = (b:block)* $$
rule block = "[" xs:item* "|" ys:(block / item)* "|" zs:(-"," z:block)* "]" ws => concat(map($zs, (e) => e.$z), map($xs, (x) => text(x)), list(len($ys)))
rule item = [a-z]
rule ws = [ ]*
`, Inputs: []string{"", "[||]", "[ab|c|]", "[ab|c[d|e|]f|]", "[a|[b|[c|d|]|]|,[e||],[f|g|,[h||]]]", "[a|b|,[c|d|]", "[ab|cd|,x]", "[a||] [b||,[c||]]  "}},
		{Name: "held lists beside predicates", Src: `rule main = xs:(r:item {text($r) != "z"} -",")* "." $$ => concat(map($xs, (x) => x.$r))
rule item = [a-z]
`, Inputs: []string{".", "a,b,.", "a,z,.", "a,b,", "z,."}},
		{Name: "held lists that recover", Src: `rule main = (s:stmt)* $$
rule stmt = set / "=" line
rule set = "{" xs:(i:(item #recover(skip=[0-9]+)) -",")* "}" => concat(map($xs, (x) => x.$i))
rule line = (xs:(-"." r:item)* ";") #recover(skip=(![;] .)* ";") => concat(map($xs, (x) => x.$r))
rule item = [a-z]
`, Inputs: []string{"", "{}", "{a,b,}", "{a,12,b,}", "{1,2,}{a,}", "{a,b}", "=;", "=.a.b;", "=.a.b!;", "=.a.b!;=.c;{1,}", "=.a.b!"}},
		{Name: "held lists of a left-recursive rule", Src: `rule main = e:sum $$ => $e
rule sum = l:sum "+" xs:item* "." / i:item => concat(list($l), list($i), map($xs, (x) => x))
rule item = [a-z] / group
rule group = "(" s:sum ")" => $s
`, Inputs: []string{"a", "a+.", "a+bc.", "a+bc.+d.+ef.", "a+b(c+de.)f.+g.", "a+bc", "a+bc.+de", "a+(b+c.", ""}},
		HeldListsThatFail(),
		{Name: "held lists outside a concat", Src: `type Elem = { Name string; Attrs []_; Kids []_ }
rule main = es:elem* $$ => map($es, (e) => e)
rule elem = "<" n:word as:(-" " a:attr)* ("/>" / ">" cs:elem* "</>") => Elem{Name: text($n), Attrs: map($as, (x) => x.$a), Kids: map($cs, (c) => c)}
rule attr = k:word vs:("=" v:word)* => (text($k), map($vs, (e) => e.$v))
rule word = [a-z]
`, Inputs: []string{"", "<a/>", "<a b c=d/>", "<a b=c=d><e/><f g/></>", "<a><b><c d=e/></><f/></><g/>", "<a b", "<a><b/>", "<a b=c><d/><e", "<a>" + strings.Repeat("<b c=d/>", 200) + "</>"}},
	}
}

// HeldListsThatFail is the case of HeldListCases whose action fails after a map has made some of its
// elements. The corpus of the optimizations leaves it out: concat-fusion counts other units for such a map
// than the build without it.
func HeldListsThatFail() Case {
	return Case{Name: "held lists under an action that fails", Src: `rule main = (l:line)* $$
rule line = xs:(w:word -",")* ys:(-"=" w:word)* ";" => concat(map($xs, (x) => 100 / len(x.$w)), map($ys, (y) => len(y.$w)))
rule word = [a-z]*
`, Inputs: []string{"", ";", "a,bb,;", "a,bb,=ccc=;", "a,,bb,;", ",;", "a,;b,;,;", "a,bb,", "=a=b;a,=;"}}
}

// SameListCases returns grammars whose actions make concat(x) of one list, so that the setting direct-lists
// takes x itself where it proves that the copy equals it (core.SameLists), and otherwise makes a list of the
// elements of x (core.SharedLists): lists that the action of a called rule makes of nodes, absent, empty or
// with elements, in structs, in lists, in a lambda, as the value of a rule and in the lines of an Operators
// Rule. Beside them are the lists that always get a node of their own: those with scalar elements, the
// value of a repetition, whose range covers its delimiters, and the lists that another call makes.
func SameListCases() []Case {
	return []Case{
		{Name: "lists as they are", Src: `type Obj = { Members []_; Name string }
rule main = (v:value -" "?)* $$
rule value = obj / arr / word
rule obj = "{" ms:members? "}" => Obj{Members: concat($ms), Name: "obj"}
rule members = -" "? first:value rest:(-"," r:value)* -" "? => concat(list($first), map($rest, (e) => e.$r))
rule arr = "[" ms:(members / none) "]" => list(Obj{Members: concat($ms), Name: "in"}, concat($ms))
rule none = "-" xs:word* => filter($xs, (x) => text(x) != "z")
rule word = [a-z]
`, Inputs: []string{"", "{}", "{a}", "{ a,b }", "{a,{b,c},{}}", "[-]", "[-z]", "[-ab]", "[ a,b ]", "[{a},[-],[-b]] {}", "{a,b", "[a,b]x{c}", "{a}\xff"}},
		{Name: "lists as they are beside others", Src: `rule main = (l:line ";")* $$
rule line = ints / values / copied / parts / nested
rule ints = "n" xs:nums => concat($xs)
rule values = "r" xs:reps => concat($xs)
rule copied = "c" a:words => concat($a)
rule parts = "m" xs:(-"," z:words)* => map($xs, (e) => len(concat(e.$z)))
rule nested = "l" a:words bs:word* => map($bs, (b) => concat($a))
rule nums = xs:num* => map($xs, (x) => x)
rule num int = d:[0-9] => len($d)
rule reps = (-"." [a-z])*
rule words = -"."* xs:word* -"."* => map($xs, (x) => x)
rule word = [a-z]
`, Inputs: []string{"", "n;", "n12;", "r;", "r.a.b;", "l.ab.;", "c;", "c..;", "c.ab.;", "m;", "m,ab,,.c.;", "l.;", "l.a.bc;", "c.ab.;n1;r.a;", "c.ab.", "cab\xff;"}},
		{Name: "lists as they are in operators", Src: `type Call = { Fun _; Args []_ }
rule main = e:expr $$ => $e
rule expr = #operators {
    operand "[" a:words? "]" => list(concat($a))
    operand w:word => list($w)
    level { postfix "(" b:words ")" => Call{Fun: $lhs, Args: concat($b)} }
}
rule words = -" "? xs:word* => map($xs, (x) => x)
rule word = [a-z]
`, Inputs: []string{"", "a", "[]", "[ ]", "[ab]", "a()", "a(b)( cd)", "[ab](c)", "[ab", "a(b"}},
		{Name: "lists of the same elements", Src: `type Elem = { Name _; Content []_ }
rule main = es:elem* $$ => concat($es)
rule elem = "<" n:word ("/>" / ">" cs:content "</>") => Elem{Name: $n, Content: concat($cs)}
rule content = (elem / word / group)*
rule group = "(" p:pair ps:pair* ")" => list(concat(filter($ps, (x) => len(x) > 1)), $p, concat(concat($ps)))
rule pair = a:word "," b:word => ($a, $b)
rule word = [a-z]
`, Inputs: []string{"", "<a/>", "<a></>", "<a>b</>", "<a>b<c>de</><f/>g</><h/>", "<a>(b,c)</>", "<a>(b,cd,e)x</>", "<a>(b,cd,ef,g)<b>(c,d)</></>", "<a>b", "<a>(b,c", "<a>" + strings.Repeat("b<c>de</>", 100) + "</>"}},
		{Name: "lists as they are with recovered errors", Src: `rule main = (l:line ";")* $$
rule line = a:words => list(concat($a), concat($a))
rule words = xs:(word #recover(skip=[0-9]+))* => map($xs, (x) => x)
rule word = [a-z]
`, Inputs: []string{"", ";", "ab;", "1;", "a12b;", "12ab3;c;", "a1", "a!;"}},
	}
}

// ListTakenTwice is a grammar whose rule takes the list ms, which the action of words makes, in two places
// of its value.
const ListTakenTwice = `type Pair = { Left []node[string]; Right []node[string] }
rule main = ms:words $$ => Pair{Left: concat($ms), Right: concat($ms)}
rule words = xs:word* => map($xs, (x) => x)
rule word = [a-z]
`
