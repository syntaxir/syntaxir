package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedLoweringOn turns typed-lowering on.
var typedLoweringOn = map[string]int{typedlower.TypedLowering: 1}

// typedLoweringOff turns typed-lowering off, for the parsers that those with it are compared with.
var typedLoweringOff = map[string]int{typedlower.TypedLowering: 0}

// castLists casts a list in a rule whose struct a register holds: once where the static type already says that every
// element fits, and once where an element may not. Both casts count a unit for each element that they examine.
var castLists = codegentest.Case{Name: "casts of lists in lowered rules", Src: `type W = node[string]
type N = { V W }
type R = { Items node[[]W]; K int }
type S = { First R; Last R }
@start
rule main S = a:list ";" b:mixed $$ => S{First: $a, Last: $b}
rule list R = xs:word* => R{Items: $xs, K: len($xs.(node[[]W]))}
rule mixed R = xs:(word / num)* => R{Items: $xs.(node[[]W]), K: len($xs)}
rule num N = v:digit => N{V: $v}
rule word W = ([a-z]) #atomic
rule digit W = ([0-9]) #atomic`, Inputs: []string{";", "a;", "abc;", "abcdefgh;ijkl", ";a1", "ab;cd1e", ";1", "ab;c-", ""}}

// typedLoweringCases are grammars for the registers of static types: rules that make a struct with and without the
// context of their action, pass on the struct of another rule, join two struct types in a choice, are memoized,
// called in loops, as options and in predicates, and fail after a part that made a struct.
var typedLoweringCases = []codegentest.Case{
	stringNodes,
	castLists,
	splitMemoHits,
	splitContextHits,
	splitMemoErrors,
	splitContextErrors,
	splitLookahead,
	splitGrowths,
	nodeJoins,
	nodeJoinsBoxed,
	memoizedNodes,
	memoHitNodes,
	memoHitLists,
	choiceNodes,
	droppedJoins,
	inlineCaptures,
	replacementCaptures,
	freshCaptures,
	operatorsRegisters,
	listsBeforeFrames,
	stringsAfterLists,
	operatorsStructs,
	operatorsPasses,
	operatorsHits,
	operatorsStringHits,
	operatorsCells,
	shadowedConverters,
	constructorSuffixes,
	{Name: "static structs", Src: `type W = node[string]
type P = { Name W; Value W }
type L = { Items []P }
type Out = { Head P; Opt *P; Rest L }
@start
rule main Out = h:pair o:(";" p:pair => $p)? r:list $$ => Out{Head: $h, Opt: $o, Rest: $r}
rule list L = "[" xs:(x:pair -","?)* "]" => L{Items: map($xs, (e) => e.$x)}
rule pair P = n:word "=" v:word => P{Name: $n, Value: $v}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a=b[]", "a=b;c=d[e=f,g=h]", "é=😁;é=é[😁=é]", "a=b;[]", "a=b;c=d[e=f,g=]", "a=b[e=f", "a", ""}},
	{Name: "static joins", Src: `type W = node[string]
type A = { X W }
type B = { Y W; Z W }
type C = { Es []E }
type E ~ A | B
type Out = { First E; Rest C }
@start
rule main Out = f:elem r:many $$ => Out{First: $f, Rest: $r}
rule many C = xs:(-"," x:elem)* => C{Es: map($xs, (e) => e.$x)}
rule elem E = (b / a)
rule a A = "a" x:word => A{X: $x}
rule b B = &("b" word) "b" y:word "." z:word => B{Y: $y, Z: $z}
rule word W = ([c-z]+) #atomic`, Inputs: []string{"ac", "bd.e", "ac,bd.e,af", "bd,ac", "bd.", "ac,", ""}},
	{Name: "static memoized", Src: `type W = node[string]
type P = { Name W }
type Q = { P P; T W }
type R = { Qs []Q }
@start
rule main R = qs:(x:q)* $$ => R{Qs: map($qs, (e) => e.$x)}
rule q Q = (p:pair t:bang / p:pair t:dot) => Q{P: $p, T: $t}
rule pair P = "(" n:word ")" => P{Name: $n}
rule bang W = ("!") #atomic
rule dot W = (".") #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"(a)!(b).", "(a).(b)!(c).", "(a)", "(a).(b", ""}},
	// Rules whose value is a list: called directly, optionally, twice for one list, as the list itself, and in
	// alternatives that fail after the call. The calls in several places make the rule memoized, and the repetition that
	// is all of the body of kids is resumed, so both keep the lists of the runtime.
	{Name: "static list rules", Src: `type W = node[string]
type P = { N W }
type Out = { A []P; B []P; C []P; D []P }
@start
rule main Out = a:items? ";" b:items c:items ";" d:items ";" (e:items "!" / e:items? "?" / "-" e:items?) $$ => Out{A: concat($a), B: concat($b, $c), C: $d, D: concat($e)}
rule items = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule pair P = n:word => P{N: $n}
rule word W = ([a-z]) #atomic`, Inputs: []string{"[a,b];[c][d,e];[f];[g,h]!", ";[][];[];?", "[];[a][];[b];[c]?", "[a];[b][c];[d];-[e,f]", "[a];[b][c];[d];-", "[a];[b][c];[d];[e", "[a];[b][c];[d];[e].", "[a];[b];[d];?", "[a,b", ""}},
	{Name: "static nested list rules", Src: `type W = node[string]
type T = { Name W; Attrs []A; Kids []K }
type A = { Name W }
type K ~ T | L
type L = { Text W }
@start
rule main T = t:tree $$ => $t
rule tree T = "<" n:word as:(-" " a:attr)* ("/>" / ">" ks:kids "</" e:word {text($e) == text($n)} ">") => T{Name: $n, Attrs: map($as, (x) => x.$a), Kids: concat($ks)}
rule attr A = n:word => A{Name: $n}
rule kids = kid*
rule kid K = tree / leaf
rule leaf L = t:word => L{Text: $t}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"<a/>", "<a></a>", "<a b c>x<d e/>y<f>z</f></a>", "<a><b><c>x</c></b><d/></a>", "<a><b>x</c></a>", "<a>x<b", "<a b", ""}},
	// The same with rules that leave their elements on the scratch stack, all on one: null, two ranges of one list, and
	// a range that a failed alternative leaves above the one that the list holds before it.
	{Name: "static list rules on a stack", Src: `type W = node[string]
type P = { N W }
type Out = { A []P; B []P; C []P; D []P }
@start
rule main Out = a:ia? ";" b:ib c:ic ";" h:ih ";" d:id (e:ie "!" / e:if? "?" / "-" e:ig?) $$ => Out{A: concat($a), B: concat($b, $c), C: $h, D: concat($d, $e)}
rule ia = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule ib = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule ic = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule ih = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule id = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule ie = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule if = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule ig = "[" xs:(-","? p:pair)* "]" => map($xs, (x) => x.$p)
rule pair P = n:word => P{N: $n}
rule word W = ([a-z]) #atomic`, Inputs: []string{"[a,b];[c][d,e];[f];[i][g,h]!", "[a,b];[c][d,e];[f];[i][g,h]?", ";[][];[];[]?", "[];[a][];[b];[c]?", "[a];[b][c];[d];[i]-[e,f]",
		"[a];[b][c];[d];[i,j]-", "[a];[b][c];[d];[]-[e", "[a];[b][c];[d];[i][e].", "[a];[b];[d];[]?", "[a,b", ""}},
	{Name: "static nested list rules on a stack", Src: `type W = node[string]
type T = { Name W; Attrs []A; Kids []K }
type A = { Name W }
type K ~ T | L
type L = { Text W }
@start
rule main T = t:tree $$ => $t
rule tree T = "<" n:word as:(-" " a:attr)* ("/>" / ">" ks:kids "</" e:word {text($e) == text($n)} ">") => T{Name: $n, Attrs: map($as, (x) => x.$a), Kids: concat($ks)}
rule attr A = n:word => A{Name: $n}
rule kids = ks:(k:kid)* => map($ks, (x) => x.$k)
rule kid K = tree / leaf
rule leaf L = t:word => L{Text: $t}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"<a/>", "<a></a>", "<a b c>x<d e/>y<f>z</f></a>", "<a><b><c>x</c></b><d/></a>", "<a>x<b>y<c/>z</b>w<d>v</d></a>", "<a><b>x</c></a>", "<a>x<b", "<a b", ""}},
	// Lists of three and more parts, whose inner parts the printed take and the range of a list rule do not name.
	{Name: "static lists of many parts", Src: `type W = node[string]
type L = { Ws []W; Vs []W }
type Out = { Ls []L }
@start
rule main Out = xs:(l:line)* $$ => Out{Ls: map($xs, (x) => x.$l)}
rule line L = singles / around / called
rule singles L = a:word "," b:word "," c:word ";" => L{Ws: list($a, $b, $c)}
rule around L = a:word ":" bs:(w:word ",")* "!" b:word "," c:word "." => L{Ws: concat(list($a), map($bs, (x) => x.$w), list($b), list($c))}
rule called L = "<" l:many ">" => L{Vs: $l}
rule many []W = a:word b:num c:word d:num => list($a, $b, $c, $d)
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a,b,c;", "a:!b,c.", "a:b,é,!c,d.", "<a1b2>", "a,b,c;a:b,!c,d.<a1é2>", "a,b;", "a:b,!c.", "<a1b>", ""}},
	// Lists of single elements, which wait in registers for the action, in the order of the body and against it, after a
	// repetition and before one, which goes on the stack at once, beside the range of a list rule, beside other lists of
	// the type with repetitions, and in rules that fail after them.
	{Name: "static single elements", Src: `type W = node[string]
type P = { N W }
type L = { Ws []W; Vs []W; Us []W; Ps []P; In *L }
type Out = { Ls []L }
@start
rule main Out = xs:(l:line)* $$ => Out{Ls: map($xs, (x) => x.$l)}
rule line L = swapped / after / before / beside / nested / whole / tail / both / three
rule swapped L = a:word p:pair b:word ";" => L{Ws: list($b, $a), Ps: list($p)}
rule after L = a:word "=" bs:(w:word ",")* "!" p:pair "." => L{Ws: concat(map($bs, (x) => x.$w), list($a)), Ps: list($p)}
rule before L = a:word ":" bs:(w:word ",")* "!" p:pair => L{Ws: concat(list($a), map($bs, (x) => x.$w)), Ps: list($p)}
rule beside L = a:word "?" l:pairs b:word "." => L{Ws: list($a, $b), Ps: $l}
rule nested L = "[" p:pair l:line? "]" => L{Ps: list($p), In: $l}
rule whole L = "<" a:word ":" bs:(w:word ",")* ">" => L{Ws: list($a), Vs: map($bs, (x) => x.$w)}
rule tail L = "{" a:word ":" bs:(w:word ",")* "|" b:word "}" => L{Ws: list($a), Vs: concat(map($bs, (x) => x.$w), list($b))}
rule both L = "/" as:(w:word ",")* "|" a:word ":" bs:(w:word ",")* "|" b:word "/" => L{Ws: concat(map($as, (x) => x.$w), list($a)), Vs: concat(map($bs, (x) => x.$w), list($b))}
rule three L = "+" a:word ":" bs:(w:word ",")* "|" b:word "|" c:word ":" ds:(w:word ",")* "|" d:word "+" => L{Ws: concat(map($bs, (x) => x.$w), list($b)), Vs: list($a, $d), Us: concat(list($c), map($ds, (x) => x.$w))}
rule pairs []P = p:pair q:pair => list($q, $p)
rule pair P = "(" w:word ")" => P{N: $w}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"", "a(b)c;", "é(😁)é;a(b)c;", "a=!(b).", "a=b,c,!(d).", "a:!(b)", "a:b,é,!(d)a(b)c;", "a?(b)(c)d.",
		"[(a)]", "[(a)[(b)[(c)x(d)y;]]]", "a(b)c", "a=b,c,!(d)", "a:b,c,!(d", "a?(b)(c)d", "a?(b)c.", "[(a)[(b)[(c)]]", "a",
		"<a:>", "<a:b,c,>", "<a:b,c,", "{a:|b}", "{a:b,é,|c}", "{a:b,c,|d", "/|a:|b/", "/a,b,|c:|d/", "/|a:b,c,|d/", "/a,b,|c:d,é,|f/<a:b,>", "/a,b,|c:d,e,|f",
		"+a:|b|c:|d+", "+a:b,c,|d|e:f,é,|g+<a:b,>", "+a:b,|c|d:e,|f"}},
	{Name: omittedLists, Src: `type W = node[string]
type P = { N W; Tags []P; Subs []P }
type Out = { A []P; B []P; C W; D []P }
@start
rule main Out = a:pair (";" b:quad)* e:word $$ => Out{A: list($a), C: $e}
rule pair P = n:word "(" s:(-","? p:leaf)* ")" => P{N: $n, Subs: map($s, (x) => x.$p)}
rule quad P = n:word "[" s:(-","? p:leaf)* "]" => P{N: $n, Tags: list(), Subs: map($s, (x) => x.$p)}
rule leaf P = n:word => P{N: $n}
rule word W = ([a-z]) #atomic`, Inputs: []string{"a(b,c)d", "a()d", "a(b);c[d,e];f[]g", "a(b);c[d", "a(b,c", "a(b)", ""}},
}

// stringNodes is the case of rules of string node types that return the offsets of their values: the matches of
// their bodies, and a capture that an action gives on. Their values are gathered into a list, stored into structs,
// read twice, read by a predicate and given as the result of the parse.
var stringNodes = codegentest.Case{Name: "static string nodes", Src: `type F = node[string]
type R = { Fields []F }
type P = { K F; V F }
type Out = { Rs []R; Tail F; Pair P; Q F }
@start
rule main Out = rs:(r:record)* ";" t:same ";" p:pair q:quoted $$ => Out{Rs: map($rs, (x) => x.$r), Tail: $t, Pair: $p, Q: $q}
rule record R = !$$ first:field rest:(-"," f:field)* "\n" => R{Fields: concat(list($first), map($rest, (x) => x.$f))}
rule field F = ("\"" [^"]* "\"" / [^,"\n;]*) #atomic
rule same F = a:field "=" b:field {text($a) == text($b)} => $a
rule pair P = k:word "=" v:word => P{K: $k, V: $v}
rule quoted F = "<" q:word ">" => $q
rule word F = ([a-zé😁]+) #atomic`, Inputs: []string{"a,b\n;\"x\"=\"x\";k=v<q>", "a,\"b,c\",d\nx\n;\"y\"=\"y\";é=😁<😁>", "é,😁\n\n;=;a=a<a>",
	";\"x\"=\"x\";k=v<q>", "a,b\n;\"x\"=\"y\";k=v<q>", ";=;k=<q>", ";=;k=v<>", ";=;k=v<q", "a,\"b\n;x=x", "\"", "a,b", ""}}

// nodeJoins is the case of a join of a struct type and a string node type: a rule of the join holds the offsets of
// the string node in its register of the join, and the node is made where the values are gathered into a list and
// stored into a struct.
var nodeJoins = codegentest.Case{Name: "static joins of string nodes", Src: `type F = node[string]
type A = { X F }
type V ~ A | F
type Out = { Vs []V; Last V }
@start
rule main Out = vs:(v:val ";")* l:val $$ => Out{Vs: map($vs, (e) => e.$v), Last: $l}
rule val V = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-zé😁]+) #atomic`, Inputs: []string{"a;(b);c", "(a)", "é;(😁)", "a;", "(a", "a;;b", ""}}

// nodeJoinsBoxed is nodeJoins with a tuple that holds a value of the join as a value of the runtime, which cannot
// read a published string node: the join is the static type of no rule.
var nodeJoinsBoxed = codegentest.Case{Name: "static joins of string nodes read by the runtime", Src: `type F = node[string]
type A = { X F }
type V ~ A | F
type Out = { Vs []V; Last (V, V) }
@start
rule main Out = vs:(v:val ";")* l:val $$ => Out{Vs: map($vs, (e) => e.$v), Last: ($l, $l)}
rule val V = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-z]+) #atomic`, Inputs: []string{"a;(b);c", "(a)", "a;(z)", "a;", ""}}

// droppedJoins is the case of a join of a struct type and a string node type whose value a struct stores on a way
// that fails after the store, where the other alternative parses the same input again: the register of the join
// holds the offsets until the store, and the failed way leaves its node behind as a match cell would.
var droppedJoins = codegentest.Case{Name: "static joins of string nodes on failed ways", Src: `type F = node[string]
type A = { X F }
type L ~ A | F
type Fld = { Name L; V F }
type E = { Name F }
type Out ~ Fld | E
@start
rule main Out = o:(field / expr) $$ => $o
rule field Fld = n:label ":" v:word => Fld{Name: $n, V: $v}
rule label L = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule expr E = n:word => E{Name: $n}
rule word F = ([a-zé😁]+) #atomic`, Inputs: []string{"a:b", "a", "(a):b", "(a)", "é:😁", "a:", ":b", ""}}

// memoizedNodes is the case of a rule of a string node type that a parse memoizes, called again at a position by
// the other alternative of a choice, and of a rule that gives its value on without a type of its own: the memo
// entry holds the match cell of the offsets.
var memoizedNodes = codegentest.Case{Name: "memoized string nodes", Src: `type W = node[string]
type J ~ P | W
type P = { A W; B J }
@start
rule main J = v:val $$ => $v
rule val J = pair / quoted
rule pair P = a:quoted "=" b:val => P{A: $a, B: $b}
rule quoted = "<" w:word ">" => $w
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"<a>", "<a>=<b>", "<a>=<b>=<c>", "<é>=<😁>", "a", "<a>=", "<a>=b", ""}}

// memoHitNodes is the case of a memoized rule of a string node type called three times at a position, by two
// alternatives that fail after it and by a third that gives on its value: the first call runs the rule, the second
// stores the memo entry, and the third takes the value from the entry's match cell.
var memoHitNodes = codegentest.Case{Name: "memo hits of string nodes", Src: `type W = node[string]
type J ~ P | W
type P = { A W; B W }
@start
rule main J = v:val $$ => $v
rule val J = eq / colon / quoted
rule eq P = a:quoted "=" b:quoted => P{A: $a, B: $b}
rule colon P = a:quoted ":" b:quoted => P{A: $a, B: $b}
rule quoted = "<" w:word ">" => $w
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"<a>", "<é😁>", "<a>=<b>", "<a>:<b>", "<a>=", "<a>:", "<a", "a", ""}}

// memoHitLists is memoHitNodes with a third alternative that gathers the values into a list: its first element is the
// match cell of the memo entry, which the list keeps until it is taken.
var memoHitLists = codegentest.Case{Name: "memo hits of string nodes in a list", Src: `type W = node[string]
type J ~ P | L
type P = { A W; B W }
type L = { Ws []W }
@start
rule main J = v:val $$ => $v
rule val J = eq / colon / many
rule eq P = a:quoted "=" b:quoted => P{A: $a, B: $b}
rule colon P = a:quoted ":" b:quoted => P{A: $a, B: $b}
rule many L = ws:(q:quoted)* => L{Ws: map($ws, (x) => x.$q)}
rule quoted = "<" w:word ">" => $w
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"<a>", "<é😁><b>", "<a>=<b>", "<a>:<b>", "<a>=", "<a><b", "a", ""}}

// choiceNodes is the case of a rule without a type of its own that gives on the value of one of two alternatives,
// each a call of the same rule of a string node type: the rule has the type of that rule, and returns the offsets
// that either alternative captures, saved and restored around the alternatives.
var choiceNodes = codegentest.Case{Name: "string nodes given on from a choice", Src: `type W = node[string]
type P = { K W; V W }
@start
rule main P = k:word "=" v:quoted $$ => P{K: $k, V: $v}
rule quoted = "<" v:word ">" / "'" v:word "'" => $v
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a=<b>", "a='b'", "é=<😁>", "a=<b'", "a='b>", "a=<>", "a=", ""}}

// inlineCaptures is the case of captures of terminals, classes and #atomic expressions, nodes of the plain string
// node type, stored into the fields of structs and pushed onto a list: each keeps the offsets of its match, of which
// the store makes the node, and the captures of an alternative that fails after them leave nothing.
var inlineCaptures = codegentest.Case{Name: "captures of plain string nodes", Src: `type P = { K node[string]; V node[string]; Ks []node[string] }
type Out = { Ps []P; Last node[string] }
@start
rule main Out = ps:(p:item ";")* l:("x" / "yz" / [é😁]) $$ => Out{Ps: map($ps, (e) => e.$p), Last: $l}
rule item P = eq / colon
rule eq P = k:([a-zé😁]+ #atomic) "=" v:([0-9]+ #atomic) ks:(c:[a-z] ",")* => P{K: $k, V: $v, Ks: map($ks, (e) => e.$c)}
rule colon P = k:([a-zé😁]+ #atomic) ":" v:"0" => P{K: $k, V: $v, Ks: list()}`, Inputs: []string{"x", "a=1;yz", "a=1b,c,;é:0;😁", "é😁:0;a=12;x",
	"a:1;x", "a=;x", "a=1b;x", "a=1;", "a:0", "", "😁"}}

// replacementCaptures is the case of captures of literals with U+FFFD, which keep the dynamic form, beside captures
// that keep offsets, on inputs with invalid UTF-8, where the text of the literal is not the input's in byte units.
var replacementCaptures = codegentest.Case{Name: "captures of literals with U+FFFD", Src: `type P = { K node[string]; L []node[string]; E node[string] }
@start
rule main P = k:"\u{fffd}" l:(c:"a\u{fffd}" ",")* e:("." / [!?]) $$ => P{K: $k, L: map($l, (x) => x.$c), E: $e}`, Inputs: []string{"\xff.", "\xef\xbf\xbd!",
	"\xffa\xff,a\xef\xbf\xbd,?", "\xe2\x82a\xff,.", "\xff", "a.", ""}}

// freshCaptures is the case of a rule of a named string node type whose body gives on the value of a capture, which a
// local of the runtime takes, beside a capture that keeps offsets.
var freshCaptures = codegentest.Case{Name: "captures that a rule's body gives on", Src: `type W = node[string]
type O = { Ws []W; End node[string] }
@start
rule main O = ws:(x:w ",")* e:("." / "!") $$ => O{Ws: map($ws, (e) => e.$x), End: $e}
rule w W = "a" / b
rule b W = [0-9]+ #atomic`, Inputs: []string{".", "a,12,a,!", "a,", "b,.", "12.", ""}}

// listsBeforeFrames is the case of a rule that takes a list from a scratch stack and, after it in the order of the
// rules, a left-recursive rule, whose action is a function that has its context alone and counts the units of a fused
// concatenation through it.
var listsBeforeFrames = codegentest.Case{Name: "a taken list before the action of a frame", Src: `type F = node[string]
type D = { Parts []F }
type M = { X D; Y D }
@start
rule main M = d:dotted ";" e:chain $$ => M{X: $d, Y: $e}
rule dotted D = first:word rest:("." w:word)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule chain D = (chain "!")? b:word rest:("," w:word)* => D{Parts: concat(list($b), map($rest, (x) => x.$w))}
rule word F = ([a-zé]+) #atomic`, Inputs: []string{"a;b", "a.b.c;d,e", "a;b!c", "a.é;b,c!d!e,f,g", "a.;b", "a;b!", ""}}

// stringsAfterLists is listsBeforeFrames with an action of a frame that makes a string without a concatenation:
// the box of the string that it gives, of which the typed library counts the memory through its context.
var stringsAfterLists = codegentest.Case{Name: "a string of the action of a frame after a taken list", Src: `type F = node[string]
type D = { Parts []F }
type M = { X D; Y _ }
@start
rule main M = d:dotted ";" e:chain $$ => M{X: $d, Y: $e}
rule dotted D = first:word rest:("." w:word)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule chain _ = (chain "!")? b:word => text($b)
rule word F = ([a-zé]+) #atomic`, Inputs: []string{"a;b", "a.b.c;d", "a;b!c", "a.é;b!c!d", "a.;b", "a;b!", ""}}

// capturedMatch matches a capture that makes its match cell at the match: the form that inlineCaptures has with the
// setting off.
var capturedMatch = regexp.MustCompile(`NewMatchOrdinary\(x\d+, p\.Pos, `)

// keptOffsets matches a capture that keeps the offsets of its match, that of a literal with its text.
var keptOffsets = regexp.MustCompile(` = (?:toff0\(p, x\d+, p\.Pos\)|tlit0\(p, x\d+, p\.Pos, ")`)

// omittedLists is the case whose structs leave a list field out while the elements of another are gathered.
const omittedLists = "static omitted lists"

// heldOffsets matches the offsets of a string node in a local put into a register of a join.
var heldOffsets = regexp.MustCompile(`tjoin_\w+\{start: int32\(`)

// endBeforeFields matches a constructor call that converts the end of the struct before its fields.
var endBeforeFields = regexp.MustCompile(`tnew_\w+\(p, p\.At\(\w+\), p\.At\(p\.Pos\), `)

// omittedTake matches the constructor call of such a struct.
var omittedTake = regexp.MustCompile(`tnew_\w+\(.*(any\(nil\).*\.Take\(|\.Take\(.*any\(nil\))`)

// typedLoweringLists are the numbers of the rules of typedLoweringCases that return a range of elements on a scratch
// stack, of the cases that have one.
var typedLoweringLists = map[string]int{"static list rules on a stack": 8, "static nested list rules on a stack": 1, "static single elements": 1, "static lists of many parts": 1}

// TestTypedLoweringOff compares the units of parsers without typed-lowering with the engine and their values with the
// route that converts Node trees, on typedLoweringCases. The long tier runs the corpus of the typed parsers too. The
// other tests of the corpus generate with the default, which has the setting on.
func TestTypedLoweringOff(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	cases := slices.Clone(typedLoweringCases)
	if codegentest.Long() {
		cases = append(cases, codegentest.GeneratedTypesCases(t)...)
	}
	off := common.GenOptions{Opt: typedLoweringOff}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, off, nil) {
		t.Error(m)
	}
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, off, codegentest.ConvertRoute())
}

// TestTypedLowering compares the typed Go parsers generated with typed-lowering on with the engine: errors and the
// compute units of the typed parse, on typedLoweringCases and the corpus of the typed parsers, with every table
// verified after each pass.
func TestTypedLowering(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	cases := append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...)
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{Opt: typedLoweringOn, Debug: common.Debug{VerifyEach: true}}, nil) {
		t.Error(m)
	}
	if codegentest.Long() {
		for _, c := range []struct{ name, old, new string }{
			{"a mapped list that counts its elements once", `p\.UnitsSized\(2 \* (tp_\w+\.Len\(\))\)`, "p.UnitsSized($1)"},
			{"a concatenated list that counts nothing", `p\.UnitsSized\((tp_\w+)\.Len\(\)\)`, "_ = $1"},
		} {
			changed, re := 0, regexp.MustCompile(c.old)
			mutate := func(b []byte) []byte {
				out := re.ReplaceAllString(string(b), c.new)
				if out != string(b) {
					changed++
				}
				return []byte(out)
			}
			if got := codegentest.GeneratedParsersUnitsMismatches(t, goBin, typedLoweringCases, common.GenOptions{Opt: typedLoweringOn}, mutate); len(got) == 0 || changed == 0 {
				t.Errorf("%s (%d parsers changed) agrees with the engine", c.name, changed)
			}
		}
	}
	// The unfused form of an action gives another function to lower.
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, typedLoweringCases, common.GenOptions{Opt: typedLoweringOn, NoOpt: []string{"concat-fusion"}}, nil) {
		t.Errorf("without concat-fusion: %s", m)
	}
}

