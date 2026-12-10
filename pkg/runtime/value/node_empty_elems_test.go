package value

import (
	"encoding/json"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// emptyElemsTree builds a tree whose nodes without elements hold empty as their element slice: a
// tuple whose elements are an empty list node and a struct, whose field holds an empty list value,
// and an empty tuple.
func emptyElemsTree(empty func() []*valueimpl.Node) Node {
	withElems := func(d valueimpl.Data[valueimpl.Node], elems []*valueimpl.Node) *valueimpl.Node {
		n := stored(d)
		n.D().SetElems(elems)
		return n
	}
	items := withElems(valueimpl.NewData(valueimpl.KindOf(valueimpl.TypeList, "items"), 0, 0, 0), empty())
	xs := withElems(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0), empty())
	s := stored(valueimpl.NewData(valueimpl.KindOf("S", ""), 0, 0, 0).WithFields(valueimpl.Fields{{Name: "xs", Value: xs}}))
	tuple := withElems(valueimpl.NewData(valueimpl.KindOf(valueimpl.TypeTuple, "unit"), 0, 0, 0), empty())
	return NodeOf(withElems(valueimpl.NewData(valueimpl.KindOf(valueimpl.TypeTuple, "file"), 0, 0, 0),
		[]*valueimpl.Node{items, s, tuple}))
}

// emptyNodes returns the nodes without elements of a tree of emptyElemsTree.
func emptyNodes(root Node) []Node {
	return []Node{root.Elem(0), root.Elem(1).Field("xs"), root.Elem(2)}
}

// TestEmptyElemsReadAsNil pins that no reader tells a nil element slice from an empty one: the parser
// state leaves either in a node without elements, and the readers of the representation and of the
// handle, the clone, JSON, String and Walk read both as no elements.
func TestEmptyElemsReadAsNil(t *testing.T) {
	read := func(root Node) string {
		t.Helper()
		out := root.String() + "\n" + walkTrace(t, root)
		js, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		out += string(js) + "\n"
		clone := root.Clone()
		js, err = json.Marshal(clone)
		if err != nil {
			t.Fatal(err)
		}
		out += clone.String() + "\n" + walkTrace(t, clone) + string(js) + "\n"
		for _, n := range emptyNodes(root) {
			js, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			out += n.String() + " " + n.Clone().String() + " " + string(js) + "\n"
		}
		return out
	}
	nilTree := emptyElemsTree(func() []*valueimpl.Node { return nil })
	emptyTree := emptyElemsTree(func() []*valueimpl.Node { return []*valueimpl.Node{} })
	if a, b := read(nilTree), read(emptyTree); a != b {
		t.Fatalf("a nil element slice reads\n%s\nand an empty one\n%s", a, b)
	}
	for _, tree := range []Node{nilTree, emptyTree} {
		for _, n := range emptyNodes(tree) {
			if n.Len() != 0 {
				t.Fatalf("%s has %d elements", n, n.Len())
			}
			for range n.Elems() {
				t.Fatalf("%s yields an element", n)
			}
			d := n.d()
			flat, ok := d.Flat()
			if !ok || len(flat) != 0 || d.Chunked() != nil || len(d.MaterializeElems(nil)) != 0 ||
				len(d.MaterializeElemsAt(1, nil)) != 0 || len(d.AppendElems(nil, nil)) != 0 {
				t.Fatalf("%s reads as elements", n)
			}
			for range d.All() {
				t.Fatalf("%s yields an element through All", n)
			}
			for range d.Backward() {
				t.Fatalf("%s yields an element through Backward", n)
			}
			if cur := d.Cursor(); func() bool { _, _, ok := cur.Next(); return ok }() {
				t.Fatalf("%s yields an element through its cursor", n)
			}
		}
	}
}
