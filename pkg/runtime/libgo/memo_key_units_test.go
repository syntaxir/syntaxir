package libgo

import (
	"math"
	"testing"
)

// Comparing the values of a memo key, or of the key of a walk of a run site, is no event: the call
// paid for its key when it counted it, and the size of the key bounds the comparison. The comparison
// of two equal strings and of two strings of one length counts no unit.
func TestMemoKeyComparisonCountsNoUnit(t *testing.T) {
	for _, c := range []struct {
		name string
		l, r []any
		want bool
	}{
		{"equal strings", []any{"abcdef", 1}, []any{"abcdef", 1}, true},
		{"strings of one length", []any{"abcdef"}, []any{"abcdeg"}, false},
		{"a string and a number", []any{"1"}, []any{1}, false},
	} {
		p := &Parser{UnitsCheck: math.MaxUint64}
		p.units.on = true
		if got := p.memoKeyEqual(c.l, c.r); got != c.want || p.Units != 0 {
			t.Errorf("%s: memoKeyEqual = %v with %d units, want %v with none", c.name, got, p.Units, c.want)
		}
	}
}