// TestTypedLoweringSpanless compares parsers generated with spanless-values with typed-lowering on and off: the
// values, which hold no range in either, and the errors are equal.
func TestTypedLoweringSpanless(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testTypedLoweringSpanless)
}

func testTypedLoweringSpanless(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("typedspanless"))
	type form struct{ src, start string }
	var forms []form
	var inputs [][]string
	for _, c := range typedLoweringCases {
		forms, inputs = append(forms, form{src: c.Src}), append(inputs, c.Inputs)
	}
	for _, c := range spanlessCases {
		forms, inputs = append(forms, form{c.grammar, "main"}), append(inputs, c.inputs)
	}
	// An Operators Rule reads where its operands start, so it is not lowered where a struct has no range.
	for _, c := range operatorsCases {
		forms, inputs = append(forms, form{src: c.Src}), append(inputs, c.Inputs)
	}
	lowered := 0
	for i, c := range forms {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		for pkg, on := range map[string]int{"off": 0, "on": 1} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: c.start, Types: true,
				Opt: map[string]int{"spanless-values": 1, typedlower.TypedLowering: on}})
			if err != nil {
				t.Fatal(err)
			}
			if on == 1 && strings.Contains(string(code), "func tnew_") {
				lowered++
			}
			write(fmt.Sprintf("c%d/%s/parser.go", i, pkg), string(code))
		}
		write(fmt.Sprintf("c%d/cmp_test.go", i), fmt.Sprintf(`package c
import ("encoding/json"; "fmt"; "testing"; off "typedspanless/c%[1]d/off"; on "typedspanless/c%[1]d/on")
func TestEqual(t *testing.T) {
	for _, in := range %#[2]v {
		a, ea := off.ParseValue(in)
		b, eb := on.ParseValue(in)
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) || fmt.Sprint(ea) != fmt.Sprint(eb) {
			t.Errorf("%%q: off %%s (%%v), on %%s (%%v)", in, ja, ea, jb, eb)
		}
	}
}
`, i, inputs[i]))
	}
	if lowered < len(typedLoweringCases) {
		t.Errorf("%d parsers have static constructors, want at least %d", lowered, len(typedLoweringCases))
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// structStart matches the start of the range in a constructor call, and structStartAtEnd replaces it with the end.
const (
	structStart      = `(tnew_\w+\(p, )p\.At\(start\)`
	structStartAtEnd = "${1}p.At(start+p.Pos-start)"
)

// TestTypedLoweringValues compares the typed values and the errors of the same parsers with the engine and with the
// conversion of the Node result, with and without limit controls. In the long tier, parsers whose constructors
// set another range, whose memo gives another value, whose joins hold another member, or whose string
// nodes take another range or text or come from another match cell must be caught.
func TestTypedLoweringValues(t *testing.T) {
	t.Parallel()
	goBin := "go"
	on := common.GenOptions{Opt: typedLoweringOn}
	codegentest.EachMode(t, func(t *testing.T) {
		codegentest.GeneratedTypesCorpusTyped(t, goBin, append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...), on, codegentest.ConvertRoute())
		if !codegentest.Long() {
			return
		}
		for _, c := range []struct{ name, old, new string }{
			{"a struct whose range starts at its end", structStart, structStartAtEnd},
			{"a struct whose range is in offsets", `(tnew_\w+\(p, )p\.At\(start\)(, .*)p\.At\(p\.Pos\)\)`, "${1}int32(start)${2}int32(p.Pos))"},
			{"a constructor that leaves the range out", `\tv\.Span = sxirinput\.Span\{Start: start, End: end\}\n`, "\t_, _ = start, end\n"},
			{"a memo answer that gives another struct", `return v\.\(\*(types\.\w+)\), true`, "_ = v\n\t\treturn new($1), true"},
			{"a memo adapter that reports a failed call as a match", `(func \w+Boxed\(p \*\w+\.TParser\) \(any, bool\) \{\n\tv, )ok( := \w+\(p\)\n)\tif !ok \{\n\t\treturn nil, false\n\t\}\n`, "${1}_${2}"},
			{"a range from the bottom of the scratch stack", `StackRange\{Start: (lm\d+),`, "StackRange{Start: $1 * 0,"},
			{"a failed alternative that leaves its elements", `(?m)^(\t+p\.Pos = x\d+\n)\t+\w+\.\w+\.Cut(?:Held\(p, |\()(?:lm\d+|\w+\.End)\)\n`, "$1"},
			{"a list that leaves out its last element", `\.Take\((\w+\.AllocSlice\(&\w+\.\w+, )([^()]+(?:\(\))?)\), `, ".Take(${1}max(0, $2-1)), "},
			{"a join conversion that gives another member", `any\((v\d+)\)\.\(types\.E\)`, "func() types.E { _ = $1; return types.E(&types.A{}) }()"},
			{"a string node whose range starts at its end", `Span\{Start: p\.At\(o\.start\)`, "Span{Start: p.At(o.end)"},
			{"a string node made of no text", `v\.Value = p\.Text\(o\.start, o\.end\)`, "v.Value = p.Text(o.start, o.start)"},
			{"a memo hit that hands out no match cell", `return tstr\{c: v\.\(\*(\w+)\.TMatch\)\}, true`, "_ = v.(*$1.TMatch)\n\t\t\treturn tstr{}, true"},
			{"an element whose range starts at its end", `Span\{Start: p\.At\(int\(e\.start\)\)`, "Span{Start: p.At(int(e.end))"},
			{"an element made of no text", `v\.Value = p\.Text\(int\(e\.start\), int\(e\.end\)\)`, "v.Value = p.Text(int(e.start), int(e.start))"},
			{"a push that loses the match cell", `tstrElem\{int32\((\w+)\.start\), int32\(\w+\.end\), \w+\.c\}`, "tstrElem{int32($1.start), int32($1.end), nil}"},
			{"a held join that makes the node of other offsets", `tstr\{int\(x\.start\), int\(x\.end\), x\.c\}`, "tstr{int(x.end), int(x.end), x.c}"},
		} {
			changed, re := 0, regexp.MustCompile(c.old)
			// The parsers that cut a stack in each form, and those of them that the mutant changes there.
			var cuts, cutsChanged [len(typedCutForms)]int
			mutate := func(b []byte) []byte {
				out := re.ReplaceAllString(string(b), c.new)
				if out != string(b) {
					changed++
				}
				for i, form := range typedCutForms {
					if n := strings.Count(string(b), form); n > 0 {
						cuts[i]++
						if strings.Count(out, form) < n {
							cutsChanged[i]++
						}
					}
				}
				return []byte(out)
			}
			if got := codegentest.GeneratedTypesMismatchesTyped(t, goBin, typedLoweringCases, on, codegentest.ConvertRoute(), mutate, len(typedLoweringCases)); len(got) == 0 || changed == 0 {
				t.Errorf("%s (%d parsers changed) agrees with the engine", c.name, changed)
			}
			if !strings.Contains(c.old, "Cut") {
				continue
			}
			if cuts == [len(typedCutForms)]int{} {
				t.Errorf("%s: no parser cuts a stack in a form of typedCutForms", c.name)
			}
			for i, form := range typedCutForms {
				if cuts[i] > 0 && cutsChanged[i] == 0 {
					t.Errorf("%s: no change in the %d parsers that cut a stack with %s", c.name, cuts[i], form)
				}
			}
		}
	})
}

