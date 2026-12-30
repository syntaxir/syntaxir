package libgo

import (
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// spliceTable returns a memo with one entry at each of the positions 0 to 3 that examined one position
// of input, holds a value and has no record of edits, and its entries.
func spliceTable() (*memoTable, []*memoEntry) {
	t := &memoTable{doc: &docSlots[*memoEntry]{}}
	all := make([]*memoEntry, 4)
	for pos := range all {
		all[pos] = &memoEntry{
			memoSide: memoSide{rule: int32(pos), from: int32(pos), examined: uint32(pos + 1), end: int32(pos + 1)},
			node:     new(valueimpl.Node),
		}
		*t.need(pos, len(all)) = all[pos]
	}
	t.doc.close() // as every parse ends
	return t, all
}

// TestSpliceCountsTheRecordsItCreates pins what a Document retains after an edit gives records of edits to
// entries that a parse stored without one. The edit takes each such record outside every parse, and the
// count of the next parse includes it, as the storage that the edit allocated for it.
func TestSpliceCountsTheRecordsItCreates(t *testing.T) {
	m, all := spliceTable()
	before := m.chargedBytes()
	// Deleting position 1 drops the entry there, whose examined input spans the edit, and moves the one
	// at 2 by the delta; the entries at 0 and 3 are outside the edit's positions and take no record
	// until a lookup finds them.
	m.splice([]documentEdit{newDocumentEdit(1, 2, -1, -1)})
	if all[0].x != nil || all[2].x == nil || all[3].x != nil {
		t.Fatalf("records of edits: %v, %v, %v at 0, 2, 3; want one at 2 alone", all[0].x != nil, all[2].x != nil, all[3].x != nil)
	}
	records := uint64(m.sides.nExt) // chunks of 1, 2, 4, ... records
	records = 1<<records - 1
	if got, want := m.chargedBytes()-before, records*uint64(unsafe.Sizeof(memoExt{})); got != want || want == 0 {
		t.Fatalf("the edit counts %d bytes more, want the %d of %d records", got, want, records)
	}
}

// TestSpliceReleasesTheEntriesItDrops checks that the entries an edit drops no longer hold their values,
// which an entry of the same storage that stays would keep.
func TestSpliceReleasesTheEntriesItDrops(t *testing.T) {
	m, all := spliceTable()
	// Two entries at the edited position, so that the splice passes a dropped one in its chain.
	second := &memoEntry{memoSide: memoSide{rule: 9, from: 1, examined: 2, end: 2}, node: new(valueimpl.Node)}
	all[1].next = second
	m.splice([]documentEdit{newDocumentEdit(1, 2, 0, 0)})
	for i, e := range append(all, second) {
		if dropped := i == 1 || i == 4; (e.node == nil) != dropped {
			t.Errorf("entry %d: holds a value: %t, dropped %t", i, e.node != nil, dropped)
		}
	}
}
