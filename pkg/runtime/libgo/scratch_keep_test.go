package libgo

import (
	"reflect"
	"slices"
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestKeepStackBudget checks that a stack that fits the budget is kept empty and cleared over its
// capacity, and that one that does not is dropped and left as it was.
func TestKeepStackBudget(t *testing.T) {
	marker := new(int)
	fill := func() []*int {
		s := make([]*int, 3, 8)
		for i := range s[:cap(s)] {
			s[:cap(s)][i] = marker
		}
		return s
	}
	s := fill()
	b := keepBudget{left: 8 * ptrBytes}
	kept := keepStack(&b, s, ptrBytes)
	if kept == nil || len(kept) != 0 || cap(kept) != 8 || b.left != 0 {
		t.Fatalf("a stack that fits: len %d cap %d, %d bytes left", len(kept), cap(kept), b.left)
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

// memoTableOf returns a memo with n entries at one position each that hold a node.
func memoTableOf(n int) (*memoTable[*valueimpl.Node], *valueimpl.Node) {
	node := &valueimpl.Node{}
	t := &memoTable[*valueimpl.Node]{}
	for i := range n {
		storeDraft(t, draftAt(i, node, true, i, false), memoKey{rule: 1}, 0, 0)
	}
	return t, node
}

// TestMemoTableKeepBudget checks that the memo keeps the slots and the leading chunks of each kind of
// record that fit the budget, clears the kept chunks that the parse used, and drops the others
// uncleared. The lists of the chunks and of their blocks count toward the budget, and what is kept of them
// names no block.
func TestMemoTableKeepBudget(t *testing.T) {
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
	m.reset(&b)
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
	if live, retired := m.counts(); live != 0 || retired != 0 {
		t.Fatalf("the kept memo holds %d entries and %d retired ones", live, retired)
	}
	// Without room for the directories the memo keeps no chunk and clears none.
	m, node = memoTableOf(entries)
	chunks = slices.Clone(m.cells.kinds[1].vals)
	b = keepBudget{left: uint64(cap(m.slots)) * memoSlotBytes}
	if m.reset(&b); m.cells.kinds[1].cells != nil || m.cells.kinds[1].vals != nil {
		t.Fatal("chunks kept without their directory")
	}
	if chunks[0][1] != node || chunks[1][0] != node {
		t.Fatal("a dropped chunk was cleared")
	}
}

// TestMemoSlabKeepBudget checks that the slab of extensions and rare parts keeps the leading chunks that fit the
// budget, clears those that the parse used, drops the others uncleared, and names no dropped chunk.
func TestMemoSlabKeepBudget(t *testing.T) {
	s, node := &memoSlab[*valueimpl.Node]{}, &valueimpl.Node{}
	for range 1600 {
		_, x := s.take()
		*x = node
	}
	chunks := slices.Clone(s.chunks)
	if got, least := s.directory(), uint64(6*3*ptrBytes+32*ptrBytes); len(chunks) != 6 || got < least {
		t.Fatalf("%d chunks with lists of %d bytes, want 6 and at least %d", len(chunks), got, least)
	}
	b := keepBudget{left: s.directory() + 1024*ptrBytes}
	s.reset(&b)
	if len(s.chunks) != 5 || len(s.blocks) != 0 {
		t.Fatalf("kept %d chunks and %d blocks in use, want 5 and none", len(s.chunks), len(s.blocks))
	}
	for k, c := range chunks[:5] {
		for i, x := range c {
			if x != nil {
				t.Fatalf("the record %d of the kept chunk %d is not cleared", i, k)
			}
		}
	}
	if chunks[5][0] != node {
		t.Fatal("the dropped chunk was cleared")
	}
	for i, b := range s.blocks[:cap(s.blocks)] {
		if b != nil {
			t.Fatalf("the kept list names block %d", i)
		}
	}
}

// TestMemoTableResetsEveryField checks that a table that a parse of a Document used is, after its reset, a new one
// but for the slots and chunks that it keeps: reset names each field, and must name one that is added.
func TestMemoTableResetsEveryField(t *testing.T) {
	m, _ := memoTableOf(100)
	m.base, m.doc, m.free, m.freeExt = 1, &docSlots[uint64]{}, [2]memoRef{1, 2}, 3
	m.index, m.indexBytes, m.slotBytes, m.reach, m.indexRoom = map[int]memoIndex[memoRef]{}, 4, 5, 6, 8
	m.one, m.holds = [1]ExpID{7}, &holdings{}
	v := reflect.ValueOf(m).Elem()
	for i := range v.NumField() {
		if v.Field(i).Kind() != reflect.Struct && v.Field(i).IsZero() {
			t.Fatalf("the test leaves the field %s zero", v.Type().Field(i).Name)
		}
	}
	b := newKeepBudget()
	m.reset(&b)
	m.slots, m.front = nil, nil
	m.cells = memoCells[*valueimpl.Node]{}
	if !v.IsZero() {
		t.Fatalf("the reset table keeps more than its storage: %+v", *m)
	}
}

// TestTArenaResetBudget checks that a typed arena keeps the leading chunks that fit the budget, clears
// those that the parse used, and drops the others uncleared.
func TestTArenaResetBudget(t *testing.T) {
	marker := new(int)
	var a tarena[*int]
	for range 3 {
		c := make([]*int, tchunk)
		for i := range c {
			c[i] = marker
		}
		a.chunks = append(a.chunks, c)
	}
	a.ci, a.off = 2, 5
	chunks := a.chunks
	dir := uint64(cap(a.chunks)) * uint64(unsafe.Sizeof(a.chunks[:0]))
	b := keepBudget{left: dir + 2*tchunk*ptrBytes}
	a.reset(&b)
	if len(a.chunks) != 2 || a.ci != 0 || a.off != 0 {
		t.Fatalf("kept %d chunks at %d/%d", len(a.chunks), a.ci, a.off)
	}
	for k, c := range chunks[:2] {
		for i, v := range c {
			if v != nil {
				t.Fatalf("kept chunk %d holds element %d", k, i)
			}
		}
	}
	for i, v := range chunks[2] {
		if v != marker {
			t.Fatalf("the dropped chunk was cleared at element %d", i)
		}
	}
}

// TestReleaseKeepsExpectationsWithinBudget checks that a parser's expectation buffers count toward
// what it keeps: one over the budget is dropped, a small one is kept for the next parse.
func TestReleaseKeepsExpectationsWithinBudget(t *testing.T) {
	needsScratchPools(t)
	for _, c := range []struct {
		name            string
		exp, arena      int
		keepExp, keepAr bool
	}{
		{"small", 64, 1024, true, true},
		{"large expectations", scratchKeepBytes/int(expIDBytes) + 1, 1024, false, true},
		{"large arena", 64, scratchKeepBytes/int(expIDBytes) + 1, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			check := func(lib string, p *Parser) {
				if (p.exp != nil) != c.keepExp || (p.arena != nil) != c.keepAr {
					t.Fatalf("%s: kept expectations %t (cap %d), arena %t (cap %d)", lib, p.exp != nil, cap(p.exp), p.arena != nil, cap(p.arena))
				}
				if len(p.exp) != 0 || len(p.arena) != 0 {
					t.Fatalf("%s: a kept buffer is not empty", lib)
				}
			}
			p := &Parser{exp: make([]ExpID, 3, c.exp), arena: make([]ExpID, 5, c.arena)}
			p.release()
			check("untyped", p)
			tp := &TParser{Parser: &Parser{exp: make([]ExpID, 3, c.exp), arena: make([]ExpID, 5, c.arena)}}
			tp.recycle()
			check("typed", tp.Parser)
		})
	}
}
