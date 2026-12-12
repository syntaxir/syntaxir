package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOneCharLiteralRepeatUnitsTS compares the compute units of generated TypeScript parsers with
// the engine's on grammars that repeat a literal of one character, case-insensitive or not, and on
// those that repeat its class in its place, which the engine's test finds equal
// (codegentest.OneCharLiteralRepeats).
func TestOneCharLiteralRepeatUnitsTS(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	literals, classes := codegentest.OneCharLiteralRepeats()
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, append(literals, classes...), common.GenOptions{}, nil) {
		t.Error(m)
	}
}
