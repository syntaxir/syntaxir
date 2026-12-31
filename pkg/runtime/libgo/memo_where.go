package libgo

import (
	"math"
	"slices"
)

// memoWhere is the form of the slots of a memo table. A table is dense: a slot for each position,
// which the entries of the rules that a parse memoizes at every call fill. A table without slots that
// stores a threshold entry (threshold.go) is kept by entry instead: it holds a slot for each position
// with an entry, in the order of their first stores, and where maps the position to the slot, so that
// the table takes storage in proportion to its entries and not to the positions of the input. The
// first store of a memoized rule makes it dense again (densify), whatever its position, so a table kept
// by entry holds threshold entries only. A Document and a parse that inserts missing tokens store
// none, so their tables are always dense.
//
// Memory counts the map by its keys and values, whereBytes for each entry, beside the slots.
type memoWhere struct {
	byEntry bool
	where   map[int32]int32
}

// whereBytes is the size of an entry of memoWhere.where: a position and a slot, 4 bytes each.
const whereBytes = 8

// pastSlots is the gap of a table kept by entry (memoGap): from position 0 on, it moves the slot of every
// position past the slots of the table. So a lookup by position finds nothing in a table kept by entry. In
// the library of the generated parsers that of a memoized rule ends there, since such a table holds no entry
// of one, and only the lookup of a threshold rule tests for the form (Parser.thrGet); the engine tests for it
// where a lookup has no slot by position. A table kept by entry is never that of a Document, which alone has
// a gap of its own.
//
// A store of the library rests on the same: in a table kept by entry the slot of a position by the gap is
// never inside the slots, whatever their number, so a store of a memoized rule there always takes the branch
// for a slot past them, which alone asks for the form (Parser.memoDensify). It holds because the gap and the
// form change together: every table begins dense with an empty gap, also when it takes the storage of an
// earlier parse, the first threshold entry sets both, only densify clears them, and a prune or a growth
// changes the slots and neither of the two.
const pastSlots = math.MaxInt / 2

// places reports whether a store at a position that has no slot chooses the form of a table with n slots:
// the table is kept by entry, or has no slots yet. Any other table is dense and stays so, and its slots grow.
// A parse grows them at each position that it stores at first, so the store tests this in place.
func (w *memoWhere) places(n int) bool { return w.byEntry || n == 0 }

// entrySlot returns the slot of the position pos of a table kept by entry, or pastSlots, which is past the
// slots of every table, if the table has none for it.
func (w *memoWhere) entrySlot(pos int) int {
	if k, ok := w.where[int32(pos)]; ok {
		return int(k)
	}
	return pastSlots
}

// place returns the slot of the position pos of a table kept by entry with n slots, and whether it is a new
// one, the slot n, which the caller adds.
func (w *memoWhere) place(pos, n int) (int, bool) {
	if k, ok := w.where[int32(pos)]; ok {
		return int(k), false
	}
	if w.where == nil {
		w.where = map[int32]int32{}
	}
	w.where[int32(pos)] = int32(n)
	return n, true
}

// densify makes a table kept by entry dense and returns its slots, each at its position, in an array
// with the capacity that a dense table has when it first reaches them (at least 64 slots, and no more
// than positions, the slots of the whole input, if that is known), and the positions by slot before the
// change, for the caller to move what it keeps by slot. The map is dropped.
func densify[E any](w *memoWhere, slots []*E, positions int) ([]*E, []int32) {
	at := make([]int32, len(slots))
	top := -1
	for pos, k := range w.where {
		at[k] = pos
		top = max(top, int(pos))
	}
	var dense []*E
	if n := top + 1; n > 0 {
		c := max(n, 64)
		if positions > 0 {
			c = min(c, max(positions, n))
		}
		dense = make([]*E, n, c)
		for k, pos := range at {
			dense[pos] = slots[k]
		}
	}
	w.byEntry, w.where = false, nil
	return dense, at
}

// pruneSparse drops the positions before k of a table kept by entry and moves the others down by k, as
// a stream does when it makes k the floor of its memo. It calls drop with the head of the chain of each
// dropped position and returns the slots, compacted in their order.
func pruneSparse[E any](w *memoWhere, slots []*E, k int, drop func(head *E)) ([]*E, []int32) {
	moved := make([]int32, len(slots)) // the new slot of each slot, -1 for a dropped one
	at := make([]int32, len(slots))
	for pos, s := range w.where {
		at[s] = pos
	}
	n := 0
	for s, pos := range at {
		if int(pos) < k {
			drop(slots[s])
			delete(w.where, pos)
			moved[s] = -1
			continue
		}
		delete(w.where, pos)
		moved[s] = int32(n)
		slots[n] = slots[s]
		n++
	}
	for s, pos := range at {
		if moved[s] >= 0 {
			w.where[pos-int32(k)] = moved[s]
		}
	}
	clear(slots[n:])
	return slots[:n], moved
}

// inOrder returns the slots of a table kept by entry in the order of their positions, and the
// position of each slot.
func (w *memoWhere) inOrder(n int) (order []int, at []int32) {
	order, at = make([]int, n), make([]int32, n)
	for i := range order {
		order[i] = i
	}
	for pos, k := range w.where {
		at[k] = pos
	}
	slices.SortFunc(order, func(a, b int) int { return int(at[a] - at[b]) })
	return order, at
}