// typedCutForms are the forms in which a typed parser cuts a scratch stack: without a memory count, and with one,
// which records what the stacks hold first.
var typedCutForms = [...]string{"Stack.Cut(", "Stack.CutHeld(p, "}

// typedLoweringArtifacts matches what the setting adds to a parser: the constructors that return static types and the
// adapters of the rules that return them.
var typedLoweringArtifacts = regexp.MustCompile(`\btnewc?_\w+\(|\bi\d+Boxed\(`)

// stringRule matches a function that returns the offsets of the value of a rule of a string node type.
var stringRule = regexp.MustCompile(`(?m)^func \w+\(p \*\w+\.TParser\) \(tstr, bool\)`)

// returnedCell matches the test for reader input at the end of a rule that returns the match cell from it, so that
// string input does not pay for the call.
var returnedCell = regexp.MustCompile(`\tif p\.Stream != nil \{\n\t+return tread\w+\(x\d+, p\.Pos, p\), true\n`)

// TestTypedLoweringShape checks the code of typed-lowering: on, each case has constructors of static types and a rule
// that returns one, a rule whose action reads no context takes none, the rules of typedLoweringLists return
// ranges, the rule of string nodes returns offsets, which the pushes keep, or the match cell from the test for
// reader input, captures keep the offsets of their matches, and the end of a struct is converted after its fields;
// off, nothing of it is printed. A parser with typed Documents, whose Documents parse with the Node table, lowers its
// typed table as the parser without them does: the same constructors, and none off.
func TestTypedLoweringShape(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	gen := func(src string, opts common.GenOptions) string {
		t.Helper()
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		opts.Package, opts.Start, opts.Types = "p", "main", true
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		return string(code)
	}
	for _, c := range typedLoweringCases {
		on, off := gen(c.Src, common.GenOptions{Opt: typedLoweringOn}), gen(c.Src, common.GenOptions{Opt: typedLoweringOff})
		if !strings.Contains(on, "tnew_") {
			t.Errorf("%s: no constructor makes a struct without a context", c.Name)
		}
		if got := len(regexp.MustCompile(`(?m)^func i\d+\(.*\(\w+\.StackRange, bool\)`).FindAllString(on, -1)); got != typedLoweringLists[c.Name] {
			t.Errorf("%s: %d rules return the range of a list, want %d", c.Name, got, typedLoweringLists[c.Name])
		}
		if c.Name == stringNodes.Name {
			if got := len(stringRule.FindAllString(on, -1)); got != 4 {
				t.Errorf("%s: %d functions return the offsets of string nodes, want 4", c.Name, got)
			}
			if got := len(returnedCell.FindAllString(on, -1)); got != 2 {
				t.Errorf("%s: %d rules return the match cell of reader input from its test, want 2", c.Name, got)
			}
			if x := endBeforeFields.FindString(on); x != "" {
				t.Errorf("%s: a struct converts its end before its fields: %s", c.Name, x)
			}
			if got := strings.Count(on, ".Push(tstrElem{"); got != 2 {
				t.Errorf("%s: %d pushes keep the offsets, want 2", c.Name, got)
			}
			if got := strings.Count(on, ".Push(tstr_F(p, "); got != 0 {
				t.Errorf("%s: %d pushes make the node of offsets, want none", c.Name, got)
			}
			if got := strings.Count(on, " = tstr_F(p, "); got != 4 {
				t.Errorf("%s: %d nodes of offsets are made, want 3 for the fields of structs and 1 where the list is taken", c.Name, got)
			}
			if got := strings.Count(on, "\t\t\tout[i] = tstr_F(p, tstr{c: e.c})\n"); got != 1 {
				t.Errorf("%s: %d lists make the nodes of elements that hold match cells where they are taken, want 1", c.Name, got)
			}
		}
		if c.Name == memoizedNodes.Name && !strings.Contains(on, "v.c = p.NewMatchOrdinary(v.start, v.end, p.Text(v.start, v.end), false)") {
			t.Errorf("%s: no memo entry holds the match cell of offsets", c.Name)
		}
		if c.Name == memoizedNodes.Name && !strings.Contains(on, "return tstr{c: v.(*rt.TMatch)}, true") {
			t.Errorf("%s: a memo hit hands out offsets without their match cell, which every store shares", c.Name)
		}
		if c.Name == choiceNodes.Name {
			if got := len(stringRule.FindAllString(on, -1)); got != 3 {
				t.Errorf("%s: %d functions return the offsets of string nodes, want 3", c.Name, got)
			}
			if strings.Contains(on, "tbox_W(p, ") {
				t.Errorf("%s: a node of offsets is boxed", c.Name)
			}
		}
		if c.Name == inlineCaptures.Name {
			if got := len(keptOffsets.FindAllString(on, -1)); got != 8 {
				t.Errorf("%s: %d captures keep the offsets of their matches, want 8", c.Name, got)
			}
			if capturedMatch.MatchString(on) || !capturedMatch.MatchString(off) {
				t.Errorf("%s: on, a capture makes its match cell at the match, or off, none does", c.Name)
			}
		}
		if want, ok := map[string]int{nodeJoins.Name: 1, nodeJoinsBoxed.Name: 0, droppedJoins.Name: 1}[c.Name]; ok {
			if got := strings.Count(on, "any(tstr_F(p, "); got != 0 {
				t.Errorf("%s: %d nodes of offsets are made into a join, want 0", c.Name, got)
			}
			if got := len(heldOffsets.FindAllString(on, -1)); got != want {
				t.Errorf("%s: %d offsets are held in a register of the join, want %d", c.Name, got, want)
			}
		}
		if got := len(omittedTake.FindAllString(on, -1)); c.Name == omittedLists && got != 2 {
			t.Errorf("%s: %d structs that leave a list out gather another, want 2", c.Name, got)
		}
		if typedLoweringArtifacts.MatchString(off) {
			t.Errorf("%s: off, the parser has constructors or adapters of static types", c.Name)
		}
		docOn, docOff := gen(c.Src, common.GenOptions{Document: true, Opt: typedLoweringOn}), gen(c.Src, common.GenOptions{Document: true, Opt: typedLoweringOff})
		if a, b := typedLoweringArtifacts.FindAllString(docOn, -1), typedLoweringArtifacts.FindAllString(on, -1); !slices.Equal(a, b) {
			t.Errorf("%s: with typed Documents, typed-lowering prints %v, want %v as without them", c.Name, a, b)
		}
		if typedLoweringArtifacts.MatchString(docOff) {
			t.Errorf("%s: off, the parser with typed Documents has constructors or adapters of static types", c.Name)
		}
	}
}

