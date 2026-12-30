package libgo

import (
	"sort"
	"testing"
	"unsafe"
)

// plainSlots is docSlots with a slot for every position of a chunk that has entries, the reference of the
// tests: the same chunks after the same stores and edits.
type plainSlots[S comparable] struct {
	// cur is the slots of the chunk found last, whose first position is lo (at).
	cur []S
	lo  int
	// list holds the chunks in the order of their positions, which cover [0, n) without gaps: the
	// positions up to the last one that a store reached, and no more than the text and its end. Every
	// chunk but the first and the last holds at least docSlotMin positions.
	list []plainSlotChunk[S]
	n    int
	// taken is the number of slots that the chunks hold, by capacity (bytes).
	taken int
	// moved counts the slots that edits copied, for the tests of the work of an edit.
	moved int
}

// plainSlotChunk is the slots of the positions [start, start+n): s, of length n, or nil while no entry was
// stored at any of them.
type plainSlotChunk[S comparable] struct {
	start, n int
	s        []S
}

// plainSlotSlack is the room for insertions that a chunk gets when an edit makes it take new slots.
const plainSlotSlack = docChunkSlots / 8

// at returns the slot of the position pos, or nil if its chunk has no slots: no entry is there.
func (d *plainSlots[S]) at(pos int) *S {
	if i := pos - d.lo; uint(i) < uint(len(d.cur)) {
		return &d.cur[i]
	}
	return d.find(pos)
}

// find is at for a position outside the chunk found last.
func (d *plainSlots[S]) find(pos int) *S {
	if pos < 0 || pos >= d.n {
		return nil
	}
	c := &d.list[d.chunkOf(pos)]
	if c.s == nil {
		return nil
	}
	d.cur, d.lo = c.s, c.start
	return &c.s[pos-c.start]
}

// chunkOf returns the index of the chunk of the position pos, 0 <= pos < d.n.
func (d *plainSlots[S]) chunkOf(pos int) int {
	return sort.Search(len(d.list), func(i int) bool { return d.list[i].start > pos }) - 1
}

// need returns the slot of the position pos for a store, taking the slots of its chunk if it has none.
// positions is the number of positions of the text and its end, which no chunk passes. The chunks come to
// cover the positions up to the one of the store only, so that a parse pays for the part of the text that
// it reaches.
func (d *plainSlots[S]) need(pos, positions int) *S {
	if s := d.at(pos); s != nil {
		return s
	}
	for d.n <= pos {
		n := min(docChunkSlots, max(positions, pos+1)-d.n)
		d.list = append(d.list, plainSlotChunk[S]{start: d.n, n: n})
		d.n += n
	}
	c := &d.list[d.chunkOf(pos)]
	if c.s == nil {
		c.s = make([]S, c.n)
		d.taken += c.n
	}
	return d.find(pos)
}

// edit applies an edit to the positions: end-start+delta positions without entries replace the
// positions [start, end), and the positions from end on, with their slots, follow them. The caller has
// emptied the slots of [start, end], so an edit that reaches the end of the covered positions leaves no
// entry to move: one that shortens the text only ends the cover at its start, which an entry may keep.
func (d *plainSlots[S]) edit(start, end, delta int) {
	if end >= d.n {
		if delta < 0 && start < d.n {
			d.cut(start + 1)
		}
		return
	}
	if delta == 0 {
		return
	}
	i := d.chunkOf(start)
	j := i
	if end >= d.list[i].start+d.list[i].n {
		j = d.chunkOf(end)
	}
	d.cur, d.lo = nil, 0
	next := j + 1
	if c := &d.list[i]; i != j || !d.resize(c, start-c.start, end-c.start, delta) {
		next = d.rebuild(i, j, start, end, delta)
	}
	for k := next; k < len(d.list); k++ {
		d.list[k].start += delta
	}
	d.n += delta
}

// cut ends the cover at the position n, 0 < n <= d.n. The slots from n on hold no entry.
func (d *plainSlots[S]) cut(n int) {
	i := d.chunkOf(n - 1)
	for _, c := range d.list[i+1:] {
		d.taken -= cap(c.s)
	}
	clear(d.list[i+1:])
	d.list = d.list[:i+1]
	c := &d.list[i]
	c.n = n - c.start
	if c.s != nil {
		c.s = c.s[:c.n]
	}
	d.cur, d.lo, d.n = nil, 0, n
	if i > 0 && c.n < docSlotMin {
		// Without this each cut could leave a chunk of one position behind.
		d.rebuild(i-1, i, n, n, 0)
	}
}

