package state

import "testing"

// TestAdvanceEntryKeepsExaminedAboveInt32 drives AdvanceEntry with an examined end past the int32
// range without a 2 GB input. The input limit is 2^31-1 units, and a call that looks one unit past
// the limit examines up to 2^31, so Examined is a uint32 (the state engine stores it as the library
// does): an edit that moves an entry past 2^31-1 must store the moved end, not a wrapped one.
func TestAdvanceEntryKeepsExaminedAboveInt32(t *testing.T) {
	const top = 1 << 31 // the examined end of a call at the input limit

	t.Run("moves past the int32 range", func(t *testing.T) {
		// The entry examined [From, top-1) at its position top-10. The edit [top-12, top-11) with delta 2
		// lies inside the examined range and before From, so the entry moves by 2: From and Pos stay
		// within int32, while the examined end becomes top+1, which int32 cannot hold.
		e := MemoEntry{Ok: true, Pos: top - 10, End: top - 10, From: top - 10, Examined: top - 1, Far: top - 10, Gen: 1, Vgen: 0}
		edits := []DocEdit{{Start: top - 12, End: top - 11, Delta: 2}}
		if !AdvanceEntry(&e, edits) {
			t.Fatalf("AdvanceEntry = false, want true")
		}
		if got, want := e.Examined, uint32(top+1); got != want {
			t.Fatalf("Examined = %d, want %d", got, want)
		}
		if e.From != top-8 || e.Pos != top-8 || e.End != top-8 || e.Far != top-8 {
			t.Fatalf("From/Pos/End/Far = %d/%d/%d/%d, want %d", e.From, e.Pos, e.End, e.Far, top-8)
		}
	})

	t.Run("an edit past the examined end keeps the wide value", func(t *testing.T) {
		e := MemoEntry{Ok: true, Pos: 10, End: 10, From: 10, Examined: top, Far: 10, Gen: 1, Vgen: 0}
		edits := []DocEdit{{Start: top + 5, End: top + 6, Delta: 3}}
		if !AdvanceEntry(&e, edits) {
			t.Fatalf("edit past examined end: AdvanceEntry = false, want true")
		}
		if e.Examined != top {
			t.Fatalf("Examined = %d, want %d", e.Examined, uint32(top))
		}
	})

	t.Run("an edit inside the examined range at the limit invalidates", func(t *testing.T) {
		e := MemoEntry{Ok: true, Pos: top - 2, End: top - 2, From: top - 2, Examined: top, Far: top - 2, Gen: 1, Vgen: 0}
		// The edit starts before the examined end and ends after From: the entry depends on it.
		edits := []DocEdit{{Start: top - 3, End: top - 1, Delta: 1}}
		if AdvanceEntry(&e, edits) {
			t.Fatalf("edit inside examined range: AdvanceEntry = true, want false")
		}
	})
}
