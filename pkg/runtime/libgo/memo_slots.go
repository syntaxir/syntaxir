package libgo

import (
	"math/bits"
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
	// cur is the slots of the plain chunk found last, whose first position is lo, and marks its marks, which
	// are nil if it was plain when the last parse ended.
	cur   []S
	lo    int
	marks []docSlotWord
	// last is the index of the chunk found last, of any form (chunk).
	last int
	// list holds the chunks in the order of their positions, which cover [0, n) without gaps: the
	// positions up to the last one that a store reached, and no more than the text and its end. Every
	// chunk but the first and the last holds at least docSlotMin positions.
	list []docSlotChunk[S]
	n    int
	// opened holds the indexes of the chunks that became plain since the last close.
	opened []int
	// taken and words are the numbers of slots and of words of marks held, by capacity (bytes). Each list is
	// made with the capacity that its place names, so these numbers hold nothing that the allocator adds.
	taken, words int
	// moved counts the slots that stores and edits copied, for the tests of their work.
	moved int
	// passed counts the positions at which edits looked for entries (take), for the same tests.
	passed int
}

// docSlotChunk is the slots of the positions [start, start+n). It is empty (neither s nor marks), plain (s holds
// the slot of each position) or packed (marks holds the marks of the positions that have a slot, and s these
// slots in the order of the positions). A chunk that became plain since the last close has marks too, of every
// position that has entries; those of other plain chunks are nil.
type docSlotChunk[S comparable] struct {
	start, n int
	s        []S
	marks    []docSlotWord
	packed   bool
	// changes is the number of slots that stores and drops made or removed since the chunk was packed.
	changes int
}

// docSlotWord is the marks of 64 positions of a chunk. In a packed chunk bit i of mask is set if the i-th
// one has a slot, and rank is the number of slots of the chunk before them.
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

// at returns the slot of the position pos, or nil if it has none: no entry is there. The caller stores no entry
// through it (need).
func (d *docSlots[S]) at(pos int) *S {
	if s := d.near(pos); s != nil {
		return s
	}
	return d.find(pos)
}

// near is at for a position in the plain chunk found last, and nil for any other. A parse goes on near its last
// position, so it mostly answers, and it is small enough to be inlined.
func (d *docSlots[S]) near(pos int) *S {
	if i := pos - d.lo; uint(i) < uint(len(d.cur)) {
		return &d.cur[i]
	}
	return nil
}

