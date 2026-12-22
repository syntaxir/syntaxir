package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// Decoding a character demands the bytes it examined, whatever a read delivered: the window that the
// memory count holds ends after a multi-byte character the parse read, not one byte into it, also
// when one read delivered the rest of the input.
func TestDecodeDemandsExamined(t *testing.T) {
	p := NewControlledStreamParser(&SharedProgram{}, strings.NewReader("éa"), input.Bytes, nil)
	r, size, examined, ok := p.Input.Decode(0)
	if !ok || r != 'é' || size != 2 || examined != 2 {
		t.Fatalf("Decode(0) = %q, %d, %d, %t", r, size, examined, ok)
	}
	if p.Loaded() != 3 {
		t.Fatalf("one read loaded %d bytes, want the whole input of 3", p.Loaded())
	}
	if p.Demanded != 2 || p.Window() != 2 {
		t.Fatalf("after decoding the first character the demand is %d and the window ends at %d, want 2", p.Demanded, p.Window())
	}
}
