package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestPassedActionsGenerated compares generated Go parsers, Node and typed, with the engine on random
// grammars whose rules have actions that fail or count units (codegentest.PassedActionCases): the
// parsers of the default settings, and those without the optimizations that pass over the calls of an
// alternative. The two agree with one reference, so they agree with each other.
func TestPassedActionsGenerated(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	n := 8
	if codegentest.Long() {
		n = 60
	}
	cases := codegentest.PassedActionCases(2, n)
	for _, off := range [][]string{nil, {"trivia-guards"}, {"guards", "trivia-guards", "scans", "dispatch"}} {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{NoOpt: off}, nil) {
			t.Errorf("without %v: %s", off, m)
		}
	}
}
