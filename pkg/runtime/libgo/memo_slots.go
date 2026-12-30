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
// A chunk holds slots only for its occupied positions, as most positions of a text have no entry: for each
// group of 64 positions, a mask of the occupied ones and the list of their slots. A range without entries
// costs its descriptor. A store makes its position occupied (need), and the position stays so until an edit
// replaces it or a lookup that removes the last entry of its chain drops it (drop). So after a parse every
// occupied position has entries: a parse that stops within a store leaves one without, but its table is
// dropped.
//
// A pointer to a slot (at, need) is valid until the next call of need, drop or edit, each of which may move
// the slots of its group.
//
// S is what a slot holds, the head of the chain of its position. Its zero value is a slot without entries.
type docSlots[S comparable] struct {
	// cur is the groups of the chunk found last, which holds the curN positions from lo on (at).
	cur      []docSlotGroup[S]
	lo, curN int
	// list holds the chunks in the order of their positions, which cover [0, n) without gaps: the
	// positions up to the last one that a store reached, and no more than the text and its end. Every
	// chunk but the first and the last holds at least docSlotMin positions.
	list []docSlotChunk[S]
	n    int
	// free holds lists that growing groups left, by the class of their room (docSlotRooms), for the next
	// groups that grow: empty lists, at most docSlotFree of each class. An edit and drop let go of them, so a
	// table that shrinks keeps none, and the room of the lists stays below 4 times the occupied positions.
	free [len(docSlotRooms)][][]S
	// taken is the number of slots that the lists hold, those of free included, by their room, and groups
	// the number of groups of the chunks (bytes).
	taken, groups int
	// moved counts the slots that stores and edits copied, for the tests of their work.
	moved int
}

// docSlotChunk is the slots of the positions [start, start+n): those of the positions from start+64*i on
// in g[i], or g is nil while no entry was stored at any of them.
type docSlotChunk[S comparable] struct {
	start, n int
	g        []docSlotGroup[S]
}

// docSlotGroup is the slots of 64 positions: bit i of mask is set if the i-th one is occupied, and s holds
// the slots of the occupied ones in their order, in a list of the least room that holds them.
type docSlotGroup[S comparable] struct {
	mask uint64
	s    []S
}

// docChunkSlots is the number of positions of a new chunk. An edit moves up to twice as many slots and
// one descriptor for each chunk after it, so the size balances the two at the texts of a few million
// positions that Documents are measured on.
const docChunkSlots = 2048

// docSlotMin is the number of positions below which an edit joins a chunk with one beside it, so that the
// number of chunks stays in proportion to the positions.
const docSlotMin = docChunkSlots / 4

// docSlotRooms are the rooms of the lists of a group. For slots of a word they are sizes that the
// allocator of Go has, so a list has no room that is not counted.
var docSlotRooms = [...]int{4, 6, 8, 12, 16, 24, 32, 48, 64}

// docSlotFree is the number of lists of each room that docSlots keeps for later groups. A parse stores
// mostly around one position, where the list that one group leaves serves the next.
const docSlotFree = 4

// docSlotClass returns the index in docSlotRooms of the least room for n slots, 0 < n <= 64.
func docSlotClass(n int) int {
	i := 0
	for docSlotRooms[i] < n {
		i++
	}
	return i
}

// at returns the slot of the position pos, or nil if it is not occupied: no entry is there.
func (d *docSlots[S]) at(pos int) *S {
	i := pos - d.lo
	if uint(i) >= uint(d.curN) {
		if !d.find(pos) {
			return nil
		}
		i = pos - d.lo
	}
	return d.cur[i>>6].at(i & 63)
}

// at returns the slot of the i-th position of the group, or nil if it is not occupied.
func (g *docSlotGroup[S]) at(i int) *S {
	bit := uint64(1) << i
	if g.mask&bit == 0 {
		return nil
	}
	return &g.s[bits.OnesCount64(g.mask&(bit-1))]
}

// find makes the chunk of the position pos the one found last and reports whether it has slots.
func (d *docSlots[S]) find(pos int) bool {
	if pos < 0 || pos >= d.n {
		return false
	}
	c := &d.list[d.chunkOf(pos)]
	if c.g == nil {
		return false
	}
	d.cur, d.lo, d.curN = c.g, c.start, c.n
	return true
}

// chunkOf returns the index of the chunk of the position pos, 0 <= pos < d.n.
func (d *docSlots[S]) chunkOf(pos int) int {
	return sort.Search(len(d.list), func(i int) bool { return d.list[i].start > pos }) - 1
}

// drop makes the position pos, whose chain has become empty, unoccupied.
func (d *docSlots[S]) drop(pos int) {
	if d.at(pos) != nil {
		d.vacate(pos, pos+1)
		d.dropFree()
	}
}

