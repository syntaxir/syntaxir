package libgo

import (
	"maps"
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"
)

// marksModel is what a table should hold: the edit count at the store of each entry, by position and rule.
type marksModel map[int]map[int32]uint32

// has reports whether the entry stored after stored edits may still be in the table for certain, after gen.
func (marksModel) has(stored, gen uint32) bool { return gen-stored <= pendingEditLimit }

// tableEntries returns the rules of the entries that the slots of m reach, by position. An edit may leave two
// entries of a rule at one position: one that stays there and one that moves to it.
func tableEntries(m *memoTable[any]) map[int][]int32 {
	at := map[int][]int32{}
	m.each(func(e memoHit[any]) { at[e.pos] = append(at[e.pos], e.key().rule) })
	return at
}

// checkMarks checks the invariants of the chunks, which include that every position with entries of a chunk that
// the parse has open is marked, and that no position without entries is marked.
func checkMarks(t *testing.T, d *docSlots[uint64], n int) {
	t.Helper()
	d.check(t, n)
	for k := range d.list {
		c := &d.list[k]
		if c.marks == nil {
			continue
		}
		marked, entries := 0, 0
		for _, w := range c.marks {
			marked += bits.OnesCount64(w.mask)
		}
		c.each(func(int, uint64) { entries++ })
		if marked != entries {
			t.Fatalf("chunk %d has %d marks for %d positions with entries", k, marked, entries)
		}
	}
}

// TestMemoTableMarksEveryStore checks after every store, or run of stores, lookup, end of a parse and edit of long random
// runs that the memo table of a Document loses no entry: each position with entries is marked in a chunk that the
// parse has open, so that closing the chunk keeps it, and the table holds the entries that a map of the stores
// has, but for those that an edit at their position or a lookup after too many edits removed. The runs meet
// chunks in each form, chains with an index, and chains that a lookup or a store empties.
func TestMemoTableMarksEveryStore(t *testing.T) {
	t.Parallel()
	var packed, dense, indexed, emptied, refilled, opened, kept int
	for seed := range uint64(4) {
		rng := rand.New(rand.NewPCG(seed, 7))
		m := &memoTable[any]{doc: &docSlots[uint64]{}}
		units, gen, model := 5*docChunkSlots, uint32(0), marksModel{}
		// checkEntries checks the entries. inside reports the positions whose entries an edit or a lookup may have removed.
		checkEntries := func(when string, inside func(pos int) bool) {
			t.Helper()
			checkMarks(t, m.doc, units+1)
			got := tableEntries(m)
			for pos, rules := range got {
				for _, r := range rules {
					if _, ok := model[pos][r]; !ok && !inside(pos) {
						t.Fatalf("seed %d, %s: an entry of rule %d at %d that nothing stored", seed, when, r, pos)
					}
				}
			}
			for pos, rules := range model {
				for r, stored := range rules {
					if slices.Contains(got[pos], r) {
						continue
					}
					if !inside(pos) || when != "edit" && model.has(stored, gen) {
						t.Fatalf("seed %d, %s: the entry of rule %d at %d is lost", seed, when, r, pos)
					}
					delete(rules, r)
				}
				if len(rules) == 0 {
					delete(model, pos)
				}
			}
			if when == "edit" {
				for pos, rules := range got {
					for _, r := range rules {
						if _, ok := model[pos][r]; !ok { // an entry at the end of the edit moved with it
							if model[pos] == nil {
								model[pos] = map[int32]uint32{}
							}
							model[pos][r] = gen
							kept++
						}
					}
				}
			}
		}
		nowhere := func(int) bool { return false }
		put := func(pos int, r int32) {
			head := m.slot(pos)
			had := head != nil && *head != 0
			stale := had
			for _, stored := range model[pos] {
				stale = stale && !model.has(stored, gen)
			}
			v := any(nil)
			if r%2 == 0 {
				v = "v"
			}
			h := draftAt(pos, v, true, pos, false)
			h.examine(false, pos)
			m.store(h, &memoKey{rule: r}, gen, units+1, func(memoHit[any]) bool { return false })
			if stale {
				refilled++
			}
			if model[pos] == nil {
				model[pos] = map[int32]uint32{}
			}
			model[pos][r] = gen
		}
		store := func(pos int, r int32) {
			put(pos, r)
			checkEntries("store", func(at int) bool { return at == pos })
			if _, ok := model[pos][r]; !ok {
				t.Fatalf("seed %d: the entry of rule %d at %d is not in the table after its store", seed, r, pos)
			}
			if m.index[pos] != nil {
				indexed++
			}
		}
		for range 40 {
			base, span := rng.IntN(units), []int{40, 600, units}[rng.IntN(3)]
			place := func() int { return min(base+rng.IntN(span), units) }
			for range 1 + rng.IntN(30) {
				switch rng.IntN(5) {
				case 0, 1, 2:
					store(place(), int32(rng.IntN(3)))
				default:
					pos, r := place(), int32(rng.IntN(3))
					if rng.IntN(2) == 0 && len(model) > 0 { // a position with entries, more often an old one
						pos = slices.Min(slices.Collect(maps.Keys(model)))
					}
					had := len(model[pos]) != 0
					if h := m.get(pos, &memoKey{rule: r}, gen); h.found() && memoLagged(h.c, gen) {
						t.Fatalf("seed %d: a lookup of rule %d at %d finds an entry past the limit of edits", seed, r, pos)
					}
					checkEntries("lookup", func(at int) bool { return at == pos })
					if had && len(model[pos]) == 0 {
						emptied++
					}
				}
			}
			switch rng.IntN(6) {
			case 0: // a chain long enough for an index
				for pos, r := place(), int32(0); r < 3*memoScan; r++ {
					store(pos, r)
				}
			case 1: // a run of positions, so that a chunk stays plain
				for pos := base; pos < min(base+docChunkSlots, units); pos += 2 {
					put(pos, 1)
				}
				checkEntries("run of stores", func(pos int) bool { return pos >= base })
			}
			opened += len(m.doc.opened)
			m.endParse()
			checkEntries("end of a parse", nowhere)
			for k := range m.doc.list {
				if c := &m.doc.list[k]; c.packed && len(c.s) > 0 {
					packed++
				} else if !c.packed && c.s != nil {
					dense++
				}
			}
			for range rng.IntN(40) {
				gen++
				start := rng.IntN(units - 2)
				if rng.IntN(2) == 0 {
					start = min(place(), units-2)
				}
				ed := memoEdit{start: start, end: start + rng.IntN(3)}
				ed.delta = rng.IntN(3) - (ed.end - ed.start)
				m.splice(ed, int(gen), func(e memoHit[any]) bool { return e.examined() <= ed.start })
				moved := marksModel{}
				at := map[int]bool{ed.start: true, ed.end + ed.delta: true}
				for pos, rules := range model {
					switch {
					case pos > ed.end:
						moved[pos+ed.delta] = rules
					case pos < ed.start:
						moved[pos] = rules
					case pos == ed.start:
						moved[pos] = rules
					}
				}
				model, units = moved, units+ed.delta
				checkEntries("edit", func(pos int) bool { return at[pos] })
			}
		}
	}
	for what, n := range map[string]int{"packed chunks": packed, "dense chunks": dense, "stores into a chain with an index": indexed,
		"lookups that empty a chain": emptied, "stores into a chain of stale entries only": refilled, "open chunks": opened, "entries that an edit moves": kept} {
		if n == 0 {
			t.Errorf("no %s", what)
		}
	}
}

