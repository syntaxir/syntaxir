package print_test

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// growthLoopsOn turns growth-loops on.
var growthLoopsOn = map[string]int{elaborate.GrowthLoops: 1}

// growthLoopCases are grammars of the shapes of growth loops: a leader whose alternatives call step
// rules (the calculator), a leader with steps in place, a value-free leader, a leader that a predicate
// calls, and leaders whose growth a step's failure, a step that ends no further and the end of the
// input stop at each point.
var growthLoopCases = []codegentest.Case{
	{Name: "steps in place", Src: `package p
type N = node[string]
type B = { L E; R N }
type E ~ N | B
@start
rule main E = &(sum ";") s:sum ";" list $$ => $s
rule sum E = (l:sum "+" r:num => B{L: $l, R: $r}) / (l:sum "-" num => $l) / (l:sum "*"? => $l) / num
rule list = list "," num / num
rule num N = ([0-9]+) #atomic
`, Inputs: []string{"1;1", "1+2;3", "1-2+3*;4,5,6", "1**+2;1,", "1+;1", "1+2", ";1", "", "1+2-3+4-5+6;7,8,9,10", "12+x;1", "1;1,,2"}},
}

// growthLoopInputs returns n inputs of the calculator with left recursion: random expressions with
// signs, groups, exponents and trivia, each followed by a copy with one character dropped, inserted or
// cut off.
func growthLoopInputs(n int) []string {
	r := rand.New(rand.NewPCG(1, 2))
	var expr func(d int) string
	expr = func(d int) string {
		ws := func() string { return strings.Repeat(" ", r.IntN(3)/2) }
		var b strings.Builder
		for i := range 1 + r.IntN(4) {
			if i > 0 {
				b.WriteString(ws() + string("+-*/%^"[r.IntN(6)]) + ws())
			}
			if r.IntN(5) == 0 {
				b.WriteString(string("-+"[r.IntN(2)]) + ws())
			}
			if d < 4 && r.IntN(4) == 0 {
				b.WriteString("(" + ws() + expr(d+1) + ws() + ")")
				continue
			}
			fmt.Fprintf(&b, "%d", r.IntN(1000))
			if r.IntN(6) == 0 {
				fmt.Fprintf(&b, ".%d", r.IntN(100))
			}
		}
		return ws() + b.String() + ws()
	}
	corrupt := func(s string) string {
		if s == "" {
			return "x"
		}
		i := r.IntN(len(s))
		switch r.IntN(3) {
		case 0:
			return s[:i] + s[i+1:]
		case 1:
			return s[:i] + string("+*()^x. "[r.IntN(8)]) + s[i:]
		}
		return s[:i]
	}
	var ins []string
	for range n {
		s := expr(0)
		ins = append(ins, s, corrupt(s))
	}
	return ins
}

// TestGrowthLoops compares the Go parsers generated with growth-loops on with the engine, which grows
// every leader: the node, the error and the compute units of the node parse, the typed parse and the
// recognition, in both position units, on the calculator with left recursion and the grammars of the
// shapes of growth loops. The parsers hold the growth loops of the leaders that they can run, so that the
// comparison covers them.
func TestGrowthLoops(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	n := 40
	if codegentest.Long() {
		n = 400
	}
	calc := codegentest.Case{Name: "calculator, left recursion", Src: codegentest.CalcLR, Inputs: growthLoopInputs(n)}
	for _, c := range codegentest.EqualUnitsCases() {
		if c.Name == calc.Name {
			calc.Inputs = append(calc.Inputs, c.Inputs...)
		}
	}
	cases := append([]codegentest.Case{calc}, growthLoopCases...)
	loops := regexp.MustCompile(`(?m)^\t(trules|recRules)\[\d+\]\.Loop = `)
	for _, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true, Recognize: true, Opt: growthLoopsOn})
		if err != nil {
			t.Fatal(err)
		}
		tables := map[string]bool{}
		for _, m := range loops.FindAllStringSubmatch(string(code), -1) {
			tables[m[1]] = true
		}
		if !tables["trules"] || !tables["recRules"] {
			t.Errorf("%s: the typed table and the recognizer hold no growth loops (%v)", c.Name, tables)
		}
		off, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true, Recognize: true})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(off), ".Loop = ") {
			t.Errorf("%s: the parser generated with growth-loops off holds growth loops", c.Name)
		}
	}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{Opt: growthLoopsOn}, nil) {
		t.Error(m)
	}
}

// TestGrowthLoopsLimits compares the Go parsers of the calculator with left recursion generated with
// growth-loops on and off under the options of a parse: the node, the typed value, the error and the
// compute units of the node parse, the typed parse and the recognition are the same under a compute
// limit at points throughout the parse, under the nesting limits from 1 to 12, with the expectations of
// the errors, in bytes, and in an observed parse, which grows every leader.
func TestGrowthLoopsLimits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	n := 12
	if codegentest.Long() {
		n = 120
	}
	inputs := append(growthLoopInputs(n), "1", "1+2", "(1)", "-1", "1^-2", "x", "1+", "(1", "1 )", "", "((((1))))+2*3", "1-2-3-4-5-6-7-8-9")
	options := []string{"", "sxirruntime.WithExpectations()", "sxirruntime.WithUnit(sxirinput.Bytes)", "sxirruntime.WithTrace(func(instrument.TraceEvent) {})"}
	for c := uint64(1); c <= 400; c += 1 + c/3 {
		options = append(options, fmt.Sprintf("sxirruntime.WithLimits(sxirruntime.Limits{Compute: %d})", c))
	}
	for d := 1; d <= 12; d++ {
		options = append(options, fmt.Sprintf("sxirruntime.WithLimits(sxirruntime.Limits{Depth: %d})", d))
	}
	runs := codegentest.GeneratedOptionRuns(t, goBin, codegentest.CalcLR, []common.GenOptions{{}, {Opt: growthLoopsOn}}, options, inputs)
	if runs[0] != runs[1] {
		off, on := strings.Split(runs[0], "\n"), strings.Split(runs[1], "\n")
		shown := 0
		for i := range min(len(off), len(on)) {
			if off[i] != on[i] && shown < 5 {
				t.Errorf("growth-loops changes a parse\n off %s\n on  %s", off[i], on[i])
				shown++
			}
		}
		if len(off) != len(on) {
			t.Errorf("growth-loops changes the number of parses: %d, %d", len(off), len(on))
		}
	}
	for _, want := range []string{"compute limit", "nesting too deep", "expected"} {
		if !strings.Contains(runs[0], want) {
			t.Errorf("no parse reports %q", want)
		}
	}
}
