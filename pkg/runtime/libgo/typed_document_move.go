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
// the sharing of the values that a parse moves: a value that the parse reaches twice, within one
// reused value or through two of them, is copied once, also where it is reached in its own form and
// in its public form (a *TMatch in a list and its published node in a struct field), as a Node Document moves
// a shared node once. Every move of one value in a parse has the same shift: the results that share
// it lie around it, between the same edits. Moving a value is work of the Document that a parse from
// scratch does not do, and counts no unit.

// TMove is the moves of the values of a typed Document parse, each by its Shift. The values of the
// typed library move here; the struct values of a grammar move in its TMover, which calls back for
// the values that they hold. Both keep the copies that the parse made until it ends.
//
// TMove is for generated parsers; not a stable API.
type TMove struct {
	Shift   int
	p       *TParser
	matches map[*TMatch]*TMatch
	pubs    map[*TNode[string]]*TNode[string]
	errors  map[*TErrorValue]*TError
	missing map[*TMissingValue]*TMissing
	seqs    map[*TSeq]*TSeq
	// pending are the tuples and lists whose copies wait for their elements and fields, and active
	// tells that a move is under way, which fills them before it returns: a value nested to any depth
	// moves on this stack, not on the goroutine's.
	pending []seqMove
	active  bool
}

// seqMove is a tuple or list from and its copy to, which waits for its elements and fields.
type seqMove struct{ from, to *TSeq }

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
// holds no position: the copy that the parse made of v before, if it did.
func (p *TParser) tmove(v any, shift int) any {
	if shift == 0 || basicValue(v) {
		return v
	}
	m := &p.move
	m.p, m.Shift = p, shift
	return m.Value(v)
}

// typedMove makes the value of the memo entry e valid at its position after edits moved it
// (memo.advance): the entry takes the moved copy of its value (TMove). It reports true, as every value
// of the typed library moves.
func (p *TParser) typedMove(e *tmemoEntry) bool {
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
	if m.active {
		// A move under way, which called back from the struct values of the grammar (TMover), fills
		// the copies that this one leaves pending.
		return m.value(v)
	}
	m.active = true
	defer func() { m.active = false; m.pending = m.pending[:0] }()
	out := m.value(v)
	for len(m.pending) > 0 {
		last := len(m.pending) - 1
		s := m.pending[last]
		m.pending = m.pending[:last]
		m.fill(s.from, s.to)
	}
	return out
}

// value returns the moved copy of v, whose tuples and lists may wait in pending for their elements.
func (m *TMove) value(v any) any {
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

// match returns the moved copy of the match cell x, made once in the parse. The copy links to the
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

// pubOf returns the moved copy of the published string node n, made once in the parse from the
// storage of the parse's published nodes (TPubStore).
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

// seq returns the moved copy of the tuple or list x, made once in the parse, whose elements and fields
// the move fills from pending before it returns (fill).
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
	if x.Kids != nil || x.fields != nil {
		m.pending = append(m.pending, seqMove{x, c})
	}
	return c
}

// fill gives the copy c of the tuple or list x the moved copies of x's elements and fields.
func (m *TMove) fill(x, c *TSeq) {
	if x.Kids != nil {
		c.Kids = m.p.NewVals(len(x.Kids))
		for i, k := range x.Kids {
			c.Kids[i] = m.value(k)
		}
	}
	if x.fields != nil {
		c.fields = m.p.tfields(len(x.fields))
		for _, f := range x.fields {
			c.fields = append(c.fields, tfield{f.name, m.value(f.val)})
		}
	}
}