// need returns the slot of the position pos for a store, making it if the position is not occupied, which
// moves at most the 63 other slots of its group. The slot is without entries until the caller stores one,
// which is a valid table too. positions is the number of positions of the text and its
// end, which no chunk passes. The chunks come to cover the positions up to the one of the store only, so
// that a parse pays for the part of the text that it reaches.
func (d *docSlots[S]) need(pos, positions int) *S {
	if s := d.at(pos); s != nil {
		return s
	}
	for d.n <= pos {
		n := min(docChunkSlots, max(positions, pos+1)-d.n)
		d.list = append(d.list, docSlotChunk[S]{start: d.n, n: n})
		d.n += n
	}
	if !d.find(pos) {
		d.makeGroups(&d.list[d.chunkOf(pos)])
		d.find(pos)
	}
	i := pos - d.lo
	return d.insert(&d.cur[i>>6], i&63)
}

// makeGroups gives the chunk c, which has none, its groups, without slots.
func (d *docSlots[S]) makeGroups(c *docSlotChunk[S]) {
	c.g = make([]docSlotGroup[S], (c.n+63)>>6)
	d.groups += len(c.g)
}

// insert makes the i-th position of the group g, which is not occupied, occupied and returns its slot.
func (d *docSlots[S]) insert(g *docSlotGroup[S], i int) *S {
	bit := uint64(1) << i
	at, n := bits.OnesCount64(g.mask&(bit-1)), len(g.s)
	old := g.s
	if n == cap(old) {
		g.s = d.take(n + 1)
		copy(g.s, old[:at])
		d.moved += at
	} else {
		g.s = old[:n+1]
	}
	d.moved += copy(g.s[at+1:], old[at:])
	if n == cap(old) {
		d.release(old)
	}
	var none S
	g.s[at] = none
	g.mask |= bit
	return &g.s[at]
}

// take returns a list of n slots, 0 < n <= 64, with the least room for them, which the caller fills.
func (d *docSlots[S]) take(n int) []S {
	class := docSlotClass(n)
	if free := d.free[class]; len(free) > 0 {
		s := free[len(free)-1]
		free[len(free)-1] = nil
		d.free[class] = free[:len(free)-1]
		return s[:n]
	}
	d.taken += docSlotRooms[class]
	return make([]S, n, docSlotRooms[class])
}

// release takes back the list s, which no group holds any longer.
func (d *docSlots[S]) release(s []S) {
	if cap(s) == 0 {
		return
	}
	class := docSlotClass(cap(s))
	if len(d.free[class]) == docSlotFree {
		d.taken -= cap(s)
		return
	}
	clear(s)
	d.free[class] = append(d.free[class], s[:0])
}

// dropFree drops the lists kept for later groups.
func (d *docSlots[S]) dropFree() {
	for class, free := range d.free {
		d.taken -= len(free) * docSlotRooms[class]
		d.free[class] = nil
	}
}

// edit applies an edit to the positions: end-start+delta positions without entries replace the
// positions [start, end), and the positions from end on, with their slots, follow them. The caller has
// emptied the slots of [start, end], which are not occupied after it. An edit that reaches the end of the
// covered positions leaves no slot to move: one that shortens the text only ends the cover at its start,
// where the caller may store again.
func (d *docSlots[S]) edit(start, end, delta int) {
	if start >= d.n {
		return
	}
	d.vacate(start, min(end+1, d.n))
	switch {
	case end >= d.n:
		if delta < 0 {
			d.cut(start + 1)
		}
	case delta != 0:
		i := d.chunkOf(start)
		j := i
		if end >= d.list[i].start+d.list[i].n {
			j = d.chunkOf(end)
		}
		d.cur, d.lo, d.curN = nil, 0, 0
		next := j + 1
		if c := &d.list[i]; i != j || !d.resize(c, start-c.start, end-c.start, delta) {
			next = d.rebuild(i, j, start, end, delta)
		}
		for k := next; k < len(d.list); k++ {
			d.list[k].start += delta
		}
		d.n += delta
	}
	d.dropFree()
}

// vacate makes the positions [from, to), 0 <= from < to <= d.n, unoccupied. Beside their slots, it moves
// those of the groups at the edges.
func (d *docSlots[S]) vacate(from, to int) {
	for k := d.chunkOf(from); k < len(d.list) && d.list[k].start < to; k++ {
		c := &d.list[k]
		if c.g == nil {
			continue
		}
		for i, last := max(0, from-c.start), min(c.n, to-c.start); i < last; {
			next := min(last, (i|63)+1)
			g := &c.g[i>>6]
			gone := g.mask >> (i & 63) & (1<<(next-i) - 1)
			if gone != 0 {
				at, n := bits.OnesCount64(g.mask&(1<<(i&63)-1)), bits.OnesCount64(gone)
				old, left := g.s, len(g.s)-n
				g.mask &^= gone << (i & 63)
				switch {
				case left == 0:
					g.s = nil
				case docSlotRooms[docSlotClass(left)] == cap(old):
					d.moved += copy(old[at:], old[at+n:])
					clear(old[left:])
					g.s, old = old[:left], nil
				default:
					g.s = d.take(left)
					copy(g.s, old[:at])
					copy(g.s[at:], old[at+n:])
					d.moved += left
				}
				d.release(old)
			}
			i = next
		}
	}
}

