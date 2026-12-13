package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestCanonicalPairUnitsTS checks that the node and typed parses of the generated TypeScript parsers
// count the compute units of the engine on grammars whose growth steps compare their results
// (codegentest.CanonicalPairCases), up to the cap of 64 pairs and not beyond it. A parser whose cap
// is 65 pairs must be caught.
func TestCanonicalPairUnitsTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.CanonicalPairCases()
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	mutate, check := codegentest.TSEdits(t, [][2]string{{"const CANONICAL_PAIR_CAP = 64;", "const CANONICAL_PAIR_CAP = 65;"}})
	if len(codegentest.TSParsersUnitsMismatches(t, node, cases[2:3], common.GenOptions{}, mutate)) == 0 {
		t.Error("a parser whose comparison of results visits 65 pairs agrees with the engine")
	}
	check()
}
