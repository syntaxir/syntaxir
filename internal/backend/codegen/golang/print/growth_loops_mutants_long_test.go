//go:build sxir_long

package print_test

import (
	"path"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// growthLoopFunc matches the start of a printed growth-loop function, which the printer names g, the
// table's prefix and the leader's ID, and nodeLoopFunc that of one of the Node table, whose prefix is r.
var (
	growthLoopFunc = regexp.MustCompile(`\nfunc g[a-z]+\d+\(p \*rt\.`)
	nodeLoopFunc   = regexp.MustCompile(`\nfunc gr\d+\(p \*rt\.`)
)

// unitsChecked is the printed count of one unit and its check, as the step of a growth and the units of
// a call made in place print it.
const unitsChecked = `\t*p\.Units\+\+\n\t*if p\.Units > p\.UnitsCheck \{\n\t*p\.PollUnits\(\)\n\t*\}\n`

// openedRule is what a growth loop prints between the units of an evaluation and its nesting level: the
// activation that a framed loop, of the Node table, opens, or the captures that a local loop clears.
const openedRule = `(?:\t*(?:a\d+ = p\.OpenRule\(rules\[\d+\]\)|k\d+ = nil)\n)*`

// growthLoopMutant changes the printed growth-loop functions of a parser.
type growthLoopMutant struct {
	name string
	edit func(body string) string
}

// growthLoopMutants drop or weaken, in every growth-loop function, one of the five operations of a growth
// loop: the step's unit or its check (flow.growStep), the unit of a step rule's call made in place
// (flow.callUnits), the unit of a left read (flow.leftRead), the leader's nesting level (flow.enterRule)
// and the levels given back (flow.leaveRule); and they make the mutants that design record 103 lists:
// the three units at a step's head checked once, and the steps after the seed without the evaluation of
// the base alternatives, whose outcome the growth discards but whose units it counts.
var growthLoopMutants = []growthLoopMutant{
	{"no step unit", drop(regexp.MustCompile(`(\n\tfor \{\n)` + unitsChecked))},
	{"step unit unchecked", drop(regexp.MustCompile(`(\n\tfor \{\n\t\tp\.Units\+\+\n)\t\tif p\.Units > p\.UnitsCheck \{\n\t\t\tp\.PollUnits\(\)\n\t\t\}\n`))},
	{"no unit of a step rule's call", drop(regexp.MustCompile(`(\n\t*x\d+ = p\.(?:Pos|Mark\(\))\n)` + unitsChecked + `(` + openedRule + `\t*p\.Enter\(\)\n)`))},
	{"no unit of a left read", drop(regexp.MustCompile(unitsChecked + `(\t*if !g\d+ \{)`))},
	{"three units at a step's head under one check", drop(regexp.MustCompile(`(\n\tfor \{\n\t\tp\.Units\+\+\n)\t\tif p\.Units > p\.UnitsCheck \{\n\t\t\tp\.PollUnits\(\)\n\t\t\}\n` +
		`(` + openedRule + `\t\tp\.Enter\(\)\n\t\tx\d+ = p\.(?:Pos|Mark\(\))\n\t\tp\.Units\+\+\n)\t\tif p\.Units > p\.UnitsCheck \{\n\t\t\tp\.PollUnits\(\)\n\t\t\}\n`))},
	{"no base alternative in a step after the first", skipBases},
	{"no nesting level of the leader", func(body string) string { return strings.Replace(body, "\t\tp.Enter()\n", "", 1) }},
	{"no nesting level given back", func(body string) string { return strings.ReplaceAll(body, "p.Depth--\n", "") }},
	{"stop at a step that ends at the current result", func(body string) string { return stopAtEnd.ReplaceAllString(body, "${1}< ${2}") }},
}

// stopAtEnd is the stop comparison of a growth loop, which stops a step that ends no further than the current result.
var stopAtEnd = regexp.MustCompile(`(p\.Pos )<= (g\d+)`)

// growthOK finds the local of a typed or Node growth-loop function that tells whether it has a current result,
// and growthBase a call of a rule that a base alternative makes at the loop's start.
var (
	growthOK   = regexp.MustCompile(`\n\t(g\d+) = false\n\tfor \{`)
	growthBase = regexp.MustCompile(`(\n\t*p\.(?:Pos = x\d+|Reset\(x\d+\))\n)(\t*if v\d+, ok = p\.Call\(t?rules\[\d+\], 0\); !ok \{\n\t*goto (L\d+)\n)`)
)

// skipBases fails the base alternatives of the leader's body that call a rule in each step that has a
// current result, as a loop that left out the evaluation of the bases in the steps after the seed would.
func skipBases(body string) string {
	m := growthOK.FindStringSubmatch(body)
	if m == nil {
		return body
	}
	return growthBase.ReplaceAllString(body, "${1}if "+m[1]+" {\ngoto ${3}\n}\n${2}")
}

// drop returns an edit that drops the text that re matches outside its groups, which it keeps.
func drop(re *regexp.Regexp) func(string) string {
	return func(body string) string { return re.ReplaceAllString(body, "${1}${2}") }
}

// apply changes the body of each growth-loop function of code with the mutant's edit.
func (m growthLoopMutant) apply(code []byte) []byte { return m.applyTo(growthLoopFunc, code) }

// applyNode changes the body of each growth-loop function of the Node table with the mutant's edit.
func (m growthLoopMutant) applyNode(code []byte) []byte { return m.applyTo(nodeLoopFunc, code) }

// applyTo changes the body of each function of code whose start matches funcs with the mutant's edit.
func (m growthLoopMutant) applyTo(funcs *regexp.Regexp, code []byte) []byte {
	src := string(code)
	locs := funcs.FindAllStringIndex(src, -1)
	if len(locs) == 0 {
		return code
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		end := len(src)
		if i := strings.Index(src[loc[1]:], "\nfunc "); i >= 0 {
			end = loc[1] + i
		}
		if loc[0] < last {
			continue
		}
		b.WriteString(src[last:loc[0]])
		b.WriteString(m.edit(src[loc[0]:end]))
		last = end
	}
	b.WriteString(src[last:])
	return []byte(b.String())
}

// growthLoopMutantInputs are the inputs of the mutant runs: those of TestGrowthLoopsLimits.
func growthLoopMutantInputs() []string {
	return append(growthLoopInputs(6), "1", "1+2", "(1)", "-1", "1^-2", "x", "1+", "(1", "1 )", "", "((((1))))+2*3", "1-2-3-4-5-6-7-8-9")
}

// TestGrowthLoopsMutants checks that the comparisons of TestGrowthLoopsLimits notice each mutant of
// growthLoopMutants: the parsers of the calculator with left recursion, generated with growth-loops on
// and a Document and changed by the mutant, differ from those generated with growth-loops off in some
// parse, both when the mutant changes the loops of every table and when it changes only the framed loops
// of the Node table, whose defects the other tables would hide. That every mutant is noticed also shows that the parses from scratch run the loops.
func TestGrowthLoopsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	on := common.GenOptions{Document: true, Opt: growthLoopsOn}
	variants := []codegentest.OptionVariant{{Gen: common.GenOptions{Document: true}}}
	for _, m := range growthLoopMutants {
		variants = append(variants, codegentest.OptionVariant{Gen: on, Mutate: requireMutated(t, m.apply)},
			codegentest.OptionVariant{Gen: on, Mutate: requireMutated(t, m.applyNode)})
	}
	runs := codegentest.GeneratedOptionRuns(t, goBin, codegentest.LibCopy(), codegentest.CalcLR, variants, growthLoopsLimitOptions(), growthLoopMutantInputs())
	for k, m := range growthLoopMutants {
		if runs[2*k+1] == runs[0] {
			t.Errorf("the mutant %q changes no parse", m.name)
		}
		if runs[2*k+2] == runs[0] {
			t.Errorf("the mutant %q of the Node table's loops changes no parse", m.name)
		}
	}
}