// cut ends the cover at the position n, 0 < n <= d.n. No position from n on is occupied.
func (d *docSlots[S]) cut(n int) {
	i := d.chunkOf(n - 1)
	for _, c := range d.list[i+1:] {
		d.groups -= len(c.g)
	}
	clear(d.list[i+1:])
	d.list = d.list[:i+1]
	c := &d.list[i]
	c.n = n - c.start
	if c.g != nil {
		old := c.g
		d.groups -= len(old)
		d.makeGroups(c)
		copy(c.g, old)
	}
	d.cur, d.lo, d.curN, d.n = nil, 0, 0, n
	if i > 0 && c.n < docSlotMin {
		// Without this each cut could leave a chunk of one position behind.
		d.rebuild(i-1, i, n, n, 0)
	}
}

// resize applies an edit of the positions [from, to) within the chunk c, none of them occupied. It makes
// the groups from the one of from on anew and keeps the lists of those before it. It reports false,
// having done nothing, when the chunk would leave the sizes of a chunk.
func (d *docSlots[S]) resize(c *docSlotChunk[S], from, to, delta int) bool {
	n := c.n + delta
	if n > 2*docChunkSlots || n < docSlotMin && len(d.list) > 1 {
		return false
	}
	if c.g == nil {
		c.n = n
		return true
	}
	old := *c
	c.n = n
	d.makeGroups(c)
	whole := from >> 6
	copy(c.g, old.g[:whole])
	d.put(c, whole<<6, &old, whole<<6, from)
	d.put(c, to+delta, &old, to, old.n)
	d.dropGroups(&old, whole)
	return true
}

// dropGroups takes back the groups of c, which is no longer in use, and the lists of those from the i-th
// on, which no other chunk took over.
func (d *docSlots[S]) dropGroups(c *docSlotChunk[S], i int) {
	d.groups -= len(c.g)
	if i < len(c.g) {
		for _, g := range c.g[i:] {
			d.release(g.s)
		}
	}
}

// put copies the slots of the occupied positions among [from, to) of the chunk src to those of the chunk c
// from at on. No position of c from at on is occupied.
func (d *docSlots[S]) put(c *docSlotChunk[S], at int, src *docSlotChunk[S], from, to int) {
	if src.g == nil {
		return
	}
	for from < to {
		n := min(to-from, 64-from&63, 64-at&63)
		g := &src.g[from>>6]
		if more := g.mask >> (from & 63) & (1<<n - 1); more != 0 {
			if c.g == nil {
				d.makeGroups(c)
			}
			first := bits.OnesCount64(g.mask & (1<<(from&63) - 1))
			d.join(&c.g[at>>6], more<<(at&63), g.s[first:first+bits.OnesCount64(more)])
		}
		from, at = from+n, at+n
	}
}

// join adds the occupied positions of mask, which come after those of the group g, with their slots s.
func (d *docSlots[S]) join(g *docSlotGroup[S], mask uint64, s []S) {
	had, n := len(g.s), len(g.s)+len(s)
	if old := g.s; n > cap(old) {
		g.s = d.take(n)
		copy(g.s, old)
		d.moved += had
		d.release(old)
	} else {
		g.s = old[:n]
	}
	d.moved += copy(g.s[had:], s)
	g.mask |= mask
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
	// put copies the slots of the positions [from, to) of c to those from pos on in the new chunks.
	put := func(pos int, c *docSlotChunk[S], from, to int) {
		for k := sort.Search(len(made), func(k int) bool { return made[k].start > pos }) - 1; from < to; k++ {
			m := &made[k]
			n := min(to-from, m.start+m.n-pos)
			d.put(m, pos-m.start, c, from, from+n)
			pos, from = pos+n, from+n
		}
	}
	for k := i; k <= j; k++ {
		c := &d.list[k]
		if c.g == nil {
			continue
		}
		put(c.start, c, 0, min(c.n, start-c.start))
		if from := max(0, end-c.start); from < c.n {
			put(c.start+from+delta, c, from, c.n)
		}
		d.dropGroups(c, 0)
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
		for i, g := range c.g {
			k := 0
			for m := g.mask; m != 0; m &= m - 1 {
				if e := g.s[k]; e != none {
					f(c.start+i<<6+bits.TrailingZeros64(m), e)
				}
				k++
			}
		}
	}
}

// bytes returns the bytes of the lists of slots, of the groups and of the descriptors of the chunks; 0 for
// no table.
func (d *docSlots[S]) bytes() uint64 {
	if d == nil {
		return 0
	}
	var none S
	return uint64(d.taken)*uint64(unsafe.Sizeof(none)) + uint64(d.groups)*uint64(unsafe.Sizeof(docSlotGroup[S]{})) +
		uint64(len(d.list))*uint64(unsafe.Sizeof(docSlotChunk[S]{}))
}
