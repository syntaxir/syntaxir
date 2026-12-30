package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestCaptureTupleGeneratedGoParity checks the generated Go parsers, untyped and typed, in parses,
// recognitions, streams and Documents, against the engine on the grammars of TestCaptureTuple.
func TestCaptureTupleGeneratedGoParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testCaptureTupleGeneratedGoParity)
}

func testCaptureTupleGeneratedGoParity(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	cases := codegentest.CaptureTupleGenCases()
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, codegentest.ConvertRoute())
	for _, m := range codegentest.GeneratedRecognizersMismatches(t, goBin, cases, common.GenOptions{}, 0, nil) {
		t.Error(m)
	}
	testGeneratedStreams(t, goBin, codegentest.CaptureTupleStreamCases(), common.GenOptions{})
	diffs, compared := runMemberDocuments(t, cases, codegentest.LibCopy())
	for i, c := range cases {
		for _, d := range diffs[i] {
			t.Errorf("%s: %s", c.Name, d)
		}
	}
	if compared == 0 {
		t.Error("no outcome of a Document compared")
	}
}

// TestCaptureTupleGeneratedGoDocumentUnits checks that the Documents of the generated Go parsers count the
// compute units of the engine's Documents on the grammars of TestCaptureTuple, also where they resume the
// runs of the iterations.
func TestCaptureTupleGeneratedGoDocumentUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	lib := codegentest.LibCopyWith(t, recordEveryRun(t), nil)
	for _, m := range generatedDocumentInsertionMismatches(t, "go", lib, codegentest.CaptureTupleDocumentCases(), true, false) {
		t.Error(m)
	}
}
