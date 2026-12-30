package libgo

import (
	"math/rand"
	"testing"
)

// TestDocSlotsMatchFlatSlots checks the chunked slots of a Document's memo against a slice that every
// edit splices whole: after any sequence of stores and edits, each position holds the same entry, the
// chunks cover the positions that stores reached, and no more than the text, without gaps, in the sizes
// that bound the work of an edit, and the slots counted are those held.
func TestDocSlotsMatchFlatSlots(t *testing.T) {
	t.Parallel()
	for seed := range int64(60) {
		rng := rand.New(rand.NewSource(seed))
		n := 1 + rng.Intn([]int{10, 3000, 60_000}[seed%3])
		var d docSlots[*int]
		flat := make([]*int, n)
		store := func(pos int) {
			head := d.need(pos, len(flat))
			if *head != flat[pos] {
				t.Fatalf("seed %d: position %d holds another entry", seed, pos)
			}
			x := new(int)
			*head, flat[pos] = x, x
		}
		store(rng.Intn(1 + n/8))
		for step := range 400 {
			// Some steps store only near the start, so that edits meet the end of the cover.
			reach := 1 + rng.Intn(len(flat))
			for range rng.Intn(40) {
				store(rng.Intn(reach))
			}
			// The last position is the end of the text, which no edit replaces.
			start := rng.Intn(len(flat))
			end := start + min(rng.Intn(1+rng.Intn(1+[]int{3, 200, 9000}[rng.Intn(3)])), len(flat)-1-start)
			ins := rng.Intn(1 + []int{3, 200, 9000}[rng.Intn(3)])
			if rng.Intn(4) == 0 {
				ins = end - start
			}
			for pos := start; pos <= end; pos++ { // as splice empties them
				if head := d.at(pos); head != nil {
					*head = nil
				}
				flat[pos] = nil
			}
			d.edit(start, end, ins-(end-start))
			next := append([]*int(nil), flat[:start]...)
			next = append(next, make([]*int, ins)...)
			flat = append(next, flat[end:]...)

			checkDocSlots(t, &d, len(flat))
			for pos, want := range flat {
				var got *int
				if head := d.at(pos); head != nil {
					got = *head
				}
				if got != want {
					t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: position %d holds %p, want %p", seed, step, start, end, ins, pos, got, want)
				}
			}
		}
		pos := 0
		d.each(func(at int, x *int) {
			for ; pos < at; pos++ {
				if flat[pos] != nil {
					t.Fatalf("seed %d: each passed over position %d", seed, pos)
				}
			}
			if flat[at] != x {
				t.Fatalf("seed %d: each gave another entry at %d", seed, at)
			}
			pos++
		})
	}
}

// checkDocSlots checks the invariants of the chunks of d for a text of n positions with its end.
func checkDocSlots(t *testing.T, d *docSlots[*int], n int) {
	t.Helper()
	at, taken := 0, 0
	for i, c := range d.list {
		if c.start != at || c.n < 1 || c.n > 2*docChunkSlots || c.s != nil && len(c.s) != c.n {
			t.Fatalf("chunk %d: start %d, %d positions, %d slots, want start %d", i, c.start, c.n, len(c.s), at)
		}
		for _, x := range c.s[len(c.s):cap(c.s)] {
			if x != nil {
				t.Fatalf("chunk %d holds an entry past its slots", i)
			}
		}
		at += c.n
		taken += cap(c.s)
	}
	if at > n || d.n != at || d.taken != taken {
		t.Fatalf("the chunks cover %d positions (n %d) with %d slots (taken %d) in a text of %d positions", at, d.n, taken, d.taken, n)
	}
	for i, c := range d.list {
		if c.n < docSlotMin && i != 0 && i != len(d.list)-1 {
			t.Fatalf("chunk %d of %d holds %d positions, want at least %d but for the first and the last", i, len(d.list), c.n, docSlotMin)
		}
	}
}

