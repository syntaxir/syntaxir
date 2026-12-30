package libgo

import (
	"testing"
)

// A lookup treats an entry that lags behind more than pendingEditLimit edits as a miss (advanceEntry), and
// a walk of its chain drops it (unlinkStale): the entries of earlier texts that a Document retains stay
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
	for i, s := range seen {
		e := p.memo.alloc()
		e.from, e.examined, e.ext(nil).vgen = 3, 3, s
		p.memo.put(i, 3, 0, nil, e, nil, 0)
	}
	for i, w := range want {
		e := p.memoGetControlled(&p.memo, i, 3, 0, nil, false)
		if got := e != nil && (e.vgen() == p.gen || p.advanceEntry(e, p.edits)); got != w {
			t.Errorf("entry at %d of %d edits: found %v, want %v", seen[i], epoch, got, w)
		}
	}
	n := 0
	for e := p.memo.slots[p.memo.slot(3)]; e != nil; e = e.next {
		n++
	}
	if n != 2 {
		t.Errorf("%d entries left in the chain, want 2", n)
	}
}
