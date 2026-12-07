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
)

// WalkEdge identifies an incoming edge. Only its Kind's index or name is meaningful.
type WalkEdge struct {
	Kind       WalkEdgeKind
	ChildIndex int
	FieldName  string
}

// WalkVisit describes a value and its nearest owning node. Node is the value reached by the edge:
// a node, the handle of a scalar in a field, or the zero Node for nil. Depth counts edges.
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
}

// Walk visits the root, then elements in order, then fields in sorted name order. Shared nodes
// are visited per edge; only cycles on the active path are rejected. Callback errors return
// unchanged; Stop succeeds; Skip omits the value's descendants. Walk does not change or retain
// the graph.
func Walk(root Node, visit func(WalkVisit) (WalkAction, error)) error {
	if visit == nil {
		return fmt.Errorf("sxir: nil walk callback")
	}
	stack := []walkTask{{visit: WalkVisit{Node: root, Edge: WalkEdge{Kind: WalkRoot}}}}
	active := make(map[Node]bool)
	var path []WalkEdge
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t.exit {
			delete(active, t.visit.Node)
			path = path[:len(path)-1]
			continue
		}
		v := t.visit
		x := v.Node
		// Only a node has edges: a scalar in a field and nil are leaves.
		inner := x.IsValid() && x.field == 0
		if inner && active[x] {
			p := append([]WalkEdge(nil), path...)
			return &CycleError{Path: append(p, v.Edge)}
		}
		action, err := visit(v)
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
		if !inner {
			continue
		}
		active[x] = true
		path = append(path, v.Edge)
		stack = append(stack, walkTask{exit: true, visit: WalkVisit{Node: x}})
		push := func(n Node, edge WalkEdge) {
			stack = append(stack, walkTask{visit: WalkVisit{Node: n, Parent: x, Depth: v.Depth + 1, Edge: edge}})
		}
		fields := walkFields(x)
		for i := len(fields) - 1; i >= 0; i-- {
			push(x.fieldAt(fields[i]), WalkEdge{Kind: WalkField, FieldName: x.d().Fields[fields[i]].Name})
		}
		for i, c := range x.d().Backward() {
			push(x.at(c), WalkEdge{Kind: WalkChild, ChildIndex: i})
		}
	}
	return nil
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
