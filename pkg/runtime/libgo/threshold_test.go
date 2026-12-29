package libgo

import (
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestThrReachBelowTheWindow checks the test of a long evaluation in a stream that has dropped the
// input from the start of the parse on. The top call of a stream keeps no threshold entry and begins no
// evaluation, but its body asks all the same where its repetitions stop: the question must not read the
// input that is gone, and must leave nothing for the next evaluation.
func TestThrReachBelowTheWindow(t *testing.T) {
	t.Parallel()
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		p := streamWindow(strings.Repeat("ab;", 20), unit, true)
		p.WideMask = unitMask(unit)
		p.streamDiscard(35)
		if p.Stream.base != 35 {
			t.Fatalf("%v: the window begins at %d, want 35", unit, p.Stream.base)
		}
		for _, pos := range []int{36, 41, 59} {
			p.thrLong = false
			p.Pos = pos
			p.ThrReach(2)
		}
		r := &Rule{}
		p.thrEnter(r, 36)
		for _, c := range []struct {
			pos  int
			long bool
		}{{37, false}, {51, false}, {52, true}, {53, true}} {
			p.Pos = c.pos
			p.ThrReach(1)
			if got := p.ThresholdLong(); got != c.long {
				t.Errorf("%v: an evaluation from 36 with a repetition that stops at %d is long: %t, want %t", unit, c.pos, got, c.long)
			}
		}
	}
}
