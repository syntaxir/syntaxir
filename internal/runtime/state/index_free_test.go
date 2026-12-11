package state

import (
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestIndexFreesBelowFloor pins the byte index of a stream under the code-point unit: the discards
// free the blocks below the floor, so the blocks held stay bounded while the input grows, and a
// converter built for an element keeps converting that element's offsets after later discards freed
// the blocks.
func TestIndexFreesBelowFloor(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("日本語😀é\n", 20000)
	in := &Input{Unit: input.CodePoints, Bs: []byte(text)}
	const step = 1024
	in.Discard(step)
	// The element that starts at the first discard point: its converter copies the live blocks.
	start := in.Base
	elem := valueimpl.NewPositionsAt(in.Base, in.BaseChars, string(in.Bs), in.index)
	maxBlocks := 0
	for keep := 2 * step; keep < len(text); keep += step {
		in.Discard(keep)
		maxBlocks = max(maxBlocks, len(in.index.Counts))
	}
	if maxBlocks > 3 {
		t.Fatalf("the index held %d blocks at once for a window of %d bytes, want at most 3", maxBlocks, step)
	}
	// Offsets of the early element convert exactly after its blocks were freed.
	for off := start; off < start+step; off += utf8.UTFMax {
		for !utf8.RuneStart(text[off]) {
			off--
		}
		want := utf8.RuneCountInString(text[:off])
		if got := elem.PositionOf(off); got != want {
			t.Fatalf("early element: PositionOf(%d) = %d, want %d", off, got, want)
		}
	}
}
