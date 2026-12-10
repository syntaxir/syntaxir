// Package nodes gives the engine access to the representation of value.Node: the parsers, the
// Document, the compiler and the structural query build and read nodes through D. It also holds
// the node helpers that only the engine needs.
package nodes

import (
	"slices"
	"strings"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Data is the representation of a value.Node.
type Data = valueimpl.Data[valueimpl.Node]

// D returns the representation of n. A value.Node holds its representation as its only field.
func D(n *valueimpl.Node) *Data { return (*Data)(unsafe.Pointer(n)) }

// Of returns the node with the representation d.
func Of(d Data) valueimpl.Node { return *(*valueimpl.Node)(unsafe.Pointer(&d)) }

// Ptr returns a new node with the representation d.
func Ptr(d Data) *valueimpl.Node {
	n := new(valueimpl.Node)
	*D(n) = d
	return n
}

// IsNode reports whether n is a node of the value model (a string node, a tuple or list node, a
// node of a named node type, or an error value) rather than a struct, a box or a list or tuple
// value.
func IsNode(n *valueimpl.Node) bool {
	n = valueimpl.Target(n)
	if k := D(n).Kind(); k != nil && k.Base >= 0 && k.Base <= valueimpl.BaseMissing {
		return true
	}
	return D(n).Terminal()
}

// UnboxNode returns the value that the carrier n stands for: the box's value for a box, nil for
// nil, and n otherwise.
func UnboxNode(n *valueimpl.Node) any {
	if n == nil {
		return nil
	}
	if d := D(valueimpl.Target(n)); d.Kind() == valueimpl.BoxKind {
		return d.Box()
	}
	return n
}

// UnboxValue is UnboxNode for a value that may be a carrier.
func UnboxValue(v any) any {
	if n, ok := v.(*valueimpl.Node); ok {
		return UnboxNode(n)
	}
	return v
}

// NodeTypeKinds are the kinds of the nodes of a named node type, by the base (BaseString,
// BaseTuple, BaseList) of the node converted to it. They have no rule.
type NodeTypeKinds [valueimpl.BaseList + 1]*valueimpl.Kind

// NewNodeTypeKinds returns the interned kinds of the named node type typ.
func NewNodeTypeKinds(typ string) *NodeTypeKinds {
	var ks NodeTypeKinds
	for base := range ks {
		ks[base] = valueimpl.NodeTypeKind(typ, base)
	}
	return &ks
}

// Convert returns the node of the named node type of ks that the value v converts to: a copy of
// v with the same range and content, or v itself if it already has the type. It reports false if
// v is not a string, tuple or list node.
func (ks *NodeTypeKinds) Convert(v any) (*valueimpl.Node, bool) {
	n, ok := v.(*valueimpl.Node)
	if !ok || n == nil || !HasBase(n) {
		return nil, false
	}
	return ks.Retype(n), true
}

// HasBase reports whether n is a string, tuple or list node, of a named node type or not: a node that
// a conversion converts.
func HasBase(n *valueimpl.Node) bool {
	k := D(valueimpl.Target(n)).Kind()
	return k != nil && k.Base >= 0 && k.Base <= valueimpl.BaseList
}

// Retype returns n, a string, tuple or list node (HasBase), as a node of the named node type of ks: a
// copy of n with the same range and content, or n itself if it already has the type.
func (ks *NodeTypeKinds) Retype(n *valueimpl.Node) *valueimpl.Node {
	if t, dist := valueimpl.Follow(n, 0); dist != 0 {
		// The copy of the target stands at the distance of n.
		return valueimpl.ShiftHeap(ks.Retype(t), dist)
	}
	d := D(n)
	k := ks[d.Kind().Base]
	if d.Kind() == k {
		return n
	}
	c := Ptr(*d)
	cd := D(c)
	cd.SetKind(k)
	cd.SetFresh(false)
	if d.Fresh() {
		// The rule that made n may still change it; the copy keeps what it holds now.
		if elems, ok := d.Flat(); ok {
			cd.SetElems(slices.Clone(elems))
		}
	}
	cd.SetFields(slices.Clone(d.Fields()))
	return c
}

// ConvertOwned gives n, a node that nothing else holds, the named node type of ks in place. It
// reports false if n is not a string, tuple or list node.
func (ks *NodeTypeKinds) ConvertOwned(n *valueimpl.Node) bool {
	if n == nil {
		return false
	}
	// HasBase on n's own kind: a node that nothing else holds is not a shift object, whose kind
	// has no such base.
	d := D(n)
	if k := d.Kind(); k != nil && k.Base >= 0 && k.Base <= valueimpl.BaseList {
		d.SetKind(ks[k.Base])
		return true
	}
	return false
}

// FieldOf returns the value of the field name of n, read at the distance of n
// (valueimpl.ShiftField).
func FieldOf(n *valueimpl.Node, name string) (any, bool) {
	t, d := valueimpl.Follow(n, 0)
	v, ok := D(t).Fields().Get(name)
	return valueimpl.ShiftField(v, d, valueimpl.ShiftHeap), ok
}

// ShapeOf returns what n stands for in the value model.
func ShapeOf(n *valueimpl.Node) valueimpl.Shape {
	n = valueimpl.Target(n)
	return valueimpl.ShapeOfKind(D(n).Kind(), D(n).Terminal())
}

// KindOfShape returns the value.NodeKind of a node that has the shape. It agrees with
// value.Node.Kind, which TestKindOfShape checks.
func KindOfShape(shape valueimpl.Shape) value.NodeKind {
	switch shape {
	case valueimpl.ShapeString:
		return value.KindString
	case valueimpl.ShapeTuple:
		return value.KindTuple
	case valueimpl.ShapeList:
		return value.KindList
	case valueimpl.ShapeError:
		return value.KindError
	case valueimpl.ShapeBox:
		return value.KindValue
	case valueimpl.ShapeTupleValue:
		return value.KindTupleValue
	case valueimpl.ShapeListValue:
		return value.KindListValue
	}
	return value.KindStruct
}

// ValueTypeName names the type of a value of the given shape in messages, in the action expressions of the
// value model: node[string] for a string node, node[(_, _)] and node[[]_] for tuple and list
// nodes (a tuple has elems elements), error for an error value, (_, _) and []_ for tuple and list
// values, and name for a struct.
func ValueTypeName(shape valueimpl.Shape, name string, elems int) string {
	switch shape {
	case valueimpl.ShapeString:
		return "node[string]"
	case valueimpl.ShapeTuple:
		return "node[" + tupleTerm(elems) + "]"
	case valueimpl.ShapeList:
		return "node[[]_]"
	case valueimpl.ShapeError:
		return "error"
	case valueimpl.ShapeTupleValue:
		return tupleTerm(elems)
	case valueimpl.ShapeListValue:
		return "[]_"
	}
	return name
}

// tupleTerm is the type term of a tuple of n elements of unknown types.
func tupleTerm(n int) string {
	if n == 1 {
		return "(_,)"
	}
	return "(" + strings.TrimSuffix(strings.Repeat("_, ", n), ", ") + ")"
}

// CaptureLocations returns the locations of the captures of the tuple node n, in name order (see
// valueimpl.CaptureLocations).
func CaptureLocations(n *valueimpl.Node) []valueimpl.CaptureLocation {
	return valueimpl.CaptureLocationsOf(n)
}

// Stored returns the stored node of the handle n, for code that reads the representation of a
// result: tests and diagnostics. A parse from scratch reaches every node at distance 0; Stored
// panics on a handle at another distance, whose stored positions are those of another text, and on
// a handle of a scalar in a field, which has no stored node of its own.
func Stored(n value.Node) *valueimpl.Node {
	p, dist := value.StoredOf(n)
	if dist != 0 {
		panic("nodes: Stored of a handle at a distance")
	}
	return p
}
