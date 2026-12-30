//go:build sxir_long

package print_test

import (
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestReturnedOperatorsMutants is the negative control of TestReturnedOperatorsUnits: each mutant of the
// printed functions must make the parsers of returnedCases differ from the engine.
func TestReturnedOperatorsMutants(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const none = "p.Settled, p.CutFailed = rt.OperatorsRuleAttempt{}, false\n"
	replace := func(text, with string) func(fn string) string {
		return func(fn string) string { return strings.Replace(fn, text, with, 1) }
	}
	for _, m := range []struct {
		name   string
		mutate func(fn string) string
	}{
		{"a failed right operand leaves the outcome of before it", replace("\t\t\t"+none, "\t\t\tp.Settled = a\n")},
		{"a failed right operand leaves the outcomes of its levels", replace("\t\t\t"+none, "")},
		{"a failed right operand leaves the cut failure of its levels", replace("\t\t\t"+none, "\t\t\tp.Settled = rt.OperatorsRuleAttempt{}\n")},
		{"an iteration after a right operand settles again", replace("\t\ttook = true\n", "\t\ttook = false\n")},
		{"the first iteration after a prefix application settles again", replace("\ttook := bound != 1073741824\n", "\ttook := false\n")},
		{"the bound after a right operand is dropped", replace("\t\tbound = rbound\n", "\t\t_ = rbound\n")},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			edited := 0
			mutate := func(src []byte) []byte {
				s, n := staticFuncEdit(string(src), []string{"operatorsExprOfRules"}, func(fn []string) []string {
					return strings.Split(m.mutate(strings.Join(fn, "\n")), "\n")
				})
				mu.Lock()
				edited += n
				mu.Unlock()
				return []byte(s)
			}
			mismatches := codegentest.GeneratedParsersUnitsMismatches(t, "go", returnedCases(), returnedOperators, mutate)
			if edited == 0 {
				t.Fatal("the mutant changes no printed function")
			}
			if len(mismatches) == 0 {
				t.Errorf("parsers in which %s agree with the engine", m.name)
			}
		})
	}
}
