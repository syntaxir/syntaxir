package state

import (
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's implementations of the Document operations (document_exec.go, printed from
// internal/ir/code/exec/compose): memo.splice applies an edit at once only to the entries at the edited positions,
// and records it in the log, from which the printed AdvanceEntry applies it to any other entry when a
// lookup finds the entry; doc.move places a reused result under the shift of the edits (shiftResult).

// DocEdit is a Document edit: the positions [start, end) were replaced by end-start+delta
// positions.
type DocEdit struct{ Start, End, Delta int }

// MaxDocumentEdits is the number of edits that the log of a Document holds at most
// (exec.MaxDocumentEdits): the edit that finds it full drops the memo and the run records and empties the
// log instead of adding to it, which bounds the levels of its index (editIndexDepth).
const MaxDocumentEdits = 1 << 16

// EditLog is the log of the edits of a Document since its memo was last dropped, as the memo reads it:
// the number of the edits, the last of them, which the runs read, and the composed shift index of all of
// them (edit_index.go), through which a lookup applies to an entry the edits it does not account for.
type EditLog struct {
	n    int
	last DocEdit
	ix   editIndex
}

// Len returns the number of edits of the log; 0 for a nil log.
func (l *EditLog) Len() int {
	if l == nil {
		return 0
	}
	return l.n
}

// Last returns the last edit of the log, which must have one.
func (l *EditLog) Last() DocEdit { return l.last }

// Bytes returns the bytes that the log holds, which a Document counts in its memory.
func (l *EditLog) Bytes() uint64 {
	if l == nil {
		return 0
	}
	return uint64(unsafe.Sizeof(*l)) + l.ix.bytes()
}

// add appends the edit ed to the log.
func (l *EditLog) add(ed DocEdit) {
	l.n++
	l.last = ed
	l.ix.add(uint32(l.n), ed.Start, ed.End, ed.Delta, ed.Delta != 0)
}

// Left reports whether an edit after the first applied that changed the length of the text lies before
// an entry at pos that no edit since decided at once (edit.left); false for a nil log.
func (l *EditLog) Left(applied, pos int) bool { return l != nil && l.ix.left(uint32(applied), pos) }

// AnyLeft reports whether an edit after the first applied, of any length, lies before an entry at pos
// that no edit since decided at once (edit.anyLeft); false for a nil log.
func (l *EditLog) AnyLeft(applied, pos int) bool {
	return l != nil && l.ix.anyLeft(uint32(applied), pos)
}

// Next returns the least start, as the later edits moved it, of the edits after the first applied that
// lie after an entry at pos that no edit since decided at once, or -1 (edit.next); -1 for a nil log.
func (l *EditLog) Next(applied, pos int) int {
	if l == nil {
		return -1
	}
	return l.ix.next(uint32(applied), pos)
}

// EditMemo applies the edit ed to the memo table t (memo.splice) and adds it to the log, which it
// returns, allocating it if it is nil. The edit charges nothing.
func EditMemo(t *MemoTable, log *EditLog, ed DocEdit) *EditLog {
	if log == nil {
		log = &EditLog{}
	}
	t.Splice(log, ed)
	log.add(ed)
	return log
}

// applyEdit applies to the entry e, which accounts for the edits before ed, the edit ed, the next of the
// log, which makes gen edits, and reports whether e is still valid: it stays if it examined only input
// before ed, moves by its change in length if it examined only input after it and moves with the input
// or the edit kept the length of the text, and is invalid otherwise, the rule of "Entries under edits"
// in spec/runtime/documents.md that memoAdvance applies for every edit.
func applyEdit(t *MemoTable, e *MemoEntry, ed DocEdit, gen int) bool {
	switch {
	case int(e.Examined) <= ed.Start:
	case int(e.From) >= ed.End && !e.recovered() && (ed.Delta == 0 || !e.Positional):
		e.End += int32(ed.Delta)
		e.From += int32(ed.Delta)
		e.Examined = uint32(int(e.Examined) + ed.Delta)
		e.Far += int32(ed.Delta)
		e.ext(t).shift += int32(ed.Delta)
	default:
		return false
	}
	e.ext(t).vgen = uint32(gen)
	return true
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
