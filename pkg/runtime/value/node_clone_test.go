package value

import (
	"runtime/debug"
	"testing"

	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Clone copies a tree built without a generator: subtrees, slice views and cycles stay shared in the
// copy as they are in the original, and nothing of the copy aliases the original.
func TestCloneKeepsSharingAndCycles(t *testing.T) {
	leaf := new(valueimpl.Node)
	shared := []*valueimpl.Node{leaf, new(valueimpl.Node)}
	values := []any{leaf, shared}
	root, a, b := new(valueimpl.Node), new(valueimpl.Node), new(valueimpl.Node)
	root.D().SetElems([]*valueimpl.Node{a, b, leaf})
	// a and b hold the same slice view in a field; b also holds it as its children.
	a.D().SetFields(valueimpl.Fields{{Name: "xs", Value: shared}, {Name: "vs", Value: values}})
	b.D().SetFields(valueimpl.Fields{{Name: "xs", Value: shared}, {Name: "back", Value: root}})
	b.D().SetElems(shared)

	c := NodeOf(root).Clone()
	cr := c.p
	if cr == root || valuetest.At(cr.D().Elem(0)) == a {
		t.Fatal("Clone returned the original nodes")
	}
	ca, cb, cleaf := valuetest.At(cr.D().Elem(0)), valuetest.At(cr.D().Elem(1)), valuetest.At(cr.D().Elem(2))
	if cleaf == leaf {
		t.Fatal("leaf was not copied")
	}
	xa, _ := ca.D().FieldValue("xs")
	xb, _ := cb.D().FieldValue("xs")
	sa, sb := xa.([]*valueimpl.Node), xb.([]*valueimpl.Node)
	if &sa[0] != &sb[0] || len(sa) != 2 {
		t.Error("a slice held by two fields is not shared in the copy")
	}
	if elems, _ := cb.D().Flat(); &sa[0] != &elems[0] {
		t.Error("a slice held as fields and as children is not shared in the copy")
	}
	if &sa[0] == &shared[0] {
		t.Error("the copy aliases the original slice")
	}
	if sa[0] != cleaf {
		t.Error("a subtree reached through a slice and a child is not shared in the copy")
	}
	vs, _ := ca.D().FieldValue("vs")
	if vs.([]any)[0] != cleaf || &vs.([]any)[1].([]*valueimpl.Node)[0] != &sa[0] {
		t.Error("nodes and slices inside a []any are not shared with the copy's")
	}
	back, _ := cb.D().FieldValue("back")
	if back.(*valueimpl.Node) != cr {
		t.Error("a cycle does not lead back to the copy's root")
	}
}

// Clone keeps a slice of elements shared between a list value in a field and the elements of a
// node, and a cycle through a field.
func TestCloneKeepsSharedListValues(t *testing.T) {
	leaf := new(valueimpl.Node)
	shared := []*valueimpl.Node{leaf, new(valueimpl.Node)}
	root, a, b := new(valueimpl.Node), new(valueimpl.Node), new(valueimpl.Node)
	list := new(valueimpl.Node)
	*list.D() = valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0)
	list.D().SetElems(shared)
	root.D().SetElems([]*valueimpl.Node{a, b, leaf})
	// a holds a list value whose elements are those of b; b also leads back to the root.
	a.D().SetFields(valueimpl.Fields{{Name: "xs", Value: list}})
	b.D().SetFields(valueimpl.Fields{{Name: "back", Value: root}})
	b.D().SetElems(shared)

	c := NodeOf(root).Clone()
	cr := c.p
	if cr == root || valuetest.At(cr.D().Elem(0)) == a {
		t.Fatal("Clone returned the original nodes")
	}
	ca, cb, cleaf := valuetest.At(cr.D().Elem(0)), valuetest.At(cr.D().Elem(1)), valuetest.At(cr.D().Elem(2))
	if cleaf == leaf {
		t.Fatal("leaf was not copied")
	}
	xs, _ := ca.D().FieldValue("xs")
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
	back, _ := cb.D().FieldValue("back")
	if back.(*valueimpl.Node) != cr {
		t.Error("a cycle does not lead back to the copy's root")
	}
}

