package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's implementations of the Document operations (document_exec.go, printed from
// internal/ir/code/exec/compose): memo.splice applies an edit at once only to the entries at the edited positions,
// and records it in the log, from which the printed AdvanceEntry applies it to any other entry when a
// lookup finds the entry; doc.move moves the nodes of a reused result in place.

// DocEdit is a Document edit: the positions [start, end) were replaced by end-start+delta
// positions.
type DocEdit struct{ Start, End, Delta int }

// EditMemo applies the edit ed to the memo table t (memo.splice) and returns the log edits with it.
// The result is what a parse reads through AdvanceEntry; the edit charges nothing.
func EditMemo(t *MemoTable, edits []DocEdit, ed DocEdit) []DocEdit {
	edits = append(edits, ed)
	t.Splice(ed.Start, ed.End, ed.Delta, func(e *MemoEntry) bool { return AdvanceEntry(e, edits) })
	return edits
}

// moveResult brings the positions of the result of the memo entry e, which edits have shifted, up
// to date.
//
// Nodes are moved in place rather than copied, so that reusing a result after an edit costs no
// allocation: a node's positions are valid after its first gen edits, and the later ones are
// replayed. No edit falls inside the input a reused result examined, so all the nodes of its tree
// move together, and for a non-empty node each edit either lies before it (the node moves by the
// edit's delta) or not (it stays), which its positions tell wherever the node is shared. An empty
// node at the point of an insertion is ambiguous: it may belong to a result before the insertion
// and to one after it at the same time. Empty nodes are therefore never modified; they are
// copied, moving with the node that contains them (or, at the root, with the memo entry).
func (p *Parser) moveResult(e *MemoEntry) {
	// Moving values is work of the Document that a parse from scratch does not do.
	defer p.FreeEnd(p.FreeBegin(true))
	n := e.Node
	p.moveBase, p.baseShift = e.Gen, int(e.shift)
	e.Gen, e.shift, e.shifted = p.Gen, 0, false
	if n == nil {
		return
	}
	if p.Moved == nil {
		p.Moved = map[*valueimpl.Node]*valueimpl.Node{}
	}
	if nodes.D(n).Start == nodes.D(n).End {
		e.Node = p.MoveEmpty(n, p.baseShift)
	} else if nodes.D(n).Mark < p.Gen {
		p.MoveTree(n, p.ShiftOf(n))
	}
	p.ClearMovementSpend()
}

// ShiftOf returns how far the non-empty node n of the result being moved moves with the edits
// since the generation of n (Data.Mark). The nodes of a result move together. Those that were current when the entry's
// result was last current (gen at most moveBase) move by the entry's shift; others were moved through
// another result since, and the edits after that are replayed once per generation (shifts).
func (p *Parser) ShiftOf(n *valueimpl.Node) int {
	if nodes.D(n).Mark <= p.moveBase {
		return p.baseShift
	}
	if d, ok := p.Shifts[nodes.D(n).Mark]; ok {
		return d
	}
	s := int(nodes.D(n).Start)
	for _, ed := range p.Edits[nodes.D(n).Mark:p.Gen] {
		p.Spend()
		if s >= ed.End {
			s += ed.Delta
		}
	}
	if p.Shifts == nil {
		p.Shifts = map[uint32]int{}
	}
	p.Shifts[nodes.D(n).Mark] = s - int(nodes.D(n).Start)
	return s - int(nodes.D(n).Start)
}

// MoveTree moves the non-empty node n by shift (ShiftOf(n)), and its descendants, in place.
func (p *Parser) MoveTree(n *valueimpl.Node, shift int) {
	p.Spend()
	gen := nodes.D(n).Mark
	nodes.D(n).Start += int32(shift)
	nodes.D(n).End += int32(shift)
	nodes.D(n).Mark = p.Gen
	if elems, ok := nodes.D(n).Flat(); ok {
		for i, c := range elems {
			p.Spend()
			if c != nil && nodes.D(c).Mark < p.Gen {
				elems[i] = p.moveChild(c, gen, shift)
			}
		}
	} else {
		p.moveChunked(n, gen, shift)
	}
	for i := range nodes.D(n).Fields {
		p.Spend()
		if c, ok := nodes.D(n).Fields[i].Value.(*valueimpl.Node); ok && c != nil && nodes.D(c).Mark < p.Gen {
			nodes.D(n).Fields[i].Value = p.moveChild(c, gen, shift)
		}
	}
}

