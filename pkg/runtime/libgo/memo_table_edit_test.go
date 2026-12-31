package libgo

import (
	"math/rand/v2"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// editModel is an entry as a table keeps it that applies every edit to every entry at once, oldest
// first, with positions of the text in place of distances. applied is the number of edits when the
// table last had to account for the entry: at a store, a lookup, or an edit at its position.
type editModel struct {
	pos, end, from, examined, far int
	pinned, errs, valid           bool
	shift                         int32
	applied                       int
}

// edit applies the edit ed, the gen-th.
func (m *editModel) edit(ed documentEdit, gen int) {
	start, end := int(ed.start), int(ed.end)
	at := start <= m.pos && m.pos <= end
	if at && gen-m.applied > pendingEditLimit {
		m.valid = false
	}
	switch {
	case m.examined <= start:
	case m.from >= end && !m.pinned && !m.errs:
		d := int(ed.delta)
		m.pos, m.end, m.from, m.examined, m.far = m.pos+d, m.end+d, m.from+d, m.examined+d, m.far+d
		m.shift += ed.shift
	default:
		m.valid = false
		if m.pos >= end {
			m.pos += int(ed.delta) // where the table may still hold it
		}
	}
	if at {
		m.applied = gen
	}
}

// TestMemoTableFollowsEdits checks that a table, which decides the entries at the positions of an edit at
// once and applies the edits to any other entry when a lookup finds it, newest first, answers as the model
// that applies them to every entry at once, oldest first: the same entries are found, with the same end,
// examined input, farthest failure and shift, and an entry that lags behind more than pendingEditLimit
// edits is not. The counts of the bytes that the table keeps are those of a walk over its storage.
func TestMemoTableFollowsEdits(t *testing.T) {
	var moved, stayed, invalid, lagged int
	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(seed, 42))
		units := 6000
		m := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
		var log []documentEdit
		models := map[int]*editModel{}
		rule := 0
		store := func() {
			pos := rng.IntN(units + 1)
			if rng.IntN(2) == 0 {
				pos = min(units, units/2+rng.IntN(60)) // where most edits fall
			}
			reach := rng.IntN(min(units-pos, 40) + 1)
			if rng.IntN(20) == 0 {
				reach = units - pos
			}
			e := &editModel{pos: pos, end: pos, from: pos, examined: pos + reach, far: pos + rng.IntN(reach+1),
				pinned: rng.IntN(20) == 0, errs: rng.IntN(8) == 0, valid: true, applied: len(log)}
			ok, before := rng.IntN(2) == 0, pos > 0 && rng.IntN(5) == 0
			if ok {
				e.end = pos + rng.IntN(reach+1)
			}
			if before {
				e.from--
			}
			h := draftAt(pos, &valueimpl.Node{}, ok, e.end, false)
			if e.errs {
				h.recs = recEntry{err: &sxirvalue.SyntaxError{}}
			}
			h.setExpected(e.far, []ExpID{ExpID(rule % 5)})
			h.examine(before, e.examined)
			if e.pinned {
				h.pin()
			}
			storeDraft(m, h, memoKey{rule: int32(rule)}, uint32(len(log)), units+1)
			models[rule] = e
			rule++
		}
		lookup := func(r int, w *editModel) {
			// The model says where the entry would be; one that an edit removed is nowhere.
			e := m.get(w.pos, &memoKey{rule: int32(r)}, uint32(len(log)))
			if e.found() && m.vacant(w.pos) {
				t.Fatalf("seed %d, %d edits: position %d has rule %d and reports no entry", seed, len(log), w.pos, r)
			}
			found := e.found() && advanceEntry(e, e.pos, log)
			late := len(log)-w.applied > pendingEditLimit
			if want := w.valid && !late; found != want {
				t.Fatalf("seed %d, %d edits: rule %d found %v, want %v (model %+v)", seed, len(log), r, found, want, *w)
			}
			switch {
			case !w.valid:
				invalid++
			case late:
				lagged++
			case w.shift != 0:
				moved++
			default:
				stayed++
			}
			if !found {
				delete(models, r)
				return
			}
			if e.examined() != w.examined || e.far() != w.far || e.shift() != w.shift || int(e.vgen()) != len(log) || e.ok() && e.end() != w.end {
				t.Fatalf("seed %d, %d edits: rule %d at %d: examined %d, far %d, end %d, shift %d, %d edits, want %+v", seed, len(log), r,
					e.pos, e.examined(), e.far(), e.end(), e.shift(), e.vgen(), *w)
			}
			w.applied = len(log)
			if w.shift != 0 && rng.IntN(2) == 0 {
				e.place(&valueimpl.Node{})
				w.shift = 0
			}
		}
		for range 300 {
			store()
		}
		for range 400 {
			// Most edits fall near one place, so that many entries see many edits and stay.
			start := min(units, units/2+rng.IntN(60))
			if rng.IntN(10) == 0 {
				start = rng.IntN(units + 1)
			}
			end := start + rng.IntN(min(units-start, 6)+1)
			length := rng.IntN(8)
			ed := newDocumentEdit(start, end, length-(end-start), length-(end-start))
			log = append(log, ed)
			units += int(ed.delta)
			spliceMemo(m, log)
			for _, w := range models {
				w.edit(ed, len(log))
			}
			for r := range rule {
				if w := models[r]; w != nil && rng.IntN(150) == 0 {
					lookup(r, w)
				}
			}
			store()
			// The tests of docSlots hold what its bytes count.
			held := slabBytes(&m.cells) + slabBytes(&m.vals) + slabBytes(&m.exts) + slabBytes(&m.rares) + m.doc.bytes()
			if m.tableBytes() != held {
				t.Fatalf("seed %d, %d edits: the table counts %d bytes, its storage takes %d", seed, len(log), m.tableBytes(), held)
			}
		}
		for r := range rule {
			if w := models[r]; w != nil {
				lookup(r, w)
			}
		}
	}
	if min(moved, stayed, invalid, lagged) < 50 {
		t.Fatalf("the edits left too few entries of a kind: %d moved, %d stayed, %d invalid, %d too far behind", moved, stayed, invalid, lagged)
	}
}

