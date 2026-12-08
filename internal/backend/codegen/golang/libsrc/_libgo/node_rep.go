package libgo

import (
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// StoredNode is a stored node, which a parse builds and holds; programs read it through the
// value.Node handle.
//
// StoredNode is for generated parsers; not a stable API.
type StoredNode = valueimpl.Node

// Data is the representation of a stored node, which the library builds and reads nodes through.
//
// Data is for generated parsers; not a stable API.
type Data = valueimpl.Data[valueimpl.Node]

// D returns the representation of the stored node n. A stored node holds a Data as its only
// field, so the conversion is free.
//
// D is for generated parsers; not a stable API.
func D(n *valueimpl.Node) *Data { return (*Data)(unsafe.Pointer(n)) }

// RefNode returns the value of the element r of a list: its node at its distance, which is the
// node itself at distance 0 and otherwise a shift object of it.
//
// RefNode is for generated parsers; not a stable API.
func RefNode(r valueimpl.Ref[valueimpl.Node]) *valueimpl.Node {
	return valueimpl.ShiftHeap(r.Node, r.Dist)
}

// ElemNode returns the value of the element i of the list or tuple d, as RefNode does.
//
// ElemNode is for generated parsers; not a stable API.
func ElemNode(d *Data, i int) *valueimpl.Node {
	return valueimpl.ShiftHeap(d.Elem(i))
}

// nodeOf returns the node whose representation is d.
func nodeOfData(d *Data) *valueimpl.Node { return (*valueimpl.Node)(unsafe.Pointer(d)) }

// The kinds of the reserved types without a rule that generated parsers name.
//
// MatchKind, SeqKind and ListKind are for generated parsers; not a stable API.
var (
	MatchKind = valueimpl.MatchKind
	SeqKind   = valueimpl.SeqKind
	ListKind  = valueimpl.ListKind
)

// TypeTupleValue and TypeListValue are the type names of tuple and list values.
//
// TypeTupleValue and TypeListValue are for generated parsers; not a stable API.
const (
	TypeTupleValue = valueimpl.TypeTupleValue
	TypeListValue  = valueimpl.TypeListValue
)

// BaseString is the base (valueimpl.Kind.Base) of string nodes.
//
// BaseString is for generated parsers; not a stable API.
const BaseString = valueimpl.BaseString

// baseKinds are the kinds without a rule of the bases a named node type converts.
var baseKinds = [...]*valueimpl.Kind{valueimpl.BaseString: valueimpl.MatchKind, valueimpl.BaseTuple: valueimpl.SeqKind, valueimpl.BaseList: valueimpl.ListKind}

// shape returns what the node n stands for in the value model.
func shape(n *valueimpl.Node) valueimpl.Shape {
	n = valueimpl.Target(n)
	return valueimpl.ShapeOfKind(D(n).Kind, D(n).Terminal)
}
