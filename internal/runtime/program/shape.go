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
	Own    bool // a tuple node made for the value is the value of the rule or operand line (core.Attrs.Own)
	K      int  // the number of valued elements
}

// One returns the one element of the result v, which shift places at the distance of its entry in a
// chunked list plus the distance of v. It is not inlined, as a chunked list takes a call to read;
// the engine, which calls it for every expression of its kind, inlines OneFlat and calls One only
// when OneFlat reports a chunked list or a shift object.
func (s Shaper) One(v *valueimpl.Node, shift valueimpl.Shifter[valueimpl.Node]) *valueimpl.Node {
	if x, ok := s.OneFlat(v); ok {
		return x
	}
	t, dist := valueimpl.Follow(v, 0)
	d := nodes.D(t)
	if d.Len() == 0 {
		return nil
	}
	x, xd := d.Elem(0)
	return shift(x, xd+dist)
}

// OneFlat is One for a v that holds its flat elements in itself, or none and is no shift object:
// ok is false otherwise, and One must read it.
func (s Shaper) OneFlat(v *valueimpl.Node) (_ *valueimpl.Node, ok bool) {
	if !s.Elems || v == nil {
		return v, true
	}
	return nodes.D(v).First()
}
