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
	shared := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "shared", 0))
	left := nodes.Ptr(nodes.Data{}.WithElems([]*valueimpl.Node{shared}))
	right := nodes.Ptr(valueimpl.NewData(nil, 4, 9, 0).WithFields(valueimpl.Fields{{Name: "nested", Value: []any{shared, nil, 7}}}))
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "z", Value: false}, {Name: "a", Value: shared}}).WithElems([]*valueimpl.Node{left, right, nil}))
	var got []string
	var parents []value.Node
	var seven []value.WalkVisit
	err := value.Walk(value.NodeOf(root), func(v value.WalkVisit) (value.WalkAction, error) {
		switch v.Edge.Kind {
		case value.WalkRoot:
			got = append(got, "root")
		case value.WalkChild:
			got = append(got, "child")
		case value.WalkField:
			got = append(got, v.Edge.FieldName)
		case value.WalkListElement:
			got = append(got, "list")
			if v.Edge.ListIndex == 2 {
				seven = append(seven, v)
			}
		}
		if v.Node == value.NodeOf(shared) {
			parents = append(parents, v.Parent)
		}
		return value.WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"root", "child", "child", "child", "nested", "list", "list", "list", "child", "a", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("visits = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(parents, []value.Node{value.NodeOf(left), value.NodeOf(right), value.NodeOf(root)}) {
		t.Fatal("shared edge parents lost")
	}
	if nodes.D(root).Fields()[0].Name != "z" {
		t.Fatal("walk sorted fields in place")
	}
	// A scalar element of a []any is visited as a KindValue node of the element over the range
	// of the owning node.
	if len(seven) != 1 {
		t.Fatalf("visits of the scalar element: %v", seven)
	}
	v := seven[0]
	if n := v.Node; n.Kind() != value.KindValue || n.Value() != 7 || n.Start() != 4 || n.End() != 9 || v.Parent != value.NodeOf(right) || v.Depth != 3 {
		t.Fatalf("scalar element visit: %v %v [%d, %d), parent %v, depth %d", n.Kind(), n.Value(), n.Start(), n.End(), v.Parent, v.Depth)
	}
}

// The elements of a list value in a field are visited as elements of a node.
func TestWalkListValueInField(t *testing.T) {
	t.Parallel()
	shared := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "shared", 0))
	left := nodes.Ptr(nodes.Data{}.WithElems([]*valueimpl.Node{shared}))
	seven := nodes.Ptr(valueimpl.NewData(valueimpl.BoxKind, 0, 0, 0).WithBox(7))
	nested := nodes.Ptr(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0).WithElems([]*valueimpl.Node{shared, nil, seven}))
	right := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "nested", Value: nested}}))
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "z", Value: false}, {Name: "a", Value: shared}}).WithElems([]*valueimpl.Node{left, right, nil}))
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
	if nodes.D(root).Fields()[0].Name != "z" {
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
	list := make([]any, 1)
	list[0] = list
	n := value.NodeOf(nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "x", Value: list}})))
	err = value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil })
	if !errors.As(err, &cycle) || len(cycle.Path) != 3 {
		t.Fatalf("list cycle = %v", err)
	}
	listValue := nodes.Ptr(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0))
	nodes.D(listValue).SetElems([]*valueimpl.Node{listValue})
	n = value.NodeOf(nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "x", Value: listValue}})))
	err = value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil })
	if !errors.As(err, &cycle) || len(cycle.Path) != 3 {
		t.Fatalf("list value cycle = %v", err)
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
		n = nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "next", Value: []any{n}}}))
	}
	count := 0
	if err := value.Walk(value.NodeOf(n), func(v value.WalkVisit) (value.WalkAction, error) {
		// The field handles of the slices are KindValue nodes; count the nodes of the chain.
		if v.Node.IsValid() && v.Node.Kind() != value.KindValue {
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

func TestWalkSliceIdentityIgnoresCapacity(t *testing.T) {
	t.Parallel()
	x := make([]any, 1, 2)
	x[0] = x[:1:1]
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "x", Value: x}}))
	visits := 0
	err := value.Walk(value.NodeOf(root), func(value.WalkVisit) (value.WalkAction, error) {
		visits++
		return value.WalkContinue, nil
	})
	var cycle *value.CycleError
	if !errors.As(err, &cycle) {
		t.Fatalf("capacity-limited slice cycle = %v, want CycleError", err)
	}
	want := []value.WalkEdge{{Kind: value.WalkRoot}, {Kind: value.WalkField, FieldName: "x"}, {Kind: value.WalkListElement, ListIndex: 0}}
	if visits != 2 || !reflect.DeepEqual(cycle.Path, want) {
		t.Fatalf("cycle detected after %d visits at %v, want 2 visits at %v", visits, cycle.Path, want)
	}
}

// A cursor reports nodes only: not the handle of a Go value in a field, nor the node that Walk
// makes for a scalar in a []any, though both have the range of the owning node.
func TestCursorSkipsGoValues(t *testing.T) {
	t.Parallel()
	leaf := nodes.Ptr(nodes.Data{Start: 2, End: 3})
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 5, 0).WithFields(valueimpl.Fields{{Name: "n", Value: 1}, {Name: "xs", Value: []any{7, leaf}}}))
	var got []value.Node
	err := (value.Cursor{Root: value.NodeOf(root), Unit: input.CodePoints}).At(2, func(v value.WalkVisit) (value.WalkAction, error) {
		got = append(got, v.Node)
		return value.WalkContinue, nil
	})
	if err != nil || !reflect.DeepEqual(got, []value.Node{value.NodeOf(root), value.NodeOf(leaf)}) {
		t.Fatalf("cursor visits %v, %v", got, err)
	}
}
