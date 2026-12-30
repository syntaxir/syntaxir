package libgo

import (
	"math/bits"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// slotForm is a form of the slots of a Document's memo: docSlots, and plainSlots, which holds a slot for
// every position of its chunks.
type slotForm interface {
	at(pos int) **int
	need(pos, positions int) **int
	edit(start, end, delta int)
	drop(pos int)
	each(f func(pos int, head *int))
	bytes() uint64
	// check checks the invariants for a text of n positions with its end, and the memory that bytes
	// counts against the storage held.
	check(t *testing.T, n int)
	// occupied returns the number of positions that have a slot, or -1 if the form does not tell.
	occupied() int
	// cover returns the number of covered positions and of the chunks that cover them.
	cover() (positions, chunks int)
	// work returns the number of slots that stores and edits copied so far.
	work() int
}

// slotForms makes the empty slots of each form.
var slotForms = map[string]func() slotForm{
	"packed": func() slotForm { return &docSlots[*int]{} },
	"plain":  func() slotForm { return &plainSlots[*int]{} },
}

// slotRange is the positions [start, start+n) of a chunk.
type slotRange struct{ start, n int }

// checkSlotRanges checks that the chunks cover [0, covered) without gaps, within a text of n positions
// with its end, in sizes that bound the work of an edit and the number of chunks.
func checkSlotRanges(t *testing.T, chunks []slotRange, covered, n int) {
	t.Helper()
	at := 0
	for i, c := range chunks {
		if c.start != at || c.n < 1 || c.n > 2*docChunkSlots {
			t.Fatalf("chunk %d: start %d, %d positions, want start %d", i, c.start, c.n, at)
		}
		if c.n < docSlotMin && i != 0 && i != len(chunks)-1 {
			t.Fatalf("chunk %d of %d holds %d positions, want at least %d but for the first and the last", i, len(chunks), c.n, docSlotMin)
		}
		at += c.n
	}
	if at != covered || at > n {
		t.Fatalf("the chunks cover %d positions, counted %d, in a text of %d", at, covered, n)
	}
}

func (d *docSlots[S]) check(t *testing.T, n int) {
	t.Helper()
	var none S
	taken, groups, occupied, free := 0, 0, 0, 0
	var chunks []slotRange
	for i, c := range d.list {
		if c.g != nil && (len(c.g) != (c.n+63)/64 || cap(c.g) != len(c.g)) {
			t.Fatalf("chunk %d has %d groups, room for %d, for %d positions", i, len(c.g), cap(c.g), c.n)
		}
		for k, g := range c.g {
			if left := c.n - 64*k; left < 64 && g.mask>>left != 0 {
				t.Fatalf("chunk %d: a position past its %d is occupied", i, c.n)
			}
			room := 0
			if g.mask != 0 {
				// The least room for the slots: the memory follows from the occupied positions.
				room = docSlotRooms[slices.IndexFunc(docSlotRooms[:], func(r int) bool { return r >= len(g.s) })]
			}
			if len(g.s) != bits.OnesCount64(g.mask) || cap(g.s) != room {
				t.Fatalf("chunk %d, group %d: %d slots in room for %d, mask %x", i, k, len(g.s), cap(g.s), g.mask)
			}
			for _, x := range g.s[len(g.s):cap(g.s)] {
				if x != none {
					t.Fatalf("chunk %d, group %d holds an entry past its slots", i, k)
				}
			}
			occupied += len(g.s)
			taken += cap(g.s)
		}
		groups += len(c.g)
		chunks = append(chunks, slotRange{c.start, c.n})
	}
	for class, lists := range d.free {
		if len(lists) > docSlotFree {
			t.Fatalf("%d free lists of room %d, want at most %d", len(lists), docSlotRooms[class], docSlotFree)
		}
		for _, s := range lists {
			if len(s) != 0 || cap(s) != docSlotRooms[class] {
				t.Fatalf("a free list of %d slots in room for %d among those of room %d", len(s), cap(s), docSlotRooms[class])
			}
			for _, x := range s[:cap(s)] {
				if x != none {
					t.Fatalf("a free list of room %d holds an entry", cap(s))
				}
			}
			free += cap(s)
		}
	}
	// A group that left a list holds more slots than it, and its lists fall short of 4 times its slots:
	// 4+6+8+12+16+24+32+48 = 150 for the 49 slots that need the room for 64.
	if free > 4*occupied {
		t.Fatalf("the free lists have room for %d slots, with %d occupied", free, occupied)
	}
	if want := uint64(taken+free)*uint64(unsafe.Sizeof(none)) + uint64(groups)*uint64(unsafe.Sizeof(docSlotGroup[S]{})) + uint64(len(d.list))*uint64(unsafe.Sizeof(docSlotChunk[S]{})); d.bytes() != want {
		t.Fatalf("the slots hold %d bytes, counted %d", want, d.bytes())
	}
	checkSlotRanges(t, chunks, d.n, n)
}

func (d *docSlots[S]) cover() (positions, chunks int) { return d.n, len(d.list) }

func (d *docSlots[S]) work() int { return d.moved }

func (d *docSlots[S]) occupied() (n int) {
	for _, c := range d.list {
		for _, g := range c.g {
			n += bits.OnesCount64(g.mask)
		}
	}
	return n
}

// emptySlots empties the slots of [start, end], as splice does before edit.
func emptySlots(d slotForm, start, end int) {
	for pos := start; pos <= end; pos++ {
		if head := d.at(pos); head != nil {
			*head = nil
		}
	}
}

// TestDocSlotsMatchMap checks both forms of the slots against a map from the positions to the entries:
// after any sequence of stores, some of them cut off before the entry is written, lookups, removals of the
// last entry of a position and edits, each position has the entry that the map has, a walk gives the
// entries in the order of their positions, and the invariants of the form hold. No position without an
// entry stays occupied, however long the run, but for that of a store cut off.
func TestDocSlotsMatchMap(t *testing.T) {
	t.Parallel()
	for name, form := range slotForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range int64(60) {
				matchMap(t, seed, form())
			}
		})
	}
}

