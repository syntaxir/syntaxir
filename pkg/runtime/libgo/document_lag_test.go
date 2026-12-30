package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A lookup treats an entry that lags behind more than pendingEditLimit edits as a miss (advanceEntry), and
// a walk of its chain drops it (memoTable.find): the entries of earlier texts that a Document retains stay
// bounded by that many edits.
func TestEntriesBeyondTheEditLimitAreMisses(t *testing.T) {
	const epoch = 200
	seen := []uint32{epoch - pendingEditLimit - 1, epoch - pendingEditLimit, epoch}
	want := []bool{false, true, true}

	log := make([]documentEdit, epoch)
	for i := range log {
		log[i] = documentEdit{start: 50, end: 50}
	}
	p := &Parser{edits: log, gen: epoch}
	m := &p.memo.memoTable
	for i, g := range seen {
		e := draftAt[*valueimpl.Node](3, nil, false, 3, false)
		e.examine(false, 3)
		storeDraft(m, e, memoKey{rule: int32(i)}, g, 0)
	}
	for i, w := range want {
		e := p.memoGet(i, 3, 0, nil, false)
		if got := e.found() && (e.vgen() == p.gen || p.advanceEntry(e, e.pos, p.edits)); got != w {
			t.Errorf("entry at %d of %d edits: found %v, want %v", seen[i], epoch, got, w)
		}
	}
	if n, _ := m.counts(); n != 2 {
		t.Errorf("%d entries left in the chain, want 2", n)
	}
}

// TestSpliceDropsEntriesPastTheEditLimit checks the limit at the positions that an edit replaces, which
// it decides at once: the edit counts among those that the entry lags behind, so an entry that accounts
// for all but the last pendingEditLimit edits, this one included, stays, and one that lags behind one
// more goes, as a lookup after the edit misses it (TestEntriesBeyondTheEditLimitAreMisses).
func TestSpliceDropsEntriesPastTheEditLimit(t *testing.T) {
	for _, after := range []bool{false, true} { // the entry before the edit's end, which stays, or at it, which moves
		for _, lag := range []int{1, pendingEditLimit, pendingEditLimit + 1} {
			m := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
			pos, end := 3, 3
			if after {
				pos, end = 5, 8
			}
			e := draftAt(pos, &valueimpl.Node{}, true, end, false)
			e.examine(false, end)
			storeDraft(m, e, memoKey{rule: 1}, 0, 9)
			// The edits before the last lie away from the entry, which a splice does not visit.
			var log []documentEdit
			for range lag - 1 {
				log = append(log, documentEdit{start: 9, end: 9})
				spliceMemo(m, log)
			}
			log = append(log, documentEdit{start: 3, end: int32(pos), delta: 1, shift: 1})
			spliceMemo(m, log)
			n, _ := m.counts()
			if want := lag <= pendingEditLimit; (n == 1) != want {
				t.Errorf("after the edit's start %v, %d edits behind: %d entries stay, want it to stay %v", after, lag, n, want)
			}
			if n == 1 {
				m.each(func(e memoHit[*valueimpl.Node]) {
					if e.vgen() != uint32(lag) {
						t.Errorf("the entry accounts for %d of %d edits", e.vgen(), lag)
					}
				})
			}
		}
	}
}
