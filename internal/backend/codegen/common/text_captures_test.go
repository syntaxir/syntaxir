package common_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTextCapturesAgree compares the backends on the text-capture cases
// (codegentest.TextCaptureCases): the closure engine and its recursive and iterative bytecode machines
// count the same compute units, and the node and typed parses and the recognitions of the generated
// TypeScript parsers return the engine's results, expectations and units, also with missing-token
// insertion. A text capture calls the twin of the rule whose value it builds on every backend
// (spec/runtime/parsing.md, Evaluations of Rules). The generated Go parsers are compared by
// TestTextCapturesUnits (internal/backend/codegen/golang/print), and the Documents of every target by
// the text-captures session of TestDocumentSessionsAcrossTargets and TestTypedDocumentSessions.
func TestTextCapturesAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.TextCaptureCases()
	t.Run("engine", func(t *testing.T) {
		t.Parallel()
		for _, c := range cases {
			engineUnitsAgree(t, c)
		}
	})
	t.Run("typescript", func(t *testing.T) {
		node := tooltest.RequireNode(t)
		t.Parallel()
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
		for _, m := range codegentest.TSParsersInsertionMismatches(t, node, cases, common.GenOptions{}, 2, nil) {
			t.Error(m)
		}
	})
}
