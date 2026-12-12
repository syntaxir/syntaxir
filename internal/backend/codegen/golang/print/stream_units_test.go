package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestStreamUnitsIgnoreDiagnosticOptions compares the compute units of the streams of generated Go
// parsers with the engine's, with no diagnostic option, a diagnostic limit and a diagnostic callback,
// on grammars whose start rule is memoized and recovers errors: the top call of the start rule takes
// no entries of recovered errors, so the units are the same with every option
// (codegentest.StreamTopEntriesCases).
func TestStreamUnitsIgnoreDiagnosticOptions(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, codegentest.StreamTopEntriesCases(), common.GenOptions{}, nil) {
		t.Error(m)
	}
}
