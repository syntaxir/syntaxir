package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// lengthStores returns the lines of the TypeScript bundle text that store the length of an array.
func lengthStores(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, ".length = ") {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

// TestGuardedLengthsTS pins the setting ts-guarded-lengths: with it on, the only store of an array
// length in the library and in the printed parser is the guarded one in truncate, and every
// truncation calls it; with it off, the library's truncate stores the length bare, and the printed
// parser calls it the same.
func TestGuardedLengthsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"* "b"?`)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "guarded", Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-guarded-lengths"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := lengthStores(string(on)); len(got) != 1 || got[0] != "if (a.length > n) a.length = n;" {
		t.Errorf("on: stores of a length = %q, want only the guard of truncate", got)
	}
	if got := lengthStores(string(off)); len(got) != 1 || got[0] != "a.length = n;" {
		t.Errorf("off: stores of a length = %q, want only the bare store of truncate", got)
	}
	if !strings.Contains(string(on), "truncate(") {
		t.Error("the parser never calls truncate")
	}
	if got, want := strings.Count(string(on), "truncate("), strings.Count(string(off), "truncate("); got != want {
		t.Errorf("calls of truncate: on %d, off %d; the setting changes only the library", got, want)
	}
}
