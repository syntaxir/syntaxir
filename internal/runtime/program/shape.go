package program

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// SingleMode is how a parser takes the value of an expression where it takes one element: an
// alternative, the operand of ?, a capture or a recovered expression.
type SingleMode uint8

const (
	SingleNone  SingleMode = iota // no value
	SinglePass                    // the one element
	SingleTuple                   // the node of the tuple of the elements
)

// Shaper converts the result of an expression's matcher to the value where it takes one element
// or is a scope.
type Shaper struct {
	Elems  bool // the matcher returns the tuple node of its elements
	Shared bool // the tuple node is the result of a splice rule: a memo entry shares it
	K      int  // the number of valued elements
}

// One returns the one element of the result v. It is not inlined, as a chunked list takes a call
// to read; the engine, which calls it for every expression of its kind, inlines OneFlat and
// calls One only when OneFlat reports a chunked list.
func (s Shaper) One(v *valueimpl.Node) *valueimpl.Node {
	if x, ok := s.OneFlat(v); ok {
		return x
	}
	d := nodes.D(v)
	if d.Len() == 0 {
		return nil
	}
	return d.Elem(0)
}

// OneFlat is One for a v that holds no chunked list: ok is false when v holds one, and One must
// read it.
func (s Shaper) OneFlat(v *valueimpl.Node) (_ *valueimpl.Node, ok bool) {
	if !s.Elems || v == nil {
		return v, true
	}
	elems, ok := nodes.D(v).Flat()
	if !ok {
		return nil, false
	}
	if len(elems) == 0 {
		return nil, true
	}
	return elems[0], true
}
