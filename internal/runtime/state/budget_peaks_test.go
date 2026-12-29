package state

import (
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestWorkingStacksCountAtTheirPeak checks that the memory count of the engine holds a working stack
// at the most elements that it has held at once, whatever capacity its storage has: two parsers whose
// stacks hold the same elements in turn count the same bytes, though one stack starts with room for
// many more, and the count keeps the peak after the stack shrinks (spec/runtime/parsing.md#memory-limit).
func TestWorkingStacksCountAtTheirPeak(t *testing.T) {
	t.Parallel()
	run := func(room int) uint64 {
		p := &Parser{KidStack: make([]*valueimpl.Node, 0, room), Trail: make([]Undo, 0, room), Recovered: make([]recEntry, 0, room)}
		n := &valueimpl.Node{}
		for range 3 {
			p.KidStack = append(p.KidStack, n)
			p.Trail = append(p.Trail, Undo{})
			p.Recovered = append(p.Recovered, recEntry{})
		}
		p.DropKids(1)
		p.CutTrail(0)
		p.CutRecovered(2)
		p.KidStack = append(p.KidStack, n)
		return p.heldBytes()
	}
	small, large := run(0), run(1000)
	if small != large {
		t.Fatalf("held bytes depend on capacity: %d with no room, %d with room for 1000", small, large)
	}
	if want := 3*ptrBytes + 3*uint64(unsafe.Sizeof(Undo{})) + 3*recEntryBytes; small != want {
		t.Fatalf("held bytes = %d, want the peaks %d", small, want)
	}
}
