//go:build sxir_reference_document_copies

package valueimpl

import "testing"

// copyHost allocates from the heap and counts the steps.
func copyHost(steps *int) *CopyHost {
	return &CopyHost{
		Node:   func(d Data[Node]) *Node { return &Node{d: d} },
		Slots:  func(n int) []*Node { return make([]*Node, n) },
		Fields: func(n int) Fields { return make(Fields, 0, n) },
		Step:   func() { *steps++ },
	}
}

// TestCopiesKeepReferences checks the copies of the reference control: a reference is copied once
// per parse, two distances of one node are two copies, a node at distance 0 is itself, ranges are
// resolved through shifts and chunk distances, and the stored graph does not change.
func TestCopiesKeepReferences(t *testing.T) {
	leaf := &Node{d: Data[Node]{kind: MatchKind, Start: 1, End: 2, text: "a", flags: FlagTerminal}}
	empty := &Node{d: Data[Node]{kind: SeqKind, Start: 2, End: 2}}
	pair := &Node{d: Data[Node]{kind: SeqKind, Start: 1, End: 3, fields: Fields{{Name: "f", Value: leaf}, {Name: "n", Value: 7}}}}
	pair.d.SetElems([]*Node{leaf, ShiftHeap(empty, 1), nil})
	var c Copies
	steps := 0
	h := copyHost(&steps)
	got := c.At(pair, 4, h)
	if got == pair || got.IsShift() || got.d.Start != 5 || got.d.End != 7 || pair.d.Start != 1 {
		t.Fatalf("copy at [%d,%d), stored at %d", got.d.Start, got.d.End, pair.d.Start)
	}
	elem0, _ := got.d.Elem(0)
	elem1, _ := got.d.Elem(1)
	elem2, _ := got.d.Elem(2)
	f, _ := got.d.fields.Get("f")
	n, _ := got.d.fields.Get("n")
	if elem0 != f || elem0.d.Start != 5 || elem0.d.text != "a" || n != 7 {
		t.Errorf("the leaf held twice is not one copy at 5: %v %v", elem0, f)
	}
	if elem1.IsShift() || elem1.d.Start != 7 || elem1.d.End != 7 || elem2 != nil {
		t.Errorf("the shifted empty node copies to [%d,%d), the nil element to %v", elem1.d.Start, elem1.d.End, elem2)
	}
	// Three nodes, three elements and two fields.
	if steps != 8 {
		t.Errorf("%d steps, want 8", steps)
	}
	if again := c.At(ShiftHeap(pair, 3), 1, h); again != got || steps != 8 {
		t.Error("the same reference copied again")
	}
	if other := c.At(pair, 5, h); other == got || other.d.Start != 6 {
		t.Error("another distance shares the copy")
	}
	if c.At(pair, 0, h) != pair || c.At(ShiftHeap(pair, 2), -2, h) != pair || c.At(nil, 3, h) != nil {
		t.Error("distance 0 or nil does not give the stored value")
	}
	// A chunked list under a distance copies to a chunked list of resolved copies.
	var elems []*Node
	for i := range int32(40) {
		elems = append(elems, &Node{d: Data[Node]{kind: MatchKind, Start: i, End: i + 1, flags: FlagTerminal}})
	}
	list := &Node{d: Data[Node]{kind: ListKind, Start: 0, End: 40}}
	list.d.SetChunked(NewChunked(elems).Shifted(2))
	cl := c.At(list, 1, h)
	if cl.d.Chunked() == nil || cl.d.Len() != 40 {
		t.Fatal("the chunked list did not copy to a chunked list")
	}
	for i, r := range cl.d.All() {
		if r.Dist != 0 || r.Node.IsShift() || r.Node.d.Start != int32(i)+3 {
			t.Fatalf("element %d at %d with distance %d", i, r.Node.d.Start, r.Dist)
		}
	}
	// A cycle reaches the copy.
	self := &Node{d: Data[Node]{kind: SeqKind, Start: 0, End: 1}}
	self.d.fields = Fields{{Name: "self", Value: self}}
	cs := c.At(self, 1, h)
	if v, _ := cs.d.fields.Get("self"); v != cs {
		t.Error("a cycle does not reach its copy")
	}
}