func matchMap(t *testing.T, seed int64, d slotForm) {
	rng := rand.New(rand.NewSource(seed))
	n := 1 + rng.Intn([]int{10, 3000, 60_000}[seed%3])
	model := map[int]*int{}
	head := func(pos int) *int {
		if s := d.at(pos); s != nil {
			return *s
		}
		return nil
	}
	store := func(pos int) {
		s := d.need(pos, n)
		if *s != model[pos] {
			t.Fatalf("seed %d: position %d holds another entry", seed, pos)
		}
		x := new(int)
		*s, model[pos] = x, x
	}
	check := func(cut int) {
		t.Helper()
		d.check(t, n)
		if got := d.occupied(); got >= 0 && got != len(model)+cut {
			t.Fatalf("seed %d: %d occupied positions, want %d with entries and %d without", seed, got, len(model), cut)
		}
	}
	store(rng.Intn(1 + n/8))
	check(0)
	for step := range 400 {
		// Some steps store only near the start, so that edits meet the end of the cover, and some store
		// at every position of a range, so that groups fill up.
		reach := 1 + rng.Intn(n)
		for range rng.Intn(40) {
			store(rng.Intn(reach))
		}
		if rng.Intn(4) == 0 {
			from := rng.Intn(reach)
			for pos := from; pos < min(from+300, n); pos++ {
				store(pos)
			}
		}
		check(0)
		// Lookups remove the last entries of some positions.
		for pos := range model {
			if rng.Intn(8) == 0 {
				break
			}
			*d.at(pos) = nil
			d.drop(pos)
			delete(model, pos)
		}
		check(0)
		if pos := rng.Intn(reach); model[pos] == nil {
			// The parse stops within a store.
			d.need(pos, n)
			check(1)
			if head(pos) != nil {
				t.Fatalf("seed %d step %d: an entry at %d, where none was written", seed, step, pos)
			}
			d.drop(pos)
		}
		check(0)
		for range 20 {
			if pos := rng.Intn(n + 100); head(pos) != model[pos] {
				t.Fatalf("seed %d step %d: position %d holds %p, want %p", seed, step, pos, head(pos), model[pos])
			}
		}
		// The last position is the end of the text, which no edit replaces.
		start := rng.Intn(n)
		end := start + min(rng.Intn(1+rng.Intn(1+[]int{3, 200, 9000}[rng.Intn(3)])), n-1-start)
		ins := rng.Intn(1 + []int{3, 200, 9000}[rng.Intn(3)])
		if rng.Intn(4) == 0 {
			ins = end - start
		}
		delta := ins - (end - start)
		emptySlots(d, start, end)
		d.edit(start, end, delta)
		next := make(map[int]*int, len(model))
		for pos, x := range model {
			switch {
			case pos < start:
				next[pos] = x
			case pos > end:
				next[pos+delta] = x
			}
		}
		n, model = n+delta, next
		check(0)
		last, met := -1, 0
		d.each(func(pos int, x *int) {
			if pos <= last || model[pos] != x {
				t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives %p at %d after %d, want %p", seed, step, start, end, ins, x, pos, last, model[pos])
			}
			last = pos
			met++
		})
		if met != len(model) {
			t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives %d entries, want %d", seed, step, start, end, ins, met, len(model))
		}
		for pos, x := range model {
			if head(pos) != x {
				t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: position %d holds %p, want %p", seed, step, start, end, ins, pos, head(pos), x)
			}
		}
	}
}

