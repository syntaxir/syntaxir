//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestFastTierParityCases runs the checks of TestFastTierParity on every corpus grammar of
// testdata/grammars with its examples, and on the cases of the scan-site, run-site and skip-run
// analyses, whose inputs also fail and recover errors, where the fast tier bails out and the exact
// tier reports the parse. A grammar outside the fast tier's subset must have a recognizer that says
// why and parses as the exact one.
func TestFastTierParityCases(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	dirs, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", "*", "*.sxir"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []fastTierCase
	for _, d := range dirs {
		name := filepath.Base(filepath.Dir(d))
		if _, err := os.Stat(filepath.Join(filepath.Dir(d), name+".sxir")); err != nil {
			continue
		}
		cases = append(cases, corpusFastTierCase(t, name, false))
	}
	for _, set := range [][]codegentest.Case{codegentest.ScanSiteCases(20), codegentest.RunSiteCases(20, false), codegentest.SkipRunCases(20)} {
		for _, c := range set {
			cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs})
		}
	}
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}
