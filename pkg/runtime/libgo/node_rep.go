package libgo

import (
	"iter"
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

// ElemNode returns the value of the element i of the list or tuple that the slot value n
// denotes: the element's node at n's distance plus the one its list places it at, which is the
// node itself at distance 0 and otherwise a shift object of it.
//
// ElemNode is for generated parsers; not a stable API.
func ElemNode(n *valueimpl.Node, i int) *valueimpl.Node {
	t, d := valueimpl.Follow(n, 0)
	x, xd := D(t).Elem(i)
	return valueimpl.ShiftHeap(x, d+xd)
}

// NodeElems yields the elements of the list or tuple that the slot value n denotes in order, each
// as ElemNode returns it.
//
// NodeElems is for generated parsers; not a stable API.
func NodeElems(n *valueimpl.Node) iter.Seq2[int, *valueimpl.Node] {
	return func(yield func(int, *valueimpl.Node) bool) {
		t, d := valueimpl.Follow(n, 0)
		for i, r := range D(t).All() {
			if !yield(i, valueimpl.ShiftHeap(r.Node, d+r.Dist)) {
				return
			}
		}
	}
}

// KindOfNode returns the kind of the node that the slot value n denotes: its target's, when n is a
// shift object.
//
// KindOfNode is for generated parsers; not a stable API.
func KindOfNode(n *valueimpl.Node) *valueimpl.Kind { return D(valueimpl.Target(n)).Kind() }

// NodeRef is the identity of a value: the stored node and the distance it stands at (record 082).
//
// NodeRef is for generated parsers; not a stable API.
type NodeRef = valueimpl.Ref[valueimpl.Node]

// RefOf returns the identity of the slot value n, which two slots that hold the same stored node
// at the same distance share, whether either holds a shift object of it.
//
// RefOf is for generated parsers; not a stable API.
func RefOf(n *valueimpl.Node) NodeRef {
	t, d := valueimpl.Follow(n, 0)
	return NodeRef{Node: t, Dist: d}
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

// FlagTerminal and FlagOwn are the flags that generated parsers pass to NewTerminal and NewBranch: FlagOwn
// marks the value of a rule or operand line, which its end names or converts in place
// (valueimpl.Data.Fresh).
//
// FlagTerminal and FlagOwn are for generated parsers; not a stable API.
const (
	FlagTerminal = valueimpl.FlagTerminal
	FlagOwn      = valueimpl.FlagFresh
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
	return valueimpl.ShapeOfKind(D(n).Kind(), D(n).Terminal())
}
