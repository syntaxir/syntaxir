package document

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestSnapshotChunkedList checks that a snapshot of a tree whose list is chunked holds the same
// graph as a snapshot of the tree with the list flat: the same children through the handles, a
// shared element shared, and materialized trees that print the same.
func TestSnapshotChunkedList(t *testing.T) {
	for _, n := range []int{1, 40, 2000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			tree := func(chunked bool) *valueimpl.Node {
				shared := nodes.Ptr(nodes.Data{Kind: valueimpl.KindOf("Leaf", "leaf"), Text: "s", Terminal: true})
				elems := []*valueimpl.Node{shared, nil}
				for i := range n {
					elems = append(elems, nodes.Ptr(nodes.Data{Kind: valueimpl.KindOf("Leaf", "leaf"), Start: int32(i), End: int32(i + 1), Text: fmt.Sprint(i), Terminal: true}))
				}
				elems = append(elems, shared)
				list := nodes.Ptr(nodes.Data{Kind: valueimpl.KindOf(valueimpl.TypeList, "items"), End: int32(n)})
				if chunked {
					nodes.D(list).SetChunked(valueimpl.NewChunked(elems))
				} else {
					nodes.D(list).SetElems(elems)
				}
				return nodes.Ptr(nodes.Data{Kind: valueimpl.SeqKind, End: int32(n)}.WithElems([]*valueimpl.Node{list, shared}))
			}
			snap := func(root *valueimpl.Node) *Snapshot {
				g, err := freezeSnapshotGraph(&state.Parser{}, root)
				if err != nil {
					t.Fatal(err)
				}
				return &Snapshot{graph: g}
			}
			flat, chunked := snap(tree(false)), snap(tree(true))
			fl, cl := flat.Root().Child(0), chunked.Root().Child(0)
			if fl.ChildCount() != cl.ChildCount() || cl.ChildCount() != n+3 {
				t.Fatalf("%d children, want %d", cl.ChildCount(), fl.ChildCount())
			}
			for i := range cl.ChildCount() {
				if cl.Child(i).Valid() != fl.Child(i).Valid() || cl.Child(i).Text() != fl.Child(i).Text() {
					t.Fatalf("child %d differs", i)
				}
			}
			if cl.Child(0) != cl.Child(n+2) || cl.Child(0) != chunked.Root().Child(1) {
				t.Fatal("the shared element is not shared")
			}
			for _, m := range []value.Node{chunked.Materialize(), chunked.Materialize()} {
				if got, want := m.String(), flat.Materialize().String(); got != want {
					t.Fatalf("materialized %.200s, want %.200s", got, want)
				}
			}
		})
	}
}
