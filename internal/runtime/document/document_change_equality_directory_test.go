package document

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestDocumentChangesDirectoryEqualityHasBoundedScratch(t *testing.T) {
	root := nodes.Ptr(valueimpl.NewData(valueimpl.KindOf("Root", "main"), 0, 0, 0).WithElems(make([]*valueimpl.Node, 4096)))
	for i := range nodes.D(root).Len() {
		nodes.D(root).SetElem(i, nodes.Ptr(valueimpl.NewString(valueimpl.KindOf("Leaf", "item"), int32(i), int32(i+1), "a", valueimpl.FlagTerminal)), valueimpl.ShiftHeap)
	}
	// Keep aliases and a cycle in the wide graph, not only a flat tree.
	nodes.D(root).SetFields(valueimpl.Fields{{Name: "self", Value: root}, {Name: "alias", Value: valuetest.At(nodes.D(root).Elem(0))}})
	a, b := changeGraphSnapshot(t, root), changeGraphSnapshot(t, cloneStored(root))
	equal := true
	allocations := testing.AllocsPerRun(10, func() { equal = equal && equalChangeSnapshots(a, b) })
	if !equal {
		t.Fatal("equal wide cyclic graph differs")
	}
	// Comparison needs no scratch proportional to width or number of nodes.
	// Capture/setup allocations are deliberately outside this observation.
	if allocations != 0 {
		t.Fatalf("comparison allocated scratch: %.1f allocs/run", allocations)
	}
}

func TestDocumentChangesDirectoryEqualityChecksIDEdges(t *testing.T) {
	leaf := func() *valueimpl.Node {
		return nodes.Ptr(valueimpl.NewString(valueimpl.KindOf("Leaf", "item"), 0, 0, "x", valueimpl.FlagTerminal))
	}
	first, second := leaf(), leaf()
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "link", Value: first}, {Name: "cycle", Value: nil}}).WithElems([]*valueimpl.Node{first, second, first}))
	nodes.D(root).SetFieldValueAt(1, root)
	a := changeGraphSnapshot(t, root)
	changed := cloneStored(root)
	nodes.D(changed).SetElem(2, valuetest.At(nodes.D(changed).Elem(1)), valueimpl.ShiftHeap)
	b := changeGraphSnapshot(t, changed)
	if a.graph.count() != b.graph.count() {
		t.Fatal("fixture must preserve directory size")
	}
	if equalChangeSnapshots(a, b) {
		t.Fatal("equal-sized graphs lost child alias topology")
	}
	changed = cloneStored(root)
	nodes.D(changed).SetFieldValueAt(0, valuetest.At(nodes.D(changed).Elem(1)))
	b = changeGraphSnapshot(t, changed)
	if a.graph.count() != b.graph.count() {
		t.Fatal("fixture must preserve directory size")
	}
	if equalChangeSnapshots(a, b) {
		t.Fatal("equal-sized graphs lost node-valued field identity")
	}
}

func TestDocumentChangesDirectoryEqualitySupportsChunkedChildStorage(t *testing.T) {
	root := nodes.Ptr(nodes.Data{}.WithElems(make([]*valueimpl.Node, snapshotChildChunkSize+1)))
	for i := range nodes.D(root).Len() {
		nodes.D(root).SetElem(i, nodes.Ptr(valueimpl.NewString(nil, 0, 0, "x", valueimpl.FlagTerminal)), valueimpl.ShiftHeap)
	}
	a := changeGraphSnapshot(t, root)
	// Build an equivalent immutable pointer directory with chunked root children.
	// Record identity/storage layout differs; edge IDs and observable output agree.
	b := &Snapshot{graph: snapshotGraph{root: a.graph.root, refs: make([]*snapshotRecord, a.graph.count())}}
	for i := range b.graph.refs {
		b.graph.refs[i] = a.graph.at(i)
	}
	chunked := *a.graph.at(0)
	ids := chunked.children
	chunked.children = nil
	chunked.childChunked = true
	b.graph.refs[0] = &chunked
	b.graph.childChunks = map[*snapshotRecord]*snapshotChildChunks{&chunked: {parts: [][]int{ids[:snapshotChildChunkSize], ids[snapshotChildChunkSize:]}, length: len(ids)}}
	if !equalChangeSnapshots(a, b) {
		t.Fatal("equivalent child storage differs")
	}
}
