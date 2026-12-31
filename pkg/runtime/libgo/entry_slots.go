package libgo

import "slices"

// entrySlots is the part of a memo table that holds the slots while its only entries are those of
// threshold rules (threshold.go): one slot for each position with an entry, and a map that finds it. Such
// entries stand at few positions, so the table takes storage in proportion to its entries, where a slot for
// each position would take it in proportion to the input.
//
// The first store of a rule that the parse memoizes at every call makes the table dense: every position
// gets its slot, the chains move there (move), and this part is dropped. A table that has slots by
// position stores every entry there. So the part is in use only while the table has none, and a lookup
// that finds its position among them, and a store that does, never ask for it; those that do not ask
// whether it is in use. A Document and a parse that inserts missing tokens store no threshold entry, so
// their tables never use it.
//
// The methods take positions from the floor of the table's memo on, as the slots by position do. The part keeps
// them as they are in the input, with the floor beside them, so a prune, which raises the floor, moves none.
//
// A pointer to a slot (at, need) is valid until the next call of need, prune or move.
//
// S is what a slot holds, the head of the chain of its position. Its zero value is a slot without entries.
type entrySlots[S comparable] struct {
	// where holds the index in heads of the slot of each position; it is nil while the part is not in use.
	where map[int32]int32
	heads []S
	// ats holds the position of each slot of heads.
	ats []int32
	// floor is the position that the methods take as 0. Positions wrap around in the 32 bits, which tell
	// those of a window apart in a stream of any length.
	floor int32
	// room is the largest number of entries that where had at a prune since it was made (roomAtPrune).
	room int
}

// mapRoomKept is the number of entries for which a map that a prune empties keeps its room in any case
// (roomAtPrune): the number of position units that a parse commits, at the least, between two prunes.
const mapRoomKept = 1024

// roomAtPrune bounds the room of a map from positions, which held held entries before a prune. A map keeps the
// room of the most entries that it ever held. room is the largest number of entries that the map had at the
// prunes since it was made; roomAtPrune returns that number with this prune, and whether the prune is to go on
// with a new map, to which it copies the entries that stay.
//
// It is to do so if the room is more than four times what the map held and more than mapRoomKept. The copy is
// paid by the entries that the prunes dropped: at least three of four of the room went since the map
// held them, and less than one of four is copied, so each entry dropped pays for less than a third of one
// copied, and pays once. A stream allocates no map in its prunes unless an element stored more than mapRoomKept entries.
func roomAtPrune(room, held int) (int, bool) {
	room = max(room, held)
	return room, room > mapRoomKept && room > 4*held
}

// entryPlaceBytes is what a slot of entrySlots takes beside its head: its position in ats, and a position and
// an index in where, 4 bytes each.
const entryPlaceBytes = 12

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
	if i, ok := f.where[f.floor+int32(pos)]; ok {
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
	at := f.floor + int32(pos)
	f.where[at] = int32(len(f.heads))
	f.ats = append(f.ats, at)
	var none S
	f.heads = append(f.heads, none)
	return &f.heads[len(f.heads)-1]
}

// last returns the last position that has a slot, or -1 for none.
func (f *entrySlots[S]) last() int {
	last := -1
	for _, at := range f.ats {
		last = max(last, int(at-f.floor))
	}
	return last
}

// move moves the slots to slots, which has one for each position up to the last (last), and takes the
// part out of use.
func (f *entrySlots[S]) move(slots []S) {
	for i, at := range f.ats {
		slots[at-f.floor] = f.heads[i]
	}
	*f = f.emptied(true)
}

// prune drops the slots of the positions before k and makes k the floor, from which on the methods take
// positions, as a stream does with its memo. It calls drop with each slot that it drops, in an order that
// depends only on the calls before. The part stays in use.
//
// If k is less than the number of slots, it looks at the k positions one by one, and the slots that stay cost
// nothing. Otherwise it goes over all slots and makes the map again. Its steps are so at most a constant times k, the
// input committed since the last prune, which is at least mapRoomKept: with roomAtPrune, clearing the map walks at
// most that or four times the slots. What the new map takes that roomAtPrune asks for is paid by the slots dropped.
func (f *entrySlots[S]) prune(k int, drop func(head S)) {
	room, anew := roomAtPrune(f.room, len(f.heads))
	all := k >= len(f.heads)
	if all {
		n := 0
		for i, at := range f.ats {
			if int(at-f.floor) < k {
				drop(f.heads[i])
				continue
			}
			f.heads[n], f.ats[n] = f.heads[i], at
			n++
		}
		clear(f.heads[n:])
		f.heads, f.ats = f.heads[:n], f.ats[:n]
	} else {
		for pos := range k {
			if i, ok := f.where[f.floor+int32(pos)]; ok {
				f.remove(i, drop)
			}
		}
	}
	f.floor += int32(k)
	if anew {
		f.where, room = make(map[int32]int32, len(f.ats)), 0
	} else if all {
		clear(f.where)
	}
	if anew || all {
		for i, at := range f.ats {
			f.where[at] = int32(i)
		}
	}
	f.room = room
}

// remove drops the slot i of heads, calling drop with it. The last slot takes its place, so that the others stay
// where they are.
func (f *entrySlots[S]) remove(i int32, drop func(head S)) {
	drop(f.heads[i])
	delete(f.where, f.ats[i])
	last := len(f.heads) - 1
	if int(i) != last {
		f.heads[i], f.ats[i] = f.heads[last], f.ats[last]
		f.where[f.ats[i]] = i
	}
	var none S
	f.heads[last] = none
	f.heads, f.ats = f.heads[:last], f.ats[:last]
}

// emptied returns the part for the next parse, not in use: with the cleared storage of the slots if keep,
// and without storage if not.
func (f *entrySlots[S]) emptied(keep bool) entrySlots[S] {
	if !keep {
		return entrySlots[S]{}
	}
	clear(f.heads) // the rest of the storage is clear already
	return entrySlots[S]{heads: f.heads[:0], ats: f.ats[:0]}
}

// storage returns the bytes of the storage that emptied keeps.
func (f *entrySlots[S]) storage() uint64 {
	return uint64(cap(f.heads))*ptrBytes + uint64(cap(f.ats))*4
}

// each calls g with every position that has entries and its slot, in the order of the positions.
func (f *entrySlots[S]) each(g func(pos int, head S)) {
	if !f.used() {
		return
	}
	at := make([]int, len(f.ats))
	for i, a := range f.ats {
		at[i] = int(a - f.floor)
	}
	slices.Sort(at)
	var none S
	for _, pos := range at {
		if head := *f.find(pos); head != none {
			g(pos, head)
		}
	}
}

// bytes returns the bytes that Memory counts for the part: its slots with their positions and the entries of
// its map, by their number and not by the room that either has.
func (f *entrySlots[S]) bytes() uint64 {
	return uint64(len(f.heads)) * (ptrBytes + entryPlaceBytes)
}