// find is at for a position outside the plain chunk found last.
func (d *docSlots[S]) find(pos int) *S {
	if pos < 0 || pos >= d.n {
		return nil
	}
	c := d.chunk(pos)
	i := pos - c.start
	if !c.packed {
		if c.s == nil {
			return nil
		}
		d.hold(c)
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
//
// Every store takes its slot from need, or from the table's heldSlot, which marks the position too: close goes by
// the marks.
func (d *docSlots[S]) need(pos, positions int) *S {
	for d.n <= pos {
		n := min(docChunkSlots, max(positions, pos+1)-d.n)
		d.list = append(d.list, docSlotChunk[S]{start: d.n, n: n})
		d.n += n
	}
	c := d.chunk(pos)
	i := pos - c.start
	if c.packed && c.marks[i>>6].mask>>(i&63)&1 != 0 {
		return &c.s[c.rank(i)]
	}
	if c.packed && c.changes < docSlotInserts {
		return d.insert(c, i)
	}
	if c.packed || c.s == nil {
		d.open(d.last)
	}
	d.hold(c)
	if c.marks != nil {
		c.marks[i>>6].mask |= 1 << (i & 63)
	}
	return &c.s[i]
}

// hold makes the plain chunk c the one that at and held find without a call.
func (d *docSlots[S]) hold(c *docSlotChunk[S]) { d.cur, d.lo, d.marks = c.s, c.start, c.marks }

// open makes the empty or packed chunk of the index k plain until the parse ends.
func (d *docSlots[S]) open(k int) {
	d.opened = append(d.opened, k)
	c := &d.list[k]
	s := make([]S, c.n)
	d.taken += cap(s) - cap(c.s)
	if c.packed {
		c.each(func(i int, x S) { s[i] = x })
		d.moved += len(c.s)
	} else {
		c.marks = make([]docSlotWord, (c.n+63)>>6)
		d.words += cap(c.marks)
	}
	c.s, c.packed = s, false
}

// close packs the chunks that became plain since the last close and in which few positions have entries, which
// their marks tell without a look at the slots. A Document calls it at the end of each parse; the table
// is valid without.
func (d *docSlots[S]) close() {
	if d == nil || len(d.opened) == 0 {
		return
	}
	d.cur, d.lo, d.marks = nil, 0, nil
	for _, k := range d.opened {
		c := &d.list[k]
		c.count(0)
		last := c.marks[len(c.marks)-1]
		if used := last.rank + bits.OnesCount64(last.mask); docSlotPacks(used, c.n) {
			d.pack(c, used)
		} else {
			d.words -= cap(c.marks)
			c.marks = nil
		}
	}
	d.opened = nil
}

// pack makes the plain chunk c, used of whose positions are marked, packed.
func (d *docSlots[S]) pack(c *docSlotChunk[S], used int) {
	s, n := d.room(used, used), 0
	for w := range c.marks {
		for m := c.marks[w].mask; m != 0; m &= m - 1 {
			s[n] = c.s[w<<6+bits.TrailingZeros64(m)]
			n++
		}
	}
	d.taken -= cap(c.s)
	d.moved += used
	c.s, c.packed, c.changes = s, true, 0
}

// room returns a list of n slots for a packed chunk, with room for size of them.
func (d *docSlots[S]) room(n, size int) []S {
	d.taken += size
	return make([]S, n, size)
}

// insert makes the slot of the i-th position of the packed chunk c, which has none, and returns it.
func (d *docSlots[S]) insert(c *docSlotChunk[S], i int) *S {
	old, n := c.s, len(c.s)
	at := c.rank(i)
	if n == cap(old) {
		c.s = d.room(n+1, n+1+n/8)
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

// drop removes the slot of the position pos, whose chain has become empty, from a packed chunk, and the mark of
// the position from a plain one.
func (d *docSlots[S]) drop(pos int) {
	if pos >= d.n {
		return
	}
	c := d.chunk(pos)
	if c.packed && c.changes == docSlotInserts {
		d.open(d.last)
	}
	if !c.packed {
		if i := pos - c.start; c.marks != nil {
			c.marks[i>>6].mask &^= 1 << (i & 63)
		}
		return
	}
	d.vacate(c, pos-c.start, pos-c.start+1)
	c.changes++
}

// vacate removes the slots of the positions [from, to) of the chunk c, 0 <= from < to <= c.n, whose chains are
// empty, if it is packed.
func (d *docSlots[S]) vacate(c *docSlotChunk[S], from, to int) {
	if !c.packed {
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
		c.s = d.room(n, n)
		d.taken -= room
		d.moved += copy(c.s, old)
	}
}

// take removes the chain of each position of [start, end] that has entries and calls f with the position and
// the head of the chain, as an edit does first. It ends with the covered positions: no entry is behind them,
// however long the text is that the edit deletes there. f neither stores nor drops.
func (d *docSlots[S]) take(start, end int, f func(pos int, head S)) {
	var none S
	for pos := start; pos <= min(end, d.n-1); pos++ {
		d.passed++
		if s := d.at(pos); s != nil && *s != none {
			head := *s
			*s = none
			f(pos, head)
		}
	}
}

// edit applies an edit to the positions: end-start+delta positions without entries replace the
// positions [start, end), and the positions from end on, with their slots, follow them. The caller has
// emptied the slots of [start, end] (take). An edit that reaches the end of the
// covered positions leaves no slot to move: one that shortens the text only ends the cover at its start,
// where the caller may store again.
//
// It closes the chunks first, whether or not the parse before did: the edit of a plain chunk does not move the
// marks that a parse sets in it, which then would be of other positions, and too few.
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
	d.cur, d.lo, d.marks = nil, 0, nil
	next := j + 1
	if i != j || !d.resize(c, start-c.start, end-c.start, delta) {
		next = d.rebuild(i, j, end, delta)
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
	if c.packed {
		c.marks = c.marks[:(c.n+63)>>6]
	} else if c.s != nil {
		c.s = c.s[:c.n]
	}
	d.cur, d.lo, d.marks, d.n = nil, 0, nil, n
	if i > 0 && c.n < docSlotMin {
		// Without this each cut could leave a chunk of one position behind.
		d.rebuild(i-1, i, n, 0)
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
	if c.packed {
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

// rebuild makes the chunks from i to j, which hold the start and the end of an edit whose positions have no
// entries, anew, together
// with a neighbor if they come out short, and returns the index of the first chunk after them, whose
// start the caller moves. The new chunks are whole but for the edges, so a run of edits at one place
// rebuilds a chunk once for the positions that it inserts or removes. Each takes the form that its
// entries ask for.
func (d *docSlots[S]) rebuild(i, j, end, delta int) int {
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
			c.s, c.marks, c.packed = d.room(0, n), make([]docSlotWord, (c.n+63)>>6), true
			d.words += cap(c.marks)
		default:
			c.s = make([]S, c.n)
			d.taken += cap(c.s)
		}
	}
	walk(func(k, i int, s S) {
		if c := &made[k]; !c.packed {
			c.s[i] = s
		} else {
			c.marks[i>>6].mask |= 1 << (i & 63)
			c.s = append(c.s, s)
		}
		d.moved++
	})
	for k := range made {
		if made[k].packed {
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

// eachSlot calls f with every position that has entries and the head of its chain, in the order of
// the positions, in the table of a memo whose slots are the array slots, or doc in a Document.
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
	if !c.packed {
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