// readerCells matches the test for reader input where a register of a string node type is made, in the functions that
// make one and at the end of a rule that returns one, without which a register holds the offsets on reader input as
// well, and a store takes the text.
const readerCells = `\tif p\.Stream != nil \{\n\t\treturn (?:(?:tread|tcell)\w+\(start, end, p(?:, text)?\)|tread\w+\(x\d+, p\.Pos, p\), true)\n\t\}\n`

// earlyReturn and earlyReturnNew are a pattern and a replacement that make a rule whose exit does more than return its
// value return the match cell at its match on reader input, before that exit.
const (
	earlyReturn    = `(?m)^\tv = toff_W\(p, (x\d+), p\.Pos\)$`
	earlyReturnNew = "\tif p.Stream != nil {\n\t\treturn tread_W(${1}, p.Pos, p), true\n\t}\n${0}"
)

// captureCostChecks are the costs that the captures of plain string nodes keep with typed-lowering on, each a grammar
// with a consumer that compares the parser on (ON) with the parser off (OFF) and a mutant of the parser on that the
// consumer must catch. A consumer checks SAME: true for the parser on, false for the mutant.
var captureCostChecks = []struct {
	name, grammar, consumer string
	// mutant matches what the mutant changes in the parser on, and new is its replacement.
	mutant, new string
	// noExpectations generates the parsers of the check without expectations.
	noExpectations bool
}{
	{
		// The texts of reader input are copies, of which short ones share a snapshot of up to 1024 bytes where they
		// are taken in the order of the input. The key of an item, matched by a rule or captured in place, is stored
		// after the items below it, so a parser that takes it at the store copies a snapshot for each key. The inputs
		// are items 100 and 1000 deep, items side by side, and texts longer than the snapshot. The mutant keeps the
		// offsets on reader input as well.
		name: "reader", grammar: `type W = node[string]
type P = { K W; N node[string]; V node[string]; Ps []P }
type Out = { Ps []P }
@start
rule main Out = ps:(p:item ",")* $$ => Out{Ps: map($ps, (e) => e.$p)}
rule item P = k:key "." n:([a-z]+ #atomic) "=" v:([0-9]+ #atomic) "{" ps:(p:item ",")* "}" => P{K: $k, N: $n, V: $v, Ps: map($ps, (e) => e.$p)}
rule key W = ([a-z]+) #atomic`,
		consumer: `func TestCost(t *testing.T) {
	deep := func(n int) string {
		return strings.Repeat("ab.cd=12{", n) + "}" + strings.Repeat(",}", n-1) + ","
	}
	long := strings.Repeat("abcdefgh", 300)
	atMost(t, deep(100), deep(1000), strings.Repeat("ab.cd=12{},", 2000), strings.Repeat(long+"."+long+"=12{ab.cd=3{},},", 20))
}`,
		mutant: readerCells, new: "",
	},
	{
		// The witness JSON, whose member stores its key after its value: objects nested 100 and 1000 deep, and one of
		// many members. The mutant is that of "reader".
		name: "reader-json", grammar: mustRead("../../../../../testdata/grammars/json/json.sxir"),
		consumer: `func TestCost(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("{\"k\":", n) + "1" + strings.Repeat("}", n) }
	atMost(t, deep(100), deep(1000), "{\"k\":\"v\"" + strings.Repeat(",\"key\":\"value\"", 2000) + "}")
}`,
		mutant: readerCells, new: "",
	},
	{
		// The match cell of a captured literal holds the constant of the literal, which is no copy of the input. The
		// mutant takes the text of the literal, longer than the snapshot, from the input.
		name: "reader-literal", grammar: `type P = { K node[string]; V node[string] }
type Out = { Ps []P }
@start
rule main Out = ps:(p:item ";")* $$ => Out{Ps: map($ps, (e) => e.$p)}
rule item P = k:"` + strings.Repeat("abcdefgh", 200) + `" "=" v:([0-9]+ #atomic) => P{K: $k, V: $v}`,
		consumer: `func TestCost(t *testing.T) {
	atMost(t, strings.Repeat("` + strings.Repeat("abcdefgh", 200) + `=12;", 500))
}`,
		mutant: `= tlit0\(p, (x\d+), p\.Pos, "\w+"\)`, new: "= toff0(p, ${1}, p.Pos)",
	},
	{
		// The key of an item is a register of a held join, stored after the items below it: a string node, or a
		// struct, which has its node at once. The mutant is that of "reader".
		name: "reader-held-join", grammar: `type F = node[string]
type A = { X F }
type V ~ A | F
type P = { K V; Ps []P }
type Out = { Ps []P }
@start
rule main Out = ps:(p:item ",")* $$ => Out{Ps: map($ps, (e) => e.$p)}
rule item P = k:val "{" ps:(p:item ",")* "}" => P{K: $k, Ps: map($ps, (e) => e.$p)}
rule val V = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-z]+) #atomic`,
		consumer: `func TestCost(t *testing.T) {
	// deep nests 2n items, whose keys are a and b in turn.
	deep := func(a, b string, n int) string {
		return strings.Repeat(a+"{"+b+"{", n) + "}" + strings.Repeat(",}", 2*n-1) + ","
	}
	atMost(t, deep("ab", "cd", 50), deep("ab", "cd", 500), deep("ab", "(cd)", 50))
}`,
		mutant: readerCells, new: "",
	},
	{
		// The left operand of a right-associative operator waits in a register of the Operators Rule for the
		// operands nested to its right, whose nodes are made first. The mutant is that of "reader".
		name: "reader-operators", grammar: `type W = node[string]
type Bin = { L E; R E }
type E ~ W | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule chain E = #operators {
    operand word
    level { infix right ">" => Bin{L: $lhs, R: $rhs} }
}
rule word W = ([a-z]+) #atomic`,
		consumer: `func TestCost(t *testing.T) {
	atMost(t, strings.Repeat("ab>", 100)+"cd", strings.Repeat("ab>", 500)+"cd")
}`,
		mutant: readerCells, new: "",
	},
	{
		// The elements of a list take their nodes where they are gathered, before the captures of the same rule that
		// precede them. A value longer than the snapshot lies between the key and the elements, so a key that is
		// taken at the store is outside the snapshot of the elements. The mutant is that of "reader".
		name: "reader-list", grammar: inlineCaptures.Src,
		consumer: `func TestCost(t *testing.T) {
	atMost(t, strings.Repeat("ab="+strings.Repeat("1234567890", 120)+"c,;", 100)+"yz")
}`,
		mutant: readerCells, new: "",
	},
	{
		// A recursive rule of a string node type leaves its nesting level after it makes its value, so it does not
		// return the match cell of reader input early: many words side by side parse under a low nesting limit.
		name: "reader-nesting", grammar: `type W = node[string]
type O = { Ws []W }
@start
rule main O = ws:(x:word ",")* $$ => O{Ws: map($ws, (e) => e.$x)}
rule word W = ("(" word ")" / [a-z]) #atomic`,
		consumer: `func TestCost(t *testing.T) {
	_, err := ParseValueReader(strings.NewReader(strings.Repeat("((a)),", 100)), sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: sxirruntime.Unlimited, Depth: 16}))
	if (err == nil) != SAME {
		t.Errorf("error %v, want none: %v", err, SAME)
	}
}`,
		mutant: earlyReturn, new: earlyReturnNew,
	},
	{
		// A rule whose body binds a variable restores the environment after it makes its value, so it does not return
		// the match cell of reader input early: its caller reads its own binding.
		name: "reader-bindings", grammar: `var n int
type W = node[string]
type O = { Ws []W; N int }
@start
rule main O = {n := 1} ws:(x:word ",")* $$ => O{Ws: map($ws, (e) => e.$x), N: n}
rule word W = ([a-z]+ {n := 2} ";") #atomic`,
		consumer: `func TestCost(t *testing.T) {
	v, err := ParseValueReader(strings.NewReader("ab;,cd;,"))
	if err != nil {
		t.Fatal(err)
	}
	if (v.N == 1) != SAME {
		t.Errorf("the caller reads %d, want its binding 1: %v", v.N, SAME)
	}
}`,
		mutant: earlyReturn, new: earlyReturnNew,
	},
	{
		// Two alternatives capture the same and differ only in the character after the capture: items that take
		// the second need the least Memory of items that take the first, so that the capture of the failed
		// alternative leaves no match cell. The mutant makes the cell at the match as well. The parsers record no
		// expectations: a failed alternative expects one more thing at its position than a matching one, and the
		// memory count holds the expectations at the most there have been at once.
		name: "cells", noExpectations: true, grammar: `type P = { K node[string]; V node[string] }
type Out = { Ps []P }
@start
rule main Out = ps:(p:item ";")* $$ => Out{Ps: map($ps, (e) => e.$p)}
rule item P = eq / colon
rule eq P = k:([a-z]+ #atomic) "=" v:([0-9]+ #atomic) => P{K: $k, V: $v}
rule colon P = k:([a-z]+ #atomic) ":" v:([0-9]+ #atomic) => P{K: $k, V: $v}`,
		consumer: `func TestCost(t *testing.T) {
	second, first := least(t, ON, strings.Repeat("ab:12;", 4000)), least(t, ON, strings.Repeat("ab=12;", 4000))
	if (second == first) != SAME {
		t.Errorf("least Memory %d with failed captures, %d without, want equal: %v", second, first, SAME)
	}
}`,
		mutant: `(?m)^(\t+)(\w+ = toff0\(p, (x\d+), p\.Pos\))$`, new: "${1}${2}\n${1}_ = p.NewMatch(${3}, p.Pos, p.Text(${3}, p.Pos), true)",
	},
	{
		// A rule of a named string node type whose body gives on the value of a capture: the runtime takes the
		// fresh match cell of the capture as the rule's node in place, so a capture that a local of the runtime
		// takes keeps its cell rather than one made of offsets, which a rule's end has made not fresh and the
		// rule would copy. The mutant makes the capture's cell not fresh.
		name: "fresh", grammar: `type W = node[string]
type O = { Ws []W; End node[string] }
@start
rule main O = ws:(x:w ",")* e:("." / "!") $$ => O{Ws: map($ws, (e) => e.$x), End: $e}
rule w W = "a" / b
rule b W = [0-9]+ #atomic`,
		consumer: `func TestCost(t *testing.T) {
	in := strings.Repeat("a,", 4000) + "."
	on := testing.AllocsPerRun(5, func() { ON(in) })
	off := testing.AllocsPerRun(5, func() { OFF(in) })
	if (on <= off) != SAME {
		t.Errorf("%v allocations on, %v off, want at most: %v", on, off, SAME)
	}
}`,
		mutant: `(NewMatchOrdinary\(x\d+, p\.Pos, "a", )true\)`, new: "${1}false)",
	},
}

