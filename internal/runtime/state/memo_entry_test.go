package state

import (
	"slices"
	"testing"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// cloned returns a copy of e with copies of its records, which a copy of the entry would share.
func (e MemoEntry) cloned() MemoEntry {
	if e.x != nil {
		x := *e.x
		if x.rare != nil {
			r := *x.rare
			x.rare = &r
		}
		e.x = &x
	}
	return e
}

// docEntry returns e with a record of edits from the heap that holds vgen and shift.
func docEntry(e MemoEntry, vgen uint32, shift int32) MemoEntry {
	x := e.ext(nil)
	x.vgen, x.shift = vgen, shift
	return e
}

// ptr returns a pointer to a copy of e.
func ptr(e MemoEntry) *MemoEntry { return &e }

// TestMemoEntryKeepsWhatItIsGiven checks that an entry gives back what its setters were given, the
// parts kept in its records included, from an entry that has no record yet: the edits it accounts
// for, the errors, a set of more than one expectation and a present set of a leader of 16 or more;
// and that clearing the entry, as Retire and a new store do, reads every part as zero again while it
// keeps its records for the next result, which then takes no new chunk.
func TestMemoEntryKeepsWhatItIsGiven(t *testing.T) {
	tab := &MemoTable{}
	err := &sxirvalue.SyntaxError{}
	list := &errList{n: 2}
	exps := []ExpID{3, 1, 4}
	check := func(e *MemoEntry, gen uint32, rs recEntry, x []ExpID, present uint32) {
		t.Helper()
		if e.Vgen() != gen || e.Seen() != gen {
			t.Fatalf("edits %d and %d, want %d", e.Vgen(), e.Seen(), gen)
		}
		if e.Recs() != rs {
			t.Fatalf("errors %+v, want %+v", e.Recs(), rs)
		}
		if got := e.Exps(); !slices.Equal(got, x) {
			t.Fatalf("expectations %v, want %v", got, x)
		}
		if e.Present() != present {
			t.Fatalf("present set %#x, want %#x", e.Present(), present)
		}
	}
	for _, rs := range []recEntry{{}, {err: err}, {list: list}} {
		for _, x := range [][]ExpID{nil, exps[:1], exps} {
			for _, present := range []uint32{0, 1 << 3, 1 << 20} {
				for _, gen := range []uint32{0, 5} {
					e := &MemoEntry{}
					e.setVgen(tab, gen)
					e.setSeen(tab, gen)
					e.SetRecs(tab, rs)
					e.SetExps(tab, x)
					e.setPresent(tab, present)
					check(e, gen, rs, x, present)
					if len(x) > 1 && &e.Exps()[0] != &x[0] {
						t.Fatal("the expectations are not the set the entry was given")
					}
					// Clearing reads as an entry never set, and the records stay for the next result.
					had, bytes := e.x, tab.ChargedBytes()
					e.clear()
					check(e, 0, recEntry{}, nil, 0)
					if e.x != had {
						t.Fatal("clearing dropped the records of the entry")
					}
					e.setVgen(tab, 7)
					e.setSeen(tab, 7)
					e.SetRecs(tab, rs)
					e.SetExps(tab, x)
					e.setPresent(tab, present)
					check(e, 7, rs, x, present)
					if had != nil && tab.ChargedBytes() != bytes {
						t.Fatalf("a cleared entry took new records: %d bytes, %d before", tab.ChargedBytes(), bytes)
					}
				}
			}
		}
	}
}

// TestMemoEntrySizes pins the sizes of an entry and of its records on 64-bit platforms: the memory
// limit counts each at its size (memoBytes, memoExtChunkBytes, memoRareChunkBytes), so a field that
// moves between them moves the counts that the budget tests pin.
func TestMemoEntrySizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("sizes of 64-bit platforms")
	}
	if e, x, r := unsafe.Sizeof(MemoEntry{}), unsafe.Sizeof(memoExt{}), unsafe.Sizeof(memoRare{}); e != 72 || x != 24 || r != 24 {
		t.Fatalf("an entry and its records have %d, %d and %d bytes; the layout gives 72, 24 and 24", e, x, r)
	}
}

// editLogOf returns the edit log of the edits eds, in order.
func editLogOf(eds ...DocEdit) *EditLog {
	log := &EditLog{}
	for _, ed := range eds {
		log.add(ed)
	}
	return log
}

// editLogAdd adds the edit ed to log, which it allocates if it is nil, without a memo.
func editLogAdd(log *EditLog, ed DocEdit) *EditLog {
	if log == nil {
		log = &EditLog{}
	}
	log.add(ed)
	return log
}
