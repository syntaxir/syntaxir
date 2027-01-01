package print_test

import (
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGeneratedTSTypesNamingMissing type-checks the typed parsers of grammars that name the type
// missing without #missing, wherever a grammar can name a type: types.ts declares Missing for them.
func TestGeneratedTSTypesNamingMissing(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs tsc")
	}
	tsc := tooltest.RequireTSC(t)
	dir := t.TempDir()
	var files []string
	for _, c := range codegentest.MissingTypeCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		gfs, err := codegentest.GenerateTS(g, common.GenOptions{Start: "main", Types: true})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		writeTSFiles(t, filepath.Join(dir, c.Name), gfs)
		files = append(files, filepath.Join(c.Name, "parser.ts"))
	}
	writeTSFiles(t, dir, nil)
	codegentest.RunTSC(t, tsc, dir, append([]string{"--noEmit", "--allowImportingTsExtensions"}, tsStrictFlags...), files, nil)
}
