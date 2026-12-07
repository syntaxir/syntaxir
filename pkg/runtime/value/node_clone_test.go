package value

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Clone copies a tree built without a generator: subtrees, element slices and cycles stay shared
// in the copy as they are in the original, and nothing of the copy aliases the original.
func TestCloneKeepsSharingAndCycles(t *testing.T) {
	leaf := new(valueimpl.Node)
	shared := []*valueimpl.Node{leaf, new(valueimpl.Node)}
	root, a, b := new(valueimpl.Node), new(valueimpl.Node), new(valueimpl.Node)
	list := new(valueimpl.Node)
	*list.D() = valueimpl.Data[valueimpl.Node]{Kind: valueimpl.ListValueKind}
	list.D().SetElems(shared)
	root.D().SetElems([]*valueimpl.Node{a, b, leaf})
	// a holds a list value whose elements are those of b; b also leads back to the root.
	a.D().Fields = valueimpl.Fields{{Name: "xs", Value: list}}
	b.D().Fields = valueimpl.Fields{{Name: "back", Value: root}}
	b.D().SetElems(shared)

	c := NodeOf(root).Clone()
	cr := c.p
	if cr == root || cr.D().Elem(0) == a {
		t.Fatal("Clone returned the original nodes")
	}
	ca, cb, cleaf := cr.D().Elem(0), cr.D().Elem(1), cr.D().Elem(2)
	if cleaf == leaf {
		t.Fatal("leaf was not copied")
	}
	xs, _ := ca.D().Fields.Get("xs")
	sa, _ := xs.(*valueimpl.Node).D().Flat()
	sb, _ := cb.D().Flat()
	if &sa[0] != &sb[0] || len(sa) != 2 {
		t.Error("a slice of elements that two nodes hold is not shared in the copy")
	}
	if &sa[0] == &shared[0] {
		t.Error("the copy aliases the original slice")
	}
	if sa[0] != cleaf {
		t.Error("a subtree reached through a list value and a child is not shared in the copy")
	}
	back, _ := cb.D().Fields.Get("back")
	if back.(*valueimpl.Node) != cr {
		t.Error("a cycle does not lead back to the copy's root")
	}
}

// Clone resolves the range of a node reached at a distance, and copies a scalar in a field into a
// box over the range of the node that holds it.
func TestCloneResolvesDistances(t *testing.T) {
	leaf := new(valueimpl.Node)
	*leaf.D() = valueimpl.Data[valueimpl.Node]{Kind: valueimpl.MatchKind, Start: 1, End: 2, Text: "x", Terminal: true}
	s := new(valueimpl.Node)
	*s.D() = valueimpl.Data[valueimpl.Node]{Kind: valueimpl.KindOf("S", ""), Start: 0, End: 3, Fields: valueimpl.Fields{{Name: "a", Value: leaf}, {Name: "n", Value: 7}}}
	h := NodeAt(s, 10)
	c := h.Clone()
	if c.Start() != 10 || c.End() != 13 || c.dist != 0 {
		t.Fatalf("clone range [%d, %d) at %d, want [10, 13) at 0", c.Start(), c.End(), c.dist)
	}
	if a := c.Field("a"); a.Start() != 11 || a.End() != 12 || a.dist != 0 || a.Text() != "x" {
		t.Fatalf("field a [%d, %d) at %d %q", a.Start(), a.End(), a.dist, a.Text())
	}
	box := h.Field("n").Clone()
	if box.Kind() != KindValue || box.Value() != 7 || box.Start() != 10 || box.End() != 13 || box.field != 0 {
		t.Fatalf("scalar clone %v [%d, %d)", box.Value(), box.Start(), box.End())
	}
}
