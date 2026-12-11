package value

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// WalkAction controls descent after a visit.
type WalkAction uint8

const (
	WalkContinue WalkAction = iota
	WalkSkip
	WalkStop
)

// WalkEdgeKind identifies the incoming edge of a value.
type WalkEdgeKind uint8

const (
	WalkRoot WalkEdgeKind = iota
	WalkChild
	WalkField
	WalkListElement
)

// WalkEdge identifies an incoming edge. Only its Kind's index or name is meaningful.
type WalkEdge struct {
	Kind       WalkEdgeKind
	ChildIndex int
	FieldName  string
	ListIndex  int
}

// WalkVisit describes a value and its nearest owning node. Node is the value reached by the edge:
// a node, the handle of a Go value in a field, a KindValue node that the walk makes for a scalar or
// a slice in a []any, or the zero Node for nil. Parent is the nearest owning node, and the zero
// Node for the root. Depth counts edges.
type WalkVisit struct {
	Node   Node
	Parent Node
	Depth  int
	Edge   WalkEdge
}

// CycleError describes an active-path back-edge, including the root and failing edge.
type CycleError struct{ Path []WalkEdge }

func (e *CycleError) Error() string {
	return fmt.Sprintf("sxir: tree cycle at depth %d", len(e.Path)-1)
}

type walkTask struct {
	visit WalkVisit
	exit  bool
	// goValue reports that visit.Node stands for a Go value that the graph holds in a field or in
	// a []any rather than for a node: the handle of a field, or a box that the walk made for an
	// element of a []any.
	goValue  bool
	identity any
}

// Walk visits the root, then elements in order, then fields in sorted name order, then the
// elements of a []any in a field in index order, recursively. Shared nodes and slices are visited
// per edge; only cycles on the active path are rejected. Callback errors return unchanged; Stop
// succeeds; Skip omits the value's descendants. Walk does not change or retain the graph.
//
// An element of a []any is visited as the node it holds, the zero Node for nil, or otherwise, for
// a scalar or a nested slice, a KindValue node that the walk makes: its Value is the element, its
// range is that of the owning node (Parent), and it is a new node on every walk.
func Walk(root Node, visit func(WalkVisit) (WalkAction, error)) error {
	if visit == nil {
		return fmt.Errorf("sxir: nil walk callback")
	}
	return walk(root, func(v WalkVisit, _ bool) (WalkAction, error) { return visit(v) })
}

// walk is Walk with visits that report whether the node stands for a Go value (walkTask.goValue).
func walk(root Node, visit func(WalkVisit, bool) (WalkAction, error)) error {
	stack := []walkTask{{visit: WalkVisit{Node: root, Edge: WalkEdge{Kind: WalkRoot}}}}
	// active holds the nodes and the []any slices (nodeJSONSliceID) on the path to the visit.
	active := make(map[any]bool)
	var path []WalkEdge
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t.exit {
			delete(active, t.identity)
			path = path[:len(path)-1]
			continue
		}
		v := t.visit
		x := v.Node
		// A node has edges, and so has a non-empty []any; a scalar and nil are leaves.
		var identity any
		var items []any
		switch {
		case !x.IsValid():
		case x.field != 0 || t.goValue:
			if s, ok := x.Value().([]any); ok && len(s) > 0 {
				identity, items = sliceIdentity(s), s
			}
		default:
			identity = x
		}
		if identity != nil && active[identity] {
			p := append([]WalkEdge(nil), path...)
			return &CycleError{Path: append(p, v.Edge)}
		}
		action, err := visit(v, x.field != 0 || t.goValue)
		if err != nil {
			return err
		}
		switch action {
		case WalkStop:
			return nil
		case WalkSkip:
			continue
		case WalkContinue:
		default:
			return fmt.Errorf("sxir: invalid walk action %d", action)
		}
		if identity == nil {
			continue
		}
		active[identity] = true
		path = append(path, v.Edge)
		stack = append(stack, walkTask{exit: true, identity: identity})
		if items != nil {
			// The elements of a []any belong to the node that holds the slice: the node of a field
			// handle, which may be the root, and otherwise the owner of the enclosing slice.
			owner := v.Parent
			if x.field != 0 {
				owner = Node{p: x.p, dist: x.dist, pos: x.pos}
			}
			for i := len(items) - 1; i >= 0; i-- {
				n, goValue := walkItem(owner, items[i])
				stack = append(stack, walkTask{visit: WalkVisit{Node: n, Parent: owner, Depth: v.Depth + 1, Edge: WalkEdge{Kind: WalkListElement, ListIndex: i}}, goValue: goValue})
			}
			continue
		}
		push := func(n Node, edge WalkEdge) {
			stack = append(stack, walkTask{visit: WalkVisit{Node: n, Parent: x, Depth: v.Depth + 1, Edge: edge}})
		}
		fields := walkFields(x)
		for i := len(fields) - 1; i >= 0; i-- {
			push(x.fieldAt(fields[i]), WalkEdge{Kind: WalkField, FieldName: x.d().Fields[fields[i]].Name})
		}
		for i, c := range x.d().Backward() {
			push(x.at(c.Node, c.Dist), WalkEdge{Kind: WalkChild, ChildIndex: i})
		}
	}
	return nil
}

// walkItem returns the node that Walk visits for the element item of a []any that owner holds: the
// handle of a stored node, the zero Node for nil, or a new KindValue node of item over the range
// of owner, which stands for a Go value.
func walkItem(owner Node, item any) (Node, bool) {
	switch x := item.(type) {
	case nil:
		return Node{}, false
	case *valueimpl.Node:
		if x == nil {
			return Node{}, false
		}
		return owner.at(x, 0), false
	}
	box := new(valueimpl.Node)
	*box.D() = valueimpl.Data[valueimpl.Node]{Kind: valueimpl.BoxKind, Start: int32(owner.bytesStart()), End: int32(owner.bytesEnd()), Box: item}
	return NodeOf(box, owner.pos), true
}

// walkFields returns the indexes of the fields that Walk visits, in name order: the fields of a
// struct, and the captures of a node with source information except those whose values are its
// elements, which Walk visits as elements. Visiting those again would make Walk exponential in the
// nesting of operator nodes, whose captures are their operands. The captures of a node without
// source information are not part of the tree.
func walkFields(n Node) []int {
	if !n.fieldsVisible() {
		return nil
	}
	d := n.d()
	out := make([]int, 0, len(d.Fields))
	for i, f := range d.Fields {
		if d.Labeled {
			if v, ok := f.Value.(*valueimpl.Node); ok && v != nil {
				if _, found := valueimpl.ElementPathOf(n.p, v); found {
					continue
				}
			}
		}
		out = append(out, i)
	}
	slices.SortStableFunc(out, func(a, b int) int { return strings.Compare(d.Fields[a].Name, d.Fields[b].Name) })
	return out
}
