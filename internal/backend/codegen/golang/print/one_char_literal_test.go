package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOneCharLiteralRepeatUnits compares the compute units of generated Go parsers with the engine's
// on grammars that repeat a literal of one character, case-insensitive or not, and on those that
// repeat its class in its place, which the engine's test finds equal
// (codegentest.OneCharLiteralRepeats): the repetition of the literal is a scan site where the class
// is one, and a run site nowhere.
func TestOneCharLiteralRepeatUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	literals, classes := codegentest.OneCharLiteralRepeats()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, append(literals, classes...), common.GenOptions{}, nil) {
		t.Error(m)
	}
}
