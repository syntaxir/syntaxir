package libgo

import (
	"context"
	"errors"
	"math/bits"
	"math/rand"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// slotForm is a form of the slots of a Document's memo: docSlots, and plainSlots, which holds a slot for
// every position of its chunks.
type slotForm interface {
	at(pos int) *uint64
	need(pos, positions int) *uint64
	edit(start, end, delta int)
	drop(pos int)
	close()
	each(f func(pos int, head uint64))
	bytes() uint64
	// check checks the invariants for a text of n positions with its end, and the memory that bytes
	// counts against the storage held.
	check(t *testing.T, n int)
	// occupied returns the number of positions that a store reached and no edit or drop has emptied since, or
	// -1 if the form does not tell.
	occupied() int
	// cover returns the number of covered positions and of the chunks that cover them.
	cover() (positions, chunks int)
	// work returns the number of slots that stores and edits copied so far.
	work() int
}

// slotForms makes the empty slots of each form.
var slotForms = map[string]func() slotForm{
	"packed": func() slotForm { return tableSlots{&docSlots[uint64]{}, &memoTable[*valueimpl.Node]{}} },
	"plain":  func() slotForm { return &plainSlots[uint64]{} },
}

// heads numbers the heads that the tests store (newHead).
var heads atomic.Uint64

// newHead returns the head of a chain that no other slot of the tests has.
func newHead() uint64 { return heads.Add(1) }

// tableSlots is docSlots as the table of a memo looks up and stores in it.
type tableSlots struct {
	*docSlots[uint64]
	table *memoTable[*valueimpl.Node]
}

func (d tableSlots) at(pos int) *uint64 {
	d.table.doc = d.docSlots
	return d.table.slot(pos)
}

func (d tableSlots) need(pos, positions int) *uint64 {
	d.table.doc = d.docSlots
	if head := d.table.heldSlot(pos); head != nil {
		return head
	}
	return d.table.needSlot(pos, positions)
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
	empty := func(s []S) bool { return !slices.ContainsFunc(s[:cap(s)], func(x S) bool { return x != none }) }
	taken, words := 0, 0
	var chunks []slotRange
	for k, c := range d.list {
		chunks = append(chunks, slotRange{c.start, c.n})
		taken += cap(c.s)
		words += cap(c.marks)
		if !empty(c.s[len(c.s):]) {
			t.Fatalf("chunk %d holds an entry past its slots", k)
		}
		if !c.packed {
			if c.s != nil && len(c.s) != c.n {
				t.Fatalf("chunk %d holds %d slots for %d positions", k, len(c.s), c.n)
			}
			if (c.marks != nil) != slices.Contains(d.opened, k) {
				t.Fatalf("chunk %d has marks: %v, in the list %v of those opened", k, c.marks != nil, d.opened)
			}
			for i, x := range c.s {
				if x != none && c.marks != nil && c.marks[i>>6].mask>>(i&63)&1 == 0 {
					t.Fatalf("chunk %d: the entry of its position %d is not marked", k, i)
				}
			}
			continue
		}
		if slices.Contains(d.opened, k) {
			t.Fatalf("chunk %d is packed and in the list %v of those opened", k, d.opened)
		}
		if len(c.marks) != (c.n+63)/64 {
			t.Fatalf("chunk %d has %d words of marks for %d positions", k, len(c.marks), c.n)
		}
		used := 0
		for w, m := range c.marks {
			if left := c.n - 64*w; left < 64 && m.mask>>left != 0 {
				t.Fatalf("chunk %d: a position past its %d is marked", k, c.n)
			}
			if m.rank != used {
				t.Fatalf("chunk %d, word %d: %d slots before it, counted %d", k, w, used, m.rank)
			}
			used += bits.OnesCount64(m.mask)
		}
		if len(c.s) != used {
			t.Fatalf("chunk %d holds %d slots for %d marked positions", k, len(c.s), used)
		}
		// The room of a list follows its slots: twice as many, or what the allocator gives for a few.
		if cap(c.s) > max(2*used, 16) {
			t.Fatalf("chunk %d has room for %d slots, with %d marked positions", k, cap(c.s), used)
		}
	}
	for i, k := range d.opened {
		if slices.Contains(d.opened[:i], k) {
			t.Fatalf("chunk %d was opened twice: %v", k, d.opened)
		}
	}
	if want := uint64(taken)*uint64(unsafe.Sizeof(none)) + uint64(words)*uint64(unsafe.Sizeof(docSlotWord{})) + uint64(len(d.list))*uint64(unsafe.Sizeof(docSlotChunk[S]{})); d.bytes() != want {
		t.Fatalf("the slots hold %d bytes, counted %d", want, d.bytes())
	}
	checkSlotRanges(t, chunks, d.n, n)
}

func (d *docSlots[S]) cover() (positions, chunks int) { return d.n, len(d.list) }

func (d *docSlots[S]) work() int { return d.moved }

// occupied counts in a packed chunk the slots, and in a plain one, which has a slot for each position, the
// entries.
func (d *docSlots[S]) occupied() (n int) {
	for _, c := range d.list {
		if c.packed {
			n += len(c.s)
		} else {
			c.each(func(int, S) { n++ })
		}
	}
	return n
}

// emptySlots empties the slots of [start, end], as splice does before edit.
func emptySlots(d slotForm, start, end int) {
	if d, ok := d.(tableSlots); ok {
		d.take(start, end, func(int, uint64) {})
		return
	}
	for pos := start; pos <= end; pos++ {
		if head := d.at(pos); head != nil {
			*head = 0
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
	run := []int{30, 300, 3000}[seed/3%3] // of positions with entries, so that some chunks fill up
	model := map[int]uint64{}
	head := func(pos int) uint64 {
		if s := d.at(pos); s != nil {
			return *s
		}
		return 0
	}
	store := func(pos int) {
		s := d.need(pos, n)
		if *s != model[pos] {
			t.Fatalf("seed %d: position %d holds another entry", seed, pos)
		}
		x := newHead()
		*s, model[pos] = x, x
	}
	check := func(cut int) {
		t.Helper()
		d.check(t, n)
		if got := d.occupied(); got >= 0 && (got < len(model) || got > len(model)+cut) {
			t.Fatalf("seed %d: %d occupied positions, want %d with entries and at most %d without", seed, got, len(model), cut)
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
			for pos := from; pos < min(from+run, n); pos++ {
				store(pos)
			}
		}
		check(0)
		// Lookups remove the last entries of some positions.
		for pos := range model {
			if rng.Intn(8) == 0 {
				break
			}
			*d.at(pos) = 0
			d.drop(pos)
			delete(model, pos)
		}
		check(0)
		if pos := rng.Intn(reach); model[pos] == 0 {
			// The parse stops within a store.
			d.need(pos, n)
			check(1)
			if head(pos) != 0 {
				t.Fatalf("seed %d step %d: an entry at %d, where none was written", seed, step, pos)
			}
			d.drop(pos)
		}
		check(0)
		if rng.Intn(4) != 0 {
			d.close() // the parse ends
			check(0)
		}
		for range 20 {
			if pos := rng.Intn(n + 100); head(pos) != model[pos] {
				t.Fatalf("seed %d step %d: position %d holds %d, want %d", seed, step, pos, head(pos), model[pos])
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
		next := make(map[int]uint64, len(model))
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
		d.each(func(pos int, x uint64) {
			if pos <= last || model[pos] != x {
				t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives %d at %d after %d, want %d", seed, step, start, end, ins, x, pos, last, model[pos])
			}
			last = pos
			met++
		})
		if met != len(model) {
			t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives %d entries, want %d", seed, step, start, end, ins, met, len(model))
		}
		for pos, x := range model {
			if head(pos) != x {
				t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: position %d holds %d, want %d", seed, step, start, end, ins, pos, head(pos), x)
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
				*d.need(pos, text) = newHead()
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
					*d.need(min(covered, n-2), n-1) = newHead()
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
					*d.need(covered, n) = newHead()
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

// TestDocSlotsMemory checks the memory of the slots after a parse against a slot for every position: no
// more but the descriptors at any share of occupied positions, and far less for a text with few.
func TestDocSlotsMemory(t *testing.T) {
	t.Parallel()
	const n = 1 << 16
	for _, every := range []int{1, 2, 3, 4, 6, 10, 64, 1000} {
		packed, plain := slotForms["packed"](), slotForms["plain"]()
		for pos := 0; pos < n; pos += every {
			*packed.need(pos, n), *plain.need(pos, n) = newHead(), newHead()
		}
		packed.check(t, n)
		packed.close()
		packed.check(t, n)
		for k, c := range packed.(tableSlots).list {
			if c.packed && cap(c.s) != len(c.s) {
				t.Errorf("one position of %d occupied: chunk %d, just packed, has room for %d slots, want its %d", every, k, cap(c.s), len(c.s))
			}
		}
		p, q := packed.bytes(), plain.bytes()
		t.Logf("one position of %d occupied: %.2f bytes for each position, %.2f plain", every, float64(p)/n, float64(q)/n)
		if p > q+n/docChunkSlots*uint64(unsafe.Sizeof(docSlotChunk[uint64]{})) {
			t.Errorf("one position of %d occupied: %d bytes, %d plain", every, p, q)
		}
		if every >= 6 && p > q/4 {
			t.Errorf("one position of %d occupied: %d bytes, want at most a quarter of %d", every, p, q)
		}
	}
}

// TestDocSlotsCountWhatStoresAsk checks that a list that has no room for a store takes an eighth more slots than
// it needs, whatever the allocator rounds that to, and that the bytes grow by these slots alone.
func TestDocSlotsCountWhatStoresAsk(t *testing.T) {
	t.Parallel()
	for used := 1; used < docChunkSlots/4; used++ {
		var d docSlots[uint64]
		for pos := range used {
			*d.need(pos, docChunkSlots) = newHead()
		}
		d.close()
		had := d.bytes()
		*d.need(used, docChunkSlots) = newHead()
		if got, want := (d.bytes()-had)/uint64(unsafe.Sizeof(uint64(0))), uint64(1+used/8); got != want || !d.list[0].packed {
			t.Fatalf("a store after %d in a packed chunk (%v) takes %d slots more, want %d", used, d.list[0].packed, got, want)
		}
	}
}

// TestDocSlotsMatchMapAtBorders is TestDocSlotsMatchMap for stores and edits that mostly fall on the borders of the
// chunks and of the words of marks, and for entries that stay at the start and at the end of an edit, as splice
// stores them again after it. It bounds the slots that each edit moves and the number of chunks too.
func TestDocSlotsMatchMapAtBorders(t *testing.T) {
	t.Parallel()
	for seed := range int64(60) {
		rng := rand.New(rand.NewSource(seed))
		n := 1 + rng.Intn(20_000)
		d := tableSlots{&docSlots[uint64]{}, &memoTable[*valueimpl.Node]{}}
		model := map[int]uint64{}
		store := func(pos int) {
			s := d.need(pos, n)
			if *s != model[pos] {
				t.Fatalf("seed %d: position %d holds another entry", seed, pos)
			}
			x := newHead()
			*s, model[pos] = x, x
		}
		// near returns a position up to two from a border of a chunk, or that far from the first or last mark
		// of a word beside it.
		near := func() int {
			if len(d.list) == 0 || rng.Intn(4) == 0 {
				return rng.Intn(n)
			}
			c := d.list[rng.Intn(len(d.list))]
			pos := c.start + rng.Intn(2)*c.n + rng.Intn(5) - 2 + 64*(rng.Intn(3)-1)
			return max(0, min(n-1, pos))
		}
		for step := range 200 {
			for range rng.Intn(150) {
				store(near())
			}
			if rng.Intn(3) == 0 {
				from := near()
				for pos := from; pos < min(n, from+rng.Intn(3000)); pos++ {
					store(pos)
				}
			}
			for pos := range model {
				if rng.Intn(20) == 0 {
					break
				}
				*d.at(pos) = 0
				d.drop(pos)
				delete(model, pos)
			}
			d.check(t, n)
			if rng.Intn(3) != 0 {
				d.close()
			}
			for range 1 + rng.Intn(3) {
				start, end := near(), near()
				if start > end {
					start, end = end, start
				}
				if rng.Intn(2) == 0 {
					end = min(n-1, start+rng.Intn(4))
				}
				ins := []int{0, 1, 2, end - start, 63, 64, 65, docChunkSlots - 1, 2 * docChunkSlots, 20_000}[rng.Intn(10)]
				if n > 60_000 {
					ins = 0
				}
				delta := ins - (end - start)
				atStart, atEnd, covered := model[start], model[end], d.n
				emptySlots(d, start, end)
				closed, had := len(d.opened) == 0, d.moved
				d.edit(start, end, delta)
				if moved := d.moved - had; closed && moved > 10*docChunkSlots { // else the edit ends the parse too
					t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions moved %d slots", seed, step, start, end, ins, moved)
				}
				next := make(map[int]uint64, len(model))
				for pos, x := range model {
					switch {
					case pos < start:
						next[pos] = x
					case pos > end:
						next[pos+delta] = x
					}
				}
				n, model = n+delta, next
				if atStart != 0 && start < covered && rng.Intn(2) == 0 {
					*d.need(start, 0), model[start] = atStart, atStart
				}
				if atEnd != 0 && end+delta != start && rng.Intn(2) == 0 {
					*d.need(end+delta, 0), model[end+delta] = atEnd, atEnd
				}
				d.check(t, n)
				if len(d.list) > d.n/docSlotMin+2 {
					t.Fatalf("seed %d step %d: %d chunks for %d positions", seed, step, len(d.list), d.n)
				}
				met := 0
				d.each(func(pos int, x uint64) {
					if model[pos] != x {
						t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives another entry at %d", seed, step, start, end, ins, pos)
					}
					met++
				})
				if met != len(model) {
					t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: the walk gives %d entries, want %d", seed, step, start, end, ins, met, len(model))
				}
				for pos, x := range model {
					if s := d.at(pos); s == nil || *s != x {
						t.Fatalf("seed %d step %d: edit [%d,%d) of %d positions: position %d holds another entry", seed, step, start, end, ins, pos)
					}
				}
			}
		}
	}
}

// TestDeletionAfterAnEarlyErrorLooksAtCoveredPositions checks that an edit looks for entries only at the
// positions that a parse reached: after an error near the start of a long text, the deletion of all that
// follows passes the rest of the first chunk.
func TestDeletionAfterAnEarlyErrorLooksAtCoveredPositions(t *testing.T) {
	t.Parallel()
	const text = 1 << 20
	d := newReachDocument()
	if err := d.State.edit(0, 0, strings.Repeat("a", text)); err != nil {
		t.Fatal(err)
	}
	_ = d.run(t, "Node", func(m reachMemo) { m.put("key") })
	doc := d.State.memo.doc
	if doc.n != docChunkSlots {
		t.Fatalf("the slots cover %d positions, want %d", doc.n, docChunkSlots)
	}
	had := doc.passed
	if err := d.State.edit(10, text, ""); err != nil {
		t.Fatal(err)
	}
	if passed := doc.passed - had; passed != docChunkSlots-10 {
		t.Errorf("the deletion of %d positions looked at %d of them, want %d", text-10, passed, docChunkSlots-10)
	}
	if live, _ := d.State.memo.counts(); live != 1 {
		t.Error("the entry before the deletion is gone")
	}
}

// TestDocSlotsWorkOfStoresInTurn bounds the slots that a parse moves by a constant number of times the slots of
// the chunks that it stores into, whatever the order in which its stores and drops go from chunk to chunk and
// however many turns they take. The parses follow each other on the same table, some of them without the
// close that ends one, as when an error stops it.
func TestDocSlotsWorkOfStoresInTurn(t *testing.T) {
	t.Parallel()
	const every, inChunk = 5, docChunkSlots / 5 // of the positions of a chunk, few enough to pack it
	// The orders of the places in a chunk: at the front of the list each store moves all of it.
	random := rand.New(rand.NewSource(1)).Perm(inChunk)
	places := map[string]func(turn int) int{
		"ascending":  func(turn int) int { return turn % inChunk * every },
		"descending": func(turn int) int { return (inChunk - 1 - turn%inChunk) * every },
		"random":     func(turn int) int { return random[turn%inChunk] * every },
		"one place":  func(int) int { return 0 },
	}
	// The changes of a list, each at most twice its slots, making the chunk plain and packing it.
	const list = docChunkSlots/4 + docSlotInserts
	const bound = (2*docSlotInserts + 2) * list
	for _, chunks := range []int{3, 5, 20} {
		for name, place := range places {
			n := chunks * docChunkSlots
			var d docSlots[uint64]
			parse := func(turns int) {
				t.Helper()
				had := d.moved
				for turn := range turns {
					for c := range chunks {
						pos := c*docChunkSlots + place(turn)
						if s := d.at(pos); s != nil && *s != 0 {
							*s = 0
							d.drop(pos)
						}
						*d.need(pos, n) = newHead()
					}
				}
				d.check(t, n)
				if moved := d.moved - had; moved > bound*chunks {
					t.Errorf("%s: %d turns through %d chunks moved %d slots, want at most %d", name, turns, chunks, moved, bound*chunks)
				}
			}
			// A few entries in each chunk, so that the stores at one place have slots to move.
			for pos := 0; pos < n; pos += 10 {
				*d.need(pos, n) = newHead()
			}
			d.close()
			packed := 0
			for i, turns := range []int{1, inChunk, 100 * inChunk, 1, 3 * inChunk} {
				parse(turns)
				if i != 1 {
					d.close()
					d.check(t, n)
				}
				if d.list[0].packed {
					packed++
				}
			}
			if packed == 0 {
				t.Errorf("%s: no parse left the first chunk packed", name)
			}
		}
	}
}

// gapSlots is the slots of a memo with one gap that moves to each edit, the form that docSlots
// replaced: the negative control of TestDocSlotsWorkOfAnEdit.
type gapSlots struct {
	slots       []uint64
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

// TestDocSlotsWorkOfAnEdit bounds the slots that an edit at a random position of a text moves by those of the
// chunks that it touches, at any length of the text, for a text with entries at every position and one with
// few. The gap that the chunks replaced moves the distance between two
// edits, a share of the text, which the same count shows.
func TestDocSlotsWorkOfAnEdit(t *testing.T) {
	t.Parallel()
	const edits = 1000
	for name, form := range slotForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			work := func(n, every, delta int) (chunks, gap int) {
				rng := rand.New(rand.NewSource(1))
				d := form()
				for pos := 0; pos < n; pos += every {
					*d.need(pos, n) = newHead()
				}
				d.close()
				first := d.work()
				g := gapSlots{slots: make([]uint64, n+edits), gap: n, gapLen: edits}
				const bound = 3 * docChunkSlots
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
			for _, c := range []struct{ every, delta int }{{1, 0}, {1, 1}, {8, 0}, {8, 1}} {
				delta := c.delta
				small, smallGap := work(1<<16, c.every, delta)
				large, largeGap := work(1<<19, c.every, delta)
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

// TestDocumentMemoHoldsSlotsForEntriesOnly checks that the packed chunks of the memo of a Document hold a slot
// for exactly the positions with entries after each parse and each edit of a long run, in which entries go by
// edits at their positions and by lookups that find them too many edits behind.
func TestDocumentMemoHoldsSlotsForEntriesOnly(t *testing.T) {
	t.Parallel()
	const text, reach = 35_000, 30_000
	rng := rand.New(rand.NewSource(1))
	d := newReachDocument()
	if err := d.State.edit(0, 0, strings.Repeat("a", text)); err != nil {
		t.Fatal(err)
	}
	packed := false
	check := func(when string) {
		t.Helper()
		for k := range d.State.memo.doc.list {
			c := &d.State.memo.doc.list[k]
			if !c.packed {
				continue
			}
			entries := 0
			c.each(func(int, uint64) { entries++ })
			if len(c.s) != entries {
				t.Fatalf("%s: chunk %d has %d slots for %d positions with entries", when, k, len(c.s), entries)
			}
			packed = packed || entries > 0
		}
		if len(d.State.memo.doc.opened) != 0 {
			t.Fatalf("%s: chunks are open", when)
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
					m.memoPut(1, pos, 0, nil, false, m.memo.newEntry(pos, nil, false, 0, false, m.gen))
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
	if emptied == 0 || !packed {
		t.Fatalf("%d lookups removed the last entry of a position in a packed chunk; a packed chunk with entries: %v", emptied, packed)
	}
}

// TestDocumentParseStopsBetweenStores checks that a parse that stops while its stores go through the chunks of
// the slots, by a limit, a canceled context or another panic, leaves an empty memo that counts no bytes,
// and that one that ends with an error of the text leaves its entries in a valid table without open chunks. Edits
// may follow a stop at once: the next parse finds no entry of the parse that stopped, and its own move with the
// text.
func TestDocumentParseStopsBetweenStores(t *testing.T) {
	t.Parallel()
	const text = 10 * docChunkSlots
	for name, stop := range map[string]any{
		"limit": fatal{errors.New("limit")}, "canceled": fatal{context.Canceled}, "panic": "stop", "syntax error": nil,
	} {
		d := newReachDocument()
		if err := d.State.edit(0, 0, strings.Repeat("a", text)); err != nil {
			t.Fatal(err)
		}
		for _, turns := range []int{1, 100, 600} {
			open := 0
			parse := func() (x any) {
				defer func() {
					// The parse returns a limit and a canceled context as an error, and passes on any other panic.
					if p := recover(); p != nil {
						x = p
					}
				}()
				return d.run(t, "Node", func(m reachMemo) {
					for turn := range turns {
						for c := range 9 {
							pos := (c+1)*docChunkSlots - 3*turn - 1
							m.memoPut(1, pos, 0, nil, false, m.memo.newEntry(pos, nil, false, 0, false, m.gen))
						}
					}
					open = len(m.memo.doc.opened)
					if stop != nil {
						panic(stop)
					}
				})
			}
			x := parse()
			if open == 0 {
				t.Fatalf("%s: no chunk was open when the parse stopped", name)
			}
			if stop != nil {
				if x == nil {
					t.Fatalf("%s: the parse did not stop", name)
				}
				if doc := d.State.memo.doc; !d.State.memo.empty() || doc.bytes() != 0 {
					t.Fatalf("%s: the memo keeps %d bytes of slots", name, doc.bytes())
				}
				// The edits fall where a chunk was open.
				if err := d.State.edit(docChunkSlots-2, docChunkSlots-1, "aa"); err != nil {
					t.Fatal(err)
				}
				var stored *memoCell
				_ = d.run(t, "Node", func(m reachMemo) {
					for pos := range text + 2 {
						if m.memoGet(1, pos, 0, nil, false).found() {
							t.Fatalf("%s: an entry of the stopped parse is left at %d", name, pos)
						}
					}
					m.memoPut(1, 3*docChunkSlots, 0, nil, false, m.memo.newEntry(3*docChunkSlots, nil, false, 0, false, m.gen))
					stored = m.memoGet(1, 3*docChunkSlots, 0, nil, false).c
				})
				d.State.memo.doc.check(t, text+2)
				if err := d.State.edit(docChunkSlots-2, docChunkSlots, "a"); err != nil {
					t.Fatal(err)
				}
				if head := d.State.memo.slot(3*docChunkSlots - 1); head == nil || stored == nil || d.State.memo.cellOf(*head) != stored {
					t.Fatalf("%s: the entry did not move with the edit", name)
				}
				d.State.memo.doc.check(t, text+1)
				d.State.resetHistory()
				continue
			}
			doc := d.State.memo.doc
			doc.check(t, text+1)
			if len(doc.opened) != 0 || doc.occupied() < 9*turns {
				t.Fatalf("%s: %d chunks open, %d positions with entries, want none open and at least %d", name, len(doc.opened), doc.occupied(), 9*turns)
			}
		}
	}
}
