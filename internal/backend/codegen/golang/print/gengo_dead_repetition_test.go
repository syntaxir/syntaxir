package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedDeadRepetitionMatchesEngine checks that the parsers of grammars with a repetition whose captures no
// element completes compile, and compares their results with the engine's: untyped, Document, typed, typed-only,
// recognize-only and stream parsers, and parses that insert missing tokens.
func TestGeneratedDeadRepetitionMatchesEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedDeadRepetition)
}

func testGeneratedDeadRepetition(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	cases := codegentest.DeadRepetitionCases()
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{Recognize: true})
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{Document: true})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, common.GenOptions{TypedOnly: true, Recognize: true}, common.GenOptions{})
	for _, m := range codegentest.GeneratedRecognizersMismatches(t, goBin, cases, common.GenOptions{}, 0, nil) {
		t.Error(m)
	}
	for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, codegentest.DeadRepetitionMissingCases(), common.GenOptions{Types: true}, 3, nil) {
		t.Error(m)
	}
	testGeneratedStreams(t, goBin, codegentest.DeadRepetitionStreamCases(), common.GenOptions{})
}