// TestSpliceMarksWhatItStores checks that the table keeps the entries that an edit places in a chunk which the edit
// itself makes plain. The slot of such an entry is there already, but not marked, so a store that marks only where it
// has to make the slot loses the entry at the end of the parse. The first parse leaves a packed chunk with three
// entries and the second too many for it to stay packed; the edit leaves entries on both of its sides.
func TestSpliceMarksWhatItStores(t *testing.T) {
	t.Parallel()
	const units = 1000
	m := &memoTable[any]{doc: &docSlots[uint64]{}}
	put := func(pos int) {
		d := draftAt(pos, any(nil), true, pos, false)
		d.examine(false, pos)
		m.store(d, &memoKey{rule: 1}, 0, units+1, func(memoHit[any]) bool { return false })
	}
	for _, pos := range []int{1, 10, 12} {
		put(pos)
	}
	m.endParse()
	for pos := 100; pos < 164; pos++ {
		put(pos)
	}
	m.endParse()
	m.splice(memoEdit{start: 10, end: 12, delta: 1}, 1, func(memoHit[any]) bool { return true })
	m.endParse()
	got := tableEntries(m)
	want := []int{1, 10, 13}
	for pos := 101; pos < 165; pos++ {
		want = append(want, pos)
	}
	if at := slices.Sorted(maps.Keys(got)); !slices.Equal(at, want) {
		t.Fatalf("the entries after the edit are at %v, want %v", at, want)
	}
}