// resize applies an edit of the slots [from, to) within the chunk c, whose slots it moves in place, or
// into a new array when the chunk has no room. It reports false, having done nothing, when the chunk
// would leave the sizes of a chunk.
func (d *plainSlots[S]) resize(c *plainSlotChunk[S], from, to, delta int) bool {
	n := c.n + delta
	if n > 2*docChunkSlots || n < docSlotMin && len(d.list) > 1 {
		return false
	}
	if c.s != nil {
		old := c.s
		if n > cap(old) {
			c.s = make([]S, n, min(n+plainSlotSlack, 2*docChunkSlots))
			d.taken += cap(c.s) - cap(old)
			copy(c.s, old[:from])
			d.moved += from
		} else {
			c.s = old[:n]
		}
		d.moved += copy(c.s[to+delta:], old[to:])
		if n > cap(old) {
			// The new array is empty between the parts.
		} else if delta > 0 {
			clear(c.s[from : to+delta])
		} else {
			clear(old[n:])
		}
	}
	c.n = n
	return true
}

// rebuild makes the chunks from i to j, which hold the start and the end of an edit, anew, together
// with a neighbor if they come out short, and returns the index of the first chunk after them, whose
// start the caller moves. The new chunks are whole but for the edges, so a run of edits at one place
// rebuilds a chunk once for the slots that it inserts or removes.
func (d *plainSlots[S]) rebuild(i, j, start, end, delta int) int {
	lo, hi := d.list[i].start, d.list[j].start+d.list[j].n
	if hi-lo+delta < docSlotMin {
		if j+1 < len(d.list) {
			j++
			hi += d.list[j].n
		} else if i > 0 {
			i--
			lo = d.list[i].start
		}
	}
	total := hi - lo + delta
	pieces := max(1, total/docChunkSlots)
	made := make([]plainSlotChunk[S], pieces)
	size, extra := total/pieces, total%pieces
	at := lo
	for k := range made {
		made[k] = plainSlotChunk[S]{start: at, n: size}
		if k < extra {
			made[k].n++
		}
		at += made[k].n
	}
	// put copies the slots src, which come to the positions from pos on, into the new chunks.
	put := func(pos int, src []S) {
		k := sort.Search(len(made), func(k int) bool { return made[k].start > pos }) - 1
		for len(src) > 0 {
			c := &made[k]
			m := min(len(src), c.start+c.n-pos)
			if c.s == nil {
				c.s = make([]S, c.n)
				d.taken += c.n
			}
			copy(c.s[pos-c.start:], src[:m])
			d.moved += m
			pos, src, k = pos+m, src[m:], k+1
		}
	}
	for _, c := range d.list[i : j+1] {
		if c.s == nil {
			continue
		}
		d.taken -= cap(c.s)
		if to := min(c.n, start-c.start); to > 0 {
			put(c.start, c.s[:to])
		}
		if from := max(0, end-c.start); from < c.n {
			put(c.start+from+delta, c.s[from:])
		}
	}
	old := len(d.list)
	d.list = append(d.list[:i], append(made, d.list[j+1:]...)...)
	if len(d.list) < old {
		clear(d.list[len(d.list):old])
	}
	return i + pieces
}

// each calls f with every position that has entries and the head of its chain, in the order of the
// positions.
func (d *plainSlots[S]) each(f func(pos int, head S)) {
	var none S
	for _, c := range d.list {
		for i, e := range c.s {
			if e != none {
				f(c.start+i, e)
			}
		}
	}
}

// bytes returns the bytes of the slots and of the descriptors of the chunks; 0 for no table.
func (d *plainSlots[S]) bytes() uint64 {
	if d == nil {
		return 0
	}
	var none S
	return uint64(d.taken)*uint64(unsafe.Sizeof(none)) + uint64(len(d.list))*uint64(unsafe.Sizeof(plainSlotChunk[S]{}))
}

func (d *plainSlots[S]) check(t *testing.T, n int) {
	t.Helper()
	var none S
	taken := 0
	var chunks []slotRange
	for i, c := range d.list {
		if c.s != nil && len(c.s) != c.n {
			t.Fatalf("chunk %d holds %d slots for %d positions", i, len(c.s), c.n)
		}
		for _, x := range c.s[len(c.s):cap(c.s)] {
			if x != none {
				t.Fatalf("chunk %d holds an entry past its slots", i)
			}
		}
		taken += cap(c.s)
		chunks = append(chunks, slotRange{c.start, c.n})
	}
	if d.taken != taken {
		t.Fatalf("the chunks hold %d slots, counted %d", taken, d.taken)
	}
	checkSlotRanges(t, chunks, d.n, n)
}

func (d *plainSlots[S]) cover() (positions, chunks int) { return d.n, len(d.list) }

func (d *plainSlots[S]) work() int { return d.moved }

func (d *plainSlots[S]) drop(int) {}

func (d *plainSlots[S]) close() {}

func (d *plainSlots[S]) occupied() int { return -1 }