// Clone resolves the range of a node reached at a distance, and copies a scalar in a field into a
// box over the range of the node that holds it.
func TestCloneResolvesDistances(t *testing.T) {
	leaf := new(valueimpl.Node)
	*leaf.D() = valueimpl.NewString(valueimpl.MatchKind, 1, 2, "x", valueimpl.FlagTerminal)
	s := new(valueimpl.Node)
	*s.D() = valueimpl.NewData(valueimpl.KindOf("S", ""), 0, 3, 0).WithFields(valueimpl.Fields{{Name: "a", Value: leaf}, {Name: "n", Value: 7}})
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
	// The Go slices in the fields of a node reached at a distance hold copies with resolved ranges.
	s.D().SetFields(append(s.D().AppendFields(nil), valueimpl.NodeField{Name: "xs", Value: []*valueimpl.Node{leaf, nil}}, valueimpl.NodeField{Name: "vs", Value: []any{leaf, 8}}))
	c = h.Clone()
	xs, _ := c.p.D().FieldValue("xs")
	vs, _ := c.p.D().FieldValue("vs")
	cx, cv := xs.([]*valueimpl.Node), vs.([]any)
	if cx[0] == leaf || cx[0].D().Start != 11 || cx[0].D().End != 12 || cx[1] != nil {
		t.Fatalf("[]*valueimpl.Node copy %v", cx)
	}
	if cv[0] != cx[0] || cv[1] != 8 {
		t.Fatalf("[]any copy %v, want the copy of the leaf shared and the scalar kept", cv)
	}
}

// Clone copies a tree deeper than a goroutine stack of 4 MiB would hold in a recursion. The nodes nest through
// elements and fields in turn, each holds one leaf that all share, and the deepest leads back to the root: the copy
// has the same sharing at every depth, also around those at which Clone leaves the stack.
func TestCloneDeep(t *testing.T) {
	for _, n := range []int{1, 255, 256, 257, 258, 511, 512, 513, 1_000_000} {
		leaf, root := new(valueimpl.Node), new(valueimpl.Node)
		last := new(valueimpl.Node)
		last.D().SetElems([]*valueimpl.Node{root, leaf})
		inner := last
		for i := range n {
			outer := root
			if i < n-1 {
				outer = new(valueimpl.Node)
			}
			if i%2 == 0 {
				outer.D().SetElems([]*valueimpl.Node{inner, leaf})
			} else {
				outer.D().SetFields(valueimpl.Fields{{Name: "in", Value: inner}, {Name: "leaf", Value: []any{leaf}}})
			}
			inner = outer
		}
		var c Node
		done := make(chan struct{})
		limit := debug.SetMaxStack(4 << 20)
		go func() { defer close(done); c = NodeOf(root).Clone() }()
		<-done
		debug.SetMaxStack(limit)

		var shared *valueimpl.Node
		at := c.p
		for i := n - 1; i >= -1; i-- {
			var in, l *valueimpl.Node
			if i%2 == 0 || i < 0 {
				in, l = valuetest.At(at.D().Elem(0)), valuetest.At(at.D().Elem(1))
			} else {
				v, _ := at.D().FieldValue("in")
				vs, _ := at.D().FieldValue("leaf")
				in, l = v.(*valueimpl.Node), vs.([]any)[0].(*valueimpl.Node)
			}
			if shared == nil {
				shared = l
			}
			if l != shared || l == leaf || at == root {
				t.Fatalf("%d levels: the copy of the node at %d does not share the copied leaf", n, i)
			}
			at = in
		}
		if at != c.p {
			t.Errorf("%d levels: the deepest node does not lead back to the root of the copy", n)
		}
	}
}
