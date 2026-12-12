package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGeneratedTypeScriptPresentIdentity checks that generated TypeScript parsers keep the present
// set of a memo entry as a set of growth identities as the engine does
// (codegentest.PresentIdentityCases), whose results the engine's TestPresentSetHoldsGrowthIdentities
// pins, with the compute units of the engine's parses, and that a library that gives every growth of
// a leader the identity of its growth at level 0, so that present sets tell growths apart only by
// their leader, differs from the engine on them.
func TestGeneratedTypeScriptPresentIdentity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.PresentIdentityCases()
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	const old = "return r.growBase + 1 + i;"
	var found atomic.Bool
	mutate := func(src string) string {
		if strings.Contains(src, old) {
			found.Store(true)
		}
		return strings.ReplaceAll(src, old, "return r.growBase;")
	}
	got := codegentest.TSParsersMismatches(t, node, cases[:1], common.GenOptions{}, mutate)
	if !found.Load() {
		t.Fatal("the generated code has no growIndex to change: the control proves nothing")
	}
	if len(got) == 0 {
		t.Error("a library whose present sets hold one identity per leader agrees with the engine")
	}
}
