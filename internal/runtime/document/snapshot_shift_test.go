package document

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestSnapshotFreezesReferences checks that freezing identifies a node by its reference: two shift
// objects of one node at one distance are one record, the node at another distance is another,
// and every record holds the range resolved at its distance.
func TestSnapshotFreezesReferences(t *testing.T) {
	x := nodes.Ptr(nodes.Data{Kind: valueimpl.MatchKind, Start: 0, End: 1, Text: "x", Terminal: true})
	root := nodes.Ptr(nodes.Data{Kind: valueimpl.SeqKind, Start: 0, End: 6}.WithElems([]*valueimpl.Node{
		x, valueimpl.ShiftHeap(x, 4), valueimpl.ShiftHeap(x, 4),
	}))
	nodes.D(root).Fields = valueimpl.Fields{{Name: "g", Value: valueimpl.ShiftHeap(x, 4)}}
	g, err := freezeSnapshotGraph(&state.Parser{}, valueimpl.ShiftHeap(root, 10))
	if err != nil {
		t.Fatal(err)
	}
	if g.count() != 3 {
		t.Fatalf("%d records, want 3: the root, x at 0 and x at 4", g.count())
	}
	s := &Snapshot{graph: g}
	r := s.Root()
	at0, at4, again := r.Child(0), r.Child(1), r.Child(2)
	if at4 != again || at4 == at0 {
		t.Fatal("records do not follow the references")
	}
	if f, _ := r.Field("g"); f != at4 {
		t.Fatal("the field holds another record than the element of the same reference")
	}
	for _, c := range []struct {
		n          SnapshotNode
		start, end int32
	}{{r, 10, 16}, {at0, 10, 11}, {at4, 14, 15}} {
		if c.n.Start() != c.start || c.n.End() != c.end {
			t.Errorf("record at [%d, %d), want [%d, %d)", c.n.Start(), c.n.End(), c.start, c.end)
		}
	}
	if r.Type() != root.Type() || at4.Text() != "x" {
		t.Error("a record does not hold its target's content")
	}
}
