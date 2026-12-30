package state

import "syntaxir.dev/sxir/internal/ir/code"

// memoBox is the handle of a memo entry in the conformance suites, which compare handles: one box for
// each cell of the table, whatever names the entry (memoHit), at the position where a store or a lookup
// found the entry last. The handle of a draft is the draft itself.
type memoBox[V comparable] struct {
	e memoHit[V]
	// from is the draft that the entry holds.
	from *memoDraft[V]
}

// memoBoxes are the boxes of the entries of a table.
type memoBoxes[V comparable] map[*memoCell]*memoBox[V]

// box returns the handle of e, nil for none.
func (m memoBoxes[V]) box(e memoHit[V]) *memoBox[V] {
	if !e.found() {
		return nil
	}
	b := m[e.c]
	if b == nil {
		b = &memoBox[V]{}
		m[e.c] = b
	}
	b.e = e
	return b
}

// stored records that the store of d left e under its key. An entry that d replaced may keep its cell, but
// it has another handle from then on, as in the model.
func (m memoBoxes[V]) stored(d *memoDraft[V], e memoHit[V]) {
	if !e.found() || d.ref&memoSilent != 0 && !e.silent() {
		return // nothing took d
	}
	delete(m, e.c)
	m.box(e).from = d
}

// memoEntryOp runs an operation on a memo entry that is a method of memoHit, or one on a draft that is a
// method of memoDraft, and reports false for any other.
func memoEntryOp[V comparable](o *code.Op, args []any) ([]any, bool) {
	if len(args) == 0 {
		return nil, false
	}
	if d, ok := args[0].(*memoDraft[V]); ok {
		switch o.Name {
		case "memo.examine":
			d.examine(args[1].(bool), int(args[2].(int64)))
			return nil, true
		case "memo.pin":
			d.pin()
			return nil, true
		}
		return nil, false
	}
	b, ok := args[0].(*memoBox[V])
	if !ok {
		return nil, false
	}
	e := b.e
	switch o.Name {
	case "memo.ok":
		return []any{e.ok()}, true
	case "memo.end":
		return []any{int64(e.end())}, true
	case "memo.silent":
		return []any{e.silent()}, true
	case "memo.examined":
		return []any{int64(e.examined())}, true
	case "memo.before":
		return []any{e.before()}, true
	}
	return nil, false
}

// documentMemo moves the slots of t to those of the table of a Document (docSlots): a case that edits the
// text becomes a Document at its first edit, and the others run on the slots of a parse from scratch.
func documentMemo[V comparable](t *memoTable[V]) {
	if t.doc != nil {
		return
	}
	d := &docSlots[uint64]{}
	for i, link := range t.slots {
		if link != 0 {
			*d.need(t.base+i, t.base+len(t.slots)) = link
		}
	}
	t.slots, t.doc, t.base, t.slotBytes = nil, d, 0, 0
}
