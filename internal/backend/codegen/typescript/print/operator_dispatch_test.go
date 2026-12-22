package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOperatorDispatchTSUnits compares the TypeScript parsers with the engine of the default settings
// on the grammars at the edges of a dispatch table (codegentest.OperatorDispatchCases) and on the
// Operators Rules of design record 087 (codegentest.OperatorCases), generated with the setting
// operator-dispatch on and off: results, expectations and compute units.
func TestOperatorDispatchTSUnits(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...)
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"on", common.GenOptions{}}, {"off", common.GenOptions{NoOpt: []string{corepass.PassOperatorDispatch}}}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}
