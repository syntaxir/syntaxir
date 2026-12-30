package state

import "testing"

// TestAdvanceEntryKeepsExaminedAboveInt32 drives AdvanceEntry with an examined end past the int32
// range without a 2 GB input. The input limit is 2^31-1 units, and a call that looks one unit past
// the limit examines up to 2^31, so the examined end does not fit an int32: an edit that moves an entry
// past 2^31-1 must leave it with the moved end, not a wrapped one.
func TestAdvanceEntryKeepsExaminedAboveInt32(t *testing.T) {
	const top = 1 << 31 // the examined end of a call at the input limit

	t.Run("moves past the int32 range", func(t *testing.T) {
		// The entry examined [top-10, top-1) at its position top-10. The edit [top-12, top-11) with delta 2
		// lies before it, so the entry stands at top-8 when a lookup finds it, and its examined end
		// becomes top+1, which int32 cannot hold.
		e := docEntry(top-10, CtxResult{Ok: true, End: top - 10, From: top - 10, Examined: top - 1, Far: top - 10}, 0, 0)
		e.pos = top - 8
		edits := []DocEdit{{Start: top - 12, End: top - 11, Delta: 2}}
		if !AdvanceEntry(e, e.pos, edits) {
			t.Fatalf("AdvanceEntry = false, want true")
		}
		if got, want := e.examined(), top+1; got != want {
			t.Fatalf("examined = %d, want %d", got, want)
		}
		if e.before() || e.end() != top-8 || e.far() != top-8 {
			t.Fatalf("before %v, end/far = %d/%d, want %d", e.before(), e.end(), e.far(), top-8)
		}
	})

	t.Run("an edit past the examined end keeps the wide value", func(t *testing.T) {
		e := docEntry(10, CtxResult{Ok: true, End: 10, From: 10, Examined: top, Far: 10}, 0, 0)
		edits := []DocEdit{{Start: top + 5, End: top + 6, Delta: 3}}
		if !AdvanceEntry(e, e.pos, edits) {
			t.Fatalf("edit past examined end: AdvanceEntry = false, want true")
		}
		if e.examined() != top {
			t.Fatalf("examined = %d, want %d", e.examined(), top)
		}
	})

	t.Run("an edit inside the examined range at the limit invalidates", func(t *testing.T) {
		e := docEntry(top-4, CtxResult{Ok: true, End: top - 4, From: top - 4, Examined: top, Far: top - 4}, 0, 0)
		// The edit starts after the entry and before its examined end: the entry depends on it.
		edits := []DocEdit{{Start: top - 3, End: top - 1, Delta: 1}}
		if AdvanceEntry(e, e.pos, edits) {
			t.Fatalf("edit inside examined range: AdvanceEntry = true, want false")
		}
	})
}
