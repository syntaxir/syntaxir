package state

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// memoTableOf returns a memo with n full chunks of entries that hold a node, used of them in use, and
// slots that refer to entries.
func memoTableOf(n, used int) (*MemoTable, *value.Node) {
	node := &value.Node{}
	t := &MemoTable{used: used}
	for range n {
		c := make([]MemoEntry, memoChunkEntries)
		for i := range c {
			c[i].Node = node
		}
		t.Chunks = append(t.Chunks, c)
	}
	t.Slots = []*MemoEntry{&t.Chunks[0][0], &t.Chunks[0][1]}
	return t, node
}

// TestMemoTableResetBudget checks that the memo keeps the slots and the leading chunks that fit the
// budget, clears the kept chunks that the parse used, and drops the others uncleared.
func TestMemoTableResetBudget(t *testing.T) {
	m, node := memoTableOf(3, 3)
	chunks := m.Chunks
	dir := uint64(cap(m.Chunks)) * uint64(unsafe.Sizeof(m.Chunks))
	b := keepBudget{left: uint64(cap(m.Slots))*ptrBytes + dir + 2*memoChunkEntries*memoBytes}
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
	marker := &value.Node{}
	fill := func() []*value.Node {
		s := make([]*value.Node, 3, 8)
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
