//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTSValueTypesDetectWrongValues is the negative control of TestTSValuesHaveTheirTypes: a
// TypeScript parser whose action of an int returns a string returns values that the check reports as
// not of their types, not only as different from the engine's.
func TestTSValueTypesDetectWrongValues(t *testing.T) {
	codegentest.PinOrdinary(t)
	node := tooltest.RequireNode(t)
	from, to := "ActFailure {\n  return 1;\n", "ActFailure {\n  return \"1\";\n"
	applied := false
	got := codegentest.TSValueTypesMismatches(t, node, []codegentest.Case{codegentest.ValueTypesMutantCase}, common.GenOptions{}, func(code string) string {
		applied = strings.Contains(code, from)
		return strings.Replace(code, from, to, 1)
	})
	if !applied {
		t.Fatalf("the generated parser has no %q", from)
	}
	codegentest.RequireValueTypeMismatch(t, "an int action returns a string", got)
}

// TestTSCaptureTypesDetectWrongCaptures is the negative control of TestTSCapturesHaveTheirTypes: a
// TypeScript parser that records the captures of a node under other names, so that a capture holds
// a value of another type, is at another place than its type records, or is not made although its
// type says it always is, returns values whose own parts all have their types and that the check
// reports as not of their types.
func TestTSCaptureTypesDetectWrongCaptures(t *testing.T) {
	codegentest.PinOrdinary(t)
	node := tooltest.RequireNode(t)
	for _, m := range codegentest.CaptureMutants {
		t.Run(m.Name, func(t *testing.T) {
			from, to := `"main", [`+m.From+`],`, `"main", [`+m.To+`],`
			applied := false
			got := codegentest.TSValueTypesMismatches(t, node, []codegentest.Case{codegentest.ValueTypesCaptureMutantCase}, common.GenOptions{SourceInfo: true}, func(code string) string {
				applied = strings.Contains(code, from)
				return strings.Replace(code, from, to, 1)
			})
			if !applied {
				t.Fatalf("the generated parser has no %q", from)
			}
			codegentest.RequireValueTypeMismatch(t, m.Name, got)
		})
	}
}