// TestMemoTableBytesPerEntry holds what a Document keeps for each entry, the largest part of its memory
// (the retained benchmark, bench/document-retained): 24 bytes for a result without a value, whether it
// failed or matched, with one expectation or none, at the distances of an ordinary token or line, and 8
// more for one with a value; and that an edit before the entries adds nothing to one without a value.
// The records come in chunks, so each kind may have one chunk of 4,096 more.
func TestMemoTableBytesPerEntry(t *testing.T) {
	const n = 1 << 17
	for _, valued := range []bool{false, true} {
		m := &memoTable[*int]{doc: &docSlots[uint64]{}}
		v, want := (*int)(nil), uint64(24)
		if valued {
			v, want = new(int), 32
		}
		for i := range n {
			pos := i / 2
			e := draftAt(pos, v, valued || i%4 < 2, pos+i%300, false)
			var exps []ExpID
			if i%3 != 0 {
				exps = []ExpID{ExpID(i % 1000)}
			}
			e.setExpected(pos+i%300, exps)
			e.examine(i%5 == 0, pos+i%300)
			e.present = uint32(i % 4)
			k := memoKey{rule: int32(i % 200), min: int32(i % 8)}
			storeDraft(m, e, k, 0, n/2+1)
		}
		if live, _ := m.counts(); live != n {
			t.Fatalf("%d entries, want %d", live, n)
		}
		check := func(when string) {
			limit := n*want + 1<<memoChunkMaxLog*(24+8)
			if got := m.tableBytes() - m.doc.bytes(); got < n*want || got > limit {
				t.Errorf("valued %v, %s: %d entries take %d bytes (%d each), want %d each", valued, when, n, got, got/n, want)
			}
		}
		check("stored")
		if !valued {
			m.splice(memoEdit{delta: 1, shift: 1}, 1, func(memoHit[*int]) bool { return true })
			m.each(func(e memoHit[*int]) { e.advance(1, 1) })
			check("moved")
		}
	}
}
