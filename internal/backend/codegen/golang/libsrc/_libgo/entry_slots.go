package libgo

import "slices"

// entrySlots is the part of a memo table that holds the slots while its only entries are those of
// threshold rules (threshold.go): one slot for each position with an entry, in the order of their first
// stores, and a map that finds it. Such entries stand at few positions, so the table takes storage in
// proportion to its entries, where a slot for each position would take it in proportion to the input.
//
// The first store of a rule that the parse memoizes at every call makes the table dense: every position
// gets its slot, the chains move there (move), and this part is dropped. A table that has slots by
// position stores every entry there. So the part is in use only while the table has none, and a lookup
// that finds its position among them, and a store that does, never ask for it; those that do not ask
// whether it is in use. A Document and a parse that inserts missing tokens store no threshold entry, so
// their tables never use it.
//
// A pointer to a slot (at, need) is valid until the next call of need, prune or move.
//
// S is what a slot holds, the head of the chain of its position. Its zero value is a slot without entries.
type entrySlots[S comparable] struct {
	// where holds the index in heads of the slot of each position; it is nil while the part is not in use.
	where map[int32]int32
	heads []S
}

// entryWhereBytes is the size of an entry of entrySlots.where: a position and an index, 4 bytes each.
const entryWhereBytes = 8

// used reports whether the part is in use: it took the first entry of the table, and the table has not
// become dense since.
func (f *entrySlots[S]) used() bool { return f.where != nil }

// at returns the slot of the position pos, or nil if it has none: no entry is there.
func (f *entrySlots[S]) at(pos int) *S {
	if f.where == nil {
		return nil
	}
	return f.find(pos)
}

// find is at for a part in use.
func (f *entrySlots[S]) find(pos int) *S {
	if i, ok := f.where[int32(pos)]; ok {
		return &f.heads[i]
	}
	return nil
}

// need returns the slot of the position pos for a store, making it if the position has none. The first
// one takes the part into use.
func (f *entrySlots[S]) need(pos int) *S {
	if s := f.at(pos); s != nil {
		return s
	}
	if f.where == nil {
		f.where = map[int32]int32{}
	}
	f.where[int32(pos)] = int32(len(f.heads))
	var none S
	f.heads = append(f.heads, none)
	return &f.heads[len(f.heads)-1]
}

// last returns the last position that has a slot, or -1 for none.
func (f *entrySlots[S]) last() int {
	last := -1
	for pos := range f.where {
		last = max(last, int(pos))
	}
	return last
}

// move moves the slots to slots, which has one for each position up to the last (last), and takes the
// part out of use.
func (f *entrySlots[S]) move(slots []S) {
	for pos, i := range f.where {
		slots[pos] = f.heads[i]
	}
	clear(f.heads)
	f.where, f.heads = nil, f.heads[:0]
}

// prune drops the slots of the positions before k and moves the others down by k, as a stream does when
// it makes k the floor of its memo. It calls drop with each slot that it drops, in the order of the
// first stores. The part stays in use.
func (f *entrySlots[S]) prune(k int, drop func(head S)) {
	at := f.positions()
	clear(f.where)
	n := 0
	for i, pos := range at {
		if int(pos) < k {
			drop(f.heads[i])
			continue
		}
		f.heads[n] = f.heads[i]
		f.where[pos-int32(k)] = int32(n)
		n++
	}
	clear(f.heads[n:])
	f.heads = f.heads[:n]
}

// emptied returns the part for the next parse, not in use: with the cleared storage of the slots if keep,
// and without storage if not.
func (f *entrySlots[S]) emptied(keep bool) entrySlots[S] {
	if !keep {
		return entrySlots[S]{}
	}
	clear(f.heads) // the rest of the storage is clear already
	return entrySlots[S]{heads: f.heads[:0]}
}

// positions returns the position of each slot.
func (f *entrySlots[S]) positions() []int32 {
	at := make([]int32, len(f.heads))
	for pos, i := range f.where {
		at[i] = pos
	}
	return at
}

// each calls g with every position that has entries and its slot, in the order of the positions.
func (f *entrySlots[S]) each(g func(pos int, head S)) {
	if !f.used() {
		return
	}
	at := f.positions()
	slices.Sort(at)
	var none S
	for _, pos := range at {
		if head := *f.find(int(pos)); head != none {
			g(int(pos), head)
		}
	}
}

// bytes returns the bytes that Memory counts for the part: its slots and the entries of its map, by
// their number and not by the room that either has.
func (f *entrySlots[S]) bytes() uint64 {
	return uint64(len(f.heads))*ptrBytes + uint64(len(f.where))*entryWhereBytes
}
