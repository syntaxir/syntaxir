package libgo

import (
	"sort"
	"unsafe"
)

// docSlots is the slots of a Document's memo table: the head of the chain of entries of each position
// of the text and of its end. It keeps them in chunks of at most 2*docChunkSlots slots, so that an edit
// moves only the slots of the chunk that holds it and the starts of the chunks after it, wherever the
// edit before it was, and one that keeps the length of the text moves nothing. The parses of a text
// from scratch, which no edit moves, keep their slots in one array.
//
// A chunk takes its slots when the first entry is stored in it, so a range without entries costs its
// descriptor.
//
// S is what a slot holds, the head of the chain of its position. Its zero value is a slot without entries.
type docSlots[S comparable] struct {
	// cur is the slots of the chunk found last, whose first position is lo (at).
	cur []S
	lo  int
	// list holds the chunks in the order of their positions, which cover [0, n) without gaps: the
	// positions up to the last one that a store reached, and no more than the text and its end. Every
	// chunk but the first and the last holds at least docSlotMin positions.
	list []docSlotChunk[S]
	n    int
	// taken is the number of slots that the chunks hold, by capacity (bytes).
	taken int
	// moved counts the slots that edits copied, for the tests of the work of an edit.
	moved int
}

// docSlotChunk is the slots of the positions [start, start+n): s, of length n, or nil while no entry was
// stored at any of them.
type docSlotChunk[S comparable] struct {
	start, n int
	s        []S
}

// docChunkSlots is the number of positions of a new chunk. An edit moves up to twice as many slots and
// one descriptor for each chunk after it, so the size balances the two at the texts of a few million
// positions that Documents are measured on.
const docChunkSlots = 2048

// docSlotMin is the number of positions below which an edit joins a chunk with one beside it, so that the
// number of chunks stays in proportion to the positions.
const docSlotMin = docChunkSlots / 4

// docSlotSlack is the room for insertions that a chunk gets when an edit makes it take new slots.
const docSlotSlack = docChunkSlots / 8

// at returns the slot of the position pos, or nil if its chunk has no slots: no entry is there.
func (d *docSlots[S]) at(pos int) *S {
	if i := pos - d.lo; uint(i) < uint(len(d.cur)) {
		return &d.cur[i]
	}
	return d.find(pos)
}

// find is at for a position outside the chunk found last.
func (d *docSlots[S]) find(pos int) *S {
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
func (d *docSlots[S]) chunkOf(pos int) int {
	return sort.Search(len(d.list), func(i int) bool { return d.list[i].start > pos }) - 1
}

// need returns the slot of the position pos for a store, taking the slots of its chunk if it has none.
// positions is the number of positions of the text and its end, which no chunk passes. The chunks come to
// cover the positions up to the one of the store only, so that a parse pays for the part of the text that
// it reaches.
func (d *docSlots[S]) need(pos, positions int) *S {
	if s := d.at(pos); s != nil {
		return s
	}
	for d.n <= pos {
		n := min(docChunkSlots, max(positions, pos+1)-d.n)
		d.list = append(d.list, docSlotChunk[S]{start: d.n, n: n})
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
func (d *docSlots[S]) edit(start, end, delta int) {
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
func (d *docSlots[S]) cut(n int) {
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
func (d *docSlots[S]) resize(c *docSlotChunk[S], from, to, delta int) bool {
	n := c.n + delta
	if n > 2*docChunkSlots || n < docSlotMin && len(d.list) > 1 {
		return false
	}
	if c.s != nil {
		old := c.s
		if n > cap(old) {
			c.s = make([]S, n, min(n+docSlotSlack, 2*docChunkSlots))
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
func (d *docSlots[S]) rebuild(i, j, start, end, delta int) int {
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
	made := make([]docSlotChunk[S], pieces)
	size, extra := total/pieces, total%pieces
	at := lo
	for k := range made {
		made[k] = docSlotChunk[S]{start: at, n: size}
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

// slotAt returns the slot of the position pos in the table of a memo whose slots are the array slots,
// or doc in a Document, or nil if the table has none there: no entry is stored there.
func slotAt[S comparable](slots []S, doc *docSlots[S], pos int) *S {
	if uint(pos) < uint(len(slots)) {
		return &slots[pos]
	}
	if doc == nil {
		return nil
	}
	return doc.at(pos)
}

// eachSlot calls f with every position that has entries and the head of its chain, in the order of
// the positions, in the table that slotAt reads.
func eachSlot[S comparable](slots []S, doc *docSlots[S], f func(pos int, head S)) {
	var none S
	for i, e := range slots {
		if e != none {
			f(i, e)
		}
	}
	if doc != nil {
		doc.each(f)
	}
}

// each calls f with every position that has entries and the head of its chain, in the order of the
// positions.
func (d *docSlots[S]) each(f func(pos int, head S)) {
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
func (d *docSlots[S]) bytes() uint64 {
	if d == nil {
		return 0
	}
	var none S
	return uint64(d.taken)*uint64(unsafe.Sizeof(none)) + uint64(len(d.list))*uint64(unsafe.Sizeof(docSlotChunk[S]{}))
}
