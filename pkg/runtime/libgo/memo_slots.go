package libgo

import (
	"math/bits"
	"slices"
	"sort"
	"unsafe"
)

// docSlots is the slots of a Document's memo table: the head of the chain of entries of each position
// of the text and of its end. It keeps them in chunks of at most 2*docChunkSlots positions, so that an
// edit moves only the slots of the chunk that holds it and the starts of the chunks after it, wherever the
// edit before it was. The parses of a text from scratch, which no edit moves, keep their slots in one
// array.
//
// Most positions of a text have no entry in some languages, and most have one in others. A chunk that takes
// stores is plain: it has a slot for every position. When the parse ends, close packs each chunk that it
// opened in which few positions have entries, to one list of their slots and the marks of these positions. An
// edit of a packed chunk moves its marks and none of the slots after it.
//
// The next parse stores into the list, which moves the slots behind the new one. So it does this a constant
// number of times only (docSlotInserts): then the chunk is plain again until the parse ends. A parse
// thus opens and closes each chunk at most once, whatever the order in which its stores go from chunk to
// chunk.
//
// The slots of a packed chunk have entries, but between a call of need and the store that it is for: an
// edit removes those of the positions that it replaces, and a lookup that removes the last entry of a chain
// removes its slot (drop).
//
// A pointer to a slot (at, need) is valid until the next call of need, drop, close or edit, each of which
// may move the slots.
//
// S is what a slot holds, the head of the chain of its position. Its zero value is a slot without entries.
type docSlots[S comparable] struct {
	// cur is the slots of the plain chunk found last, whose first position is lo (at, need).
	cur []S
	lo  int
	// last is the index of the chunk found last, of any form (chunk).
	last int
	// list holds the chunks in the order of their positions, which cover [0, n) without gaps: the
	// positions up to the last one that a store reached, and no more than the text and its end. Every
	// chunk but the first and the last holds at least docSlotMin positions.
	list []docSlotChunk[S]
	n    int
	// opened holds the indexes of the chunks that became plain since the last close.
	opened []int
	// taken and words are the numbers of slots and of words of marks held, by capacity (bytes).
	taken, words int
	// moved counts the slots that stores and edits copied, for the tests of their work.
	moved int
}

// docSlotChunk is the slots of the positions [start, start+n). It is empty (neither s nor marks), plain (s holds
// the slot of each position) or packed (marks holds the marks of the positions that have a slot, and s these
// slots in the order of the positions).
type docSlotChunk[S comparable] struct {
	start, n int
	s        []S
	marks    []docSlotWord
	// changes is the number of slots that stores and drops made or removed since the chunk was packed.
	changes int
}

