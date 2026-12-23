//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestLiteralInPlaceMutantsFail checks that TestLiteralMatchesInPlace fails with each mutant of the
// literal matches: the in-place charge without the term of the Bytes unit or in bytes, the general
// path's count of the input in bytes, which only a parse that is not UntrackedInPlace reaches, and a
// prefix test of the first byte alone.
func TestLiteralInPlaceMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	charge := "p.Units += uint64(len(rs) + (len(text)-len(rs))&p.WideMask)"
	for _, m := range []struct{ name, file, head, fn, old, new string }{
		{"charge without the Bytes term", "units.go", "func (p *Parser) ", "MatchLiteralLogical", charge, "p.Units += uint64(len(rs))"},
		{"charge in bytes", "units.go", "func (p *Parser) ", "MatchLiteralLogical", charge, "p.Units += uint64(len(text))"},
		{"general count in bytes", "units.go", "func (p *Parser) ", "MatchLiteralLogical", "p.Units += p.unitsIn(start, p.Pos)", "p.Units += uint64(p.Pos - start)"},
		{"first byte alone", "budget.go", "func (p *Parser) ", "hasLiteralPrefix", " && (len(text) == 1 || p.Src[p.Pos+1:end] == text[1:])", ""},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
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
