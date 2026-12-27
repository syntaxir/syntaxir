//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSizeProfileDuckDB pins the goal that the generated parser.go of the DuckDB grammar in the size
// profile is at least 15% smaller than in the speed profile, both as the ready-made parser is generated
// (testdata/grammars/generate.txt: typed only, without limit controls, with the library imported) and
// with the limit controls that a parser has by default.
func TestSizeProfileDuckDB(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", "duckdb", "duckdb.sxir"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := parseTest(string(src))
	if err != nil {
		t.Fatal(err)
	}
	size := func(profile string, noLimits bool) int {
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "duckdb", Module: "example.com/duckdb", Lib: common.LibImport, Types: true, TypedOnly: true, NoLimitControls: noLimits, Optimize: profile})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.Path == "parser.go" {
				return len(f.Content)
			}
		}
		t.Fatal("no parser.go")
		return 0
	}
	for _, noLimits := range []bool{true, false} {
		speed, small := size("speed", noLimits), size("size", noLimits)
		pct := 100 * float64(speed-small) / float64(speed)
		t.Logf("without limit controls %v: parser.go speed %d B, size %d B (%.2f%% smaller)", noLimits, speed, small, pct)
		if float64(small) > 0.85*float64(speed) {
			t.Errorf("without limit controls %v: the size profile's parser is %d B against %d B, %.2f%% smaller; want at least 15%%", noLimits, small, speed, pct)
		}
	}
}
