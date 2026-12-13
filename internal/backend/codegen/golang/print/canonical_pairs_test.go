package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestCanonicalPairUnits checks that the node parse, the typed parse and the recognition of the
// generated Go parsers count the compute units of the engine on grammars whose growth steps compare
// their results (codegentest.CanonicalPairCases): the typed parse compares its values by the pairs of
// composites that the node parse compares, so both find the same results equal, up to the cap of 64
// pairs and not beyond it. Each library mutant miscounts the pairs of the typed comparison, or moves
// the cap, and must be caught.
func TestCanonicalPairUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.CanonicalPairCases()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	for _, m := range []struct {
		name  string
		file  string
		cases []codegentest.Case
		edits [][2]string
	}{
		// The typed comparison counts the field of a tuple node as a pair of its own, beside the value
		// it holds, as a walk of the Go representation does.
		{"counts the fields of a tuple node", "context_memo.go", cases[:1], [][2]string{{
			"\t\tfor i := range x.fields {\n",
			"\t\tfor i := range x.fields {\n\t\t\tif !p.comparePair(budget) {\n\t\t\t\treturn false\n\t\t\t}\n",
		}}},
		// The typed comparison counts the pointer that holds a value in a struct field.
		{"counts the pointers of struct fields", "context_memo.go", cases[2:3], [][2]string{{
			"\t\tif a.CanInterface() {\n",
			"\t\tif !p.comparePair(budget) {\n\t\t\treturn false\n\t\t}\n\t\tif a.CanInterface() {\n",
		}}},
		{"moves the cap to 65 pairs", "context_table.go", cases[2:3], [][2]string{{"const canonicalPairCap = 64\n", "const canonicalPairCap = 65\n"}}},
	} {
		lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{m.file: m.edits}), nil)
		if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, m.cases, common.GenOptions{}, nil)) == 0 {
			t.Errorf("a library whose comparison of results %s agrees with the engine", m.name)
		}
	}
}