// capturedStep is the printed capture of a step alternative as a whole in a framed growth loop: field 0 is
// x of growthLoopCaptured, whose steps in place are the only nodes stored in it.
var capturedStep = regexp.MustCompile(`(\n\t*)p\.SetCapture\(0, (v\d+)\)\n`)

// TestGrowthLoopsCapturedMutant checks that the comparison of TestGrowthLoopsLimits on growthLoopCaptured
// notices a framed loop that leaves out the capture of a step alternative as a whole.
func TestGrowthLoopsCapturedMutant(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	m := growthLoopMutant{"no capture of a step", func(body string) string {
		return capturedStep.ReplaceAllString(body, "${1}_ = ${2}\n")
	}}
	runs := codegentest.GeneratedOptionRuns(t, goBin, codegentest.LibCopy(), growthLoopCaptured,
		[]codegentest.OptionVariant{{}, {Gen: common.GenOptions{Opt: growthLoopsOn}, Mutate: requireMutated(t, m.applyNode)}},
		growthLoopsLimitOptions(), growthLoopAtoms(growthLoopCapturedAtoms, 24))
	if runs[1] == runs[0] {
		t.Errorf("the mutant %q changes no parse", m.name)
	}
}

// typedLoopFunc matches the start of a printed growth-loop function of the typed table, whose prefix is s.
var typedLoopFunc = regexp.MustCompile(`\nfunc gs\d+\(p \*rt\.`)

