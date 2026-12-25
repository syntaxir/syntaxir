package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedLookaheadRecoveryMatchesEngine compares the results and errors of node and typed
// parsers that recover errors inside lookaheads and Operators Rule skips with the engine's.
func TestGeneratedLookaheadRecoveryMatchesEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.PinOrdinary(t)
	goBin := "go"
	codegentest.GeneratedParsersCorpus(t, goBin, codegentest.LookaheadRecoveryCases(), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.LookaheadRecoveryCases(), common.GenOptions{})
}
