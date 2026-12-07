package libgo

import (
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

// memoTableOf returns a table with n full chunks of entries that hold a node, used of them in use,
// and slots that refer to entries.
func memoTableOf(n, used int) (*memoTable, *valueimpl.Node) {
	node := &valueimpl.Node{}
	m := &memoTable{used: used}
	for range n {
		c := make([]memoEntry, memoChunkEntries)
		for i := range c {
			c[i].node = node
		}
		m.chunks = append(m.chunks, c)
	}
	m.slots = []*memoEntry{&m.chunks[0][0], &m.chunks[0][1]}
	return m, node
}

// TestMemoTableKeepBudget checks that the memo keeps the slots and the leading chunks that fit the
// budget, clears the kept chunks that the parse used, and drops the others uncleared.
func TestMemoTableKeepBudget(t *testing.T) {
	m, node := memoTableOf(3, 3)
	chunks := m.chunks
	dir := uint64(cap(m.chunks)) * uint64(unsafe.Sizeof(m.chunks))
	b := keepBudget{left: uint64(cap(m.slots))*ptrBytes + dir + 2*memoChunkEntries*memoEntryBytes}
	kept := m.keep(&b)
	if len(kept.chunks) != 2 || kept.slots == nil || len(kept.slots) != 0 {
		t.Fatalf("kept %d chunks, slots %v", len(kept.chunks), kept.slots)
	}
	for k, c := range chunks[:2] {
		for i := range c {
			if c[i].node != nil {
				t.Fatalf("kept chunk %d holds entry %d", k, i)
			}
		}
	}
	for i := range chunks[2] {
		if chunks[2][i].node != node {
			t.Fatalf("the dropped chunk was cleared at entry %d", i)
		}
	}
	// Without room for the directory the table keeps no chunk and clears none.
	m, node = memoTableOf(2, 2)
	chunks = m.chunks
	b = keepBudget{left: uint64(cap(m.slots)) * ptrBytes}
	if kept := m.keep(&b); kept.chunks != nil {
		t.Fatal("chunks kept without their directory")
	}
	for _, c := range chunks {
		if c[0].node != node {
			t.Fatal("a dropped chunk was cleared")
		}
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
