//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestUnitsCharactersMutantsFail is the proof that units_characters_test.go holds the places of the
// library that count characters in code points and that no generated parser's units can show: the
// read that no generator prints, and the hot spans of the walks, which decide where records are kept
// and so never what a parse counts. Each mutant counts the bytes of a range instead of its characters.
func TestUnitsCharactersMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	for _, m := range []struct{ name, file, fn, old, new string }{
		{"MatchAnyLogical", "units.go", "MatchAnyLogical", "p.Units += p.unitsIn(start, p.Pos)", "p.Units += uint64(p.Pos - start)"},
		{"scanReach", "scan_strides.go", "scanReach", "w.q, w.n = p.position(p.Pos), count", "w.q, w.n = p.Pos, count"},
		{"walked", "skip_walks.go", "walked", "p.position(min(p.Pos, c.end))-p.position(start)", "min(p.Pos, c.end)-start"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, "func (p *Parser) ", m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^(TestMatchAnyLogicalCountsCharacters|TestWalksTurnHotInCharacters|TestStrideCrossingsInCharacters)$").CombinedOutput()
			if err == nil {
				t.Fatalf("the tests pass with the mutant of %s:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant of %s fails no test:\n%s", m.name, out)
			}
		})
	}
}
