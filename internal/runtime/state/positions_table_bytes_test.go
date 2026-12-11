package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestPositionsTableInHeldBytes checks that the converter table that a CodePoints input builds on its
// first conversion is counted in the held bytes of the parse, and that an ASCII input's table holds
// nothing (the 8 rows of TestBudgetUnrecordedContextCalls convert no position, and their ASCII
// source builds no blocks).
func TestPositionsTableInHeldBytes(t *testing.T) {
	t.Parallel()
	p := &Parser{Input: NewTextInput(strings.Repeat("é", 1000), input.CodePoints, false)}
	before := p.heldBytes()
	if got := p.Input.charsOf().PositionOf(2000); got != 1000 {
		t.Fatalf("position %d, want 1000", got)
	}
	// Four blocks of 16 bytes, the capacity of the block slice after its appends.
	if got, want := p.heldBytes()-before, p.Input.charsOf().Bytes(); got != want || want == 0 {
		t.Fatalf("table counted %d bytes, want %d (a non-zero table)", got, want)
	}
	pa := &Parser{Input: NewTextInput(strings.Repeat("a", 1000), input.CodePoints, false)}
	before = pa.heldBytes()
	pa.Input.charsOf().PositionOf(1000)
	if got := pa.heldBytes() - before; got != 0 {
		t.Fatalf("ASCII table counted %d bytes, want 0", got)
	}
}
