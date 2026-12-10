package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The engine's implementations of the Document operations (document_exec.go, printed from
// internal/ir/code/exec/compose): memo.splice applies an edit at once only to the entries at the edited positions,
// and records it in the log, from which the printed AdvanceEntry applies it to any other entry when a
// lookup finds the entry; doc.move places a reused result under the shift of the edits (shiftResult).

// DocEdit is a Document edit: the positions [start, end) were replaced by end-start+delta
// positions.
type DocEdit struct{ Start, End, Delta int }

// EditMemo applies the edit ed to the memo table t (memo.splice) and returns the log edits with it.
// The result is what a parse reads through AdvanceEntry; the edit charges nothing.
func EditMemo(t *MemoTable, edits []DocEdit, ed DocEdit) []DocEdit {
	edits = append(edits, ed)
	t.Splice(edits)
	return edits
}

// shiftResult brings the positions of the result of the memo entry e, which edits have shifted, up
// to date: it places the node under the entry's shift (record 082), and the entry keeps the shifted
// value, so that a later lookup in the same parse returns the same one. It visits no node of the
// result, so reusing a result after an edit costs one shift object whatever the size of the result.
// Placing the shift is one step of the Document's work, which a parse from scratch does not do; an
// entry without a value has nothing to place.
func (p *Parser) shiftResult(e *MemoEntry) {
	// Only a shifted entry is placed (doc.move), and the edit that shifted it left it a record of edits.
	x := e.x
	if e.Node != nil {
		e.Node = p.shiftStep(e.Node, x.shift)
	}
	x.shift = 0
}

// shiftValue places the value v of a run element under shift, as shiftResult places the result of
// a memo entry, and returns it.
func (p *Parser) shiftValue(v *valueimpl.Node, shift int) *valueimpl.Node {
	if v == nil {
		return nil
	}
	return p.shiftStep(v, int32(shift))
}

// shiftStep places x under the distance d at one step of the Document's work. A poll that stops the
// parse at the step leaves x as it was.
func (p *Parser) shiftStep(x *valueimpl.Node, d int32) *valueimpl.Node {
	defer p.FreeEnd(p.FreeBegin(true))
	p.Spend()
	return p.placeAt(x, d)
}
