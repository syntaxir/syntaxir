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
