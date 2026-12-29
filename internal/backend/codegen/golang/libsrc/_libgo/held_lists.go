package libgo

import (
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The loop of a repetition that a stack-held slot captures leaves its elements on KidStack, and the slot
// holds a held list, as in the engine: a list node of the parser's own whose elements are that part of
// the stack. The action of the rule, which alone reads the slot, takes the elements in order and keeps
// neither the node nor the slice. The end of a call drops the lists held since it began (invoke), and a
// backtracking point those held since its mark. A recursive rule holds a node for each of its slots at
// each depth of nesting. When KidStack moves to a larger array, a held list reads the array that it was
// made on until it is dropped.

// heldList is a held list: its node, and the height of KidStack where its elements begin.
type heldList struct {
	node valueimpl.Node
	base int
}

// heldLists is the stack of the held lists of a parse: the first n of made are held, and the others
// have no elements.
type heldLists struct {
	made []*heldList
	n    int
}

// bytes returns the size of the lists that the parse made, which are the most that it held at once.
func (h *heldLists) bytes() uint64 {
	return uint64(len(h.made)) * (ptrBytes + uint64(unsafe.Sizeof(heldList{})))
}

// drop drops the lists after the first n. A list that is dropped gives up its elements, which may be
// in an array that KidStack has left.
func (h *heldLists) drop(n int) {
	for i := n; i < h.n; i++ {
		if framePoison {
			poisonHeld(h.made[i])
			h.made[i] = new(heldList)
			continue
		}
		*h.made[i] = heldList{}
	}
	h.n = min(h.n, n)
}

// HoldKids returns the list from start to the position of the values gathered above base, and leaves
// them on the stack as the elements of a held list. A node holds its elements without a capacity, so an
// append to the slice that a reader takes copies them.
//
// HoldKids is for generated parsers; not a stable API.
func (p *Parser) HoldKids(start, base int) *valueimpl.Node {
	h := &p.held
	if h.n == len(h.made) {
		h.made = append(h.made, new(heldList))
	}
	l := h.made[h.n]
	h.n++
	d := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	d.InitElems(p.KidStack[base:])
	*l.node.D(), l.base = d, base
	return &l.node
}

// HeldLen returns the number of held lists.
//
// HeldLen is for generated parsers; not a stable API.
func (p *Parser) HeldLen() int { return p.held.n }

// DropHeld drops the held lists after the first n, and the values gathered since the first of them
// began.
//
// DropHeld is for generated parsers; not a stable API.
func (p *Parser) DropHeld(n int) {
	if p.held.n > n {
		p.DropKids(p.held.made[n].base)
		p.held.drop(n)
	}
}
