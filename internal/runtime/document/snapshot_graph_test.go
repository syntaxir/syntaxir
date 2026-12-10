package document

import (
	"fmt"
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func snapshotVariants(t *testing.T, run func(*testing.T, state.ParseOptions)) {
	t.Helper()
	for _, backend := range []state.Backend{state.Closure, state.Bytecode, state.BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) { run(t, state.ParseOptions{Backend: backend, Unit: unit}) })
		}
	}
}

func TestSnapshotGraphIdentityAndOwnership(t *testing.T) {
	leaf := nodes.Ptr(valueimpl.NewString(valueimpl.KindOf("Leaf", "leaf"), 2, 3, "x", valueimpl.FlagTerminal).WithFields(valueimpl.Fields{}).WithElems([]*valueimpl.Node{}))
	root := nodes.Ptr(valueimpl.NewData(valueimpl.SeqKind, 1, 4, 0).WithElems([]*valueimpl.Node{leaf, nil, leaf}))
	nodes.D(root).SetFields(valueimpl.Fields{{Name: "self", Value: root}, {Name: "leaf", Value: leaf}, {Name: "typedNil", Value: (*valueimpl.Node)(nil)}, {Name: "nil", Value: nil}, {Name: "int", Value: 42}, {Name: "text", Value: "hi"}, {Name: "bool", Value: true}})
	g, err := freezeSnapshotGraph(&state.Parser{}, root)
	if err != nil {
		t.Fatal(err)
	}
	s := &Snapshot{graph: g}
	n := s.Root()
	if !n.Valid() || n.Type() != valueimpl.TypeTuple || n.Start() != 1 || n.End() != 4 || n.ChildCount() != 3 {
		t.Fatal("metadata")
	}
	if n.Child(0) != n.Child(2) || n.Child(1).Valid() || n.Child(0).Rule() != "leaf" || !n.Child(0).IsTerminal() {
		t.Fatal("identity")
	}
	if self, _ := n.Field("self"); self != n {
		t.Fatal("cycle")
	}
	if v, ok := n.Field("typedNil"); !ok || v != (SnapshotNode{}) {
		t.Fatal("typed nil")
	}
	if v, ok := n.Field("nil"); !ok || v != nil {
		t.Fatal("nil")
	}
	if _, ok := n.Field("absent"); ok {
		t.Fatal("absent")
	}
	fs := n.Fields()
	fs[0].Name = "changed"
	fs[0].Value = nil
	if v, ok := n.Field("self"); !ok || v != n {
		t.Fatal("field slice alias")
	}
	nodes.D(root).Start = 99
	nodes.D(root).SetElem(0, nil, valueimpl.ShiftHeap)
	nodes.D(root).Fields()[0].Value = nil
	nodes.D(leaf).SetText("changed")
	if n.Start() != 1 || n.Child(0).Text() != "x" {
		t.Fatal("legacy alias")
	}
	a, b := s.Materialize(), s.Materialize()
	if a == b || valuetest.At(nodes.D(nodes.Stored(a)).Elem(0)) == valuetest.At(nodes.D(nodes.Stored(b)).Elem(0)) || valuetest.At(nodes.D(nodes.Stored(a)).Elem(0)) != valuetest.At(nodes.D(nodes.Stored(a)).Elem(2)) || valuetest.At(nodes.D(nodes.Stored(a)).Elem(1)) != nil || nodes.D(nodes.Stored(a)).Fields()[0].Value != any(nodes.Stored(a)) {
		t.Fatal("materialized graph")
	}
	// The empty field list of the leaf stays allocated; its empty element list is no elements, as a
	// node keeps none.
	if nodes.D(valuetest.At(nodes.D(nodes.Stored(a)).Elem(0))).Len() != 0 || nodes.D(valuetest.At(nodes.D(nodes.Stored(a)).Elem(0))).Fields() == nil {
		t.Fatal("allocated empty lost")
	}
	if v, ok := nodes.D(nodes.Stored(a)).Fields()[2].Value.(*valueimpl.Node); !ok || v != nil {
		t.Fatal("materialized typed nil")
	}
	nodes.D(valuetest.At(nodes.D(nodes.Stored(a)).Elem(0))).SetText("mutated")
	if n.Child(0).Text() != "x" || nodes.D(valuetest.At(nodes.D(nodes.Stored(b)).Elem(0))).Text() != "x" {
		t.Fatal("materialized alias")
	}
	var z SnapshotNode
	if z.Valid() || z.Type() != "" || z.Rule() != "" || z.Start() != 0 || z.End() != 0 || z.Text() != "" || z.IsTerminal() || z.ChildCount() != 0 || z.Fields() != nil {
		t.Fatal("zero metadata")
	}
	for _, handle := range []SnapshotNode{z, n} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("bad child index did not panic")
				}
			}()
			handle.Child(handle.ChildCount())
		}()
	}
}

func TestSnapshotGraphDeepAndUnsupported(t *testing.T) {
	root := &valueimpl.Node{}
	at := root
	for i := 0; i < 20000; i++ {
		next := &valueimpl.Node{}
		nodes.D(at).SetElems([]*valueimpl.Node{next})
		at = next
	}
	nodes.D(at).SetFields(valueimpl.Fields{{Name: "back", Value: root}})
	g, err := freezeSnapshotGraph(&state.Parser{}, root)
	if err != nil || len(g.nodes) != 20001 {
		t.Fatal("deep capture", err)
	}
	s := &Snapshot{graph: g}
	at = nodes.Stored(s.Materialize())
	for i := 0; i < 20000; i++ {
		at = valuetest.At(nodes.D(at).Elem(0))
	}
	if valuetest.At(nodes.D(nodes.D(at).Fields()[0].Value.(*valueimpl.Node)).Elem(0)) == nil {
		t.Fatal("deep cycle")
	}
	type namedInt int
	for _, val := range []any{namedInt(1), []int(nil), map[string]int(nil), (*int)(nil), (chan int)(nil), (func())(nil)} {
		child := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "bad\"name", Value: val}}))
		root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "other", Value: val}}).WithElems([]*valueimpl.Node{child}))
		_, err := freezeSnapshotGraph(&state.Parser{}, root)
		if err == nil || err.ValueType != reflect.TypeOf(val) || err.Path != `root.Children[0].Fields[0]("bad\"name")` {
			t.Fatalf("rejection %v", err)
		}
	}
}
