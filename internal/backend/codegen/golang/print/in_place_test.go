package print_test

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// inPlaceOn turns in-place-rules on.
var inPlaceOn = map[string]int{elaborate.InPlaceRules: 1}

// inPlaceGrammar is a grammar most of whose rules are called from one place, where a body in place could
// lose what the call keeps: cutting cuts, which must not cut the alternatives of item; back fails after it
// consumed input; named reads its captures as text, one of them optional, which an element of the list
// skips after one that set it; looked is called in a lookahead; labeled has a renamed expectation; nest is
// on a cycle of calls; and deep is a chain of three rules.
const inPlaceGrammar = `package p
type N = node[string]
type P = { Name string; V N }
type G = { Items []I }
type I ~ N | P | G
@start
rule main G = g:list $$ => $g
rule list G = xs:(i:item ";")* => G{Items: map($xs, (x) => x.$i)}
rule item I = cutting / back / named / (&looked n:num => $n) / labeled / nest / deep
rule cutting N = ("a" #cut "b" / "a" "c" / "ad") #atomic
rule back N = ("a" "d" "e") #atomic
rule named P = k:key ("." m:mark)? "=" v:num => P{Name: text($k) + text($m), V: $v}
rule key = ([k-m]+) #atomic
rule mark = ([k-m]+) #atomic
rule looked = [0-9] [0-9]
rule labeled N = ("#" [0-9]+ @error(message="digits")) #atomic
rule nest G = "(" g:list ")" => $g
rule deep N = "[" d:deeper "]" => $d
rule deeper N = "<" d:deepest ">" => $d
rule deepest N = ([x-z]+) #atomic
rule num N = ([0-9]+) #atomic
`

// inPlaceAtoms are the pieces of the inputs of inPlaceGrammar.
var inPlaceAtoms = []string{"ab;", "ac;", "ad;", "ade;", "k=1;", "k.l=22;", "k.=1;", "k=;", "12;", "1;", "#1;", "#;", "(", ")", ");", "(12;);", "[<x>];", "[<x];", "[<>];", ";", "12", "a"}

// inPlaceInputs returns n inputs made of up to eight of the atoms each, after one input of each atom.
func inPlaceInputs(n int) []string {
	r := rand.New(rand.NewPCG(7, 11))
	ins := append([]string{"", "k.l=1;k=2;", "((((12;););););", "ab;ac;12;"}, inPlaceAtoms...)
	for range n {
		var b strings.Builder
		for range 1 + r.IntN(8) {
			b.WriteString(inPlaceAtoms[r.IntN(len(inPlaceAtoms))])
		}
		ins = append(ins, b.String())
	}
	return ins
}

// inPlaceCarried is a grammar without actions, whose values carry the captures of the rules in place, one
// of them optional in a repetition.
const inPlaceCarried = `package p
@start
rule main = xs:(-ws x:pair)* ws $$
rule pair = "(" l:num ("," r:right)? ")"
rule right = a:num ("!" b:bang)?
rule bang = [a-z]
rule num = ([0-9]+) #atomic
rule ws = [ ]*
`

// inPlaceCarriedInputs are inputs of inPlaceCarried that set, skip and fail the optional captures.
var inPlaceCarriedInputs = []string{"", "(1)", "(1,2!a)(3)", "(1,2!a) (3,4) (5)", "(1,2!)", "(1,2!a)(3,4!)", "(1,", "(1,2!a", " (1)x"}

// TestInPlaceRules compares the Go parsers generated with in-place-rules on, alone and with
// growth-loops, with the engine: the node, the error and the compute units of the node parse, the typed
// parse and the recognition, in both position units, on the cases of equal units, those of text
// captures, random expressions of the calculator with left recursion and the grammars of this file.
func TestInPlaceRules(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	n := 40
	if codegentest.Long() {
		n = 400
	}
	cases := append(append(codegentest.EqualUnitsCases(), codegentest.TextCaptureCases()...),
		codegentest.Case{Name: "random expressions", Src: codegentest.CalcLR, Inputs: growthLoopInputs(n)},
		codegentest.Case{Name: "rules in place", Src: inPlaceGrammar, Inputs: inPlaceInputs(n)},
		codegentest.Case{Name: "rules in place with captures in their values", Src: inPlaceCarried, Inputs: inPlaceCarriedInputs})
	for _, src := range []string{codegentest.CalcLR, inPlaceGrammar, inPlaceCarried} {
		g, err := compiletest.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		on, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true, Opt: inPlaceOn})
		if err != nil {
			t.Fatal(err)
		}
		off, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(on, off) {
			t.Errorf("in-place-rules changes no function of the parser of\n%s", src)
		}
	}
	for _, opt := range []map[string]int{inPlaceOn, {elaborate.InPlaceRules: 1, elaborate.GrowthLoops: 1}} {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, common.GenOptions{Opt: opt}, nil) {
			t.Errorf("%v: %s", opt, m)
		}
	}
}

// TestInPlaceRulesLimits compares the Go parsers generated with in-place-rules on and off under the options
// of growthLoopsLimitOptions: compute limits at points throughout the parse, the nesting limits from 1 to
// 12, expectations, bytes and an observed parse; and the parses of a Document, which call every rule.
func TestInPlaceRulesLimits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	n := 12
	if codegentest.Long() {
		n = 120
	}
	for _, c := range []codegentest.Case{
		{Name: "calculator", Src: codegentest.CalcLR, Inputs: append(growthLoopInputs(n), "", "1", "(1", "-(1)^2", "((((1))))+2*3")},
		{Name: "rules in place", Src: inPlaceGrammar, Inputs: inPlaceInputs(n)},
		{Name: "carried", Src: inPlaceCarried, Inputs: inPlaceCarriedInputs},
	} {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			both := map[string]int{elaborate.InPlaceRules: 1, elaborate.GrowthLoops: 1}
			runs := codegentest.GeneratedOptionRuns(t, "go", codegentest.LibCopy(), c.Src, []codegentest.OptionVariant{
				{}, {Gen: common.GenOptions{Opt: inPlaceOn}}, {Gen: common.GenOptions{Opt: both}},
				{Gen: common.GenOptions{Document: true}}, {Gen: common.GenOptions{Document: true, Opt: inPlaceOn}}}, growthLoopsLimitOptions(), c.Inputs)
			for _, v := range []struct {
				name      string
				want, got int
			}{{"in-place-rules", 0, 1}, {"in-place-rules with growth-loops", 0, 2}, {"in-place-rules with a Document", 3, 4}} {
				for _, d := range runDiffs(runs[v.want], runs[v.got], 5) {
					t.Errorf("%s changes a parse\n%s", v.name, d)
				}
			}
			if !strings.Contains(runs[1], "compute limit") {
				t.Error("no parse reports a compute limit")
			}
		})
	}
}
