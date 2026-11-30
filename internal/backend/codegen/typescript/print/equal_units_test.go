package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestEqualUnitsTSCorpus compares the TypeScript parsers generated with the default settings with the
// engine on the grammars of the differential tests of design record 083 (codegentest.EqualUnitsCases):
// results, expectations and compute units. TestOptimizationDisabledTSParity runs the same corpus with
// each setting of that record off.
func TestEqualUnitsTSCorpus(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, codegentest.EqualUnitsCases(), common.GenOptions{}, nil) {
		t.Error(m)
	}
}
