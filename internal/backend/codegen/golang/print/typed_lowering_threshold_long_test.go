//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTypedLoweringThresholdMutant checks that the comparison of TestTypedLowering catches lowered threshold rules
// that store no entry: the second call of a rule at a position then evaluates it again.
func TestTypedLoweringThresholdMutant(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	changed := 0
	mutate := func(b []byte) []byte {
		out := strings.ReplaceAll(string(b), "if p.ThresholdLong() {", "if p.ThresholdLong() && false {")
		if out != string(b) {
			changed++
		}
		return []byte(out)
	}
	cases := []codegentest.Case{thresholdHits}
	if got := codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, common.GenOptions{Opt: typedLoweringOn}, mutate); len(got) == 0 || changed == 0 {
		t.Errorf("a parser that stores no threshold entry (%d parsers changed) agrees with the engine", changed)
	}
}
