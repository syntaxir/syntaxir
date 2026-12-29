package print_test

import (
	"fmt"
	"math/rand/v2"
	"regexp"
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
// calls, leaders whose growth a step's failure, a step that ends no further and the end of the
// input stop at each point, leaders whose step alternatives are captured as a whole, and a step rule
// that is also a start rule, declared after its leader and before it.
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
	{Name: "cuts and predicates in steps", Src: growthLoopCuts, Inputs: growthLoopAtoms(growthLoopCutsAtoms, 40)},
	{Name: "a step rule that is a leader's base", Src: growthLoopNested, Inputs: growthLoopAtoms(growthLoopNestedAtoms, 40)},
	{Name: "steps captured as a whole", Src: growthLoopCaptured, Inputs: growthLoopAtoms(growthLoopCapturedAtoms, 60)},
	{Name: "steps that skip a capture that a step before set", Src: growthLoopOptional, Inputs: growthLoopOptionalInputs},
	{Name: "a step rule that reads captures as text", Src: growthLoopText, Inputs: growthLoopTextInputs},
	{Name: "a step rule that is also a start rule", Src: growthLoopStartStep, Inputs: growthLoopAtoms(growthLoopStartStepAtoms, 40)},
	{Name: growthLoopStepLeaderName, Src: growthLoopStepLeader, Inputs: growthLoopAtoms(growthLoopStartStepAtoms, 40)},
}

// growthLoopCuts is a grammar whose growth loops have cuts in step alternatives and in a step rule, a
// base alternative first, a step that consumes nothing, predicates in steps, and a leader whose loop
// calls another leader at the same position.
const growthLoopCuts = `package p

type N = node[string]
type B = { L E; R N }
type E ~ N | B

@start
rule main E = &(top ";") s:top ws ";" ws $$ => $s
rule top E = top2

rule top2 E = (l:top2 ws "," ws sum => $l) / (l:top2 ws "|" #cut ws sum => $l) / sum

rule sum E = (n:num ws "?" #cut ws => $n) / add / cutstep / (l:sum ws "!" ws "!" => $l) / (l:sum "=" #cut ws r:num => B{L: $l, R: $r}) / (l:sum "~"? !"~" => $l) / num
rule add E = l:sum ws op:"+" #atomic r:num => B{L: $l, R: $r}
rule cutstep E = l:sum ws "-" #cut r:num => B{L: $l, R: $r}
rule num N = ([0-9]+) #atomic
rule ws = [ ]*
`

// growthLoopCutsAtoms are the pieces of the inputs of growthLoopCuts.
var growthLoopCutsAtoms = []string{"1", "22", "3 ", " 4", "5?", "6 ?", "+", "-", ",", "|", "!", "!!", "=", "= 7", "~", ";", " ", "+8", "-9", "=1"}

// growthLoopNested is a grammar with a leader m whose step rule x is a base of m and calls m, and a leader
// lead below it whose base alternatives hold predicates.
const growthLoopNested = `package p

type N = node[string]
type B = { L E; R N }
type E ~ N | B

@start
rule main E = s:m ";" $$ => $s

rule m E = (l:m "+" r:num => B{L: $l, R: $r}) / x
rule x E = (l:m "?" => $l) / (l:m "#" r:num => B{L: $l, R: $r}) / lead
rule lead E = (l:lead "*" r:num => B{L: $l, R: $r}) / (l:lead "/" r:num => B{L: $l, R: $r}) / base
rule base E = (&"1" n:num => $n) / (!"~" &[0-9] n:num => $n) / (&(num "$") n:num => $n)
rule num N = ([0-9]+) #atomic
`

// growthLoopCaptured is a grammar whose step alternatives are captured as a whole: in place, without a
// capture inside and with one, and through the step rule b. The leader a has no action, so its value
// carries the captures as fields.
const growthLoopCaptured = `package p
@start
rule main = s:a ";" $$
rule a = x:(a "x") / y:(l:a "y" n:num) / z:b / num
rule b = a "z" num
rule num = ([0-9]+) #atomic
`

// growthLoopOptional is a grammar whose steps, in place and through the step rule b, have a capture that a
// step may skip after a step that set it. The rules have no action, so their values carry the captures.
const growthLoopOptional = `package p
@start
rule main = s:a ";" $$
rule a = (l:a "+" r:num ("!" t:num)?) / b / num
rule b = m:a "*" n:num ("?" o:num)?
rule num = ([0-9]+) #atomic
`

