package libgo

import (
	"slices"
	"testing"
)

// A lookup treats an entry that lags behind more than pendingEditLimit edits as a miss (advanceEntry), and
// a walk of its chain drops it (memoTable.find): the entries of earlier texts that a Document retains stay
// bounded by that many edits, in both libraries.
func TestEntriesBeyondTheEditLimitAreMisses(t *testing.T) {
	const epoch = 200
	seen := []uint32{epoch - pendingEditLimit - 1, epoch - pendingEditLimit, epoch}
	want := []bool{false, true, true}

	log := make([]documentEdit, epoch)
	for i := range log {
		log[i] = documentEdit{start: 50, end: 50}
	}
	p := &Parser{edits: log, gen: epoch}
	tp := &TParser{Parser: p}
	lagging(t, "nodes", &p.memo.memoTable, seen, want, func(rule int) bool {
		e := p.memoGet(rule, 3, 0, nil, false)
		return e.found() && (e.vgen() == p.gen || p.advanceEntry(e, e.pos, p.edits))
	})
	lagging(t, "typed", &tp.tmemo, seen, want, func(rule int) bool {
		e := tp.memoGet(rule, 3, 0, nil, false)
		return e.found() && (e.vgen() == tp.gen || tp.advanceEntry(e, e.pos, tp.edits))
	})
}

// lagging stores in m an entry of each rule at the position 3 that accounts for the edits of seen, and
// checks which lookup finds and that the walks left the others.
func lagging[V comparable](t *testing.T, name string, m *memoTable[V], seen []uint32, want []bool, lookup func(rule int) bool) {
	for i, s := range seen {
		e := draftAt(3, *new(V), false, 3, false)
		e.examine(false, 3)
		storeDraft(m, e, memoKey{rule: int32(i)}, s, 0)
	}
	for i, w := range want {
		if got := lookup(i); got != w {
			t.Errorf("%s: entry at %d edits: found %v, want %v", name, seen[i], got, w)
		}
	}
	if n, _ := m.counts(); n != 2 {
		t.Errorf("%s: %d entries left in the chain, want 2", name, n)
	}
}

// TestSpliceDropsEntriesPastTheEditLimit checks the limit at the positions that an edit replaces, which
// it decides at once: the edit counts among those that the entry lags behind, so an entry that accounts
// for all but the last pendingEditLimit edits, this one included, stays, and one that lags behind one
// more goes, as a lookup after the edit misses it (TestEntriesBeyondTheEditLimitAreMisses).
func TestSpliceDropsEntriesPastTheEditLimit(t *testing.T) {
	for _, after := range []bool{false, true} { // the entry before the edit's end, which stays, or at it, which moves
		for _, lag := range []int{1, pendingEditLimit, pendingEditLimit + 1} {
			m := &memoTable[any]{doc: &docSlots[uint64]{}}
			pos, end := 3, 3
			if after {
				pos, end = 5, 8
			}
			e := draftAt[any](pos, "v", true, end, false)
			e.examine(false, end)
			storeDraft(m, e, memoKey{rule: 1}, 0, 9)
			// The edits before the last lie away from the entry, which a splice does not visit.
			var log []documentEdit
			for range lag - 1 {
				log = append(log, documentEdit{start: 9, end: 9})
				spliceMemo(m, log, advanceTEntry)
			}
			log = append(log, documentEdit{start: 3, end: int32(pos), delta: 1, shift: 1})
			spliceMemo(m, log, advanceTEntry)
			n, _ := m.counts()
			if want := lag <= pendingEditLimit; (n == 1) != want {
				t.Errorf("after the edit's start %v, %d edits behind: %d entries stay, want it to stay %v", after, lag, n, want)
			}
			if n == 1 {
				m.each(func(e memoHit[any]) {
					if e.vgen() != uint32(lag) {
						t.Errorf("the entry accounts for %d of %d edits", e.vgen(), lag)
					}
				})
			}
		}
	}
}

// TestSpliceEndsAtTheLastStore checks that an edit visits no position past the last one that the parse
// stored an entry at: the parse of a long text may stop near its start, and an edit of the rest costs
// nothing. A visit of every position of this edit would not end.
func TestSpliceEndsAtTheLastStore(t *testing.T) {
	m := &memoTable[any]{doc: &docSlots[uint64]{}}
	const text = 1 << 40
	for pos := range 4 {
		e := draftAt[any](pos, "v", true, pos, false)
		e.examine(false, pos)
		storeDraft(m, e, memoKey{rule: 1}, 0, text+1)
	}
	m.splice(memoEdit{start: 2, end: text, delta: 2 - text}, 1, func(memoHit[any]) bool { return true })
	var kept []int
	m.each(func(e memoHit[any]) { kept = append(kept, e.pos) })
	if !slices.Equal(kept, []int{0, 1, 2}) {
		t.Errorf("entries at %v stay, want those that examined nothing after 2", kept)
	}
}
