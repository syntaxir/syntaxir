package libgo

import (
	"strings"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestPositionRunStaysAhead checks that a conversion behind the run (Parser.runOff) leaves the run
// where it is: a parse converts the start of a node after the ends of its children, and the run moved
// back to that start would miss the next conversion ahead. Every conversion stays exact.
func TestPositionRunStaysAhead(t *testing.T) {
	// Records of ASCII after a non-ASCII byte, so that no conversion past the first is in the ASCII
	// prefix of the input.
	src := strings.Repeat("é{\"key\": 12345, \"v\": [1, 2, 3]}\n", 40)
	want := func(off int) int { return utf8.RuneCountInString(src[:off]) }
	p := &Parser{}
	p.setSource(src, sxirinput.CodePoints)
	rec := len("é{\"key\": 12345, \"v\": [1, 2, 3]}\n")
	for r := 1; r < 40; r++ {
		start := r*rec + len("é")
		ahead := start + 20
		if got := p.position(ahead); got != want(ahead) {
			t.Fatalf("position(%d) = %d, want %d", ahead, got, want(ahead))
		}
		if posCursor && (p.runOff != ahead || p.runEnd <= ahead) {
			t.Fatalf("after position(%d): run [%d, %d], want it to start there", ahead, p.runOff, p.runEnd)
		}
		// The start of the node, behind the run.
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		if posCursor && p.runOff != ahead {
			t.Fatalf("position(%d) behind the run moved it from %d to %d", start, ahead, p.runOff)
		}
		// The next conversion ahead is in the run, and exact.
		next := ahead + 5
		if posCursor && next > p.runEnd {
			t.Fatalf("the run [%d, %d] does not reach %d", p.runOff, p.runEnd, next)
		}
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}

// TestStreamPositionRunStaysAhead is TestPositionRunStaysAhead for a stream window: a conversion
// behind the run leaves it, and the conversions stay exact.
func TestStreamPositionRunStaysAhead(t *testing.T) {
	src := strings.Repeat("é{\"key\": 12345, \"v\": [1, 2, 3]}\n", 40)
	want := func(off int) int { return utf8.RuneCountInString(src[:off]) }
	p := streamWindow(src, sxirinput.CodePoints, true)
	rec := len("é{\"key\": 12345, \"v\": [1, 2, 3]}\n")
	for r := 1; r < 40; r++ {
		start := r*rec + len("é")
		ahead := start + 20
		if got := p.position(ahead); got != want(ahead) {
			t.Fatalf("position(%d) = %d, want %d", ahead, got, want(ahead))
		}
		if posCursor && (p.runOff != ahead || p.runEnd <= ahead) {
			t.Fatalf("after position(%d): run [%d, %d], want it to start there", ahead, p.runOff, p.runEnd)
		}
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		if posCursor && p.runOff != ahead {
			t.Fatalf("position(%d) behind the run moved it from %d to %d", start, ahead, p.runOff)
		}
		next := ahead + 5
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}
