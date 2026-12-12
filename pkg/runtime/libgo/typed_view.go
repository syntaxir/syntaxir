package libgo

import (
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The reads of the typed views that a parser generated with -types and -document declares (record
// 082, Typed Values): a view holds one Node handle, and reads the value of its type from it with the
// mapping of the Node-to-typed converter, one field or element at a time and without allocating.

// ViewIs reports whether n is a node of the type typ (Node.Type).
//
// ViewIs is for generated parsers; not a stable API.
func ViewIs(n sxirvalue.Node, typ string) bool { return n.IsValid() && n.Type() == typ }

// ViewIsString reports whether n is a string node, also one of a named node type, as the converter
// of a TNode[string] decides it.
//
// ViewIsString is for generated parsers; not a stable API.
func ViewIsString(n sxirvalue.Node) bool {
	if !n.IsValid() || n.Kind() == sxirvalue.KindValue {
		return false
	}
	p, _ := sxirvalue.StoredOf(n)
	return KindOfNode(p).Base == BaseString
}

// ViewScalar returns the scalar of type T that n holds, a scalar in a field or a value node, and the
// zero value for any other n, as the converter reads an int, a string or a bool.
//
// ViewScalar is for generated parsers; not a stable API.
func ViewScalar[T int | string | bool](n sxirvalue.Node) T {
	if !n.IsValid() || n.Kind() != sxirvalue.KindValue {
		var zero T
		return zero
	}
	x, _ := n.Value().(T)
	return x
}

// ViewOptScalar returns the scalar of type T that n holds and true, or false where n is the zero
// Node: an optional scalar that is absent.
//
// ViewOptScalar is for generated parsers; not a stable API.
func ViewOptScalar[T int | string | bool](n sxirvalue.Node) (T, bool) {
	if !n.IsValid() {
		var zero T
		return zero, false
	}
	return ViewScalar[T](n), true
}

// ViewKid returns the element i of the tuple n, and the zero Node if it has none, as the converter
// reads the elements of a tuple.
//
// ViewKid is for generated parsers; not a stable API.
func ViewKid(n sxirvalue.Node, i int) sxirvalue.Node {
	if !n.IsValid() || i >= n.Len() {
		return sxirvalue.Node{}
	}
	return n.Elem(i)
}

// ViewText returns the string in the field name of the node n, which the converter reads for the
// messages of error and missing values; n must be valid.
//
// ViewText is for generated parsers; not a stable API.
func ViewText(n sxirvalue.Node, name string) string {
	p, _ := sxirvalue.StoredOf(n)
	s, _ := RawField(p, name).(string)
	return s
}

// ViewSlot returns a slot value that denotes the node n, which the converter takes: the stored node,
// or a shift object of it at the distance of n.
//
// ViewSlot is for generated parsers; not a stable API.
func ViewSlot(n sxirvalue.Node) *StoredNode {
	p, d := sxirvalue.StoredOf(n)
	return valueimpl.ShiftHeap(p, d)
}
