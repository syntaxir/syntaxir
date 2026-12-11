package state

import (
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// memoTableOf returns a memo with n full chunks of entries that hold a node, used of them in use, and
// slots that refer to entries.
func memoTableOf(n, used int) (*MemoTable, *valueimpl.Node) {
	node := &valueimpl.Node{}
	t := &MemoTable{used: used}
	for i := range n {
		c := make([]MemoEntry, memoChunkEntriesAt(i))
		for i := range c {
			c[i].Node = node
		}
		t.Chunks = append(t.Chunks, c)
	}
	t.Slots = []*MemoEntry{&t.Chunks[0][0], &t.Chunks[1][1]}
	return t, node
}

// TestMemoTableResetBudget checks that the memo keeps the slots and the leading chunks that fit the
// budget, clears the kept chunks that the parse used, and drops the others uncleared.
func TestMemoTableResetBudget(t *testing.T) {
	m, node := memoTableOf(3, 3)
	chunks := m.Chunks
	dir := uint64(cap(m.Chunks)) * uint64(unsafe.Sizeof(m.Chunks))
	b := keepBudget{left: uint64(cap(m.Slots))*ptrBytes + dir + memoChunkBytesAt(0) + memoChunkBytesAt(1)}
	m.Reset(&b)
	if len(m.Chunks) != 2 || m.Slots == nil || len(m.Slots) != 0 {
		t.Fatalf("kept %d chunks, slots %v", len(m.Chunks), m.Slots)
	}
	for k, c := range chunks[:2] {
		for i := range c {
			if c[i].Node != nil {
				t.Fatalf("kept chunk %d holds entry %d", k, i)
			}
		}
	}
	for i := range chunks[2] {
		if chunks[2][i].Node != node {
			t.Fatalf("the dropped chunk was cleared at entry %d", i)
		}
	}
	// Without room for the directory the memo keeps no chunk and clears none.
	m, node = memoTableOf(2, 2)
	chunks = m.Chunks
	b = keepBudget{left: uint64(cap(m.Slots)) * ptrBytes}
	if m.Reset(&b); m.Chunks != nil {
		t.Fatal("chunks kept without their directory")
	}
	for _, c := range chunks {
		if c[0].Node != node {
			t.Fatal("a dropped chunk was cleared")
		}
	}
}

// TestKeepStackBudget checks that a stack that fits the budget is kept empty and cleared over its
// capacity, and that one that does not is dropped and left as it was.
func TestKeepStackBudget(t *testing.T) {
	marker := &valueimpl.Node{}
	fill := func() []*valueimpl.Node {
		s := make([]*valueimpl.Node, 3, 8)
		for i := range s[:cap(s)] {
			s[:cap(s)][i] = marker
		}
		return s
	}
	s := fill()
	b := keepBudget{left: 8 * ptrBytes}
	if kept := keepStack(&b, s, ptrBytes); kept == nil || len(kept) != 0 || cap(kept) != 8 || b.left != 0 {
		t.Fatalf("a stack that fits: %v, %d bytes left", kept, b.left)
	}
	for i, v := range s[:cap(s)] {
		if v != nil {
			t.Errorf("a kept stack holds element %d", i)
		}
	}
	s = fill()
	b = keepBudget{left: 8*ptrBytes - 1}
	if keepStack(&b, s, ptrBytes) != nil || b.left != 8*ptrBytes-1 {
		t.Fatal("a stack over the budget was kept or charged")
	}
	for i, v := range s[:cap(s)] {
		if v != marker {
			t.Errorf("a dropped stack was cleared at element %d", i)
		}
	}
}

// frameNode is the node releasedFrames stores in every slot of the frames it takes.
var frameNode = &valueimpl.Node{}

// releasedFrames runs ReleaseScratch on a pooled parser that took frames of the slot counts in sizes,
// each slot holding frameNode, and decoded input of runes code points, and leaves every frame taken, as
// a parse that a limit stopped does. It returns the scratch the parser kept, the slot chunks that the
// stack held, and the slots of each frame taken. The frames' slots are the stack's chunks in the
// default build; in the poisoning build each frame has storage of its own and the chunks hold nothing.
func releasedFrames(t *testing.T, sizes []int, inputBytes int) (*scratch, [][]*valueimpl.Node, [][]*valueimpl.Node) {
	t.Helper()
	if !ScratchPools {
		t.Skip("the reference build keeps no scratch")
	}
	p := AcquirePooledParser(&SharedProgram{})
	sc := p.Scratch
	var vals [][]*valueimpl.Node
	for _, n := range sizes {
		f := p.slotFrame(n)
		for i := range f.Vals {
			f.Vals[i] = frameNode
		}
		vals = append(vals, f.Vals)
	}
	if p.FramesTaken() != len(sizes) {
		t.Fatalf("took %d frames, want %d", p.FramesTaken(), len(sizes))
	}
	p.Bs = make([]byte, inputBytes) // the window of the input, which the scratch keeps as its bytes
	slots := p.frameStack.slots
	p.ReleaseScratch()
	return sc, slots, vals
}

// TestReleaseScratchFramesBudget checks that the capture-frame stack a parser keeps is charged to the
// keep budget, decided before it is reset: a stack that fits is kept with every frame given back and
// every slot cleared, a stack beyond the budget is dropped, and the frames are charged ahead of the
// decoded input.
func TestReleaseScratchFramesBudget(t *testing.T) {
	t.Run("kept", func(t *testing.T) {
		sc, slots, vals := releasedFrames(t, []int{3, 0, 600, 2}, 0)
		if sc.frames.top != (FrameMark{}) || sc.frames.bytes == 0 || len(sc.frames.slots) != len(slots) {
			t.Fatalf("kept top %+v, %d bytes, %d slot chunks, want an empty stack of %d chunks", sc.frames.top, sc.frames.bytes, len(sc.frames.slots), len(slots))
		}
		for c, s := range slots {
			for i, v := range s {
				if v != nil {
					t.Fatalf("the kept stack holds a node in chunk %d slot %d", c, i)
				}
			}
		}
		// Every frame was given back: cleared, or poisoned in the poisoning build.
		for k, s := range vals {
			for i, v := range s {
				if v == frameNode {
					t.Fatalf("frame %d slot %d still holds its node", k, i)
				}
			}
		}
	})
	t.Run("dropped", func(t *testing.T) {
		// One frame whose slots alone exceed the budget.
		n := int(scratchKeepBytes/ptrBytes) + 1
		sc, _, vals := releasedFrames(t, []int{n}, 0)
		if sc.frames.bytes != 0 || sc.frames.slots != nil || sc.frames.frames != nil {
			t.Fatalf("kept a stack of %d bytes beyond the budget of %d", sc.frames.bytes, scratchKeepBytes)
		}
		// Dropped as it was, neither cleared nor given back: nothing refers to it once the parser is
		// gone.
		if vals[0][0] != frameNode || vals[0][n-1] != frameNode {
			t.Fatal("the dropped stack was cleared")
		}
	})
	t.Run("before the input", func(t *testing.T) {
		// Frames of half the budget, then input of more than the other half: the frames are kept and
		// the input, which alone fits, is not.
		half := int(scratchKeepBytes / 2 / ptrBytes)
		inputBytes := int(scratchKeepBytes/2) + 1
		sc, _, _ := releasedFrames(t, []int{half}, inputBytes)
		if sc.frames.bytes == 0 {
			t.Fatal("dropped frames that fit the budget")
		}
		if sc.bytes != nil {
			t.Fatalf("kept %d bytes of input beside %d bytes of frames, beyond the budget of %d", cap(sc.bytes), sc.frames.bytes, scratchKeepBytes)
		}
	})
}