// readerMemoryCases are the other places that hold offsets, with long inputs that the parsers accept: registers of a
// held join and lists of it, memo hits of a string rule, lists of captures and captured literals, and the operands of
// an Operators Rule that take memo hits. On reader input each needs no more least Memory than with the parser off.
// They have no mutant: these grammars store their texts in the order of the input, where a text that is taken at the
// store shares the snapshot as well. The checks "reader-held-join", "reader-list" and "reader-operators" prove with a
// mutant that held joins, lists of captures and operands make their cells at the match. A memo hit has no such
// check, since it cannot be late: the entry holds the match cell, which is made where the entry is stored, at the end
// of the rule, so every hit hands out a cell that holds its text.
var readerMemoryCases = []codegentest.Case{
	{Name: "held-joins", Src: nodeJoins.Src, Inputs: []string{strings.Repeat("ab;(cd);", 1000) + "ef", strings.Repeat("é;(😁);", 1000) + "é"}},
	{Name: "memo-hits", Src: memoHitNodes.Src, Inputs: []string{"<" + strings.Repeat("ab", 1200) + ">",
		"<" + strings.Repeat("ab", 1200) + ">:<" + strings.Repeat("cd", 1200) + ">", "<ab>:<" + strings.Repeat("cd", 1200) + ">"}},
	{Name: "list-captures", Src: inlineCaptures.Src, Inputs: []string{strings.Repeat("ab=12c,d,e,;cd:0;", 1000) + "yz"}},
	{Name: "operators", Src: operatorsStringHits.Src, Inputs: []string{"#" + strings.Repeat("<ab>+", 1000) + "<cd>"}},
}

