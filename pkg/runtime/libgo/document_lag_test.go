package libgo

import (
	"testing"
)

// A lookup finds an entry whose examined input no edit replaced however many edits it lags behind, and
// treats one that an edit dropped as a miss, which a walk of its chain removes (unlinkDead), in both
// libraries: the entries of earlier texts that a Document retains are those that a lookup can return.
func TestEntriesFarBehindTheLogAreFound(t *testing.T) {
	const epoch = 200
	// The entries at 3: three that examined [3, 4), which the edits at 50 leave, and one that examined
	// [3, 60), which the first of them dropped.
	seen := []uint32{0, epoch - 129, epoch - 1, 0}
	examined := []uint32{4, 4, 4, 60}
	want := []bool{true, true, true, false}

	log := &editLog{}
	for range epoch {
		log.add(documentEdit{start: 50, end: 51, delta: 1, shift: 1})
	}
	p := &Parser{edits: log, gen: epoch}
	for i, s := range seen {
		e := p.memo.alloc()
		e.from, e.examined, e.ext(nil).vgen = 3, examined[i], s
		p.memo.put(i, 3, 0, nil, e, nil, 0)
	}
	for i, w := range want {
		e := p.memoGetControlled(i, 3, 0, nil, false)
		if got := e != nil && (e.vgen() == p.gen || p.advanceEntry(e, p.edits, 3)); got != w {
			t.Errorf("entry at %d of %d edits: found %v, want %v", seen[i], epoch, got, w)
		}
	}
	n := 0
	for e := p.memo.slots[p.memo.slot(3)]; e != nil; e = e.next {
		n++
	}
	if n != 3 {
		t.Errorf("%d entries left in the chain, want 3", n)
	}

	tp := &TParser{Parser: &Parser{edits: log, gen: epoch, Control: p.Control, memoryLimited: p.memoryLimited}}
	tp.memoSlots = make([]*tmemoEntry, 4)
	for i, s := range seen {
		e := &tmemoEntry{memoSide: memoSide{x: &memoExt{vgen: s}, rule: int32(i), from: 3, examined: examined[i]}}
		e.next, tp.memoSlots[3] = tp.memoSlots[3], e
	}
	for i, w := range want {
		e := tp.memoGetControlled(i, 3, 0, nil, false)
		if got := e != nil && (e.vgen() == tp.gen || tp.advanceEntry(e, tp.edits, 3)); got != w {
			t.Errorf("typed entry at %d of %d edits: found %v, want %v", seen[i], epoch, got, w)
		}
	}
	n = 0
	for e := tp.memoSlots[3]; e != nil; e = e.next {
		n++
	}
	if n != 3 {
		t.Errorf("%d typed entries left in the chain, want 3", n)
	}
}

// logOf returns the edit log of the edits eds, in order.
func logOf(eds ...documentEdit) *editLog {
	log := &editLog{}
	for _, ed := range eds {
		log.add(ed)
	}
	return log
}