// TestDocSlotsCover checks that the chunks cover only what stores reach, and that rounds of edits at the
// end of the cover, each with a store after it, leave no chunks behind: the last chunk would else be cut
// to a few positions in each round, or stand past the end of the text.
func TestDocSlotsCover(t *testing.T) {
	t.Parallel()
	const text = 1 << 20
	for name, form := range slotForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first := func(pos int) slotForm {
				d := form()
				*d.need(pos, text) = new(int)
				d.check(t, text)
				return d
			}
			if n, chunks := first(0).cover(); chunks != 1 || n != docChunkSlots {
				t.Fatalf("a store at 0 covers %d positions with %d chunks, want %d with 1", n, chunks, docChunkSlots)
			}
			// Each round takes the number of positions of the text and returns it after the round.
			for name, round := range map[string]func(t *testing.T, d slotForm, n int) int{
				// The deletion moves the cover to the left, and the store appends to it.
				"delete at the start": func(_ *testing.T, d slotForm, n int) int {
					emptySlots(d, 0, 1)
					d.edit(0, 1, -1)
					covered, _ := d.cover()
					*d.need(min(covered, n-2), n-1) = new(int)
					return n - 1
				},
				// The deletion leaves one position of the last chunk, and an insertion at the end of the
				// text restores its length.
				"cut the last chunk": func(t *testing.T, d slotForm, n int) int {
					end, _ := d.cover()
					start := end - docChunkSlots
					emptySlots(d, start, end)
					d.edit(start, end, start-end)
					covered, _ := d.cover()
					*d.need(covered, n) = new(int)
					if covered, chunks := d.cover(); chunks > 3 {
						t.Fatalf("%d chunks for %d positions, want at most 3", chunks, covered)
					}
					return n
				},
			} {
				t.Run(name, func(t *testing.T) {
					d, n := first(docChunkSlots), text
					for i := range 1000 {
						if n = round(t, d, n); i%50 == 0 || i > 950 {
							d.check(t, n)
						}
					}
				})
			}
			// A deletion past the cover ends it, so that the chunks after its start do not outlive the text.
			d := first(100 * docChunkSlots)
			emptySlots(d, 10, text-1)
			d.edit(10, text-1, 11-text)
			d.check(t, 11)
			if n, chunks := d.cover(); n != 11 || chunks != 1 {
				t.Fatalf("after the deletion %d chunks cover %d positions, want 1 and 11", chunks, n)
			}
		})
	}
}

// TestDocSlotsMemory checks the memory of the packed slots against the plain ones: at most the groups and
// the free lists more at any share of occupied positions, and far less for a text with few.
func TestDocSlotsMemory(t *testing.T) {
	t.Parallel()
	const n = 1 << 16
	free := uint64(0)
	for _, room := range docSlotRooms {
		free += docSlotFree * uint64(room) * ptrBytes
	}
	for _, every := range []int{1, 2, 6, 64, 1000} {
		packed, plain := slotForms["packed"](), slotForms["plain"]()
		for pos := 0; pos < n; pos += every {
			*packed.need(pos, n), *plain.need(pos, n) = new(int), new(int)
		}
		packed.check(t, n)
		p, q := packed.bytes(), plain.bytes()
		t.Logf("one position of %d occupied: %d bytes packed, %d plain", every, p, q)
		if most := q + n/64*uint64(unsafe.Sizeof(docSlotGroup[*int]{})) + free; p > most {
			t.Errorf("one position of %d occupied: %d bytes packed, want at most %d", every, p, most)
		}
		if every >= 6 && p > q/3 {
			t.Errorf("one position of %d occupied: %d bytes packed, want at most a third of %d", every, p, q)
		}
	}
}

