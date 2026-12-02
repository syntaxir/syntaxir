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
	left := nodes.Ptr(nodes.Data{}.WithElems([]*value.Node{shared}))
	right := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "nested", Value: []any{shared, nil, 7}}}})
	root := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "z", Value: false}, {Name: "a", Value: shared}}}.WithElems([]*value.Node{left, right, nil}))
	var got []string
	var parents []*value.Node
	err := value.Walk(root, func(v value.WalkVisit) (value.WalkAction, error) {
		switch v.Edge.Kind {
		case value.WalkRoot:
			got = append(got, "root")
		case value.WalkChild:
			got = append(got, "child")
		case value.WalkField:
			got = append(got, v.Edge.FieldName)
		case value.WalkListElement:
			got = append(got, "list")
		}
		if v.Node == shared {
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
	if !reflect.DeepEqual(parents, []*value.Node{left, right, root}) {
		t.Fatal("shared edge parents lost")
	}
	if nodes.D(root).Fields[0].Name != "z" {
		t.Fatal("walk sorted fields in place")
	}
}

func TestWalkCyclesAndControls(t *testing.T) {
	t.Parallel()
	n := &value.Node{}
	nodes.D(n).SetElems([]*value.Node{n})
	var cycle *value.CycleError
	err := value.Walk(n, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil })
	if !errors.As(err, &cycle) || len(cycle.Path) != 2 || cycle.Path[1].Kind != value.WalkChild {
		t.Fatalf("cycle = %#v, %v", cycle, err)
	}
	list := make([]any, 1)
	list[0] = list
	n = nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "x", Value: list}}})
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
	if err := value.Walk(nil, func(v value.WalkVisit) (value.WalkAction, error) {
		count++
		if v.Value != nil || v.Node != nil || v.Depth != 0 {
			t.Fatal(v)
		}
		return value.WalkContinue, nil
	}); err != nil || count != 1 {
		t.Fatal(err, count)
	}
}

func TestWalkDeep(t *testing.T) {
	t.Parallel()
	n := &value.Node{}
	const depth = 20000
	for i := 0; i < depth; i++ {
		n = nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "next", Value: []any{n}}}})
	}
	count := 0
	if err := value.Walk(n, func(v value.WalkVisit) (value.WalkAction, error) {
		if v.Node != nil {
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
		root := nodes.Ptr(nodes.Data{Start: 20, End: 21}.WithElems([]*value.Node{a, b, z, a}))
		c := value.Cursor{Root: root, Unit: unit}
		var got []*value.Node
		callback := func(v value.WalkVisit) (value.WalkAction, error) {
			got = append(got, v.Node)
			return value.WalkContinue, nil
		}
		if err := c.At(3, callback); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []*value.Node{b, z}) {
			t.Fatalf("point = %v", got)
		}
		got = nil
		if err := c.Range(1, 3, callback); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []*value.Node{a, a}) {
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
	root := nodes.Ptr(nodes.Data{Fields: valueimpl.Fields{{Name: "x", Value: x}}})
	visits := 0
	err := value.Walk(root, func(value.WalkVisit) (value.WalkAction, error) {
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
