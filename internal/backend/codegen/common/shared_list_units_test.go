package common_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestSharedListUnitsAgree checks that generated Go and TypeScript parsers count the units of the engine's parse for the
// actions that take a list which walks share (codegentest.SharedListPaths). The engine's units are checked against the
// specification by TestSharedListActionUnits (internal/testing/complexitytest).
func TestSharedListUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.SharedListCases()
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("typescript", func(t *testing.T) {
		node := tooltest.RequireNode(t)
		t.Parallel()
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
}
