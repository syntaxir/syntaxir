package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorsEmptyRecordEnds checks that the generated Go parsers, with the Operators Rules printed per
// rule and through the library's table interpreter, apply an operator that consumes no input in an
// expression that is no right operand, whatever an expression before it did
// (codegentest.EmptyRecordPair). TestStaticOperatorsUnits compares the units and the typed values of the
// same cases with the engine's.
func TestOperatorsEmptyRecordEnds(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		for _, opts := range []common.GenOptions{{}, tableOperators} {
			got, _ := codegentest.GeneratedParsersOutputs(t, "go", codegentest.EmptyRecordCases(), opts, nil)
			codegentest.CheckEmptyRecord(t, got)
		}
	})
}
