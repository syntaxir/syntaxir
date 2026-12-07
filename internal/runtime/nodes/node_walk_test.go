package nodes_test

import (
	"errors"
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestWalkEdgeOrderAndSharedParents(t *testing.T) {
	t.Parallel()
	shared := nodes.Ptr(nodes.Data{Text: "shared"})
	left := nodes.Ptr(nodes.Data{}.WithElems([]*valueimpl.Node{shared}))
	seven := nodes.Ptr(nodes.Data{Kind: valueimpl.BoxKind, Box: 7})
	nested := nodes.Ptr(nodes.Data{Kind: valueimpl.ListValueKind}.WithElems([]*valueimpl.Node{shared, nil, seven}))
	right := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "nested", Value: nested}}})
	root := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "z", Value: false}, {Name: "a", Value: shared}}}.WithElems([]*valueimpl.Node{left, right, nil}))
	var got []string
	var parents []value.Node
	err := value.Walk(value.NodeOf(root), func(v value.WalkVisit) (value.WalkAction, error) {
		switch v.Edge.Kind {
		case value.WalkRoot:
			got = append(got, "root")
		case value.WalkChild:
			got = append(got, "child")
		case value.WalkField:
			got = append(got, v.Edge.FieldName)
		}
		if v.Node == value.NodeOf(shared) {
			parents = append(parents, v.Parent)
		}
		return value.WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"root", "child", "child", "child", "nested", "child", "child", "child", "child", "a", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("visits = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(parents, []value.Node{value.NodeOf(left), value.NodeOf(nested), value.NodeOf(root)}) {
		t.Fatal("shared edge parents lost")
	}
	if nodes.D(root).Fields[0].Name != "z" {
		t.Fatal("walk sorted fields in place")
	}
}

func TestWalkCyclesAndControls(t *testing.T) {
	t.Parallel()
	self := nodes.Ptr(nodes.Data{})
	nodes.D(self).SetElems([]*valueimpl.Node{self})
	var cycle *value.CycleError
	err := value.Walk(value.NodeOf(self), func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil })
	if !errors.As(err, &cycle) || len(cycle.Path) != 2 || cycle.Path[1].Kind != value.WalkChild {
		t.Fatalf("cycle = %#v, %v", cycle, err)
	}
	list := nodes.Ptr(nodes.Data{Kind: valueimpl.ListValueKind})
	nodes.D(list).SetElems([]*valueimpl.Node{list})
	n := value.NodeOf(nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "x", Value: list}}}))
	err = value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil })
	if !errors.As(err, &cycle) || len(cycle.Path) != 3 {
		t.Fatalf("list cycle = %v", err)
	}
	sentinel := errors.New("callback")
	if err := value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, sentinel }); err != sentinel {
		t.Fatal(err)
	}
	for _, action := range []value.WalkAction{value.WalkSkip, value.WalkStop} {
		count := 0
		if err := value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { count++; return action, nil }); err != nil || count != 1 {
			t.Fatalf("control %d = %d, %v", action, count, err)
		}
	}
	count := 0
	if err := value.Walk(value.Node{}, func(v value.WalkVisit) (value.WalkAction, error) {
		count++
		if v.Node.IsValid() || v.Parent.IsValid() || v.Depth != 0 {
			t.Fatal(v)
		}
		return value.WalkContinue, nil
	}); err != nil || count != 1 {
		t.Fatal(err, count)
	}
}

func TestWalkDeep(t *testing.T) {
	t.Parallel()
	n := nodes.Ptr(nodes.Data{})
	const depth = 20000
	for i := 0; i < depth; i++ {
		n = nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "next", Value: n}}})
	}
	count := 0
	if err := value.Walk(value.NodeOf(n), func(v value.WalkVisit) (value.WalkAction, error) {
		if v.Node.IsValid() {
			count++
		}
		return value.WalkContinue, nil
	}); err != nil || count != depth+1 {
		t.Fatal(count, err)
	}
}

func TestCursorBoundariesAndUncontainedChildren(t *testing.T) {
	t.Parallel()
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		a, b, z := nodes.Ptr(nodes.Data{Start: 1, End: 3}), nodes.Ptr(nodes.Data{Start: 3, End: 4}), nodes.Ptr(nodes.Data{Start: 3, End: 3})
		root := nodes.Ptr(nodes.Data{Start: 20, End: 21}.WithElems([]*valueimpl.Node{a, b, z, a}))
		c := value.Cursor{Root: value.NodeOf(root), Unit: unit}
		var got []value.Node
		callback := func(v value.WalkVisit) (value.WalkAction, error) {
			got = append(got, v.Node)
			return value.WalkContinue, nil
		}
		if err := c.At(3, callback); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []value.Node{value.NodeOf(b), value.NodeOf(z)}) {
			t.Fatalf("point = %v", got)
		}
		got = nil
		if err := c.Range(1, 3, callback); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []value.Node{value.NodeOf(a), value.NodeOf(a)}) {
			t.Fatal("range must preserve shared edges and exclude upper bound")
		}
		got = nil
		if err := c.Range(3, 3, callback); err != nil || len(got) != 0 {
			t.Fatal(got, err)
		}
		if err := c.Range(4, 3, callback); err == nil {
			t.Fatal("reversed range accepted")
		}
		if err := c.At(-1, callback); err == nil {
			t.Fatal("negative position accepted")
		}
	}
	if err := (value.Cursor{Unit: input.PositionUnit(99)}).At(0, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil }); err == nil {
		t.Fatal("invalid unit accepted")
	}
}

// A Go slice in a field is not a value of the value model: Walk visits it as a leaf and does not
// descend into it, even when the slice holds itself.
func TestWalkGoSliceIsLeaf(t *testing.T) {
	t.Parallel()
	x := make([]any, 1, 2)
	x[0] = x[:1:1]
	root := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "x", Value: x}}})
	var edges []value.WalkEdge
	err := value.Walk(value.NodeOf(root), func(v value.WalkVisit) (value.WalkAction, error) {
		edges = append(edges, v.Edge)
		return value.WalkContinue, nil
	})
	want := []value.WalkEdge{{Kind: value.WalkRoot}, {Kind: value.WalkField, FieldName: "x"}}
	if err != nil || !reflect.DeepEqual(edges, want) {
		t.Fatalf("visits %v, %v; want %v", edges, err, want)
	}
}