// mustRead returns the text of the file path.
func mustRead(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// captureCostHelpers are the helpers of the consumers of captureCostChecks.
const captureCostHelpers = `
func least(t *testing.T, parse func(string, ...sxirruntime.ParseOption) error, in string) uint64 {
	t.Helper()
	if err := parse(in); err != nil {
		t.Fatal(err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(in, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: mid})) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// atMost checks that no input needs more least Memory from a reader with the parser on than with the parser off,
// for readers of the whole input, in both units, of single bytes and of a source with a size, or for the mutant that
// one does.
func atMost(t *testing.T, inputs ...string) {
	t.Helper()
	type reads = func(string, ...sxirruntime.ParseOption) error
	holds := true
	for i, in := range inputs {
		for _, r := range []struct {
			name    string
			on, off reads
		}{
			{"whole", func(s string, o ...sxirruntime.ParseOption) error { _, err := ParseValueReader(strings.NewReader(s), o...); return err },
				func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValueReader(strings.NewReader(s), o...); return err }},
			{"whole, in the unit bytes", func(s string, o ...sxirruntime.ParseOption) error { _, err := ParseValueReader(strings.NewReader(s), append(o, WithUnit(Bytes))...); return err },
				func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValueReader(strings.NewReader(s), append(o, off.WithUnit(off.Bytes))...); return err }},
			{"single bytes", func(s string, o ...sxirruntime.ParseOption) error { _, err := ParseValueReader(iotest.OneByteReader(strings.NewReader(s)), o...); return err },
				func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValueReader(iotest.OneByteReader(strings.NewReader(s)), o...); return err }},
			{"a source with a size", func(s string, o ...sxirruntime.ParseOption) error { _, err := ParseValueReaderAt(strings.NewReader(s), int64(len(s)), o...); return err },
				func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValueReaderAt(strings.NewReader(s), int64(len(s)), o...); return err }},
		} {
			on, off := least(t, r.on, in), least(t, r.off, in)
			t.Logf("input %d of %d bytes read as %s: least Memory %d on, %d off", i, len(in), r.name, on, off)
			if on > off {
				holds = false
				if SAME {
					t.Errorf("input %d of %d bytes read as %s: least Memory %d on, %d off, want at most", i, len(in), r.name, on, off)
				}
			}
		}
	}
	if !SAME && holds {
		t.Error("no input needs more least Memory than with the parser off, want one that does")
	}
}
`

// TestTypedLoweringCaptureCosts checks the costs of captureCostChecks: that a capture keeps the offsets of its match,
// so that one in an alternative that fails after it makes no match cell, that string nodes need no more Memory on
// reader input than with the parser off (also those of readerMemoryCases), and that the captures that keep the
// dynamic form keep the Memory and the allocations of the parser off. Each mutant of captureCostChecks must be caught.
func TestTypedLoweringCaptureCosts(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated typed parsers")
	}
	files := map[string]string{"go.mod": codegentest.GoMod("capcosts")}
	gen := func(grammar string, noExpectations bool) (on, off string) {
		t.Helper()
		g, err := parseTest(grammar)
		if err != nil {
			t.Fatal(err)
		}
		one := func(opt map[string]int) string {
			t.Helper()
			generate := codegentest.Generate
			if noExpectations {
				generate = codegentest.GenerateRaw
			}
			out, err := generate(t, g, common.GenOptions{Package: "capcosts", Module: "capcosts", Start: "main", Lib: common.LibImport, Types: true, Opt: opt})
			if err != nil {
				t.Fatal(err)
			}
			return string(codegentest.MergeGenerated(out))
		}
		return one(typedLoweringOn), one(typedLoweringOff)
	}
	// add adds the package pkg of the check name: the parser code, with the consumer of it and the parser off.
	add := func(name, pkg, code, consumer string, same bool) {
		files[name+"/"+pkg+"/parser.go"] = code
		test := "package capcosts\n\nimport (\n\t\"strings\"\n\t\"testing\"\n\t\"testing/iotest\"\n\n\toff \"capcosts/" + name + "/off\"\n\tsxirruntime \"syntaxir.dev/sxir/pkg/runtime\"\n)\n\n" +
			"var _ = strings.Repeat\n\nfunc ON(s string, o ...sxirruntime.ParseOption) error { _, err := ParseValue(s, o...); return err }\n\n" +
			"func OFF(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValue(s, o...); return err }\n" + captureCostHelpers + "\n" + consumer + "\n"
		files[name+"/"+pkg+"/cost_test.go"] = strings.ReplaceAll(test, "SAME", fmt.Sprint(same))
	}
	for _, c := range captureCostChecks {
		on, off := gen(c.grammar, c.noExpectations)
		mutant := regexp.MustCompile(c.mutant).ReplaceAllString(on, c.new)
		if mutant == on {
			t.Fatalf("%s: the mutant changes nothing", c.name)
		}
		files[c.name+"/off/parser.go"] = off
		add(c.name, "on", on, c.consumer, true)
		add(c.name, "mutant", mutant, c.consumer, false)
	}
	for _, c := range readerMemoryCases {
		on, off := gen(c.Src, false)
		files[c.Name+"/off/parser.go"] = off
		add(c.Name, "on", on, fmt.Sprintf("func TestCost(t *testing.T) { atMost(t, %#v...) }", c.Inputs), true)
	}
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestTypedLoweringReader checks ParseValueReader and ParseValueReaderAt with typed-lowering on: the values, errors and
// units of every case of typedLoweringCases equal those of ParseValue of the same input, in both units, for four shapes
// of the reads and a source with a size.
func TestTypedLoweringReader(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := "go"
		for _, m := range codegentest.GeneratedReaderMismatchesOpt(t, goBin, typedLoweringCases, typedLoweringOn) {
			t.Error(m)
		}
	})
}

