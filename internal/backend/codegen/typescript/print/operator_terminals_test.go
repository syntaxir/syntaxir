package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOperatorTerminalsTSUnits compares the TypeScript parsers with the engine of the default settings
// on the Operators Rules of design record 087 (codegentest.OperatorCases), generated with the setting
// operator-terminals on and off: results, expectations and compute units.
func TestOperatorTerminalsTSUnits(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"on", common.GenOptions{}}, {"off", common.GenOptions{NoOpt: []string{elaborate.OperatorTerminals}}}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.TSParsersUnitsMismatches(t, node, codegentest.OperatorCases(), v.opts, nil) {
				t.Error(m)
			}
		})
	}
}
