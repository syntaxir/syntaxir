package state

import (
	"slices"
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// memoTableOf returns a memo with n entries at one position each that hold a node.
func memoTableOf(n int) (*MemoTable, *valueimpl.Node) {
	node := &valueimpl.Node{}
	t := NewMemoTable()
	for i := range n {
		t.Store(MemoStored{Key: MemoKey{Rule: 1, Pos: i}, CtxResult: CtxResult{Node: node}})
	}
	return t, node
}

// TestMemoTableResetBudget checks that the memo keeps the slots and the leading chunks of each kind of
// record that fit the budget, clears the kept chunks that the parse used, and drops the others
// uncleared. The lists of the chunks and of their blocks count toward the budget, and what is kept of them
// names no block.
func TestMemoTableResetBudget(t *testing.T) {
	const entries = 1600 // six chunks, of 64, 64, 128, 256, 512 and 1,024 records
	m, node := memoTableOf(entries)
	valued := &m.cells.kinds[1]
	chunks := slices.Clone(valued.vals)
	if len(chunks) != 6 || len(valued.cells) != 6 {
		t.Fatalf("%d chunks of values and %d of cells, want 6 of each", len(chunks), len(valued.cells))
	}
	// Six chunks of 2,048 records together: lists of 6 slices and of 32 pointers to blocks of 64, for cells and
	// for values.
	if got, least := m.cells.directory(), uint64(2*(6*3*ptrBytes+32*ptrBytes)); got < least {
		t.Fatalf("the lists of six chunks count %d bytes, want at least %d", got, least)
	}
	records := uint64(64+64+128+256+512) * (uint64(unsafe.Sizeof(memoCell{})) + ptrBytes)
	b := keepBudget{left: uint64(cap(m.slots))*memoSlotBytes + m.cells.directory() + records}
	m.Reset(&b)
	if len(valued.cells) != 5 || len(valued.vals) != 5 || m.slots == nil || len(m.slots) != 0 {
		t.Fatalf("kept %d chunks of cells and %d of values, slots %v", len(valued.cells), len(valued.vals), m.slots)
	}
	for k, c := range chunks[:5] {
		for i := range c {
			if c[i] != nil {
				t.Fatalf("kept chunk %d holds value %d", k, i)
			}
		}
	}
	if chunks[5][0] != node {
		t.Fatal("the dropped chunk was cleared")
	}
	// The kept lists name no block, so that they hold no dropped chunk, not even past their length.
	if len(m.cells.blocks) != 0 || len(m.cells.vals) != 0 {
		t.Fatalf("the kept memo has %d blocks of cells and %d of values in use", len(m.cells.blocks), len(m.cells.vals))
	}
	for i, b := range m.cells.blocks[:cap(m.cells.blocks)] {
		if b != nil {
			t.Fatalf("the kept list of cells names block %d", i)
		}
	}
	for i, b := range m.cells.vals[:cap(m.cells.vals)] {
		if b != nil {
			t.Fatalf("the kept list of values names block %d", i)
		}
	}
	if live, retired := m.Counts(); live != 0 || retired != 0 {
		t.Fatalf("the kept memo holds %d entries and %d retired ones", live, retired)
	}
	// Without room for the directories the memo keeps no chunk and clears none.
	m, node = memoTableOf(entries)
	chunks = slices.Clone(m.cells.kinds[1].vals)
	b = keepBudget{left: uint64(cap(m.slots)) * memoSlotBytes}
	if m.Reset(&b); m.cells.kinds[1].cells != nil || m.cells.kinds[1].vals != nil {
		t.Fatal("chunks kept without their directory")
	}
	if chunks[0][1] != node || chunks[1][0] != node {
		t.Fatal("a dropped chunk was cleared")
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
func releasedFrames(t *testing.T, sizes []int, runes int) (*scratch, [][]*valueimpl.Node, [][]*valueimpl.Node) {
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
	p.In = make([]rune, runes)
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
		runes := int(scratchKeepBytes/2/uint64(unsafe.Sizeof(rune(0)))) + 1
		sc, _, _ := releasedFrames(t, []int{half}, runes)
		if sc.frames.bytes == 0 {
			t.Fatal("dropped frames that fit the budget")
		}
		if sc.runes != nil {
			t.Fatalf("kept %d runes of input beside %d bytes of frames, beyond the budget of %d", cap(sc.runes), sc.frames.bytes, scratchKeepBytes)
		}
	})
}