// clearedCaptures are the captures that a local growth loop clears before the nesting level of an evaluation.
var clearedCaptures = regexp.MustCompile(`(?:\t*k\d+ = nil\n)+(\t*p\.Enter\(\)\n)`)

// TestGrowthLoopsClearedMutant checks that the comparison of TestGrowthLoopsLimits on growthLoopOptional
// notices a local loop that keeps the captures of the step before.
func TestGrowthLoopsClearedMutant(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	m := growthLoopMutant{"captures not cleared", func(body string) string {
		return clearedCaptures.ReplaceAllString(body, "${1}")
	}}
	typed := func(code []byte) []byte { return m.applyTo(typedLoopFunc, code) }
	runs := codegentest.GeneratedOptionRuns(t, "go", codegentest.LibCopy(), growthLoopOptional,
		[]codegentest.OptionVariant{{}, {Gen: common.GenOptions{Opt: growthLoopsOn}, Mutate: requireMutated(t, typed)}},
		growthLoopsLimitOptions(), growthLoopOptionalInputs)
	if runs[1] == runs[0] {
		t.Errorf("the mutant %q changes no parse", m.name)
	}
}

// neverLoop are the edits of the library's call protocol that make a call of a leader grow it always: the
// conditions under which the compositions call and callMemo run the growth-loop function in place of the
// growth turn false.
var neverLoop = []mutanttest.Edit{
	{File: "pkg/runtime/libgo/call_exec.go", Old: "if (r.Loop != nil && p.directCalls()) && min == 0 {", New: "if false {", Count: 2},
	{File: "pkg/runtime/libgo/call_exec.go", Old: "if r.Loop != nil && p.directCalls() {", New: "if false {"},
}

// libWithEdits returns a library copy with the edits applied.
func libWithEdits(t *testing.T, edits []mutanttest.Edit) string {
	t.Helper()
	return codegentest.LibCopyWith(t, func(name, src string) string {
		for _, e := range edits {
			if name != path.Base(e.File) {
				continue
			}
			out, err := e.Apply(src)
			if err != nil {
				t.Fatal(err)
			}
			src = out
		}
		return src
	}, nil)
}

// TestGrowthLoopsDoorMutants checks that the tests of growth loops notice a mutant of the choice
// between the loop and the growth in the library's calls of a leader. A protocol that never runs the
// loop leaves every mutant of growthLoopMutants unnoticed, which fails TestGrowthLoopsMutants: here a
// mutant that drops the step's unit changes no parse with it. (A protocol that runs the loop in a
// Document parse, the one parse with a growth-loop table that takes no direct calls, changes no parse of
// the calculator or of growthLoopCuts and growthLoopNested, edits included: design record 103 states it.)
func TestGrowthLoopsDoorMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	inputs := growthLoopMutantInputs()
	options := growthLoopsLimitOptions()
	off := codegentest.OptionVariant{Gen: common.GenOptions{Document: true}}
	on := common.GenOptions{Document: true, Opt: growthLoopsOn}
	t.Run("never the loop", func(t *testing.T) {
		t.Parallel()
		runs := codegentest.GeneratedOptionRuns(t, goBin, libWithEdits(t, neverLoop), codegentest.CalcLR,
			[]codegentest.OptionVariant{off, {Gen: on, Mutate: requireMutated(t, growthLoopMutants[0].apply)}}, options, inputs)
		if runs[0] != runs[1] {
			t.Errorf("a parse runs a growth loop under a protocol that never runs one:\n%s", strings.Join(runDiffs(runs[0], runs[1], 3), "\n"))
		}
	})
}
