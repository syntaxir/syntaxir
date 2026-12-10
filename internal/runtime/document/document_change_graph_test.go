package document

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func changeGraphSnapshot(t *testing.T, root *valueimpl.Node) *Snapshot {
	t.Helper()
	graph, err := freezeSnapshotGraph(&state.Parser{}, root)
	if err != nil {
		t.Fatal(err)
	}
	return &Snapshot{graph: graph}
}

// cloneStored returns a deep copy of the stored tree n (value.Node.Clone).
func cloneStored(n *valueimpl.Node) *valueimpl.Node { return nodes.Stored(value.NodeOf(n).Clone()) }

func TestDocumentChangesConservativeGraphEquality(t *testing.T) {
	leaf := func() *valueimpl.Node {
		return nodes.Ptr(valueimpl.NewString(valueimpl.KindOf("Leaf", "leaf"), 1, 2, "x", valueimpl.FlagTerminal))
	}
	shared := leaf()
	a := nodes.Ptr(nodes.Data{}.WithElems([]*valueimpl.Node{shared, shared, nil}))
	nodes.D(a).SetFields(valueimpl.Fields{{Name: "self", Value: a}, {Name: "nil", Value: (*valueimpl.Node)(nil)}, {Name: "value", Value: 4}, {Name: "flag", Value: true}})
	b := cloneStored(a)
	if !equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("equal cyclic graph")
	}
	nodes.D(b).SetElem(1, leaf(), valueimpl.ShiftHeap)
	if equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("changed alias topology omitted")
	}
	b = cloneStored(a)
	nodes.D(valuetest.At(nodes.D(b).Elem(0))).Start++
	if equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("position omitted")
	}
	b = cloneStored(a)
	nodes.D(b).Fields()[2].Value = 5
	if equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("scalar omitted")
	}
	b = cloneStored(a)
	nodes.D(b).Fields()[1].Value = nil
	if equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("typed nil omitted")
	}
	b = cloneStored(a)
	nodes.D(b).Fields()[2], nodes.D(b).Fields()[3] = nodes.D(b).Fields()[3], nodes.D(b).Fields()[2]
	if equalChangeSnapshots(changeGraphSnapshot(t, a), changeGraphSnapshot(t, b)) {
		t.Fatal("field order omitted")
	}
	if equalChangeSnapshots(changeGraphSnapshot(t, &valueimpl.Node{}), changeGraphSnapshot(t, nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{})))) {
		t.Fatal("nil versus empty fields omitted")
	}
	// A node keeps no empty element list: no elements and empty elements are one node.
	if !equalChangeSnapshots(changeGraphSnapshot(t, &valueimpl.Node{}), changeGraphSnapshot(t, nodes.Ptr(nodes.Data{}.WithElems([]*valueimpl.Node{})))) {
		t.Fatal("empty elements differ from none")
	}
	x, y := changeGraphSnapshot(t, a), changeGraphSnapshot(t, cloneStored(a))
	x.parseError = &value.SyntaxError{Pos: 1, Line: 1, Col: 2, Expected: []string{"x"}}
	y.parseError = &value.SyntaxError{Pos: 2, Line: 1, Col: 2, Expected: []string{"x"}}
	if equalChangeSnapshots(x, y) {
		t.Fatal("diagnostic position hidden by formatting")
	}
}

// TestDocumentChangesComparisonObservesCancellation pins that the comparison of two outputs, Document
// work that no Compute limit counts, polls the context as it compares long strings, from the count of
// the invocation that it continues.
func TestDocumentChangesComparisonObservesCancellation(t *testing.T) {
	leaf := nodes.Ptr(valueimpl.NewString(valueimpl.KindOf("Leaf", "leaf"), 0, 0, strings.Repeat("x", 8192), valueimpl.FlagTerminal))
	a, b := changeGraphSnapshot(t, leaf), changeGraphSnapshot(t, cloneStored(leaf))
	p := cancelAfter(4096)
	p.Control.Charge(4096) // The units of the parse and the capture before the comparison.
	if err := catchFatal(t, func() { equalChangeSnapshotsControlled(p, a, b) }); !errors.Is(err, context.Canceled) {
		t.Fatal("comparison escaped cancellation", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := catchFatal(t, func() {
		equalChangeSnapshotsControlled(&state.Parser{Control: state.NewBudgetControl(ctx, runtime.Limits{})}, a, b)
	}); !errors.Is(err, context.Canceled) {
		t.Fatal("comparison ignored cancellation", err)
	}
}
