//go:build sxir_long

package libgo_test

import (
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// literalInPlaceMutants are the mutants of the literal matches that TestLiteralInPlaceMutantsFail runs:
// the in-place charge without the term of the Bytes unit or in bytes, the general path's count of the
// input in bytes, which only a parse that is not UntrackedInPlace reaches, the charges of the matches
// without a value, and a prefix test of the first byte alone.
var literalInPlaceMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"charge without the Bytes term", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
		Old: "p.Units += uint64(len(rs) + (len(text)-len(rs))&p.WideMask)\n\t\treturn nil, true",
		New: "p.Units += uint64(len(rs))\n\t\treturn nil, true"}},
	{"charge in bytes", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
		Old: "p.Units += uint64(len(rs) + (len(text)-len(rs))&p.WideMask)\n\t\treturn nil, true",
		New: "p.Units += uint64(len(text))\n\t\treturn nil, true"}},
	{"charge without the Bytes term, without a value", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
		Old: "p.Units += uint64(len(rs) + (len(text)-len(rs))&p.WideMask)\n\t\treturn true",
		New: "p.Units += uint64(len(rs))\n\t\treturn true"}},
	{"no charge for a literal of one byte", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
		Old: "p.Pos++\n\t\tp.Units++\n\t\treturn true",
		New: "p.Pos++\n\t\treturn true"}},
	{"general count in bytes", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
		Old: "\t\tv, ok = p.MatchLiteralOrdinary(rs, text, desc, build)\n\t}\n\tif ok {\n\t\tp.Units += p.unitsIn(start, p.Pos)",
		New: "\t\tv, ok = p.MatchLiteralOrdinary(rs, text, desc, build)\n\t}\n\tif ok {\n\t\tp.Units += uint64(p.Pos - start)"}},
	{"first byte alone", mutanttest.Edit{File: "pkg/runtime/libgo/budget.go",
		Old: " && (len(text) == 1 || p.Src[p.Pos+1:end] == text[1:])",
		New: ""}},
}

// TestLiteralInPlaceMutantsFail checks that TestLiteralMatchesInPlace fails with each mutant of the
// literal matches.
func TestLiteralInPlaceMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	for _, m := range literalInPlaceMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := editedLib(t, m.edit)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestLiteralMatchesInPlace$").CombinedOutput()
			if err == nil {
				t.Fatalf("the tests pass with the mutant %s:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %s fails no test:\n%s", m.name, out)
			}
		})
	}
}

// editedLib returns an overlay of the library in which the edit is applied to its file once; the
// edit's old text must occur there exactly once.
func editedLib(t *testing.T, e mutanttest.Edit) string {
	t.Helper()
	done := false
	overlay := libOverlay(t, func(name, src string) string {
		if name != filepath.Base(e.File) {
			return src
		}
		if n := strings.Count(src, e.Old); n != e.Copies() {
			t.Fatalf("%s: the old text occurs %d times, want %d", e.File, n, e.Copies())
		}
		done = true
		return strings.Replace(src, e.Old, e.New, e.Copies())
	})
	if !done {
		t.Fatalf("%s is not in the library", e.File)
	}
	return overlay
}
