package codegentest

import (
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/limits"
)

// Mutants returns n random edits of each input (a character inserted, deleted or replaced, or two
// characters swapped, up to three times), with characters from the inputs, reproducibly for a seed.
func Mutants(inputs []string, n int, seed uint64) []string {
	rng := rand.New(rand.NewPCG(seed, 1))
	var pool []rune
	for _, in := range inputs {
		pool = append(pool, []rune(in)...)
	}
	if len(pool) == 0 {
		return nil
	}
	var out []string
	for _, in := range inputs {
		for range n {
			rs := []rune(in)
			for range 1 + rng.IntN(3) {
				i := rng.IntN(len(rs) + 1)
				switch c := pool[rng.IntN(len(pool))]; rng.IntN(4) {
				case 0:
					rs = append(rs[:i], append([]rune{c}, rs[i:]...)...)
				case 1:
					if i < len(rs) {
						rs = append(rs[:i], rs[i+1:]...)
					}
				case 2:
					if i < len(rs) {
						rs[i] = c
					}
				default:
					if i+1 < len(rs) {
						rs[i], rs[i+1] = rs[i+1], rs[i]
					}
				}
			}
			out = append(out, string(rs))
		}
	}
	return out
}

// GeneratedTypesCases returns the grammars of TestGeneratedTypes: the corpus, a nesting limit and
// the typed grammar, with mutated inputs for the grammars written for direct rules.
func GeneratedTypesCases(t *testing.T) []Case {
	// Exactly at and just beyond the nesting limit, through direct rules (as in
	// TestGeneratedParsersMatchEngine).
	cases := append(GenCorpus(t), Case{Name: "nesting limit", Src: `type R = { T node[string] }
rule main R = t:n #atomic => R{T: $t}
rule n = "(" n ")" / "x"`, Inputs: []string{strings.Repeat("(", limits.DefaultMaxDepth-2) + "x" + strings.Repeat(")", limits.DefaultMaxDepth-2),
		strings.Repeat("(", limits.DefaultMaxDepth-1) + "x" + strings.Repeat(")", limits.DefaultMaxDepth-1)}})
	cases = append(cases, TypedLeaderValueCases...)
	cases = append(cases, AbsentValuesCase)
	cases = append(cases, RuleOptionCases...)
	cases = append(cases, JoinConversionCases...)
	cases = append(cases, ListFieldsCases...)
	cases = append(cases, Case{Name: "typed", Src: TypedGrammar, Inputs: []string{"f(1,x)!?;[3];zz", "f(1,(;g();", "f(a);"}})
	// The grammars written for direct rules also get mutated inputs, which reach other partial
	// matches and failures than the written ones.
	for i := range cases {
		if strings.Contains(cases[i].Name, "typed/direct_") {
			cases[i].Inputs = append(cases[i].Inputs, Mutants(cases[i].Inputs, 8, uint64(i))...)
		}
	}
	return cases
}

// AbsentValuesCase converts options of every scalar type, present and absent, and tuples that are
// set, hold an absent element or are left unset: an absent option is nil (null) whatever its element
// type, never the zero value of the element, and an unset tuple is the tuple of the zero values of
// its elements, never nil.
var AbsentValuesCase = Case{Name: "absent options and tuples", Src: `type S = { I *int; S *string; B *bool; T (string, *int); U (int, bool) }
@start
rule main S = (
    ("-" $$ => S{}) /
    ("+" $$ => S{I: 1, S: "s", B: true, T: ("t", 2), U: (3, true)}) /
    ("~" $$ => S{I: nil, S: nil, B: nil, T: ("t", nil)}) /
    ("0" $$ => S{I: 0, S: "", B: false, T: ("", 0), U: (0, false)})
)`, Inputs: []string{"-", "+", "~", "0", "x"}}

// JoinConversionCases convert values to joins of structs and named string nodes, in lists and
// single fields: a struct member is its own value, a string node of a named member is converted by
// its node type, a string node of a named type that is no member converts to the unnamed string node
// member, and the members of an open join that are neither (an unnamed node, an error value) take
// the join's general conversion.
var JoinConversionCases = []Case{
	{Name: "closed join of a struct and named string nodes", Src: `type K = { W Word }
type Word = node[string]
type Num = node[string]
type J ~ K | Word | Num
type Doc = { Items []J; Last J; Inner K }
@start
rule main Doc = xs:(j:item "," => $j)* l:item ";" i:k $$ => Doc{Items: $xs.Value, Last: $l, Inner: $i}
rule item J = k / word / num
rule k K = "<" w:word ">" => K{W: $w}
rule word Word = ([a-z]+) #atomic
rule num Num = ([0-9]+) #atomic`, Inputs: []string{"a;<b>", "1,<x>,yz;<w>", "<a>,2;<c>", "12;<q>", "a,;<b>", "<1>;<b>", ""}},
	{Name: "closed join with an unnamed string node member", Src: `type K = { W string }
type Num = node[string]
type Word = node[string]
type J ~ K | Num | node[string]
type Doc = { Items []J; Last J }
@start
rule main Doc = xs:(j:item "," => $j)* l:item $$ => Doc{Items: $xs.Value, Last: $l}
rule item J = k / num / named / raw
rule k K = "<" w:[a-z]+ ">" => K{W: text($w)}
rule num Num = ([0-9]+) #atomic
rule named node[string] = "#" w:word => $w
rule word Word = ([a-z]+) #atomic
rule raw node[string] = ([A-Z]+) #atomic`, Inputs: []string{"#a", "1,<x>,#yz", "<a>,2,AB", "AB,#c,3", "#a,,B", "<1>", "a", ""}},
	{Name: "open join with unnamed nodes and errors", Src: `type S = { T string }
type Word = node[string]
type J ~ S | Word | node[_] | error
type Doc = { Items []J; Last J }
@start
rule main Doc = xs:item* l:item $$ => Doc{Items: $xs.Value, Last: $l}
rule item J = (s / w / anon) #recover(skip=[^;]+ ";")
rule s S = "<" t:[a-z]+ ">" ";" => S{T: text($t)}
rule w Word = x:word ";" => $x
rule word Word = ([a-z]+) #atomic
rule anon = "#" [0-9]+ ";"`, Inputs: []string{"a;", "<b>;c;#1;", "#12;x;", "?!;a;", "a;??;", "<;b;", ""}},
}

