package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestCaptureTupleGeneratedTypeScriptParity checks the generated TypeScript parsers in
// parses and Documents against the engine on the grammars of TestCaptureTuple.
func TestCaptureTupleGeneratedTypeScriptParity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.CaptureTupleGenCases()
	codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{})
	patched := 0
	for _, m := range tsDocumentInsertionMismatches(t, node, codegentest.CaptureTupleDocumentCases(), everyRun(&patched), true, false) {
		t.Error(m)
	}
	if patched == 0 {
		t.Error("no Document records runs")
	}
}
