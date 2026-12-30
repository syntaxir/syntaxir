//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestUnitsCharactersMutantsFail is the proof that units_characters_test.go holds the places of the
// library that count characters in code points and that the units of generated parsers do not hold: the
// read that no generator prints, and the hot spans of the walks, which decide from which walk on records
// are kept. A mutant counts the bytes of a range instead of its characters, or loses walks whose length is
// open.
func TestUnitsCharactersMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	tests := checkedLibTests(t, "TestMatchAnyLogicalCountsCharacters", "TestWalksTurnHotInCharacters",
		"TestRunWalksCompareCharacters", "TestWalkReachesMatchesPositions", "TestWalkReachesAroundTheSpan", "TestRunWalksMatchTheModel",
		"TestOpenWalksKeepTheLongOne", "TestOpenWalksStorage", "TestOpenWalksCountIgnoresKeptStorage")
	for _, m := range []struct{ name, file, fn, old, new string }{
		{"MatchAnyLogical", "units.go", "MatchAnyLogical", "p.Units += p.unitsIn(start, p.Pos)", "p.Units += uint64(p.Pos - start)"},
		{"scanWalked", "scan_sites.go", "scanWalked", "p.position(min(p.Pos, c.end))-p.position(start)", "min(p.Pos, c.end)-start"},
		{"walkedAgain", "skip_runs_lib.go", "walkedAgain", "p.walkReaches(start, min(end, c.end), span)", "min(end, c.end)-start >= span"},
		{"walkReaches", "skip_runs_lib.go", "walkReaches", "utf8.RuneCountInString(walk) >= span", "len(walk) >= span"},
		{"settleWalks, the last open walk only", "skip_runs_lib.go", "settleWalks", "k >= 0; k--", "k == c.n-1; k--"},
		{"growOpenWalks, a long walk dropped", "skip_runs_lib.go", "growOpenWalks", "c.end, c.n = w.end(), 0", "c.n = 0"},
		{"growOpenWalks, room by the kept storage", "skip_runs_lib.go", "growOpenWalks", "max(64, 2*len(c.open))", "max(64, 2*len(c.open), cap(c.open))"},
		{"settleWalksBefore, walks past the floor dropped", "skip_runs_lib.go", "settleWalksBefore", "c.open[j].end() > floor", "c.open[j].end() < floor"},
		{"heldBytes", "budget_memory.go", "heldBytes", " + p.openWalkBytes()", ""},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, "func (p *Parser) ", m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the tests pass with the mutant of %s:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant of %s fails no test:\n%s", m.name, out)
			}
		})
	}
}
