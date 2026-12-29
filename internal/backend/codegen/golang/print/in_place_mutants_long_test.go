//go:build sxir_long

package print_test

import (
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// typedRuleFunc matches the start of the function of a rule in the typed table: a plain one, or the
// invocation of one with captures.
var typedRuleFunc = regexp.MustCompile(`\nfunc [siuv]\d+\(p \*[\w.]*TParser\)`)

// inPlaceEntry is the start of an evaluation in place of a rule on a cycle of calls: the units of the call,
// the captures cleared, and the nesting level.
var inPlaceEntry = regexp.MustCompile(unitsChecked + `((?:\t*(?:k|x)\d+ = (?:nil|0)\n)*)(\t*p\.Enter\(\)\n)(\t*x\d+ = p\.Pos\n)`)

// inPlaceMutant returns the mutant that replaces each evaluation in place in the functions of the
// typed table by the expansion of repl over the groups of inPlaceEntry. The first statements of a function
// are the entry of its own rule and stay.
func inPlaceMutant(name, repl string) growthLoopMutant {
	return growthLoopMutant{name, func(body string) string {
		head := 0
		if loc := regexp.MustCompile(`^\nfunc [^\n]*\n` + unitsChecked).FindStringIndex(body); loc != nil {
			head = loc[1]
		}
		return body[:head] + inPlaceEntry.ReplaceAllString(body[head:], repl)
	}}
}

// inPlaceMutants drop, in every evaluation in place of a rule on a cycle, the unit of the call and the
// nesting level.
var inPlaceMutants = []growthLoopMutant{
	inPlaceMutant("no unit of the call", "${1}${2}${3}"),
	inPlaceMutant("no nesting level", "p.Units++\nif p.Units > p.UnitsCheck {\np.PollUnits()\n}\n${1}p.Depth++\n${3}"),
}

// inPlaceCleared are the captures that an evaluation in place clears before it notes its start.
var inPlaceCleared = regexp.MustCompile(`(?:\t*k\d+ = nil\n)+(\t*x\d+ = p\.Pos\n)`)

// TestInPlaceRulesMutants checks that the comparison of TestInPlaceRulesLimits notices a function that
// leaves out an event of the call that it evaluates in place, or that keeps the captures of the evaluation
// before.
func TestInPlaceRulesMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range []struct {
		name, src string
		inputs    []string
		mutants   []growthLoopMutant
	}{
		{"calculator", codegentest.CalcLR, growthLoopMutantInputs(), inPlaceMutants},
		{"carried", inPlaceCarried, inPlaceCarriedInputs, []growthLoopMutant{
			{"captures not cleared", func(body string) string { return inPlaceCleared.ReplaceAllString(body, "${1}") }}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			variants := []codegentest.OptionVariant{{}}
			for _, m := range c.mutants {
				variants = append(variants, codegentest.OptionVariant{Gen: common.GenOptions{Opt: inPlaceOn},
					Mutate: requireMutated(t, func(code []byte) []byte { return m.applyTo(typedRuleFunc, code) })})
			}
			runs := codegentest.GeneratedOptionRuns(t, "go", codegentest.LibCopy(), c.src, variants, growthLoopsLimitOptions(), c.inputs)
			for k, m := range c.mutants {
				if runs[k+1] == runs[0] {
					t.Errorf("the mutant %q changes no parse", m.name)
				}
			}
		})
	}
}
