package state

import (
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The loop of a repetition that a stack-held slot captures (core.HeldSlots) leaves its elements on
// KidStack, and the slot holds a held list: a list node of the parser's own whose elements are that
// part of the stack. The action of the rule reads it as any other list. The one read of such a slot
// takes the elements in order and keeps neither the node nor the slice, so no value, memo entry,
// record or event holds them.
//
// The held lists are a stack beside KidStack, in the order in which their elements lie on it. The call
// of a rule drops those held since it began when it ends (InvokeEnd), and a backtracking point those
// held since its mark, so both stacks are as they were before. Both keep the number of lists rather
// than the height of KidStack, which an empty list does not change. A recursive rule holds a node for
// each of its slots at each depth of nesting: a call takes the nodes above those of its callers, which
// are in use, and the next call at that depth takes the same nodes again. When KidStack moves to a
// larger array while a list is held, the list reads the array that it was made on, which nothing
// writes any more, until it is dropped.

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
		if FramePoison {
			poisonHeld(h.made[i])
			h.made[i] = new(heldList)
			continue
		}
		*h.made[i] = heldList{}
	}
	h.n = min(h.n, n)
}

// HoldKids is flow.holdKids: it returns the list from start to the position of the values gathered
// above base, and leaves them on the stack as the elements of a held list. A node holds
// its elements without a capacity, so an append to the slice that a reader takes copies them and does
// not write over the stack. The node is not the value of the rule, so it has no mark own.
func (p *Parser) HoldKids(start, base int) *valueimpl.Node {
	h := &p.held
	if h.n == len(h.made) {
		h.made = append(h.made, new(heldList))
	}
	l := h.made[h.n]
	h.n++
	d := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0)
	d.InitElems(p.KidStack[base:])
	*nodes.D(&l.node), l.base = d, base
	return &l.node
}

// HeldLen is flow.heldLen: it returns the number of held lists.
func (p *Parser) HeldLen() int { return p.held.n }

// DropHeld is flow.dropHeld: it drops the held lists after the first n, and the values gathered since
// the first of them began.
func (p *Parser) DropHeld(n int) {
	if p.held.n > n {
		p.TruncateKids(p.held.made[n].base)
		p.held.drop(n)
	}
}