// TestTypedLoweringLimitBoundary checks that typed-lowering keeps every event where it was: for each input of
// typedLoweringCases, the parsers with it on and off succeed at the same least compute limit and fail alike below it.
func TestTypedLoweringLimitBoundary(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated typed consumers")
	}
	limitBoundary(t, typedlower.TypedLowering, typedLoweringCases, common.GenOptions{Opt: typedLoweringOn}, common.GenOptions{Opt: typedLoweringOff})
}

// tracedStatic matches a function of a traced table that returns a value of a static type.
var tracedStatic = regexp.MustCompile(`func \w+Traced(ObservedBody)?\(p \*\w+\.TParser\) \((\*?types\.\w+), bool\)`)

// TestTypedLoweringObserved compares the observed parses of parsers with typed-lowering on and off, which run the
// traced tables: the values, the errors, the trace and the profile are equal, and so are the value and the error
// of the parse that is not observed. The long tier runs the corpus of the typed parsers too.
func TestTypedLoweringObserved(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testTypedLoweringObserved)
}

func testTypedLoweringObserved(t *testing.T) {
	cases := append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.ListFieldsCases...)
	if codegentest.Long() {
		cases = append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...)
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("typedobserved"))
	lowered := 0
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for pkg, on := range map[string]int{"off": 0, "on": 1} {
			code := codegentest.GeneratePackageIn(t, dir, "typedobserved", fmt.Sprintf("c%d%s", i, pkg), g, common.GenOptions{Start: "main", Types: true, Observability: true,
				Opt: map[string]int{typedlower.TypedLowering: on}})
			if tracedStatic.MatchString(code) {
				if on == 0 {
					t.Errorf("%s: off, a traced function returns a static type", c.Name)
				}
				lowered++
			} else if on == 1 && i < len(typedLoweringCases) {
				t.Errorf("%s: no traced function returns a static type", c.Name)
			}
		}
		inputs := make([][]byte, len(c.Inputs)) // as bytes, since an input need not be valid UTF-8
		for k, in := range c.Inputs {
			inputs[k] = []byte(in)
		}
		write(fmt.Sprintf("t%d/cmp_test.go", i), strings.NewReplacer("OFF", fmt.Sprintf("typedobserved/c%doff", i), "ON", fmt.Sprintf("typedobserved/c%don", i), "INPUTS", fmt.Sprintf("%#v", inputs)).Replace(typedLoweringObservedTest))
	}
	if lowered < len(typedLoweringCases) {
		t.Errorf("%d parsers have traced functions of static types, want at least %d", lowered, len(typedLoweringCases))
	}
	t.Logf("%d of %d parsers have traced functions of static types", lowered, len(cases))
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const typedLoweringObservedTest = `package t

import (
	"encoding/json"
	"fmt"
	"testing"

	off "OFF"
	on "ON"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

func show(v any, err error, more ...any) string {
	b, jerr := json.Marshal(append([]any{v}, more...))
	return fmt.Sprint(string(b), " ", err, " ", jerr)
}

func TestEqual(t *testing.T) {
	events := 0
	for _, b := range INPUTS {
		in := string(b)
		for _, bytes := range []bool{false, true} {
			u, w := off.CodePoints, on.CodePoints
			if bytes {
				u, w = off.Bytes, on.Bytes
			}
			v1, e1 := off.ParseValue(in, off.WithUnit(u))
			v2, e2 := on.ParseValue(in, on.WithUnit(w))
			if a, b := show(v1, e1), show(v2, e2); a != b {
				t.Errorf("%q, not observed:\noff %s\non  %s", in, a, b)
			}
			var t1 []off.TraceEvent
			var t2 []on.TraceEvent
			v1, e1 = off.ParseValue(in, off.WithUnit(u), off.WithTrace(func(e off.TraceEvent) { t1 = append(t1, e) }))
			v2, e2 = on.ParseValue(in, on.WithUnit(w), on.WithTrace(func(e on.TraceEvent) { t2 = append(t2, e) }))
			if a, b := show(v1, e1, t1), show(v2, e2, t2); a != b {
				t.Errorf("%q, traced:\noff %s\non  %s", in, a, b)
			}
			events += len(t2)
			var p1, p2 sxirinstrument.Profile
			v1, e1 = off.ParseValue(in, off.WithUnit(u), off.WithProfile(&p1))
			v2, e2 = on.ParseValue(in, on.WithUnit(w), on.WithProfile(&p2))
			if a, b := show(v1, e1, p1), show(v2, e2, p2); a != b {
				t.Errorf("%q, profiled:\noff %s\non  %s", in, a, b)
			}
		}
	}
	if events == 0 {
		t.Error("no parse was traced")
	}
}
`