// growthLoopOptionalInputs are inputs of growthLoopOptional that skip, set and fail the optional captures in
// steps after one that set them.
var growthLoopOptionalInputs = []string{"1;", "1+2;", "1+2!3;", "1+2!3+4;", "1+2!3+4!5+6;", "1*2?3*4;", "1*2?3+4;", "1+2!3*4;",
	"1+2!3*4?5*6+7;", "1+2!3+4!;", "1*2?3*4?;", "1+2!3+;", "1+2!3", ""}

// growthLoopText is a grammar whose step rule reads two captures only as their text, one of them
// optional, so that a typed function holds them as ranges of the input.
const growthLoopText = `package p
type N = node[string]
type B = { L E; Op string; R N }
type E ~ N | B
@start
rule main E = s:sum ";" $$ => $s
rule sum E = add / num
rule add E = l:sum op:sign r:num ("!" m:mark)? => B{L: $l, Op: text($op) + text($m), R: $r}
rule sign = ([+\-]+) #atomic
rule mark = ([a-z]+) #atomic
rule num N = ([0-9]+) #atomic
`

// growthLoopTextInputs are inputs of growthLoopText that set, skip and fail the optional capture.
var growthLoopTextInputs = []string{"1;", "1+2;", "1+-2!ab;", "1+2!ab-3;", "1+2!ab--3!c+4;", "1+2!;", "1+2!ab-;", "1+2!ab-3", ""}

// growthLoopCapturedAtoms are the pieces of the inputs of growthLoopCaptured.
var growthLoopCapturedAtoms = []string{"1", "22", "x", "y3", "z4", "y", "z", "x", ";"}

// growthLoopStartStep is a grammar whose step rule add is also a start rule: add is a step of the leader expr,
// which is declared before it, and a parse that starts at add evaluates the leader's growth from its own
// call.
const growthLoopStartStep = `package p
type N = node[string]
type B = { L E; R N }
type E ~ N | B
@start(default)
rule main E = s:expr ";" $$ => $s
rule expr E = add / num
@start
rule add E = l:expr "+" r:num => B{L: $l, R: $r}
rule num N = ([0-9]+) #atomic
`

// growthLoopStepLeaderName names the case of growthLoopStepLeader, whose leader has no growth loop (see TestGrowthLoops).
const growthLoopStepLeaderName = "a step rule declared before its leader"

// growthLoopStepLeader is the grammar growthLoopStartStep with add declared before expr. The leader of a cycle
// is its rule declared first, so add, whose body is no choice, leads the cycle, and no rule has the
// shape of a growth loop.
const growthLoopStepLeader = `package p
type N = node[string]
type B = { L E; R N }
type E ~ N | B
@start(default)
rule main E = s:expr ";" $$ => $s
@start
rule add E = l:expr "+" r:num => B{L: $l, R: $r}
rule expr E = add / num
rule num N = ([0-9]+) #atomic
`

// growthLoopStartStepAtoms are the pieces of the inputs of growthLoopStartStep.
var growthLoopStartStepAtoms = []string{"1", "22", "+", "+", "3", "x", ";", "+1", " "}

// growthLoopNestedAtoms are the pieces of the inputs of growthLoopNested.
var growthLoopNestedAtoms = []string{"1", "22", "3", "4$", "?", "+", "#", "*", "/", "~", "5", "7", ";"}

