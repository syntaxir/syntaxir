package value

import (
	"reflect"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Equal reports whether a and b denote the same value, as a reader of the two sees them: the
// same kind, type name and rule, the same range, the same text, whether each is a leaf and shows
// its fields, the same Value of a KindValue node, equal elements in order, and, where fields are
// visible, the same field names in order with equal values. Two handles of the same node are
// equal, and so are the trees of two separate parses of the same input; how a value is stored
// does not take part, so a struct whose fields are kept in the layout of its literal equals one
// that keeps them by name. Shared values and cycles are compared as the graphs they form: a pair
// of nodes already under comparison counts as equal. reflect.DeepEqual does not compare nodes
// from separate parses: a node holds its text, elements or fields through an unsafe.Pointer,
// which reflect.DeepEqual compares by address; use Equal.
//
// A scalar is compared with reflect.DeepEqual, except that a stored node, a []*valueimpl.Node
// and a []any that a field or a KindValue node holds are compared through the nodes they reach.
func Equal(a, b Node) bool {
	e := equality{seen: map[[2]Node]bool{}}
	e.push(a, b)
	for len(e.work) > 0 {
		p := e.work[len(e.work)-1]
		e.work = e.work[:len(e.work)-1]
		if !e.node(p[0], p[1]) {
			return false
		}
	}
	return true
}

// equality compares two graphs of nodes with its own stack, for deep trees: work holds the pairs
// still to compare, seen the pairs already taken, and elems the elements of the second node of
// the pair being compared.
type equality struct {
	work  [][2]Node
	seen  map[[2]Node]bool
	elems []Node
}

func (e *equality) push(a, b Node) {
	if a == b {
		return
	}
	k := [2]Node{a, b}
	if e.seen[k] {
		return
	}
	e.seen[k] = true
	e.work = append(e.work, k)
}

// node compares a and b themselves and pushes the pairs of their elements and field values.
func (e *equality) node(a, b Node) bool {
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	k := a.Kind()
	if k != b.Kind() || a.Type() != b.Type() || a.Rule() != b.Rule() || a.Start() != b.Start() ||
		a.End() != b.End() || a.IsTerminal() != b.IsTerminal() || a.Text() != b.Text() ||
		a.Len() != b.Len() || a.fieldsVisible() != b.fieldsVisible() {
		return false
	}
	if k == KindValue && !e.scalar(a, a.Value(), b, b.Value()) {
		return false
	}
	if a.Len() > 0 {
		// Elems reads a chunked list in constant time per element, where Elem takes logarithmic
		// time for each.
		e.elems = e.elems[:0]
		for _, y := range b.Elems() {
			e.elems = append(e.elems, y)
		}
		for i, x := range a.Elems() {
			e.push(x, e.elems[i])
		}
	}
	if !a.fieldsVisible() {
		return true
	}
	da, db := a.d(), b.d()
	if da.NumFields() != db.NumFields() {
		return false
	}
	for i := range da.NumFields() {
		f, g := da.FieldAt(i), db.FieldAt(i)
		if f.Name != g.Name || !e.scalar(a, f.Value, b, g.Value) {
			return false
		}
	}
	return true
}

// scalar compares the Go values x of the node a and y of the node b, which an element list, a field
// or a KindValue node holds: the nodes they reach are pushed at the distances of a and b.
func (e *equality) scalar(a Node, x any, b Node, y any) bool {
	switch x := x.(type) {
	case *valueimpl.Node:
		y, ok := y.(*valueimpl.Node)
		if !ok {
			return false
		}
		e.push(a.at(x, 0), b.at(y, 0))
		return true
	case []*valueimpl.Node:
		y, ok := y.([]*valueimpl.Node)
		if !ok || len(x) != len(y) || (x == nil) != (y == nil) {
			return false
		}
		for i := range x {
			e.push(a.at(x[i], 0), b.at(y[i], 0))
		}
		return true
	case []any:
		y, ok := y.([]any)
		if !ok || len(x) != len(y) || (x == nil) != (y == nil) {
			return false
		}
		for i := range x {
			if !e.scalar(a, x[i], b, y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(x, y)
}
