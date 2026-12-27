package libgo

import (
	"fmt"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// Moving the values of a typed Document (spec/runtime/documents.md, "Reuse Model"). A typed Document
// parse reuses a memo entry or a run element after edits moved it, as a Node parse does: the
// positions of its value then move by the shift of the edits. The values of a typed Document are
// write-once, since results published earlier share them (TypedDocumentParse), so a move copies the
// value with its positions moved, and the entry or the element keeps the copy. The copies preserve
// the sharing of the values that a parse moves: a value that the parse reaches twice at one shift,
// within one reused value or through two of them, is copied once, also where it is reached in its own
// form and in its public form (a *TMatch in a list and its published node in a struct field), as a
// Node Document moves a shared node once. A value can have two shifts in one parse, and then has a copy
// for each: an empty value at the point of an insertion belongs to the result that ends there, which
// stays before the inserted text, and to the result that starts there, which moves behind it. A parse
// from scratch makes two values there too. Moving a value is work of the Document that a parse from
// scratch does not do, and counts no unit.

// TMove is the moves of the values of a typed Document parse, each by its Shift. The values of the
// typed library move here; the struct values of a grammar move in its TMover, which calls back for
// the values that they hold. Both keep the copies that the parse made until it ends, apart for each
// shift: a value has at most one copy at each. The tables of the copies count toward the memory of the
// parse (tableBytes, TCopyTableBytes).
//
// TMove is for generated parsers; not a stable API.
type TMove struct {
	Shift int
	p     *TParser
	tmoveCopies
	// others holds the copies of the shifts of the parse other than Shift, nil while it has one.
	others map[int]tmoveCopies
	// otherTables is the bytes of the tables of others, but those of Shift.
	otherTables uint64
}

// tmoveCopies are the copies that a parse made of values at one shift, by value.
type tmoveCopies struct {
	matches map[*TMatch]*TMatch
	pubs    map[*TNode[string]]*TNode[string]
	errors  map[*TErrorValue]*TError
	missing map[*TMissingValue]*TMissing
	seqs    map[*TSeq]*TSeq
}

// tableBytes returns the bytes of the tables of the copies that the parse made at every shift, which
// the memory count holds beside the copies themselves.
func (m *TMove) tableBytes() uint64 { return m.tmoveCopies.tableBytes() + m.otherTables }

// tableBytes returns the bytes of the tables c.
func (c *tmoveCopies) tableBytes() uint64 {
	return TCopyTableBytes(c.matches) + TCopyTableBytes(c.pubs) + TCopyTableBytes(c.seqs) +
		uint64(len(c.errors)+len(c.missing))*2*ptrBytes
}

// TCopyTableBytes returns the bytes of the table t from values to their copies: its keys and values.
//
// TCopyTableBytes is for generated parsers; not a stable API.
func TCopyTableBytes[T any](t map[*T]*T) uint64 { return uint64(len(t)) * 2 * ptrBytes }

// TMover copies the struct values of a grammar for a move (the generated typedDocumentMove).
//
// TMover is for generated parsers; not a stable API.
type TMover interface {
	// TMoveStruct returns the copy of the struct value v that the move m makes.
	TMoveStruct(m *TMove, v TVal) TVal
	// TMoveForget forgets the copies of the parse that ends.
	TMoveForget()
}

// tmove returns the copy of the value v with its positions moved by shift, or v if shift is 0 or v
// holds no position: the copy that the parse made of v at that shift before, if it did.
func (p *TParser) tmove(v any, shift int) any {
	if shift == 0 || basicValue(v) {
		return v
	}
	m := &p.move
	m.p = p
	m.turn(shift)
	return m.Value(v)
}

// turn makes shift the shift of the moves that follow, with the copies that the parse made at it.
func (m *TMove) turn(shift int) {
	if m.Shift != 0 && m.Shift != shift {
		if m.others == nil {
			m.others = map[int]tmoveCopies{}
		}
		m.otherTables += m.tmoveCopies.tableBytes()
		m.others[m.Shift] = m.tmoveCopies
		m.tmoveCopies = m.others[shift]
		m.otherTables -= m.tmoveCopies.tableBytes()
	}
	m.Shift = shift
}

// typedMove makes the value of the memo entry e valid at its position after edits moved it
// (memo.advance): the entry takes the moved copy of its value (TMove). Every value of the
// typed library moves: it reports false, and moves nothing, only for an entry that the top call does
// not reuse (evaluatesTop).
func (p *TParser) typedMove(e *tmemoEntry) bool {
	if p.evaluatesTop(e.rule, e.ok, e.end) {
		return false
	}
	if s := e.shift(); s != 0 {
		e.val = p.tmove(e.val, int(s))
		e.x.shift = 0
	}
	return true
}

// Span returns the range s moved.
//
// Span is for generated parsers; not a stable API.
func (m *TMove) Span(s sxirinput.Span) sxirinput.Span {
	return sxirinput.Span{Start: s.Start + int32(m.Shift), End: s.End + int32(m.Shift)}
}

// Spans returns a copy of the ranges s moved, nil for nil.
//
// Spans is for generated parsers; not a stable API.
func (m *TMove) Spans(s []sxirinput.Span) []sxirinput.Span {
	if s == nil {
		return nil
	}
	out := make([]sxirinput.Span, len(s))
	for i, x := range s {
		out[i] = m.Span(x)
	}
	return out
}

// Value returns the moved copy of the value v of the typed library.
//
// Value is for generated parsers; not a stable API.
func (m *TMove) Value(v any) any {
	switch x := v.(type) {
	case *TMatch:
		return m.match(x)
	case *TMatchV:
		return x // holds no position
	case *TError:
		return m.error(x)
	case *TMissing:
		return m.missingValue(x)
	case *TSeq:
		return m.seq(x)
	case TVal:
		if x.TStruct() && m.p.mover != nil {
			return m.p.mover.TMoveStruct(m, x)
		}
	}
	if basicValue(v) {
		return v
	}
	panic(fmt.Sprintf("internal error: a typed Document cannot move a value of type %T", v))
}

// match returns the moved copy of the match cell x, made once in the parse at each shift. The copy links to the
// moved copy of x's published node (pubOf), so a node that a cell and a struct value share stays one
// node after the move.
func (m *TMove) match(x *TMatch) *TMatch {
	if c, ok := m.matches[x]; ok {
		return c
	}
	start, end := x.TSpan()
	c := m.p.newMatchAt(start+m.Shift, end+m.Shift, x.Value, x.fresh)
	c.Nt = x.Nt
	if x.pub != nil {
		c.pub = m.pubOf(x.pub)
	}
	if m.matches == nil {
		m.matches = map[*TMatch]*TMatch{}
	}
	m.matches[x] = c
	return c
}

// pubOf returns the moved copy of the published string node n, made once in the parse at each
// shift from the storage of the parse's published nodes (TPubStore).
func (m *TMove) pubOf(n *TNode[string]) *TNode[string] {
	if c, ok := m.pubs[n]; ok {
		return c
	}
	var c *TNode[string]
	if s, ok := m.p.Ext.(TPubStore); ok {
		c = s.TAllocMatch()
	} else {
		c = new(TNode[string])
	}
	*c = TNode[string]{n.Value, m.Span(n.Span)}
	if m.pubs == nil {
		m.pubs = map[*TNode[string]]*TNode[string]{}
	}
	m.pubs[n] = c
	return c
}

// TMoveMatch returns the moved copy of the public form n of a string node (nil for nil): the moved copy
// of the published node (pubOf), seen as an N. N has the layout of TNode[string]: it is the types
// package's TNode[string] or a named node type of string nodes (see TMatchAs).
//
// TMoveMatch is for generated parsers; not a stable API.
func TMoveMatch[N any](m *TMove, n *N) *N {
	if n == nil {
		return nil
	}
	return (*N)(unsafe.Pointer(m.pubOf((*TNode[string])(unsafe.Pointer(n)))))
}

// TMoveMatchV is TMoveMatch for a parser whose string nodes hold no range (TMatchV): the node does not
// move, so its move is itself.
//
// TMoveMatchV is for generated parsers; not a stable API.
func TMoveMatchV[N any](m *TMove, n *N) *N { return n }

func (m *TMove) error(x *TError) *TError {
	c := m.errorOf(&x.TErrorValue)
	c.fresh = x.fresh
	return c
}

func (m *TMove) errorOf(e *TErrorValue) *TError {
	if c, ok := m.errors[e]; ok {
		return c
	}
	c := &TError{TErrorValue: TErrorValue{Span: m.Span(e.Span), Message: e.Message}}
	if m.errors == nil {
		m.errors = map[*TErrorValue]*TError{}
	}
	m.errors[e] = c
	return c
}

// TMoveError returns the moved copy of the public form e of an error value (nil for nil), whose type E,
// the types package's Error, has the layout of TErrorValue.
//
// TMoveError is for generated parsers; not a stable API.
func TMoveError[E any](m *TMove, e *E) *E {
	if e == nil {
		return nil
	}
	return (*E)(unsafe.Pointer(&m.errorOf((*TErrorValue)(unsafe.Pointer(e))).TErrorValue))
}

func (m *TMove) missingValue(x *TMissing) *TMissing {
	c := m.missingOf(&x.TMissingValue)
	c.fresh = x.fresh
	return c
}

func (m *TMove) missingOf(v *TMissingValue) *TMissing {
	if c, ok := m.missing[v]; ok {
		return c
	}
	c := &TMissing{TMissingValue: TMissingValue{Span: m.Span(v.Span), Expected: v.Expected, Message: v.Message}}
	if m.missing == nil {
		m.missing = map[*TMissingValue]*TMissing{}
	}
	m.missing[v] = c
	return c
}

// TMoveMissing returns the moved copy of the public form v of a missing value (nil for nil), whose
// type M, the types package's Missing, has the layout of TMissingValue.
//
// TMoveMissing is for generated parsers; not a stable API.
func TMoveMissing[M any](m *TMove, v *M) *M {
	if v == nil {
		return nil
	}
	return (*M)(unsafe.Pointer(&m.missingOf((*TMissingValue)(unsafe.Pointer(v))).TMissingValue))
}

// seq returns the moved copy of the tuple or list x, with its elements and fields moved.
func (m *TMove) seq(x *TSeq) *TSeq {
	if c, ok := m.seqs[x]; ok {
		return c
	}
	c := m.p.newNodeAt(x.Typ, int(x.Start)+m.Shift, int(x.End)+m.Shift, nil)
	c.fresh, c.nt = x.fresh, x.nt
	if m.seqs == nil {
		m.seqs = map[*TSeq]*TSeq{}
	}
	m.seqs[x] = c
	if x.Kids != nil {
		c.Kids = m.p.NewVals(len(x.Kids))
		for i, k := range x.Kids {
			c.Kids[i] = m.Value(k)
		}
	}
	if x.fields != nil {
		c.fields = m.p.tfields(len(x.fields))
		for _, f := range x.fields {
			c.fields = append(c.fields, tfield{f.name, m.Value(f.val)})
		}
	}
	return c
}