// TestDocSlotsWorkOfAStore bounds the slots that a store moves by the others of its group, in any order of
// the stores.
func TestDocSlotsWorkOfAStore(t *testing.T) {
	t.Parallel()
	const n = 3 * docChunkSlots
	up := make([]int, n)
	for i := range up {
		up[i] = i
	}
	down := slices.Clone(up)
	slices.Reverse(down)
	for name, order := range map[string][]int{"ascending": up, "descending": down, "random": rand.New(rand.NewSource(1)).Perm(n)} {
		var d docSlots[*int]
		for _, pos := range order {
			had := d.moved
			if *d.need(pos, n) = new(int); d.moved-had > 63 {
				t.Fatalf("%s: a store moved %d slots, want at most 63", name, d.moved-had)
			}
		}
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

// TestDocSlotsWorkOfAnEdit bounds the slots that an edit at a random position of a text moves: those of
// the groups at its edges when it keeps the length of the text, and at most those of the chunks it touches
// otherwise, at any length of the text. The gap that the chunks replaced moves the distance between two
// edits, a share of the text, which the same count shows.
func TestDocSlotsWorkOfAnEdit(t *testing.T) {
	t.Parallel()
	const edits = 1000
	for name, form := range slotForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			work := func(n, delta int) (chunks, gap int) {
				rng := rand.New(rand.NewSource(1))
				d := form()
				for pos := range n {
					*d.need(pos, n) = new(int)
				}
				first := d.work()
				g := gapSlots{slots: make([]*int, n+edits), gap: n, gapLen: edits}
				bound := 2 * 64
				if delta != 0 {
					bound += 3 * docChunkSlots
				}
				for range edits {
					start := rng.Intn(n - 1)
					emptySlots(d, start, start+1)
					had := d.work()
					d.edit(start, start+1, delta)
					if moved := d.work() - had; moved > bound {
						t.Errorf("delta %d: an edit of %d positions moved %d slots, want at most %d", delta, n, moved, bound)
					}
					g.edit(start, start+1, delta)
				}
				return d.work() - first, g.moved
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
		})
	}
}

// occupiedAt reports whether the chain at pos has an entry.
func occupiedAt[V comparable](t *memoTable[V], pos int) bool {
	head := t.slot(pos)
	return head != nil && *head != 0
}

// TestDocumentMemoHoldsSlotsForEntriesOnly checks that the memo of a Document holds a slot for exactly the
// positions with entries after each parse and each edit of a long run, in which entries go by edits at
// their positions and by lookups that find them too many edits behind.
func TestDocumentMemoHoldsSlotsForEntriesOnly(t *testing.T) {
	t.Parallel()
	const text, reach = 6000, 5000
	rng := rand.New(rand.NewSource(1))
	d := newReachDocument()
	if err := d.State.edit(0, 0, strings.Repeat("a", text)); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		entries := 0
		d.State.memo.doc.each(func(_ int, link uint64) {
			if link != 0 {
				entries++
			}
		})
		if got := d.State.memo.doc.occupied(); got != entries {
			t.Fatalf("%s: slots for %d positions, %d of them with entries", when, got, entries)
		}
	}
	emptied := 0
	for range 40 {
		_ = d.run(t, "Node", func(m reachMemo) {
			for range 200 {
				pos := rng.Intn(reach)
				had := occupiedAt(&m.memo.memoTable, pos)
				if !m.memoGet(1, pos, 0, nil, false).found() && had && m.memo.slot(pos) == nil {
					emptied++
				}
				if rng.Intn(2) == 0 {
					m.memoStore(1, 0, nil, false, draftAt[*valueimpl.Node](pos, nil, false, 0, false))
				}
			}
		})
		check("after a parse")
		for range rng.Intn(100) {
			start := rng.Intn(reach)
			if err := d.State.edit(start, start+rng.Intn(3), strings.Repeat("b", rng.Intn(3))); err != nil {
				t.Fatal(err)
			}
			check("after an edit")
		}
	}
	if emptied == 0 {
		t.Fatal("no lookup removed the last entry of a position")
	}
}