// docSlotWord is the marks of 64 positions of a packed chunk: bit i of mask is set if the i-th one has a slot.
// rank is the number of slots of the chunk before them.
type docSlotWord struct {
	mask uint64
	rank int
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

// docSlotInserts is the number of slots that stores and drops make or remove in a packed chunk before it becomes
// plain. Each moves up to the whole list, and becoming plain costs about as much as a few of them.
const docSlotInserts = 64

// docSlotPacks reports whether a chunk of n positions, used of them with entries, is packed.
func docSlotPacks(used, n int) bool { return 4*used <= n }

// at returns the slot of the position pos, or nil if it has none: no entry is there.
func (d *docSlots[S]) at(pos int) *S {
	if i := pos - d.lo; uint(i) < uint(len(d.cur)) {
		return &d.cur[i]
	}
	return d.find(pos)
}

// find is at for a position outside the plain chunk found last.
func (d *docSlots[S]) find(pos int) *S {
	if pos < 0 || pos >= d.n {
		return nil
	}
	c := d.chunk(pos)
	i := pos - c.start
	if c.marks == nil {
		if c.s == nil {
			return nil
		}
		d.cur, d.lo = c.s, c.start
		return &c.s[i]
	}
	w, bit := &c.marks[i>>6], uint64(1)<<(i&63)
	if w.mask&bit == 0 {
		return nil
	}
	return &c.s[w.rank+bits.OnesCount64(w.mask&(bit-1))]
}

// chunk returns the chunk of the position pos, 0 <= pos < d.n.
func (d *docSlots[S]) chunk(pos int) *docSlotChunk[S] {
	if d.last < len(d.list) {
		if c := &d.list[d.last]; uint(pos-c.start) < uint(c.n) {
			return c
		}
	}
	d.last = d.chunkOf(pos)
	return &d.list[d.last]
}

// chunkOf returns the index of the chunk of the position pos, 0 <= pos < d.n.
func (d *docSlots[S]) chunkOf(pos int) int {
	return sort.Search(len(d.list), func(i int) bool { return d.list[i].start > pos }) - 1
}

// need returns the slot of the position pos for a store, making it if the position has none. The slot is
// without entries until the caller stores one, which is a valid table too. positions is the number of
// positions of the text and its end, which no chunk passes. The chunks come to cover the positions up to
// the one of the store only, so that a parse pays for the part of the text that it reaches.
func (d *docSlots[S]) need(pos, positions int) *S {
	if s := d.at(pos); s != nil {
		return s
	}
	for d.n <= pos {
		n := min(docChunkSlots, max(positions, pos+1)-d.n)
		d.list = append(d.list, docSlotChunk[S]{start: d.n, n: n})
		d.n += n
	}
	c := d.chunk(pos)
	if c.marks != nil && c.changes < docSlotInserts {
		return d.insert(c, pos-c.start)
	}
	d.open(d.last)
	return &c.s[pos-c.start]
}

// open makes the empty or packed chunk of the index k plain until the parse ends.
func (d *docSlots[S]) open(k int) {
	d.opened = append(d.opened, k)
	c := &d.list[k]
	s := make([]S, c.n)
	c.each(func(i int, x S) { s[i] = x })
	if c.marks != nil {
		d.moved += len(c.s)
	}
	d.release(c)
	d.taken += cap(s)
	c.s, c.marks = s, nil
	d.cur, d.lo = s, c.start
}

// close packs the chunks that became plain since the last close and in which few positions have entries. A
// Document calls it at the end of each parse; the table is valid without.
func (d *docSlots[S]) close() {
	if d == nil || len(d.opened) == 0 {
		return
	}
	d.cur, d.lo = nil, 0
	for _, k := range d.opened {
		c := &d.list[k]
		var masks [2 * docChunkSlots / 64]uint64
		used := 0
		for w := range (c.n + 63) >> 6 {
			masks[w] = slotMask(c.s[w<<6 : min(w<<6+64, c.n)])
			used += bits.OnesCount64(masks[w])
		}
		if docSlotPacks(used, c.n) {
			d.pack(c, masks[:(c.n+63)>>6], used)
		}
	}
	d.opened = nil
}

// slotMask returns the mask of the slots of s, at most 64, that have entries. Most chunks that it reads have
// few, so it passes over four empty ones at a time.
func slotMask[S comparable](s []S) (mask uint64) {
	var none S
	i := 0
	for ; i+4 <= len(s); i += 4 {
		q := (*[4]S)(s[i:])
		if q[0] == none && q[1] == none && q[2] == none && q[3] == none {
			continue
		}
		for j := range q {
			if q[j] != none {
				mask |= 1 << (i + j)
			}
		}
	}
	for ; i < len(s); i++ {
		if s[i] != none {
			mask |= 1 << i
		}
	}
	return mask
}

// pack makes the plain chunk c packed. masks are those of its slots, used of which have entries.
func (d *docSlots[S]) pack(c *docSlotChunk[S], masks []uint64, used int) {
	s, marks := d.room(used), make([]docSlotWord, len(masks))
	n := 0
	for w, m := range masks {
		marks[w] = docSlotWord{mask: m, rank: n}
		for ; m != 0; m &= m - 1 {
			s[n] = c.s[w<<6+bits.TrailingZeros64(m)]
			n++
		}
	}
	d.taken -= cap(c.s)
	d.words += cap(marks)
	d.moved += used
	c.s, c.marks, c.changes = s, marks, 0
}

// room returns a list of n slots for a packed chunk, with what the allocator has beyond them as room.
func (d *docSlots[S]) room(n int) []S {
	s := slices.Grow([]S(nil), n)[:n]
	d.taken += cap(s)
	return s
}

// insert makes the slot of the i-th position of the packed chunk c, which has none, and returns it.
func (d *docSlots[S]) insert(c *docSlotChunk[S], i int) *S {
	old, n := c.s, len(c.s)
	at := c.rank(i)
	if n == cap(old) {
		c.s = d.room(n + 1 + n/8)[:n+1]
		d.taken -= cap(old)
		d.moved += copy(c.s, old[:at])
	} else {
		c.s = old[:n+1]
	}
	d.moved += copy(c.s[at+1:], old[at:])
	var none S
	c.s[at] = none
	c.marks[i>>6].mask |= 1 << (i & 63)
	c.count(i >> 6)
	c.changes++
	return &c.s[at]
}

// rank returns the number of slots before the i-th position of the packed chunk, 0 <= i <= n.
func (c *docSlotChunk[S]) rank(i int) int {
	if i>>6 == len(c.marks) {
		return len(c.s)
	}
	w := &c.marks[i>>6]
	return w.rank + bits.OnesCount64(w.mask&(1<<(i&63)-1))
}

// count sets the ranks of the words of marks after the k-th one, whose own is right.
func (c *docSlotChunk[S]) count(k int) {
	marks := c.marks[k:]
	n := marks[0].rank
	for i := range marks {
		marks[i].rank = n
		n += bits.OnesCount64(marks[i].mask)
	}
}

// drop removes the slot of the position pos, whose chain has become empty, from a packed chunk.
func (d *docSlots[S]) drop(pos int) {
	if pos >= d.n {
		return
	}
	c := d.chunk(pos)
	if c.marks == nil {
		return
	}
	if c.changes == docSlotInserts {
		d.open(d.last)
		return
	}
	d.vacate(c, pos-c.start, pos-c.start+1)
	c.changes++
}

// vacate removes the slots of the positions [from, to) of the chunk c, 0 <= from < to <= c.n, whose chains are
// empty, if it is packed.
func (d *docSlots[S]) vacate(c *docSlotChunk[S], from, to int) {
	if c.marks == nil {
		return
	}
	first, last := c.rank(from), c.rank(to)
	if first == last {
		return
	}
	for i := from; i < to; {
		next := min(to, (i|63)+1)
		c.marks[i>>6].mask &^= (1<<(next-i) - 1) << (i & 63)
		i = next
	}
	n := len(c.s) - (last - first)
	d.moved += copy(c.s[first:], c.s[last:])
	clear(c.s[n:])
	c.s = c.s[:n]
	c.count(from >> 6)
	if room := cap(c.s); room > 16 && 2*n < room {
		// The list follows its slots down, so a chunk that empties keeps no room.
		old := c.s
		c.s = d.room(n)
		d.taken -= room
		d.moved += copy(c.s, old)
	}
}

// edit applies an edit to the positions: end-start+delta positions without entries replace the
// positions [start, end), and the positions from end on, with their slots, follow them. The caller has
// emptied the slots of [start, end]. An edit that reaches the end of the
// covered positions leaves no slot to move: one that shortens the text only ends the cover at its start,
// where the caller may store again.
func (d *docSlots[S]) edit(start, end, delta int) {
	d.close()
	if start >= d.n {
		return
	}
	c := d.chunk(start)
	i := d.last
	d.vacate(c, start-c.start, min(c.n, end+1-c.start))
	j := i
	for j+1 < len(d.list) && d.list[j+1].start <= end {
		j++
		d.vacate(&d.list[j], 0, min(d.list[j].n, end+1-d.list[j].start))
	}
	if end >= d.n {
		if delta < 0 {
			d.cut(start + 1)
		}
		return
	}
	if delta == 0 {
		return
	}
	d.cur, d.lo = nil, 0
	next := j + 1
	if i != j || !d.resize(c, start-c.start, end-c.start, delta) {
		next = d.rebuild(i, j, start, end, delta)
	}
	for k := next; k < len(d.list); k++ {
		d.list[k].start += delta
	}
	d.n += delta
}

// cut ends the cover at the position n, 0 < n <= d.n. No position from n on has an entry.
func (d *docSlots[S]) cut(n int) {
	i := d.chunkOf(n - 1)
	for k := i + 1; k < len(d.list); k++ {
		d.release(&d.list[k])
	}
	clear(d.list[i+1:])
	d.list = d.list[:i+1]
	c := &d.list[i]
	c.n = n - c.start
	if c.marks != nil {
		c.marks = c.marks[:(c.n+63)>>6]
	} else if c.s != nil {
		c.s = c.s[:c.n]
	}
	d.cur, d.lo, d.n = nil, 0, n
	if i > 0 && c.n < docSlotMin {
		// Without this each cut could leave a chunk of one position behind.
		d.rebuild(i-1, i, n, n, 0)
	}
}

// release takes the storage of the chunk c, which goes, from the numbers of what the chunks hold.
func (d *docSlots[S]) release(c *docSlotChunk[S]) {
	d.taken -= cap(c.s)
	d.words -= cap(c.marks)
}

// resize applies an edit of the positions [from, to) within the chunk c, none of which nor the position to
// has an entry. It moves the slots of a plain chunk in place, or into a new array when the chunk has no
// room, and only the marks of a packed one. It reports false, having done nothing, when the chunk would
// leave the sizes of a chunk.
func (d *docSlots[S]) resize(c *docSlotChunk[S], from, to, delta int) bool {
	n := c.n + delta
	if n > 2*docChunkSlots || n < docSlotMin && len(d.list) > 1 {
		return false
	}
	if c.marks != nil {
		d.shiftMarks(c, from, to, delta)
	} else if c.s != nil {
		old := c.s
		if n > cap(old) {
			c.s = make([]S, n, min(n+docSlotSlack, 2*docChunkSlots))
			d.taken += cap(c.s) - cap(old)
			d.moved += copy(c.s, old[:from])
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

// shiftMarks applies the edit of resize to the marks of the packed chunk c. The slots keep their order, so
// none of them moves.
func (d *docSlots[S]) shiftMarks(c *docSlotChunk[S], from, to, delta int) {
	first := from >> 6
	var old [2*docChunkSlots/64 + 1]uint64
	for k := first; k < len(c.marks); k++ {
		old[k] = c.marks[k].mask
	}
	if words := (c.n + delta + 63) >> 6; words > cap(c.marks) {
		marks := make([]docSlotWord, words, words+docSlotSlack/64)
		copy(marks, c.marks[:first+1])
		d.words += cap(marks) - cap(c.marks)
		c.marks = marks
	} else {
		c.marks = c.marks[:words]
	}
	for k := first; k < len(c.marks); k++ {
		// The word takes the marks of the 64 positions from p on, as far as they follow the edit.
		var m uint64
		if p := k<<6 - delta; p+64 > to {
			if p < 0 {
				m = old[0] << -p
			} else if q := p >> 6; q < len(old)-1 {
				m = old[q]>>(p&63) | old[q+1]<<(64-p&63)
			}
			if p < to {
				m &^= 1<<(to-p) - 1
			}
		}
		if k == first {
			m |= old[k] & (1<<(from&63) - 1)
		}
		c.marks[k].mask = m
	}
	c.count(first)
}

// rebuild makes the chunks from i to j, which hold the start and the end of an edit, anew, together
// with a neighbor if they come out short, and returns the index of the first chunk after them, whose
// start the caller moves. The new chunks are whole but for the edges, so a run of edits at one place
// rebuilds a chunk once for the positions that it inserts or removes. Each takes the form that its
// entries ask for.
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
	// walk calls f with the slot of each position that has entries, the index of the new chunk that it comes to and
	// its place there.
	walk := func(f func(k, i int, s S)) {
		k := 0
		for q := i; q <= j; q++ {
			c := &d.list[q]
			c.each(func(i int, s S) {
				pos := c.start + i
				if pos >= end {
					pos += delta
				}
				for pos >= made[k].start+made[k].n {
					k++
				}
				f(k, pos-made[k].start, s)
			})
		}
	}
	used := make([]int, pieces)
	walk(func(k, _ int, _ S) { used[k]++ })
	for k, n := range used {
		switch c := &made[k]; {
		case n == 0:
		case docSlotPacks(n, c.n):
			c.s, c.marks = d.room(n)[:0], make([]docSlotWord, (c.n+63)>>6)
			d.words += cap(c.marks)
		default:
			c.s = make([]S, c.n)
			d.taken += cap(c.s)
		}
	}
	walk(func(k, i int, s S) {
		if c := &made[k]; c.marks == nil {
			c.s[i] = s
		} else {
			c.marks[i>>6].mask |= 1 << (i & 63)
			c.s = append(c.s, s)
		}
		d.moved++
	})
	for k := range made {
		if made[k].marks != nil {
			made[k].count(0)
		}
	}
	for k := i; k <= j; k++ {
		d.release(&d.list[k])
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
	for k := range d.list {
		c := &d.list[k]
		c.each(func(i int, head S) { f(c.start+i, head) })
	}
}

// each calls f with each position of the chunk that has entries, counted from its start, and its slot.
func (c *docSlotChunk[S]) each(f func(i int, s S)) {
	var none S
	if c.marks == nil {
		for i, s := range c.s {
			if s != none {
				f(i, s)
			}
		}
		return
	}
	k := 0
	for w := range c.marks {
		for m := c.marks[w].mask; m != 0; m &= m - 1 {
			if s := c.s[k]; s != none {
				f(w<<6+bits.TrailingZeros64(m), s)
			}
			k++
		}
	}
}

// bytes returns the bytes of the slots, of the marks and of the descriptors of the chunks; 0 for no table.
func (d *docSlots[S]) bytes() uint64 {
	if d == nil {
		return 0
	}
	var none S
	return uint64(d.taken)*uint64(unsafe.Sizeof(none)) + uint64(d.words)*uint64(unsafe.Sizeof(docSlotWord{})) +
		uint64(len(d.list))*uint64(unsafe.Sizeof(docSlotChunk[S]{}))
}
