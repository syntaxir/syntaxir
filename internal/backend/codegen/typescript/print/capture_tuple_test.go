package print_test

import (
	"slices"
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
	same := func(s string) string { return s }
	for _, m := range tsDocumentInsertionMismatches(t, node, insertingCases(cases), same, true, false) {
		t.Error(m)
	}
}

// insertingCases returns the cases with one more rule, which no input reaches, that has a #missing: the
// comparison of Documents sets a missing-token limit, which only such a grammar takes.
func insertingCases(cases []codegentest.Case) []codegentest.Case {
	out := slices.Clone(cases)
	for i := range out {
		out[i].Src = startAllRules(out[i].Src + "rule inserts = \"?\" #missing\n")
	}
	return out
}