// constructorCall and constructorDecl match the calls and the declarations of the constructors of typed structs.
var (
	constructorCall = regexp.MustCompile(`\b(?:tnewc?|tmk)_\w+\(`)
	constructorDecl = regexp.MustCompile(`(?m)^func ((?:tnewc?|tmk)_\w+\()`)
)

// TestTypedLoweringGenerates generates a parser with typed-lowering on of each grammar of the repository with each
// combination of options that gives the typed table another form, and checks that the parser declares the
// constructors that it calls. It builds the parsers of the memory profile, whose storage is the parser's own. The
// default tier takes three small grammars.
func TestTypedLoweringGenerates(t *testing.T) {
	t.Parallel()
	options := []struct {
		name string
		opts common.GenOptions
	}{
		{"plain", common.GenOptions{}},
		{"observability", common.GenOptions{Observability: true}},
		{"observability, typed only", common.GenOptions{Observability: true, TypedOnly: true}},
		{"observability, no limits", common.GenOptions{Observability: true, NoLimitControls: true}},
		{"observability, typed only, no limits", common.GenOptions{Observability: true, TypedOnly: true, NoLimitControls: true}},
		{"observability, document", common.GenOptions{Observability: true, Document: true}},
		{"observability, recognize, expectations", common.GenOptions{Observability: true, Recognize: true, Expectations: true}},
		{"observability, spanless", common.GenOptions{Observability: true, Opt: map[string]int{"spanless-values": 1}}},
		{"observability, unfused actions", common.GenOptions{Observability: true, NoOpt: []string{"concat-fusion", "go-list-fields", "fused-fields"}}},
		{"typed only", common.GenOptions{TypedOnly: true}},
		{"no limits", common.GenOptions{NoLimitControls: true}},
		{"document", common.GenOptions{Document: true}},
		{"stream", common.GenOptions{Stream: true}},
		{"stream, observability", common.GenOptions{Stream: true, Observability: true}},
		{"size", common.GenOptions{Optimize: "size", Observability: true}},
		{"memory", common.GenOptions{Optimize: "memory", Observability: true}},
	}
	var paths []string
	grammars, err := filepath.Glob("../../../../../testdata/grammars/*/*.sxir")
	if err != nil || len(grammars) == 0 {
		t.Fatalf("%d grammars of testdata/grammars, %v", len(grammars), err)
	}
	examples, err := filepath.Glob("../../../../../examples/*/*.sxir")
	if err != nil || len(examples) == 0 {
		t.Fatalf("%d grammars of examples, %v", len(examples), err)
	}
	paths = append(append(paths, grammars...), examples...)
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".sxir")
		t.Run(name, func(t *testing.T) {
			if !codegentest.Long() && name != "json" && name != "csv" && name != "minilang" {
				t.Skip("long tier only: a larger grammar, or one without another shape")
			}
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			g, err := parseTest(string(src))
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range options {
				if o.opts.Stream && !strings.Contains(string(src), "#stream") {
					continue // a stream parser needs a #stream repetition
				}
				opts := o.opts
				opts.Package, opts.Module, opts.Types, opts.Lib = "p", "example.com/p", true, common.LibImport
				opts.Opt = map[string]int{typedlower.TypedLowering: 1}
				for k, v := range o.opts.Opt {
					opts.Opt[k] = v
				}
				files, err := codegentest.GenerateRaw(t, g, opts)
				if err != nil {
					t.Errorf("%s: %v", o.name, err)
					continue
				}
				if opts.Optimize == "memory" {
					buildGenerated(t, files)
				}
				code := codegentest.MergeGenerated(files)
				declared := map[string]bool{}
				for _, m := range constructorDecl.FindAllStringSubmatch(string(code), -1) {
					declared[m[1]] = true
				}
				for _, c := range constructorCall.FindAllString(string(code), -1) {
					if !declared[c] {
						t.Errorf("%s: the parser calls %s), which it does not declare", o.name, c)
						declared[c] = true
					}
				}
			}
		})
	}
}

// buildGenerated builds the generated package of files, whose module is example.com/p.
func buildGenerated(t *testing.T, files []common.GeneratedFile) {
	t.Helper()
	dir := t.TempDir()
	codegentest.WriteGenerated(t, dir, "example.com/p", files)
	cmd := childexec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the parser does not build: %v\n%s", err, out[:min(len(out), 8000)])
	}
}
