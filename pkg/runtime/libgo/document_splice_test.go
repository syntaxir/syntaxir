package libgo

import (
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// spliceTable returns the memo of a Document with one entry at each of the positions 0 to 3 that examined
// one position of input, holds a value and has no extension, and its entries.
func spliceTable() (*memoTable[*valueimpl.Node], []memoHit[*valueimpl.Node]) {
	t := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
	all := make([]memoHit[*valueimpl.Node], 4)
	for pos := range all {
		all[pos] = storeSpliced(t, pos, pos, len(all))
	}
	t.endParse()
	return t, all
}

// storeSpliced stores such an entry of the rule at pos in a table of the given number of positions.
func storeSpliced(t *memoTable[*valueimpl.Node], rule, pos, positions int) memoHit[*valueimpl.Node] {
	e := t.newEntry(pos, new(valueimpl.Node), true, pos+1, false, 0)
	e.examine(false, pos+1)
	return t.put(e, memoKey{rule: int32(rule)}, 0, positions, nil)
}

// TestSpliceCountsTheRecordsItCreates pins what a Document retains after an edit gives extensions to
// entries that a parse stored without one: that of an entry with a value holds how far the entry moved.
// The edit takes each such record outside every parse, and the count of the next parse includes it, as
// the storage that the edit allocated for it.
func TestSpliceCountsTheRecordsItCreates(t *testing.T) {
	m, all := spliceTable()
	before := m.tableBytes()
	// Deleting position 1 drops the entry there, whose examined input spans the edit, and moves the one
	// at 2 by the delta; the entries at 0 and 3 are outside the edit's positions and take no record
	// until a lookup finds them.
	spliceMemo(m, []documentEdit{newDocumentEdit(1, 2, -1, -1)})
	if all[0].ext() != nil || all[2].ext() == nil || all[3].ext() != nil {
		t.Fatalf("extensions: %v, %v, %v at 0, 2, 3; want one at 2 alone", all[0].ext() != nil, all[2].ext() != nil, all[3].ext() != nil)
	}
	if got, want := m.tableBytes()-before, uint64(memoChunkLen(0))*uint64(unsafe.Sizeof(memoExt{})); got != want {
		t.Fatalf("the edit counts %d bytes more, want the %d of a chunk of extensions", got, want)
	}
}

// TestSpliceReleasesTheEntriesItDrops checks that the entries an edit drops no longer hold their values,
// which the storage of the table would keep.
func TestSpliceReleasesTheEntriesItDrops(t *testing.T) {
	m, all := spliceTable()
	// Two entries at the edited position, so that the splice passes a dropped one in its chain.
	all = append(all, storeSpliced(m, 9, 1, 4))
	m.endParse()
	if live, _ := m.counts(); live != len(all) {
		t.Fatalf("%d entries, want %d", live, len(all))
	}
	spliceMemo(m, []documentEdit{newDocumentEdit(1, 2, 0, 0)})
	for i, e := range all {
		held := *m.vals.at(memoRef(e.c.ref & memoRefMask)) != nil
		if dropped := i == 1 || i == 4; held == dropped {
			t.Errorf("entry %d: holds a value: %t, dropped %t", i, held, dropped)
		}
	}
}
