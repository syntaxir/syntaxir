package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTriviaGuardsAtTheNestingLimitGenerated checks the nesting limit of the guards through trivia in
// generated Go parsers, as TestTriviaGuardsAtTheNestingLimit of the engines does: with small depth
// limits, the parser of the default build parses and recognizes nestings of signs from below the
// limit to one past it with the result, the error and its position and the units of the parser
// without the guards.
func TestTriviaGuardsAtTheNestingLimitGenerated(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, c := range codegentest.EqualUnitsCases() {
		if c.Name != "calculator, left recursion" && c.Name != "long trivia chain" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			runs := codegentest.GeneratedNestingRuns(t, goBin, c.Src,
				[]common.GenOptions{{}, {NoOpt: []string{corepass.PassTriviaGuards}}}, []int{12, 13, 14, 15}, codegentest.NestingLimitInputs)
			if runs[0] != runs[1] {
				t.Errorf("the parser differs from the parser without guards through trivia at the nesting limit\n on  %s\n off %s", runs[0], runs[1])
			}
			if !strings.Contains(runs[0], "nesting too deep") {
				t.Errorf("no input reaches the nesting limit:\n%s", runs[0])
			}
		})
	}
}