// moveChunked moves the elements of the chunked list n, as MoveTree moves those of a flat one. A
// chunked list shares its chunks with the lists of earlier parses, which keep them: an element
// that moves as a copy takes a new path to it. It is a function of its own so that the loop over
// the list's iterator, whose body captures gen and shift, keeps them out of the registers of MoveTree.
func (p *Parser) moveChunked(n *valueimpl.Node, gen uint32, shift int) {
	list := nodes.D(n).Chunked()
	// Moved lists place no entry at a distance: moving replaces shifting until shifts take over.
	for i, r := range list.All() {
		p.Spend()
		if c := r.Node; c != nil && nodes.D(c).Mark < p.Gen {
			if m := p.moveChild(c, gen, shift); m != c {
				list = list.With(i, m, p.shift)
			}
		}
	}
	nodes.D(n).SetChunked(list)
}

// moveChild moves the descendant c of a node of generation gen that moved by shift, and returns
// it or its copy.
func (p *Parser) moveChild(c *valueimpl.Node, gen uint32, shift int) *valueimpl.Node {
	if d := nodes.D(c); d.Start != d.End {
		if d.Mark != gen {
			shift = p.ShiftOf(c)
		}
		if elems, flat := d.Flat(); flat && len(elems) == 0 && len(d.Fields) == 0 {
			// A leaf has nothing below it to move; this is MoveTree without its call.
			p.Spend()
			d.Start += int32(shift)
			d.End += int32(shift)
			d.Mark = p.Gen
			return c
		}
		p.MoveTree(c, shift)
		return c
	}
	// An empty node is not modified after it is made, so its positions are valid where its
	// parent's were, and it moves with its parent.
	if shift == 0 {
		return c
	}
	return p.MoveEmpty(c, shift)
}

// MoveEmpty returns a copy of the empty node n moved by shift. Its descendants move with it: empty
// ones are copied the same way, and non-empty ones (captured in a lookahead) are moved in place.
// Copies made in the same moveResult are shared.
func (p *Parser) MoveEmpty(n *valueimpl.Node, shift int) *valueimpl.Node {
	p.Spend()
	if c, ok := p.Moved[n]; ok {
		return c
	}
	c := p.NewNode(*nodes.D(n))
	nodes.D(c).Start += int32(shift)
	nodes.D(c).End += int32(shift)
	p.Moved[n] = c
	// A flat list is walked by index: ranging over All would allocate its closure and the loop body
	// for each node moved, and the tree of a chunked list is walked in one pass by All.
	if elems, ok := nodes.D(n).Flat(); ok {
		if elems != nil {
			moved := p.Nodes(len(elems))
			for i, k := range elems {
				p.Spend()
				moved[i] = p.moveDescendant(k, nodes.D(n).Mark, shift)
			}
			nodes.D(c).SetElems(moved)
		}
	} else {
		moved := p.Nodes(nodes.D(n).Len())
		for i, k := range nodes.D(n).All() {
			p.Spend()
			moved[i] = p.moveDescendant(k.Node, nodes.D(n).Mark, shift)
		}
		nodes.D(c).SetChunked(valueimpl.NewChunked(moved))
	}
	if nodes.D(n).Fields != nil {
		nodes.D(c).Fields = p.fields(len(nodes.D(n).Fields))[:len(nodes.D(n).Fields)]
		for i, f := range nodes.D(n).Fields {
			p.Spend()
			if vn, ok := f.Value.(*valueimpl.Node); ok {
				f.Value = p.moveDescendant(vn, nodes.D(n).Mark, shift)
			}
			nodes.D(c).Fields[i] = f
		}
	}
	return c
}

// moveDescendant moves the descendant c of an empty node of generation gen that moved by shift.
func (p *Parser) moveDescendant(c *valueimpl.Node, gen uint32, shift int) *valueimpl.Node {
	switch {
	case c == nil:
		return nil
	case nodes.D(c).Start == nodes.D(c).End:
		return p.MoveEmpty(c, shift)
	case nodes.D(c).Mark < p.Gen:
		return p.moveChild(c, gen, shift)
	}
	return c
}

// moveValue moves the nodes of the value v of an element recorded in the generation base by
// shift, as moveResult moves the result of a memo entry, and returns it or its copy.
func (p *Parser) moveValue(v *valueimpl.Node, shift int, base uint32) *valueimpl.Node {
	defer p.FreeEnd(p.FreeBegin(true))
	if v == nil {
		return nil
	}
	if p.Moved == nil {
		p.Moved = map[*valueimpl.Node]*valueimpl.Node{}
	}
	p.moveBase, p.baseShift = base, shift
	if nodes.D(v).Start == nodes.D(v).End {
		v = p.MoveEmpty(v, shift)
	} else if nodes.D(v).Mark < p.Gen {
		p.MoveTree(v, p.ShiftOf(v))
	}
	p.ClearMovementSpend()
	return v
}
