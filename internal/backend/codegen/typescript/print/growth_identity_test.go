package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGeneratedTypeScriptGrowthIdentity checks that generated TypeScript parsers keep a growth of
// left recursion for each binding level as the engine does (codegentest.GrowthIdentityCases), whose
// results the engine's TestLevelCallStartsItsOwnGrowth pins.
func TestGeneratedTypeScriptGrowthIdentity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	codegentest.TSParsersCorpus(t, node, codegentest.GrowthIdentityCases(), common.GenOptions{})
}

// TestGeneratedTypeScriptGrowthIdentityInsertion checks that generated TypeScript parsers tell
// growths apart by insertion state as the engine does (codegentest.GrowthIdentityInsertionCases),
// with no insertion and with a limit of missing tokens; the engine's TestSkipCallStartsItsOwnGrowth
// pins the results.
func TestGeneratedTypeScriptGrowthIdentityInsertion(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, limit := range []int{0, 5} {
		for _, m := range codegentest.TSParsersInsertionMismatches(t, node, codegentest.GrowthIdentityInsertionCases(), common.GenOptions{}, limit, nil) {
			t.Errorf("limit %d: %s", limit, m)
		}
	}
}
