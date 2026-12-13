//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestFastTierParityCases runs the checks of TestFastTierParity on the cases of the scan-site,
// run-site and skip-run analyses, whose inputs also fail and recover errors, where the fast tier
// bails out and the exact tier reports the parse.
func TestFastTierParityCases(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	var cases []fastTierCase
	for _, set := range [][]codegentest.Case{codegentest.ScanSiteCases(20), codegentest.RunSiteCases(20, false), codegentest.SkipRunCases(20)} {
		for _, c := range set {
			cases = append(cases, fastTierCase{src: c.Src, inputs: c.Inputs})
		}
	}
	runFastTierFixture(t, cases)
}
