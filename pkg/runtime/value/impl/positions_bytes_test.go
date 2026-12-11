package valueimpl

import (
	"strings"
	"testing"
	"unsafe"
)

// TestPositionsTableBytes pins the bytes of a converter's table for the memory budget: none for an
// ASCII source or before the first conversion, and one block (16 bytes) per PositionsStride
// characters of a non-ASCII source once it is built.
func TestPositionsTableBytes(t *testing.T) {
	t.Parallel()
	block := uint64(unsafe.Sizeof(PositionBlock{}))
	if block != 16 {
		t.Fatalf("a block is %d bytes, want 16", block)
	}
	ascii := NewPositions(strings.Repeat("a", 1000))
	if got := ascii.PositionOf(1000); got != 1000 {
		t.Fatalf("ASCII position %d", got)
	}
	if got := ascii.Bytes(); got != 0 {
		t.Fatalf("ASCII source holds %d bytes, want 0", got)
	}
	c := NewPositions(strings.Repeat("é", 1000)) // 1000 characters of 2 bytes: 4 blocks
	if got := c.Bytes(); got != 0 {
		t.Fatalf("unbuilt table holds %d bytes, want 0", got)
	}
	if got := c.PositionOf(2000); got != 1000 {
		t.Fatalf("position %d, want 1000", got)
	}
	if n := len(c.blocks); n != 4 {
		t.Fatalf("%d blocks, want 4", n)
	}
	if got, want := c.Bytes(), uint64(cap(c.blocks))*block; got != want || want < 4*block {
		t.Fatalf("table holds %d bytes, want %d (at least 4 blocks)", got, want)
	}
}
