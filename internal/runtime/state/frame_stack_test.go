package state

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFrameStackRewindsAndCountsCapacity holds the capture-frame stack to its contract: frames taken
// after a mark are given back by a rewind to it, with their slots cleared, the storage is taken again
// by the next frames, a frame larger than a chunk gets a chunk of its own, and the memory count holds
// the chunks by their capacity, which a rewind keeps.
func TestFrameStackRewindsAndCountsCapacity(t *testing.T) {
	t.Parallel()
	p := &Parser{}
	if p.frameStack.bytes != 0 || p.FramesTaken() != 0 {
		t.Fatal("a new parser holds capture frames")
	}
	root := p.slotFrame(2)
	live := new(valueimpl.Node)
	root.Vals[1] = live
	m := p.FrameTop()
	node := new(valueimpl.Node)
	var taken []*Frame
	for i := range frameChunk + 3 {
		f := p.slotFrame(i % 5)
		if len(f.Vals) != i%5 {
			t.Fatalf("frame %d has %d slots, want %d", i, len(f.Vals), i%5)
		}
		for j := range f.Vals {
			if f.Vals[j] != nil {
				t.Fatalf("frame %d starts with a capture in slot %d", i, j)
			}
			f.Vals[j] = node
		}
		taken = append(taken, f)
	}
	big := p.slotFrame(slotChunk + 1)
	big.Vals[slotChunk] = node
	held := p.frameStack.bytes
	if p.FramesTaken() != frameChunk+5 || held == 0 {
		t.Fatalf("frames=%d bytes=%d", p.FramesTaken(), held)
	}
	p.RewindFrames(m)
	if p.FramesTaken() != 1 || root.Vals[1] != live || p.frameStack.bytes != held {
		t.Fatalf("after the rewind: frames=%d root=%v bytes=%d, want 1, the live capture and %d", p.FramesTaken(), root.Vals, p.frameStack.bytes, held)
	}
	if FramePoison {
		return // the poisoning build hands out storage of its own
	}
	for i, f := range taken {
		for j, v := range f.Vals {
			if v != nil {
				t.Fatalf("frame %d keeps its capture in slot %d after the rewind", i, j)
			}
		}
	}
	if big.Vals[slotChunk] != nil {
		t.Fatal("the large frame keeps its capture after the rewind")
	}
	if again := p.slotFrame(1); again != taken[0] {
		t.Fatal("the next frame does not reuse the storage given back")
	}
	// Taking as many frames again takes no new chunk.
	p.RewindFrames(m)
	for i := range frameChunk + 3 {
		p.slotFrame(i % 5)
	}
	p.slotFrame(slotChunk + 1)
	if p.frameStack.bytes != held {
		t.Fatalf("taking the frames again grew the stack from %d to %d bytes", held, p.frameStack.bytes)
	}
	// A rewind to a mark above the top is a no-op outside the poisoning build.
	top := p.FrameTop()
	p.RewindFrames(m)
	p.RewindFrames(top)
	if p.FramesTaken() != 1 {
		t.Fatalf("a rewind above the top took frames: %d", p.FramesTaken())
	}
}

// TestFrameStackInHeldBytes holds the memory count to the capacity of the capture-frame stack.
func TestFrameStackInHeldBytes(t *testing.T) {
	t.Parallel()
	p := &Parser{}
	before := p.heldBytes()
	p.slotFrame(1)
	if got, want := p.heldBytes()-before, uint64(frameChunk*frameBytes+slotChunk*ptrBytes); got != want {
		t.Fatalf("one frame holds %d bytes, want %d", got, want)
	}
}