// growthLoopAtoms returns n inputs made of up to nine of the atoms each, most of them ending with ";".
func growthLoopAtoms(atoms []string, n int) []string {
	r := rand.New(rand.NewPCG(3, 5))
	var ins []string
	for range n {
		var b strings.Builder
		for range 1 + r.IntN(9) {
			b.WriteString(atoms[r.IntN(len(atoms))])
		}
		if r.IntN(3) != 0 {
			b.WriteString(";")
		}
		ins = append(ins, b.String())
	}
	return append(ins, "1;", "1+2;", "1-2;", "1,2;", "1|2;", "1?;", "1!!;", "1=2;", "1~;", "1+2-3=4!!,5|6;", "1*2/3?#4+5;", "4$;")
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
	goBin := "go"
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
	loops := regexp.MustCompile(`(?m)^\t(rules|trules|recRules)\[\d+\]\.Loop = `)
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
		if c.Name == growthLoopStepLeaderName {
			// The leader has not the shape; the comparison below holds the parses of its growth in place.
			if len(tables) != 0 {
				t.Errorf("%s: a leader whose body is no choice has a growth loop (%v)", c.Name, tables)
			}
		} else if !tables["rules"] || !tables["trules"] || !tables["recRules"] {
			t.Errorf("%s: not all of the Node table, the typed table and the recognizer hold growth loops (%v)", c.Name, tables)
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

// TestGrowthLoopsLimits compares the Go parsers of the calculator with left recursion and of the
// grammars growthLoopCuts and growthLoopNested generated with growth-loops on and off under the options
// of a parse: the node, the typed value, the error and the
// compute units of the node parse, the typed parse and the recognition are the same under a compute
// limit at points throughout the parse, under the nesting limits from 1 to 12, with the expectations of
// the errors, in bytes, and in an observed parse, which grows every leader; and so are those of the
// node and typed parses of a Document, which grows every leader too, before and after an edit.
func TestGrowthLoopsLimits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	n := 12
	if codegentest.Long() {
		n = 120
	}
	for _, c := range []codegentest.Case{
		{Name: "calculator", Src: codegentest.CalcLR, Inputs: append(growthLoopInputs(n),
			"1", "1+2", "(1)", "-1", "1^-2", "x", "1+", "(1", "1 )", "", "((((1))))+2*3", "1-2-3-4-5-6-7-8-9")},
		{Name: "cuts", Src: growthLoopCuts, Inputs: growthLoopAtoms(growthLoopCutsAtoms, 2*n)},
		{Name: "nested", Src: growthLoopNested, Inputs: growthLoopAtoms(growthLoopNestedAtoms, 2*n)},
		{Name: "captured", Src: growthLoopCaptured, Inputs: growthLoopAtoms(growthLoopCapturedAtoms, 2*n)},
		{Name: "optional", Src: growthLoopOptional, Inputs: growthLoopOptionalInputs},
		{Name: "text", Src: growthLoopText, Inputs: growthLoopTextInputs},
	} {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			runs := codegentest.GeneratedOptionRuns(t, goBin, codegentest.LibCopy(), c.Src, []codegentest.OptionVariant{
				{}, {Gen: common.GenOptions{Opt: growthLoopsOn}},
				{Gen: common.GenOptions{Document: true}}, {Gen: common.GenOptions{Document: true, Opt: growthLoopsOn}}}, growthLoopsLimitOptions(), c.Inputs)
			for k, name := range []string{"", " with a Document"} {
				for _, d := range runDiffs(runs[2*k], runs[2*k+1], 5) {
					t.Errorf("growth-loops changes a parse%s\n%s", name, d)
				}
			}
			for _, want := range []string{"compute limit", "nesting too deep", "expected", "after an edit"} {
				// The start rule of growthLoopCuts begins with a lookahead, whose failure reports a syntax error
				// at the start without expectations.
				if want == "expected" && c.Src == growthLoopCuts {
					continue
				}
				if !strings.Contains(runs[2], want) {
					t.Errorf("no parse reports %q", want)
				}
			}
		})
	}
}

// growthLoopsLimitOptions are the options of the parses of TestGrowthLoopsLimits: none, expectations,
// bytes, an observed parse, compute limits at points throughout the parse and the nesting limits from 1
// to 12.
func growthLoopsLimitOptions() []string {
	options := []string{"", "sxirruntime.WithExpectations()", "sxirruntime.WithUnit(sxirinput.Bytes)", "sxirruntime.WithTrace(func(instrument.TraceEvent) {})"}
	for c := uint64(1); c <= 400; c += 1 + c/3 {
		options = append(options, fmt.Sprintf("sxirruntime.WithLimits(sxirruntime.Limits{Compute: %d})", c))
	}
	for d := 1; d <= 12; d++ {
		options = append(options, fmt.Sprintf("sxirruntime.WithLimits(sxirruntime.Limits{Depth: %d})", d))
	}
	return options
}

// runDiffs describes up to n of the lines in which the runs a and b of GeneratedOptionRuns differ, and a
// difference in their number of lines.
func runDiffs(a, b string, n int) []string {
	if a == b {
		return nil
	}
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	var diffs []string
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] && len(diffs) < n {
			diffs = append(diffs, fmt.Sprintf(" a %s\n b %s", x[i], y[i]))
		}
	}
	if len(x) != len(y) {
		diffs = append(diffs, fmt.Sprintf(" %d lines, %d lines", len(x), len(y)))
	}
	return diffs
}
