//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestFastTierMutants checks that TestFastTierParity, TestFastTierPredicates and TestFastTierGrowth
// detect each lowering of the fast tier's printer left out (print.FastLowerings)
// (checkFastTierMutants).
func TestFastTierMutants(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	checkFastTierMutants(t, print.FastLowerings())
}
