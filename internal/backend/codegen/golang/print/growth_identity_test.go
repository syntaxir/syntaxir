package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedGoGrowthIdentity checks that generated Go parsers keep a growth of left recursion
// for each binding level as the engine does (codegentest.GrowthIdentityCases), whose results the
// engine's TestLevelCallStartsItsOwnGrowth pins.
func TestGeneratedGoGrowthIdentity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		codegentest.GeneratedParsersCorpus(t, goBin, codegentest.GrowthIdentityCases(), common.GenOptions{})
	})
}

// TestGeneratedGoGrowthIdentityInsertion checks that generated Go parsers tell growths apart by
// insertion state as the engine does (codegentest.GrowthIdentityInsertionCases), with no insertion
// and with a limit of missing tokens; the engine's TestSkipCallStartsItsOwnGrowth pins the results.
func TestGeneratedGoGrowthIdentityInsertion(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		for _, limit := range []int{0, 5} {
			for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, codegentest.GrowthIdentityInsertionCases(), common.GenOptions{}, limit, nil) {
				t.Errorf("limit %d: %s", limit, m)
			}
		}
	})
}
