//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedLoweringForms are grammars whose lists and captures have the forms at the edges of the conditions of the lowering:
// elements that may be missing, a capture read by two fields, parts that nested concatenations give in another order,
// list rules under an optional, elements inside lookaheads and recursion, actions that fail after they made a list,
// several lists of one type on one stack, list rules on ways that fail, in recursion, under a recovery and under an
// Operators Rule, and captures that several ways or no way assigns.
var typedLoweringForms = []codegentest.Case{
	{Name: "optional element", Src: `type W = node[string]
type D = { Parts []*W; K int }
@start
rule main D = d:dot $$ => $d
rule dot D = first:word rest:("," w:word?)* => D{Parts: concat(list($first), map($rest, (x) => x.$w)), K: 3}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a", "a,", "a,,b,", "a,é,,", "a;", ""}},
	{Name: "optional struct element", Src: `type W = node[string]
type P = { N W }
type D = { Parts []*P }
@start
rule main D = d:dot $$ => $d
rule dot D = rest:("," w:pair?)* => D{Parts: map($rest, (x) => x.$w)}
rule pair P = n:word => P{N: $n}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"", ",", ",a,,b,", "a"}},
	{Name: "two alternatives of an element", Src: `type W = node[string]
type D = { Parts []W; Q *W }
@start
rule main D = d:dot $$ => $d
rule dot D = rest:(w:word "," / w:word ";" / "<" w:word ">")* q:word? => D{Parts: map($rest, (x) => x.$w), Q: $q}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"", "a,b;<c>d", "a,b;<c", "a,b;c", "é;"}},
	{Name: "nested concatenations", Src: `type W = node[string]
type D = { Parts []W }
@start
rule main D = d:(one / two) $$ => $d
rule one D = a:word rest:("," w:word)* ":" b:word c:word2 => D{Parts: concat(concat(list($a), map($rest, (x) => x.$w)), list($b), list($c))}
rule two D = a:word rest:("," w:word)* ":" b:word => D{Parts: concat(list($b), concat(map($rest, (x) => x.$w), list($a)))}
rule word2 W = ("!" [0-9]+) #atomic
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a:b", "a,b,c:d", "a,b:c!1", "a:b!", "a,b", ""}},
	{Name: "a capture read twice", Src: `type W = node[string]
type P = { N W }
type D = { A []P; B []P; X P; Y P }
@start
rule main D = d:dot $$ => $d
rule dot D = x:pair rest:("," w:pair)* => D{A: map($rest, (x) => x.$w), B: map($rest, (x) => x.$w), X: $x, Y: $x}
rule pair P = n:word => P{N: $n}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a", "a,b,c", "a,"}},
	{Name: "action errors", Src: `type W = node[string]
type D = { Parts []W; K int; L int }
type O = { D D; E D }
@start
rule main O = d:dot ";" e:err $$ => O{D: $d, E: $e}
rule dot D = a:word rest:("," w:word)* => D{Parts: concat(list($a), map($rest, (x) => x.$w)), K: 1, L: 12 / (len(text($a)) - 2)}
rule err D = a:word rest:("," w:word)* => D{Parts: concat(list($a), map($rest, (x) => x.$w)), K: 12 / (len($rest) - 2)}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a;b", "aa;b", "a,b;c,d,e", "a;c,d", "aa", ""}},
	{Name: "optional list rule", Src: `type W = node[string]
type D = { Parts []W; Rest []W }
@start
rule main D = d:dot $$ => $d
rule dot D = "(" a:words? ")" b:others => D{Parts: concat($a), Rest: $b}
rule words []W = a:word rest:("," w:word)* => concat(list($a), map($rest, (x) => x.$w))
rule others []W = rest:("." w:word)* => map($rest, (x) => x.$w)
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"()", "(a,b).c.d", "(a).c.", "(a,)", "("}},
	{Name: "counted repetitions", Src: `type W = node[string]
type D = { Parts []W }
@start
rule main D = d:(three / one) $$ => $d
rule three D = rest:(w:word ",") #repeat(3,4) => D{Parts: map($rest, (x) => x.$w)}
rule one D = rest:(w:word ",")+ => D{Parts: map($rest, (x) => x.$w)}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a,", "a,b,", "a,b,c,", "a,b,c,d,", "a,b,c,d,e,", "a,b,c", ""}},
	{Name: "elements in lookaheads", Src: `type W = node[string]
type D = { Parts []W; Sub []D }
@start
rule main D = d:dot $$ => $d
rule dot D = &("[" dot) "[" rest:(w:word ",")* subs:(d:dot)* "]" => D{Parts: map($rest, (x) => x.$w), Sub: map($subs, (x) => x.$d)} 
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"[]", "[a,b,]", "[a,[]]", "[a,b,"}},
	{Name: "recursive lists", Src: `type W = node[string]
type D = { Parts []W; Sub []D; After []W }
@start
rule main D = d:dot $$ => $d
rule dot D = !"[x" "[" rest:(w:word ",")* subs:(d:dot)* more:(w:word ",")* "]" / "[" rest:("x" w:word ",")* subs:(d:dot)* more:(w:word ".")* "]" => D{Parts: map($rest, (x) => x.$w), Sub: map($subs, (x) => x.$d), After: map($more, (x) => x.$w)}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"[]", "[a,b,[c,]d,]", "[a,[b,[c,][]e,]f,]", "[xa,[b,]c.]", "[a,b,[c,]d,", "[xa,[xb,c,]"}},
	{Name: "named kinds and literals", Src: "type W = node[string]\ntype D = { Parts []W; L node[string]; M node[string] }\n@start\nrule main D = d:dot $$ => $d\nrule dot D = l:\"\\u{fffd}a\" rest:(w:word \",\")* m:(. #atomic) => D{Parts: map($rest, (x) => x.$w), L: $l, M: $m}\nrule word W = ([^,.]+) #atomic", Inputs: []string{"\xffa.", "\xffa\xfe,b,.", "\xef\xbf\xbda\xe2\x82,\xff"}},
	{Name: "field read by another action", Src: `type W = node[string]
type D = { A []W; N int }
type O = { D D; P []W }
@start
rule main O = d:dot ";" e:dot $$ => O{D: $e, P: $d.A}
rule dot D = a:word as:("," w:word)* => D{A: concat(list($a), map($as, (x) => x.$w)), N: 1}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a;b", "a,b;c,d,é", "a;", ""}},
	{Name: "captures assigned on several ways", Src: `type W = node[string]
type P = { N W }
type D = { A *W; B *P; C *W; Ws []W }
@start
rule main D = d:dot $$ => $d
rule dot D = (a:word "," / a:word ";" b:pair? / "!" b:pair) (c:word "." / c:word &"?" / "")  ws:(w:word? ",")* "?"? => D{A: $a, B: $b, C: $c, Ws: concat(list(), list())}
rule pair P = "(" n:word ")" => P{N: $n}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a,", "a;", "a;(b)", "a;(b", "!(é)c.", "!(é)c", "!(é)c?", "a,b.", "a,b,", "a,b,c,?", ""}},
	{Name: "a repeated capture in an iteration", Src: `type W = node[string]
type I = { A W; B *W }
type D = { Is []I; L *W }
@start
rule main D = d:dot $$ => $d
rule dot D = is:(i:item)* l:word? => D{Is: map($is, (x) => x.$i), L: $l}
rule item I = a:word (b:word2 "," / ";") => I{A: $a, B: $b}
rule word2 W = ([0-9é]+) #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a1,b;c", "a1;", "a1,b2,cé,d;", "a1,b2", ""}},
	{Name: "list rules on failing ways", Src: `type W = node[string]
type D = { A []W; B []W }
@start
rule main D = d:(one / two / three / four) $$ => $d
rule one D = "1" (a:words1 ";" / a:words2 "." / "-") b:others => D{A: concat($a), B: $b}
rule two D = "2" a:word2 (x:more1 "!" / x:more2 "?" y:word) => D{A: concat(list($a), $x), B: list()}
rule three D = "3" x:more3 ys:(y:word ":")* z:more4? => D{A: concat($x, map($ys, (e) => e.$y), $z)}
rule four D = "4" x:more5 ys:(y:word ":")* => D{A: concat($x, map($ys, (e) => e.$y)), B: list()}
rule words1 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule words2 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule others []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule more1 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule more2 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule more3 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule more4 []W = "/" ws:("," w:word)* "/" => map($ws, (x) => x.$w)
rule more5 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule word2 W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"1,a,b;,c", "1,a.,é,d", "1,a.", "1-,x", "1;", "27,a,b!", "27?é", "3,a,b", "3,a,bc:d:/,e,f/", "3/,e", "3c:/,e", "4,a,bc:d:", "27,a", ""}},
	{Name: "recursion through list rules", Src: `type W = node[string]
type T = { N W; K []T; S []W }
@start
rule main T = t:tree $$ => $t
rule tree T = n:word "(" k:kids? ")" s:(w:word ".")* => T{N: $n, K: concat($k), S: map($s, (x) => x.$w)}
rule kids []T = first:tree rest:("," t:tree)* => concat(list($first), map($rest, (x) => x.$t))
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a()", "a(b(),c(d()e.f.)é.)g.", "a(b(c(d(),e()),f())g.,h())", "a(b(),c(", "a(b()", ""}},
	{Name: "left recursion over list rules", Src: `type W = node[string]
type E = { L *E; Ws []W }
@start
rule main E = e:sum $$ => $e
rule sum E = add / one
rule add E = l:sum "+" ws:words1 => E{L: $l, Ws: concat($ws)}
rule one E = ws:words2 => E{Ws: concat($ws)}
rule words1 []W = a:word ws:("," w:word)* => concat(list($a), map($ws, (x) => x.$w))
rule words2 []W = a:word ws:("," w:word)* => concat(list($a), map($ws, (x) => x.$w))
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a", "a,b+c,d+é", "a+", "a,b+c,", ""}},
	{Name: "recovery around lists", Src: `type W = node[string]
type S = { N W; Ws []W }
type Out = { Ss []_; K int }
@start
rule main Out = ss:(s:stmt ";")* $$ => Out{Ss: map($ss, (x) => x.$s), K: 1}
rule stmt = st #recover(skip=(![;] .)*)
rule st S = n:word "=" ws:words "." => S{N: $n, Ws: concat($ws)}
rule words []W = a:word ws:("," w:word)* => concat(list($a), map($ws, (x) => x.$w))
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a=b,c.;", "a=b,;d=e.;", "a=b,c;d=e,f.;", "a=b.;c=d,e.x;f=g,h.;", ";", ""}},
	{Name: "operators over list rules", Src: `type W = node[string]
type C = { F W; As []E }
type B = { L E; R E }
type N = { X E }
type E ~ W | C | B | N
type O = { Es []E }
@start
rule main O = es:(e:expr ";")* $$ => O{Es: map($es, (x) => x.$e)}
rule expr E = #operators {
    skip [ ]*
    operand f:word "(" a:args ")" => C{F: $f, As: $a}
    operand word
    operand "(" e:expr ")" => $e
    level { infix left "+" => B{L: $lhs, R: $rhs} }
    level { infix none "=" => B{L: $lhs, R: $rhs} }
    level { prefix "-" => N{X: $rhs} }
    level { postfix "!" => N{X: $lhs} }
}
rule args []E = a:expr as:("," e:expr)* => concat(list($a), map($as, (x) => x.$e))
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a;", "é(b, c+d, f(g,h)!)+ -i;", "(é)+b;", "((é)+b)!;a=b=c;", "a(b,c", "a=b;c(d)=é(😁+(a));", "a+;", ""}},
	{Name: "optional captures in an iteration", Src: `type W = node[string]
type I = { A W; B *W }
type D = { Is []I; L *W; K int }
@start
rule main D = d:dot $$ => $d
rule dot D = is:(a:word b:num? ",")* l:word? => D{Is: map($is, (x) => I{A: x.$a, B: x.$b}), L: $l, K: 1}
rule num W = ([0-9é]+) #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a1,b,c2,", "a1,b,", "a1,b2,c", "a,b1,c,d", "a1,b", ""}},
	{Name: "optional captures read by a predicate", Src: `type W = node[string]
type D = { A *W; B *W; C int }
@start
rule main D = d:dot $$ => $d
rule dot D = (a:num? b:word? "," {$a != nil || $b != nil})* (a2:num / b2:word)? (c:num ":" / c:word ";" / "") {$c == nil || len(text($c)) < 3} => D{A: $a2, B: $b2, C: 1}
rule num W = ([0-9é]+) #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"1a,b,2,", "1a,,", "a,1", "1,ab;", "1,2:", "a,abc;", "a,b", ""}},
	{Name: "one name on both sides of a failure", Src: `type W = node[string]
type P = { N W }
type D = { A *W; P *P; T _ }
@start
rule main D = d:dot $$ => $d
rule dot D = ((a:word p:pair "!" / a:num) / a:word (p:pair)?) ";"? => D{A: $a, P: $p, T: $a}
rule pair P = "(" n:word ")" => P{N: $n}
rule num W = ([0-9é]+) #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a(b)!", "a(b)", "a(b", "a", "1", "a;", ""}},
	{Name: "lists of one type, ordered", Src: `type W = node[string]
type D = { As []W; Bs []W; Cs []W }
@start
rule main D = d:dot $$ => $d
rule dot D = a:word p:("," u:word)* ":" b:word q:("," v:word)* r:("." w:word)* => D{As: concat(list($a), map($p, (x) => x.$u)), Bs: concat(list($b), map($q, (x) => x.$v)), Cs: map($r, (x) => x.$w)}
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a,b,é:c,d.e.f", "a:b", "a:b.c", "a,b:c,", ""}},
	{Name: "lists of one type, singles late and early", Src: `type W = node[string]
type D = { As []W; Bs []W; Cs []W }
@start
rule main D = d:dot $$ => $d
rule dot D = p:(u:word ",")* "/" a:word ":" q:(v:word ",")* "/" b:word c:num => D{As: concat(map($p, (x) => x.$u), list($a)), Bs: concat(map($q, (x) => x.$v), list($b)), Cs: list($c)}
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a,b,/c:d,é,/f1", "/a:/b2", "a,/b:c,/", "a,/b:c,/d", ""}},
	{Name: "lists of one type, against the order of the fields", Src: `type W = node[string]
type D = { As []W; Bs []W; Cs []W }
@start
rule main D = d:dot $$ => $d
rule dot D = a:word p:(u:word ",")* "/" b:num c:num => D{Cs: map($p, (x) => x.$u), As: list($c, $b), Bs: list($a)}
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"/1", "ab,c,/12", "a/1", "ab,é,/1", ""}},
	{Name: "lists of one type, list rules", Src: `type W = node[string]
type D = { As []W; Bs []W; Cs []W }
@start
rule main D = d:dot $$ => $d
rule dot D = p:words1 b:num ":" q:words2 "/" r:(v:word ";")* => D{As: concat($p, list($b)), Bs: concat($q), Cs: map($r, (x) => x.$v)}
rule words1 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule words2 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{",a,b1:,c,de/f;g;", "1:/", ",a1:,b/", "1:,/", "1:,a/b", "1", ""}},
	{Name: "lists of one type, optional list rules", Src: `type W = node[string]
type D = { As []W; Bs []W; Cs []W }
@start
rule main D = d:dot $$ => $d
rule dot D = p:words1? b:num ":" (q:words2 "!" / "?") r:(v:word ";")* => D{As: concat($p, list($b)), Bs: concat($q), Cs: map($r, (x) => x.$v)}
rule words1 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule words2 []W = ws:("," w:word)* => map($ws, (x) => x.$w)
rule num W = ([0-9]+) #atomic
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{",a,b1:,c,d!e;f;", "1:?", "1:!", ",a1:,b?", ",a1:?c;", "1:,b!c", ""}},
	{Name: "a list in a field after the first sixty-four", Src: `type W = node[string]
type D = { K W; F0 []W; F1 []W; F2 []W; F3 []W; F4 []W; F5 []W; F6 []W; F7 []W; F8 []W; F9 []W; F10 []W; F11 []W; F12 []W; F13 []W; F14 []W; F15 []W; F16 []W; F17 []W; F18 []W; F19 []W; F20 []W; F21 []W; F22 []W; F23 []W; F24 []W; F25 []W; F26 []W; F27 []W; F28 []W; F29 []W; F30 []W; F31 []W; F32 []W; F33 []W; F34 []W; F35 []W; F36 []W; F37 []W; F38 []W; F39 []W; F40 []W; F41 []W; F42 []W; F43 []W; F44 []W; F45 []W; F46 []W; F47 []W; F48 []W; F49 []W; F50 []W; F51 []W; F52 []W; F53 []W; F54 []W; F55 []W; F56 []W; F57 []W; F58 []W; F59 []W; F60 []W; F61 []W; F62 []W; F63 []W; F64 []W; F65 []W }
@start
rule main D = d:dot $$ => $d
rule dot D = k:word a:("," w:word)* ";" b:("," w:word)* => D{K: $k, F3: map($a, (x) => x.$w), F65: map($b, (x) => x.$w)}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a;", "a,b;,c,d", "a,b;,", ""}},
	{Name: "single elements after a repetition", Src: `type W = node[string]
type D = { Parts []W }
@start
rule main D = d:dot $$ => $d
rule dot D = a:word rest:("," w:word)* ":" b:word c:word2 => D{Parts: concat(list($a), map($rest, (x) => x.$w), list($b), list($c))}
rule word2 W = ("!" [0-9]+) #atomic
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a:b!1", "a,b,c:d!22", "a,b:c", "a,b", ""}},
	{Name: "lists around a recursion", Src: `type W = node[string]
type D = { Parts []W; Sub []D; After []W }
@start
rule main D = d:dot $$ => $d
rule dot D = "[" subs:(d:dot)* more:(w:word ",")* "]" => D{Sub: map($subs, (x) => x.$d), After: map($more, (x) => x.$w)}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"[]", "[[c,]d,]", "[[[c,][]e,]f,é,]", "[[[c,]d,]", "[[b,"}},
	{Name: "an action that fails after a list was made", Src: `type W = node[string]
type D = { Parts []W; N W }
type O = { D D; K int }
@start
rule main O = o:(one ";")? p:two $$ => $p
rule one O = n:word "=" d:dot "!" => O{D: $d, K: 12 / (len(text($n)) - 2)}
rule two O = n:word "=" d:dot => O{D: $d, K: 12 / (len(text($n)) - 1)}
rule dot D = n:word rest:("," w:word)* => D{Parts: map($rest, (x) => x.$w), N: $n}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"ab=c", "a=b", "ab=a,b,c", "a=a,b,c", "a=c!;bc=c,d", "ab=c,c!;bc=c,d", "abc=c,é!;bc=c,d", "abc=c,é!;b=c,d", "abc=c,é!;", ""}},
}

// typedLoweringNoLists names the forms of typedLoweringForms whose lists stay dynamic, since a condition of the
// lowering excludes them.
var typedLoweringNoLists = map[string]bool{
	"optional element":                             true,
	"optional struct element":                      true,
	"two alternatives of an element":               true,
	"nested concatenations":                        true,
	"a capture read twice":                         true,
	"action errors":                                true,
	"recursive lists":                              true,
	"field read by another action":                 true,
	"captures assigned on several ways":            true,
	"optional captures in an iteration":            true,
	"optional captures read by a predicate":        true,
	"one name on both sides of a failure":          true,
	"lists of one type, list rules":                true,
	"lists of one type, optional list rules":       true,
	"a list in a field after the first sixty-four": true,
}

// TestTypedLoweringForms compares the parsers of typedLoweringForms with typed-lowering on with the engine (errors and
// units), with the conversion of the Node result (values), with ParseValue on reader input, and with the setting off
// (the least compute limit at which each input parses). The parser of each form
// gathers lists on scratch stacks, except for those of typedLoweringNoLists, and that of the setting off gathers none.
func TestTypedLoweringForms(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range typedLoweringForms {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, opt := range []map[string]int{typedLoweringOn, typedLoweringOff} {
				g, err := parseTest(c.Src)
				if err != nil {
					t.Fatal(err)
				}
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, Opt: opt})
				if err != nil {
					t.Fatal(err)
				}
				want := opt[typedlower.TypedLowering] != 0 && !typedLoweringNoLists[c.Name]
				if got := strings.Contains(string(code), ".Push("); got != want {
					t.Errorf("with %v the parser gathers lists on scratch stacks: %v, want %v", opt, got, want)
				}
			}
			cases := []codegentest.Case{c}
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, common.GenOptions{Opt: typedLoweringOn}, nil) {
				t.Error(m)
			}
			codegentest.GeneratedTypesCorpusTyped(t, "go", cases, common.GenOptions{Opt: typedLoweringOn}, codegentest.ConvertRoute(), 1)
			for _, m := range codegentest.GeneratedReaderMismatchesOpt(t, "go", cases, typedLoweringOn) {
				t.Error("reader: ", m)
			}
			limitBoundary(t, "typed-lowering", cases, common.GenOptions{Opt: typedLoweringOn}, common.GenOptions{Opt: typedLoweringOff})
		})
	}
}
