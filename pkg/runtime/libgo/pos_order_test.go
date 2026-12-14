package libgo

import (
	"strings"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestPositionBehindConversion checks the order in which a parse converts: the start of a node after
// the ends of its children, behind the conversion before, and then the next offset ahead. Every
// conversion is exact.
func TestPositionBehindConversion(t *testing.T) {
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
		// The start of the node, behind the conversion before.
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		// The next conversion ahead.
		next := ahead + 5
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}

// TestStreamPositionBehindConversion is TestPositionBehindConversion for a stream window.
func TestStreamPositionBehindConversion(t *testing.T) {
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
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		next := ahead + 5
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}
