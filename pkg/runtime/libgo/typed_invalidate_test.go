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
	d.memo.each(func(e memoHit[any]) {
		if !advanceTEntry(e, e.pos, log) {
			return
		}
		from := e.pos
		if e.before() {
			from--
		}
		out = append(out, typedRecord{int(e.key().rule), e.pos, from, e.examined(), e.end(), int(e.shift())})
	})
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
		d := &typedDocumentState{memo: memoTable[any]{doc: &docSlots[uint64]{}}}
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
				e := draftAt[any](pos, "v", true, r.end, false)
				e.examine(r.from < pos, r.examined)
				if rng.Intn(6) == 0 {
					e.pin()
				}
				if rng.Intn(8) == 0 {
					e.recs = recEntry{err: &sxirvalue.SyntaxError{}}
				}
				pinned[id], errs[id] = e.ref&memoPinned != 0, !e.recs.None()
				storeDraft(&d.memo, e, memoKey{rule: int32(id)}, 0, n)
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
// counts it (retainedBytes), after an edit gives records to entries that a batch parse stored without
// one: the splice takes each such record from the table, outside every parse, and the count of the next
// parse includes the chunk that holds them, exactly as allocated.
func TestTypedSpliceCountsTheRecordsItCreates(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	// One entry with a value at each of the positions 0 to 3 that examined one position of input; none
	// has a record.
	d := &typedDocumentState{memo: memoTable[any]{doc: &docSlots[uint64]{}}}
	for pos := range 4 {
		e := draftAt[any](pos, "v", true, pos+1, false)
		e.examine(false, pos+1)
		storeDraft(&d.memo, e, memoKey{rule: int32(pos)}, 0, 4)
	}
	// The slots, whose bytes the tests of docSlots hold, and the first chunks of cells and values.
	const first = memoBlockLen * (24 + 16)
	if got, want := d.retainedBytes(), d.memo.doc.bytes()+first; got != want {
		t.Fatalf("before the edit: %d bytes retained, want %d", got, want)
	}
	// Deleting position 1 drops the entry there, whose examined input spans the edit, and moves the
	// one at 2, which examined only input after it, by the delta, which takes it a record; the entries
	// at 0 and 3 are outside the edit's positions and take none until a lookup finds them.
	log := []documentEdit{newDocumentEdit(1, 2, -1, -1)}
	d.splice(log)
	var records, entries int
	d.memo.each(func(e memoHit[any]) {
		entries++
		if e.ext() != nil {
			records++
		}
	})
	if entries != 3 || records != 1 {
		t.Fatalf("after the edit: %d entries with %d records, want 3 with 1", entries, records)
	}
	// The record of 48 bytes takes the first chunk of its kind.
	if got, want := d.retainedBytes(), d.memo.doc.bytes()+first+memoBlockLen*48; got != want {
		t.Fatalf("after the edit: %d bytes retained, want %d", got, want)
	}
}

// TestTypedSpliceReleasesTheEntriesItDrops checks that the slots of the values of the entries that an
// edit drops, which stay in the table for later entries, no longer hold the values, and that the others do.
func TestTypedSpliceReleasesTheEntriesItDrops(t *testing.T) {
	d := &typedDocumentState{memo: memoTable[any]{doc: &docSlots[uint64]{}}}
	var slots []memoRef
	store := func(pos, rule int) {
		e := draftAt[any](pos, "value", true, pos+1, false)
		e.examine(false, pos+1)
		slots = append(slots, storeDraft(&d.memo, e, memoKey{rule: int32(rule)}, 0, 4).valRef())
	}
	for pos := range 4 {
		store(pos, pos)
	}
	// Two entries at the first edited position, so that the splice passes a dropped one in its chain.
	store(1, 9)
	d.splice([]documentEdit{newDocumentEdit(1, 2, 0, 0)})
	for i, r := range slots {
		dropped := i == 1 || i == 4
		if v := *d.memo.vals.at(r); (v == nil) != dropped {
			t.Errorf("entry %d: value %v, dropped %t", i, v, dropped)
		}
	}
}