// TestDocSlotsCover checks that the chunks cover only what stores reach, and that rounds of edits at the
// end of the cover, each with a store after it, leave no chunks behind: the last chunk would else be cut
// to a few positions in each round, or stand past the end of the text.
func TestDocSlotsCover(t *testing.T) {
	t.Parallel()
	const text = 1 << 20
	first := func(pos int) *docSlots[*int] {
		var d docSlots[*int]
		*d.need(pos, text) = new(int)
		return &d
	}
	if d := first(0); len(d.list) != 1 || d.taken != docChunkSlots {
		t.Fatalf("a store at 0 made %d chunks with %d slots, want 1 with %d", len(d.list), d.taken, docChunkSlots)
	}
	// empty empties the slots of [start, end], as splice does before edit.
	empty := func(d *docSlots[*int], start, end int) {
		for pos := start; pos <= min(end, d.n-1); pos++ {
			if head := d.at(pos); head != nil {
				*head = nil
			}
		}
	}
	// Each round takes the number of positions of the text and returns it after the round.
	for name, round := range map[string]func(d *docSlots[*int], n int) int{
		// The deletion moves the cover to the left, and the store appends to it.
		"delete at the start": func(d *docSlots[*int], n int) int {
			empty(d, 0, 1)
			d.edit(0, 1, -1)
			*d.need(min(d.n, n-2), n-1) = new(int)
			return n - 1
		},
		// The deletion leaves one position of the last chunk, and an insertion at the end of the text
		// restores its length.
		"cut the last chunk": func(d *docSlots[*int], n int) int {
			start, end := d.list[len(d.list)-1].start, d.n
			empty(d, start, end)
			d.edit(start, end, start-end)
			*d.need(d.n, n) = new(int)
			if len(d.list) > 3 {
				t.Fatalf("cut the last chunk: %d chunks for %d positions, want at most 3", len(d.list), d.n)
			}
			return n
		},
	} {
		d, n := first(docChunkSlots), text
		for range 1000 {
			n = round(d, n)
			if checkDocSlots(t, d, n); t.Failed() {
				t.Fatal(name)
			}
		}
	}
	// A deletion past the cover ends it, so that the chunks after its start do not outlive the text.
	d := first(100 * docChunkSlots)
	empty(d, 10, text-1)
	d.edit(10, text-1, 11-text)
	checkDocSlots(t, d, 11)
	if d.n != 11 || len(d.list) != 1 || d.taken != 0 {
		t.Fatalf("after the deletion the chunks cover %d positions in %d chunks with %d slots, want 11 in 1 with 0", d.n, len(d.list), d.taken)
	}
}

// gapSlots is the slots of a memo with one gap that moves to each edit, the form that docSlots
// replaced: the negative control of TestDocSlotsWorkOfAnEdit.
type gapSlots struct {
	slots       []*int
	gap, gapLen int
	moved       int
}

func (g *gapSlots) edit(start, end, delta int) {
	switch {
	case g.gap > start:
		g.moved += copy(g.slots[start+g.gapLen:g.gap+g.gapLen], g.slots[start:g.gap])
	case g.gap < start:
		g.moved += copy(g.slots[g.gap:start], g.slots[g.gap+g.gapLen:start+g.gapLen])
	}
	g.gap, g.gapLen = start+(end-start)+delta, g.gapLen-delta
}

// TestDocSlotsWorkOfAnEdit bounds the slots that an edit at a random position of a text moves: none
// when it keeps the length of the text, and at most those of the chunks it touches otherwise, at any
// length of the text. The gap that the chunks replaced moves the distance between two edits, a
// share of the text, which the same count shows.
func TestDocSlotsWorkOfAnEdit(t *testing.T) {
	t.Parallel()
	const edits = 1000
	work := func(n, delta int) (chunks, gap int) {
		rng := rand.New(rand.NewSource(1))
		var d docSlots[*int]
		for pos := range n {
			*d.need(pos, n) = new(int)
		}
		g := gapSlots{slots: make([]*int, n+edits), gap: n, gapLen: edits}
		most := 0
		for range edits {
			start := rng.Intn(n - 1)
			for pos := start; pos <= start+1; pos++ {
				*d.at(pos) = nil
			}
			had := d.moved
			d.edit(start, start+1, delta)
			most = max(most, d.moved-had)
			g.edit(start, start+1, delta)
		}
		if delta == 0 && d.moved != 0 {
			t.Errorf("edits that keep the length of %d positions moved %d slots", n, d.moved)
		}
		if most > 3*docChunkSlots {
			t.Errorf("an edit of %d positions moved %d slots, want at most %d", n, most, 3*docChunkSlots)
		}
		return d.moved, g.moved
	}
	for _, delta := range []int{0, 1} {
		small, smallGap := work(1<<16, delta)
		large, largeGap := work(1<<19, delta)
		if large > 2*small {
			t.Errorf("delta %d: the edits moved %d slots at %d positions and %d at %d", delta, small, 1<<16, large, 1<<19)
		}
		if largeGap < 6*smallGap {
			t.Errorf("delta %d: the control moved %d slots, then %d at 8 times the positions, want about 8 times as many", delta, smallGap, largeGap)
		}
	}
}
