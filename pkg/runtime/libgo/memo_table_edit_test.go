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
			held := cellBytes(&m.cells) + slabBytes(&m.exts) + slabBytes(&m.rares) + m.doc.bytes()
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
// (the retained benchmark, bench/document-retained): 16 bytes for a result without a value, whether it
// failed or matched, and 8 more for one with a value. That holds for an entry with one expectation or a present set,
// at the distances of an ordinary token or line, and for one with neither that looked far past its end or failed far
// before the end of what it looked at. An entry with both an expectation and a present set takes an
// extension of 48 bytes, and so does one with an expectation and such a long look. An edit before the
// entries adds nothing to one without a value. The records come in chunks, so each kind may have one chunk of
// 4,096 more.
func TestMemoTableBytesPerEntry(t *testing.T) {
	const n = 1 << 17
	for _, c := range []struct {
		name string
		// give returns what the entry i, which matched up to the distance end if ok, holds besides, with the
		// distances of its farthest failure and its examined end, and whether it needs an extension.
		give func(i, end int, ok bool) (exps []ExpID, present uint32, far, reach int, extended bool)
	}{
		{"an expectation or a present set", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			if i%3 != 0 {
				return []ExpID{ExpID(i % 1000)}, 0, end, end + i%64, false
			}
			return nil, uint32(i % 4), end, end + i%64, false
		}},
		{"an expectation and a present set", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			if i%3 != 0 {
				return []ExpID{ExpID(i % 1000)}, uint32(i % 4), end, end, i%4 != 0
			}
			return nil, uint32(i % 4), end, end, false
		}},
		{"a present set in a parse that records no expectations", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			return []ExpID{ExpFar}, uint32(i % (1 << memoSideBits)), end, end + i%64, false
		}},
		{"a long look", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			return [][]ExpID{nil, {ExpFar}}[i/4%2], 0, end, end + i%(1<<memoReachBits-300), false
		}},
		{"an expectation and a long look", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			return []ExpID{ExpID(i % 1000)}, 0, end, end + i%128, i%128 >= 64
		}},
		{"an expectation at the end of a long look", func(i, end int, ok bool) ([]ExpID, uint32, int, int, bool) {
			return []ExpID{ExpID(i % 1000)}, 0, end + i%128, end + i%128, ok && i%128 >= 64
		}},
	} {
		for _, valued := range []bool{false, true} {
			m := &memoTable[*int]{doc: &docSlots[uint64]{}}
			v, want := (*int)(nil), uint64(n*16)
			if valued {
				v, want = new(int), n*24
			}
			limit := want + 1<<memoChunkMaxLog*(16+8)
			for i := range n {
				pos, end, ok := i/2, i%300, valued || i%4 < 2
				exps, present, far, reach, extended := c.give(i, end, ok)
				e := draftAt(pos, v, ok, pos+end, false)
				e.setExpected(pos+far, exps)
				e.examine(i%5 == 0, pos+reach)
				e.present = present
				if extended {
					want, limit = want+48, limit+48
				}
				k := memoKey{rule: int32(i % 200), min: int32(i % 8)}
				storeDraft(m, e, k, 0, n/2+1)
			}
			if want > n*24 {
				limit += 1 << memoChunkMaxLog * 48
			}
			if live, _ := m.counts(); live != n {
				t.Fatalf("%s: %d entries, want %d", c.name, live, n)
			}
			check := func(when string) {
				if got := m.tableBytes() - m.doc.bytes(); got < want || got > limit {
					t.Errorf("%s, valued %v, %s: %d entries take %d bytes, want %d to %d", c.name, valued, when, n, got, want, limit)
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
}
