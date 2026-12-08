//go:build sxir_long

package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedUTF8FragmentsAgree compares generated Go parsers with the engine, and their reader
// entry points with their entry points of strings, on inputs that mix fragments of invalid UTF-8 with
// characters of every width at the edges of 64-byte blocks, over grammars whose non-ASCII and folded
// tokens, classes, lookaheads and inserted tokens read them: the values with their positions, the
// errors and the compute units of the node parse, the typed parse and the recognition in both units,
// and the parses with missing tokens.
func TestGeneratedUTF8FragmentsAgree(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.UTF8FragmentCases()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	for _, missing := range []int{0, 2} {
		for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, cases, common.GenOptions{}, missing, nil) {
			t.Errorf("missing tokens %d: %s", missing, m)
		}
	}
	for _, m := range codegentest.GeneratedReaderMismatches(t, goBin, cases) {
		t.Error(m)
	}
}