// RuleOptionCases convert options whose elements are written as rules or joins of rules whose
// values are scalars or tuples, as tuple elements, list elements and parts of tuples: such an option
// is a pointer (nullable) like an option of the scalar or tuple written in place, and its absent
// value is nil (null), not the zero value of the element.
var RuleOptionCases = []Case{
	{Name: "options of rule values in a tuple", Src: "rule n = \"1\" => 1\nrule s = \"s\" => \"s\"\nrule b = \"t\" => true\nrule main = x:n? y:s? z:b? $$ => ($x, $y, $z)", Inputs: []string{"", "1", "1st", "s"}},
	{Name: "options of rule values in a list", Src: "rule n = \"1\" => 1\nrule e = (x:n? \",\" => $x)\nrule main = xs:e* $$ => $xs", Inputs: []string{",1,", "1,", ","}},
	{Name: "option of a rule of a tuple", Src: "rule p = \"p\" => (1, \"a\")\nrule main = x:p? \";\" $$ => ($x, 0)", Inputs: []string{";", "p;"}},
	{Name: "option of a join of rules", Src: "rule n = \"1\" => 1\nrule m = \"2\" => 2\nrule main = x:(n / m)? \";\" $$ => ($x, 0)", Inputs: []string{"1;", "2;", ";"}},
}

// TypedLeaderValueCases are left-recursion leaders without an action of their own, whose values
// are not nodes: the results of their alternatives' actions or of the rules they call. The typed
// library finishes a leader's value itself, so the value must survive that, wherever the leader
// is captured, and a node built over it must keep the positions the engine gives it. The typed
// parsers' values are compared with the engine's like those of every other corpus case.
var TypedLeaderValueCases = []Case{
	{Name: "typed leader reads its own value", Src: `rule main string = e:e $$ => $e
rule e string = (l:e "," o:o => $l + $o) / (o:o => $o)
rule o string = x:[a-z] => text($x)`, Inputs: []string{"a", "a,b", "a,b,c", "a,", ""}},
	{Name: "typed leader over a rule call", Src: `rule main string = "<" e:e ">" $$ => "<" + $e + ">"
rule e string = (l:e "+" o:o => $l + $o) / o
rule o string = x:[a-z] => text($x)`, Inputs: []string{"<a>", "<a+b>", "<a+b+c>", "<+>", "<a"}},
	{Name: "typed leader in a plain rule", Src: `rule main string = "[" s:p "]" $$ => $s
rule p string = (l:p "." x:[a-z] => $l + "." + text($x)) / (x:[a-z] => text($x))`, Inputs: []string{"[a]", "[a.b]", "[a.b.c]", "[a.]", "[]"}},
	{Name: "typed leader in an Operators Rule operand", Src: `rule main string = o:ops $$ => $o
rule ops string = #operators {
    operand "[" s:p "]" => "[" + $s + "]"
    operand x:[a-z] => text($x)
    level { infix left "+" => $lhs + "+" + $rhs }
}
rule p string = (l:p "." x:[a-z] => $l + "." + text($x)) / (x:[a-z] => text($x))`, Inputs: []string{"[a]", "[a.b]", "c+[a.b]", "[a.b]+c", "[a", "+"}},
	{Name: "typed leader in a negative lookahead predicate", Src: `rule main string = e:e $$ => $e
rule e string = (l:e !("q" {$l != ""}) c:[a-z] => $l + text($c)) / (d:[0-9] => text($d))`, Inputs: []string{"1a", "1ab", "1q", "1aq", "q", ""}},
	{Name: "typed leader spanned by an operator node", Src: `rule main = v:e $$ => ($v.(node[_]).Start, $v.(node[_]).End, text($v.(node[_])))
rule e = #operators {
    operand p
    level { infix left "+" }
}
rule p string = (l:p "." x:[a-z] => $l + text($x)) / (x:[a-z] => text($x))`, Inputs: []string{"a+b", "a.b+c", "c+a.b", "a.b.c+d.e+f"}},
	{Name: "typed leader in a tuple node", Src: `rule main = v:q $$ => ($v.Start, $v.End, $v.Value[0], text($v.Value[1]))
rule q = p "!"
rule p string = (l:p "." x:[a-z] => $l + text($x)) / (x:[a-z] => text($x))`, Inputs: []string{"a!", "a.b!", "a.b.c!", "!", "a."}},
}

// LibraryNamedFieldsCase is a typed grammar whose struct has fields named like the names of the
// generated Go structs for the typed library (LibMethodNames of the Go generator: the fields and
// methods of the embedded Span and the methods of the typed values), which Go renames with a
// trailing underscore and TypeScript keeps.
func LibraryNamedFieldsCase() Case {
	return Case{Name: "fields named like the typed library", Src: `type Thing = { Start int; End int; Range int; Span int; TName string }
@start
rule main Thing = a:"a" => Thing{Start: 7, End: 8, Range: 9, Span: 10, TName: "n"}`, Inputs: []string{"a", "b"}}
}
