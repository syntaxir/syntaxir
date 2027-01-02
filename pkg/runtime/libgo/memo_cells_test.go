package libgo

import (
	"math/rand/v2"
	"testing"
)

// TestMemoCellForms holds which entries the 16 bytes of a cell hold alone, at each width of its fields: the
// examined end below 4,096; the end and the farthest failure less than 64 before it, or anywhere before it in an
// entry that has neither a recorded expectation nor a present set; and one expectation or a present set below 4,096, with at
// most the placeholder of a parse that records none.
func TestMemoCellForms(t *testing.T) {
	const pos = 7
	one := []ExpID{5}
	none := []ExpID{ExpFar}
	for _, c := range []struct {
		name            string
		ok              bool
		end, reach, far int
		exps            []ExpID
		present         uint32
		alone           bool
	}{
		{"the largest examined end", true, 4095, 4095, 4095, one, 0, true},
		{"one past the largest examined end", true, 4096, 4096, 4096, one, 0, false},
		{"one past the largest examined end, without an expectation", true, 4096, 4096, 4096, nil, 0, false},
		{"the largest look past the end", true, 10, 73, 73, one, 0, true},
		{"one past the largest look", true, 10, 74, 74, one, 0, false},
		{"one past the largest look, without an expectation", true, 10, 74, 74, nil, 0, true},
		{"one past the largest look, in a parse that records none", true, 10, 74, 74, none, 0, true},
		{"the farthest look without an expectation", true, 0, 4095, 0, nil, 0, true},
		{"one past the farthest look", true, 0, 4096, 0, nil, 0, false},
		{"a long look with a present set", true, 10, 74, 74, nil, 1, false},
		{"the earliest failure", true, 73, 73, 10, one, 0, true},
		{"one before the earliest failure", true, 74, 74, 10, one, 0, false},
		{"one before the earliest failure, without an expectation", true, 74, 74, 10, nil, 0, true},
		{"a failed call whose farthest failure is its examined end", false, 0, 4095, 4095, one, 0, true},
		{"a failed call past the largest examined end", false, 0, 4096, 4096, one, 0, false},
		{"a failed call with an early failure", false, 0, 74, 10, one, 0, false},
		{"a failed call with an early failure, without an expectation", false, 0, 74, 10, none, 0, true},
		{"the largest present set", true, 10, 10, 10, nil, 4095, true},
		{"one past the largest present set", true, 10, 10, 10, nil, 4096, false},
		{"a present set in a parse that records none", true, 10, 10, 10, none, 4095, true},
		{"a present set with an expectation", true, 10, 10, 10, one, 1, false},
		{"the largest expectation", true, 10, 10, 10, []ExpID{1<<15 - 3}, 0, true},
		{"one past the largest expectation", true, 10, 10, 10, []ExpID{1<<15 - 2}, 0, false},
		{"the largest message", true, 10, 10, 10, []ExpID{1<<14 - 3 | MsgBit}, 0, true},
		{"one past the largest message", true, 10, 10, 10, []ExpID{1<<14 - 2 | MsgBit}, 0, false},
		{"two expectations", true, 10, 10, 10, []ExpID{5, 6}, 0, false},
	} {
		tab := &memoTable[*int]{}
		d := draftAt(pos, new(int), c.ok, pos+c.end, false)
		d.setExpected(pos+c.far, c.exps)
		d.examine(false, pos+c.reach)
		d.present = c.present
		e := storeDraft(tab, d, memoKey{rule: 1}, 1, 0)
		if alone := e.ext() == nil; alone != c.alone {
			t.Errorf("%s: a cell alone holds the entry: %t, want %t", c.name, alone, c.alone)
		}
		if c.present != 0 {
			continue
		}
		// An edit gives the entry an extension until its value is placed again.
		e.advance(2, 3)
		if e.ext() == nil || e.shift() != 3 {
			t.Errorf("%s: the shift of the entry is %d", c.name, e.shift())
		}
		e.place(new(int))
		if alone := e.ext() == nil; alone != c.alone {
			t.Errorf("%s: a cell alone holds the entry after an edit: %t, want %t", c.name, alone, c.alone)
		}
	}
}

// TestEntriesKeepTheirValues checks that the value beside a cell stays that of its entry, and that no retired cell
// keeps one, while stores replace entries by ones with and without a value, edits move entries and join those
// of one key, and a stream prunes them. The one expectation of each entry names its value.
func TestEntriesKeepTheirValues(t *testing.T) {
	for _, doc := range []bool{true, false} {
		rng := rand.New(rand.NewPCG(11, 16))
		m := &memoTable[*int]{}
		if doc {
			m.doc = &docSlots[uint64]{}
		}
		tag, gen, length, seen, joined := 0, 0, 40, 0, 0
		for step := range 20000 {
			tag = tag%16000 + 1
			pos := m.base + rng.IntN(length)
			var v *int
			if tag%2 != 0 {
				v = new(int)
				*v = tag
			}
			end, far := 0, 0
			if rng.IntN(4) == 0 {
				end, far = rng.IntN(100), rng.IntN(100)
			}
			d := draftAt(pos, v, v != nil || tag%4 == 0, pos+end, rng.IntN(4) == 0)
			d.setExpected(pos+far, []ExpID{ExpID(tag)})
			d.examine(false, pos+max(end, far))
			storeDraft(m, d, memoKey{rule: int32(rng.IntN(60))}, uint32(gen), length+1)
			if step%20 != 0 {
				continue
			}
			before, _ := m.counts()
			if doc {
				start := rng.IntN(length - 10)
				ed := memoEdit{start: start, end: start + rng.IntN(5)}
				ed.delta = start - ed.end
				if length < 30 || rng.IntN(3) == 0 {
					ed.delta = rng.IntN(5)
				}
				ed.shift = int32(ed.delta)
				gen++
				length += ed.delta
				m.splice(ed, gen, func(e memoHit[*int]) bool { e.advance(gen-1, 0); return true })
			} else {
				m.prune(rng.IntN(5))
			}
			live, _ := m.counts()
			joined += before - live
			m.each(func(e memoHit[*int]) {
				seen++
				want := int(e.exps()[0])
				if v := e.value(); (v != nil) != (want%2 != 0) || v != nil && *v != want {
					t.Fatalf("document %t, step %d: the entry of the value %d has the value %v", doc, step, want, v)
				}
			})
			for kind, r := range m.free {
				for ; r != 0; r = memoRef(m.cells.at(r).key & memoRefMask) {
					vals := m.cells.vals[r>>memoBlockLog]
					if (vals != nil) != (kind == 1) || vals != nil && vals[r&(memoBlockLen-1)] != nil {
						t.Fatalf("document %t, step %d: the retired cell %d of the kind %d keeps a value or is of the other kind", doc, step, r, kind)
					}
				}
			}
		}
		if seen < 100000 || joined < 1000 {
			t.Fatalf("document %t: %d entries read and %d gone", doc, seen, joined)
		}
	}
}
