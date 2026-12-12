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
