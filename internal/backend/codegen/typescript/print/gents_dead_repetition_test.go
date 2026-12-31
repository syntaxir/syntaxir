package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGeneratedTSDeadRepetitionMatchesEngine compares the TypeScript parsers of grammars with a repetition whose
// captures no element completes with the engine, and their recognize-only and typed-only parsers with the full build.
func TestGeneratedTSDeadRepetitionMatchesEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	cases := codegentest.DeadRepetitionCases()
	codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{})
	codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{Types: true})
	for _, m := range codegentest.TSParsersInsertionMismatches(t, node, codegentest.DeadRepetitionMissingCases(), common.GenOptions{}, 3, nil) {
		t.Error(m)
	}
	checkRecognizeOnly(t, cases)
	checkTypedOnly(t, cases, 0)
}
