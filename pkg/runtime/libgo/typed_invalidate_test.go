package libgo

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// typedRecord is what a test compares of an entry that a lookup would return: its rule as an id, its
// position, and the record that the edits moved.
type typedRecord struct {
	rule, pos, from, examined, end, shift int
}

// eagerSplice is a copying splice of every entry at once, written from the contract of memo.splice:
// an entry that examined only input before the edit stays, one whose examined input starts at or after
// the edit's end moves by its delta unless it is pinned or holds recovered errors, and any other is
// dropped. It applies ed to the records of recs.
func eagerSplice(recs []typedRecord, pinned, errs map[int]bool, ed documentEdit) []typedRecord {
	var out []typedRecord
	for _, r := range recs {
		switch {
		case r.examined <= int(ed.start):
		case r.from >= int(ed.end) && !pinned[r.rule] && !errs[r.rule]:
			r.pos += int(ed.delta)
			r.from += int(ed.delta)
			r.examined += int(ed.delta)
			r.end += int(ed.delta)
			r.shift += int(ed.shift)
		default:
			continue
		}
		out = append(out, r)
	}
	return out
}

// lazyRecords reads the entries of d that a lookup of the next parse would return after the edits of
// log (advanceTEntry), with their positions.
func lazyRecords(d *typedDocumentState, log []documentEdit) []typedRecord {
	var out []typedRecord
	for i, head := range d.slots {
		pos := i
		if i >= d.gap {
			pos -= d.gapLen
		}
		for e := head; e != nil; e = e.next {
			if advanceTEntry(e, log) {
				out = append(out, typedRecord{int(e.rule), pos, int(e.from), int(e.examined), int(e.end), int(e.shift())})
			}
		}
	}
	return out
}

func sortRecords(recs []typedRecord) {
	slices.SortFunc(recs, func(a, b typedRecord) int { return a.rule - b.rule })
}

// TestTypedSpliceMatchesEagerReference pins the typed Document memo, which applies an edit at once only
// to the entries at its positions and leaves the others to the lookup, to a splice that applies every
// edit to every entry at once: after any sequence of edits, a lookup returns the same entries at the
// same positions with the same record.
func TestTypedSpliceMatchesEagerReference(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := 0; round < 500; round++ {
		n := 1 + rng.Intn(12)
		d := &typedDocumentState{slots: make([]*tmemoEntry, n)}
		var want []typedRecord
		pinned, errs := map[int]bool{}, map[int]bool{}
		id := 0
		for pos := range n {
			for k := rng.Intn(4); k > 0; k-- {
				// An entry that examined no input records the empty range at its position.
				r := typedRecord{rule: id, pos: pos, from: pos, examined: pos + rng.Intn(7), end: pos + rng.Intn(3)}
				if pos > 0 && rng.Intn(3) == 0 {
					r.from--
				}
				e := &tmemoEntry{rule: int32(id), from: int32(r.from), examined: uint32(r.examined), end: int32(r.end), pinned: rng.Intn(6) == 0}
				if rng.Intn(8) == 0 {
					e.setRecs(nil, recEntry{err: &sxirvalue.SyntaxError{}})
				}
				pinned[id], errs[id] = e.pinned, !e.recs().None()
				e.next, d.slots[pos] = d.slots[pos], e
				want = append(want, r)
				id++
			}
		}
		var log []documentEdit
		for k := 1 + rng.Intn(4); k > 0; k-- {
			start := rng.Intn(n + 3)
			end := start + rng.Intn(4)
			delta := start - end + rng.Intn(4)
			ed := newDocumentEdit(start, end, delta, delta)
			log = append(log, ed)
			d.splice(log)
			want = eagerSplice(want, pinned, errs, ed)
		}
		got := lazyRecords(d, log)
		sortRecords(got)
		sortRecords(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d edits %v:\n got  %v\n want %v", round, log, got, want)
		}
	}
}

// TestTypedSpliceCountsTheRecordsItCreates pins what a typed Document retains, as the next parse
// counts it (retainedBytes), after an edit gives records of edits to entries that a batch parse stored
// without one. The splice takes each such record from the heap, outside every parse, and the count
// of the next parse includes it as one record per entry (memoSide.sideBytes), exactly as allocated.
func TestTypedSpliceCountsTheRecordsItCreates(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	// One entry at each of the positions 0 to 3 that examined one position of input; none has a record.
	d := &typedDocumentState{slots: make([]*tmemoEntry, 4)}
	for pos := range 4 {
		d.slots[pos] = &tmemoEntry{rule: int32(pos), from: int32(pos), examined: uint32(pos + 1), end: int32(pos + 1)}
	}
	// 4 slots and 4 entries of 80 bytes.
	if got := d.retainedBytes(); got != 4*8+4*80 {
		t.Fatalf("before the edit: %d bytes retained, want %d", got, 4*8+4*80)
	}
	// Deleting position 1 drops the entry there, whose examined input spans the edit, and moves the
	// one at 2, which examined only input after it, by the delta, which takes it a record; the entries
	// at 0 and 3 are outside the edit's positions and take none until a lookup finds them.
	log := []documentEdit{newDocumentEdit(1, 2, -1, -1)}
	d.splice(log)
	var records, entries int
	for _, head := range d.slots {
		for e := head; e != nil; e = e.next {
			entries++
			if e.x != nil {
				records++
			}
		}
	}
	if entries != 3 || records != 1 {
		t.Fatalf("after the edit: %d entries with %d records, want 3 with 1", entries, records)
	}
	// The slots the gap leaves, 3 entries of 80 bytes and 1 record of edits of 16 bytes.
	want := uint64(len(d.slots))*8 + 3*80 + 16
	if got := d.retainedBytes(); got != want {
		t.Fatalf("after the edit: %d bytes retained, want %d", got, want)
	}
}

// TestTypedSpliceReleasesTheEntriesItDrops keeps the entries that an edit drops, as an entry of their slab
// that stays does, and checks that they no longer hold their values.
func TestTypedSpliceReleasesTheEntriesItDrops(t *testing.T) {
	d := &typedDocumentState{slots: make([]*tmemoEntry, 4)}
	all := make([]*tmemoEntry, 4)
	for pos := range all {
		all[pos] = &tmemoEntry{rule: int32(pos), from: int32(pos), examined: uint32(pos + 1), end: int32(pos + 1), val: "value"}
		d.slots[pos] = all[pos]
	}
	// Two entries at the first edited position, so that the splice passes a dropped one in its chain.
	second := &tmemoEntry{rule: 9, from: 1, examined: 2, end: 2, val: "value"}
	all[1].next = second
	d.splice([]documentEdit{newDocumentEdit(1, 2, 0, 0)})
	for i, e := range append(all, second) {
		dropped := i == 1 || i == 4
		if (e.val == nil) != dropped {
			t.Errorf("entry %d: value %v, dropped %t", i, e.val, dropped)
		}
	}
}
