package valueimpl

import (
	"errors"
	"fmt"
	"iter"
)

// Node is a stored node: a node, a box, a struct or a tuple or list value as a parse builds and
// holds it, in the coordinates of the text of the parse that built it. The runtime packages, the
// engine and generated parsers keep pointers to stored nodes; programs read them through the
// value.Node handle (value.NodeOf), which never exposes a stored node. Its representation is its
// only field, so that a *Node converts to a *Data[Node] and back.
type Node struct {
	d Data[Node]
}

// D returns the representation of n.
func (n *Node) D() *Data[Node] { return &n.d }

// errStoredJSON is the error of encoding a stored node as JSON.
var errStoredJSON = errors.New("sxir: a stored node has no JSON encoding; encode its value.Node handle")

// MarshalJSON fails: the JSON of a node is that of the value.Node handle that reads it, whose
// distance the stored node does not know. A stored node reached by encoding/json, such as one in a
// Go slice that a program stored in a field, is an error rather than an empty object.
func (n *Node) MarshalJSON() ([]byte, error) { return nil, errStoredJSON }

// Shape returns what n stands for in the value model.
func (n *Node) Shape() Shape { return ShapeOfKind(n.d.Kind, n.d.Terminal) }

// Type returns the node's type name: the kind of a node of the value model, or otherwise the name
// of a type defined in the grammar.
func (n *Node) Type() string { return n.d.Kind.TypeName() }

// Rule returns the name of the rule that produced the node, if it was produced by a rule without
// an action, or "".
func (n *Node) Rule() string { return n.d.Kind.RuleName() }

// IsTerminal reports whether the node holds text: a string node or an error value.
func (n *Node) IsTerminal() bool { return n != nil && n.d.Terminal }

// Start returns the start of the stored range of the node.
func (n *Node) Start() int { return int(n.d.Start) }

// End returns the end of the stored range of the node (exclusive).
func (n *Node) End() int { return int(n.d.End) }

// Text returns the string value of a string node, and the message of an error value; it returns ""
// for other nodes and nil.
func (n *Node) Text() string {
	if n == nil {
		return ""
	}
	switch n.Shape() {
	case ShapeString:
		return n.d.Text
	case ShapeError:
		msg, _ := n.d.Fields.Get("message")
		s, _ := msg.(string)
		return s
	}
	return ""
}

// Len returns the number of elements of a tuple or a list, and 0 for other nodes and nil.
func (n *Node) Len() int {
	if n == nil {
		return 0
	}
	switch n.Shape() {
	case ShapeTuple, ShapeList, ShapeTupleValue, ShapeListValue:
		return n.d.Len()
	}
	return 0
}

// Elem returns the element i of a tuple or a list: a node, or nil for an optional that did not
// match. It panics if i is out of the range [0, Len()).
func (n *Node) Elem(i int) *Node {
	if i < 0 || i >= n.Len() {
		panic(fmt.Sprintf("sxir: element %d of a node with %d elements", i, n.Len()))
	}
	return n.d.Elem(i)
}

// Elems returns the elements of a tuple or a list in order, as Elem does.
func (n *Node) Elems() iter.Seq2[int, *Node] {
	if n.Len() == 0 {
		return func(func(int, *Node) bool) {}
	}
	return n.d.All()
}

// Value returns the value of a box node (such as an int, a string or a bool) and the string of a
// string node; it returns nil for other nodes and nil.
func (n *Node) Value() any {
	if n == nil {
		return nil
	}
	switch n.Shape() {
	case ShapeBox:
		return n.d.Box
	case ShapeString:
		return n.d.Text
	}
	return nil
}

// FieldsVisible reports whether the fields of n are public: those of a struct, and the captures of
// a node with source information.
func (n *Node) FieldsVisible() bool {
	return n != nil && (n.d.Labeled || n.Shape() == ShapeStruct)
}

// Field returns the value of the field name of a struct, and, with source information, the value
// of the capture name of a node: a *Node, an int, a string, a bool, or nil.
func (n *Node) Field(name string) any {
	if !n.FieldsVisible() {
		return nil
	}
	v, _ := n.d.Fields.Get(name)
	return v
}

// Fields returns the fields of a struct, and, with source information, the captures of a node, in
// the order the action wrote them.
func (n *Node) Fields() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		if !n.FieldsVisible() {
			return
		}
		for _, f := range n.d.Fields {
			if !yield(f.Name, f.Value) {
				return
			}
		}
	}
}

// rep returns the representation of n.
func rep(n *Node) *Data[Node] { return &n.d }

// CaptureLocationsOf returns the locations of the captures of the tuple node n, in name order.
func CaptureLocationsOf(n *Node) []CaptureLocation { return CaptureLocations(&n.d, rep) }

// ElementPathOf returns the path of x among the elements of the tuple node n and of the tuple
// nodes nested in it, breadth first.
func ElementPathOf(n, x *Node) ([]int, bool) { return ElementPath(&n.d, x, rep) }
