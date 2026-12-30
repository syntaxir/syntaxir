//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestCaptureTupleGeneratedTypeScriptTyped checks the typed values of the generated TypeScript parsers,
// in parses, parses of a rule and Documents, on the grammars of TestCaptureTuple.
func TestCaptureTupleGeneratedTypeScriptTyped(t *testing.T) {
	t.Parallel()
	cases := codegentest.CaptureTupleGenCases()
	patched := 0
	for _, m := range tsDocumentInsertionMismatches(t, tooltest.RequireNode(t), codegentest.CaptureTupleDocumentCases(), everyRun(&patched), true, true) {
		t.Error(m)
	}
	if patched == 0 {
		t.Error("no Document records runs")
	}
	t.Run("typed only", func(t *testing.T) { checkTypedOnly(t, cases, 0) })
	t.Run("rule value", func(t *testing.T) { checkRuleValue(t, cases, 0) })
}
