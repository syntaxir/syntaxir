package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestPopShrinksTS pins the setting ts-pop-shrinks: with it on, the library's truncate pops a shrink of at
// most four entries and stores the length only of a longer one; with it off, truncate is the guarded store
// alone, and the printed parser is the same text.
func TestPopShrinksTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"* "b"?`)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "pops", Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-pop-shrinks"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	const pops = "  if (a.length - n <= 4) { while (a.length > n) a.pop(); return; }\n"
	if !strings.Contains(string(on), pops) || strings.Contains(string(off), pops) {
		t.Errorf("the popping line is in the library on: %v, off: %v", strings.Contains(string(on), pops), strings.Contains(string(off), pops))
	}
	if strings.Replace(string(on), pops, "", 1) != string(off) {
		t.Error("the setting changes more than the one line of truncate")
	}
	if !strings.Contains(string(off), "if (a.length > n) a.length = n;") {
		t.Error("the library with the setting off has no guarded store: the setting acts on ts-guarded-lengths")
	}
}
