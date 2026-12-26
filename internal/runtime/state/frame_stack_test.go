package state

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFrameStackRewindsAndCountsPeak holds the capture-frame stack to its contract: frames taken
// after a mark are given back by a rewind to it, with their slots cleared, the storage is taken again
// by the next frames without new chunks, a frame larger than a chunk gets a chunk of its own, and the
// memory count holds the stack at the most frames and slots taken at once, which a rewind keeps.
func TestFrameStackRewindsAndCountsPeak(t *testing.T) {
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
	slots := 2 + slotChunk + 1
	for i := range frameChunk + 3 {
		slots += i % 5
	}
	peak := p.frameStack.peakBytes()
	if want := uint64(frameChunk+5)*frameBytes + uint64(slots)*ptrBytes; peak != want {
		t.Fatalf("memory count %d, want the frames and slots taken %d", peak, want)
	}
	p.RewindFrames(m)
	if p.FramesTaken() != 1 || root.Vals[1] != live || p.frameStack.bytes != held || p.frameStack.peakBytes() != peak {
		t.Fatalf("after the rewind: frames=%d root=%v bytes=%d count=%d, want 1, the live capture, %d and %d", p.FramesTaken(), root.Vals, p.frameStack.bytes, p.frameStack.peakBytes(), held, peak)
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
	if p.frameStack.bytes != held || p.frameStack.peakBytes() != peak {
		t.Fatalf("taking the frames again grew the stack from %d to %d bytes, the count from %d to %d", held, p.frameStack.bytes, peak, p.frameStack.peakBytes())
	}
	// A rewind to a mark above the top is a no-op outside the poisoning build.
	top := p.FrameTop()
	p.RewindFrames(m)
	p.RewindFrames(top)
	if p.FramesTaken() != 1 {
		t.Fatalf("a rewind above the top took frames: %d", p.FramesTaken())
	}
}

// TestFrameStackInHeldBytes holds the memory count to the most frames and slots of the capture-frame
// stack taken at once, not to the chunks that hold them: a frame of one slot adds a frame and a slot, a
// rewind keeps the mark, and a frame taken again in the room of the rewound one adds nothing.
func TestFrameStackInHeldBytes(t *testing.T) {
	t.Parallel()
	p := &Parser{}
	before := p.heldBytes()
	m := p.FrameTop()
	p.slotFrame(1)
	one := frameBytes + ptrBytes
	if got := p.heldBytes() - before; got != one {
		t.Fatalf("one frame holds %d bytes, want %d", got, one)
	}
	p.RewindFrames(m)
	if got := p.heldBytes() - before; got != one {
		t.Fatalf("after a rewind the stack holds %d bytes, want its peak %d", got, one)
	}
	p.slotFrame(1)
	if got := p.heldBytes() - before; got != one {
		t.Fatalf("a frame taken again holds %d bytes, want %d", got, one)
	}
	p.slotFrame(1)
	if got := p.heldBytes() - before; got != 2*one {
		t.Fatalf("two frames hold %d bytes, want %d", got, 2*one)
	}
}
