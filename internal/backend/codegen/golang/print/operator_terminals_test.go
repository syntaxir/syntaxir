package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorTerminalsUnits compares the generated Go parsers, Node and typed, with the engine of the
// default settings on the Operators Rules of design record 087 (codegentest.OperatorCases), generated
// with the setting operator-terminals on and off: results, expectations and compute units.
func TestOperatorTerminalsUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"on", common.GenOptions{}}, {"off", common.GenOptions{NoOpt: []string{elaborate.OperatorTerminals}}}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, codegentest.OperatorCases(), v.opts, nil) {
				t.Error(m)
			}
		})
	}
}
