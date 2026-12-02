package valueimpl

import (
	"slices"
	"testing"
)

// TestDataElems checks the element methods on a flat and a chunked list with the same elements,
// and that only a list or a list value is read as chunked.
func TestDataElems(t *testing.T) {
	want := elems(0, 100)
	flat := Data[elem]{Kind: ListKind}.WithElems(slices.Clone(want))
	var chunked Data[elem]
	chunked.Kind = ListValueKind
	chunked.SetChunked(NewChunked(want))
	if flat.Chunked() != nil || chunked.Chunked() == nil {
		t.Fatal("Chunked does not tell the two forms apart")
	}
	for _, d := range []*Data[elem]{&flat, &chunked} {
		if d.Len() != len(want) || !slices.Equal(d.MaterializeElems(), want) || !slices.Equal(d.AppendElems(nil), want) {
			t.Fatalf("the elements of %v differ", d.Kind.Type)
		}
		for i, e := range d.All() {
			if d.Elem(i) != e || e != want[i] {
				t.Fatalf("element %d differs", i)
			}
		}
		cur, back := d.Cursor(), len(want)-1
		for i, e := range d.All() {
			if c, ok := cur.Next(); !ok || c != e {
				t.Fatalf("Cursor element %d differs", i)
			}
		}
		if _, ok := cur.Next(); ok {
			t.Fatal("Cursor reads past the end")
		}
		for i, e := range d.Backward() {
			if i != back || e != want[i] {
				t.Fatalf("Backward element %d differs", i)
			}
			back--
		}
		if back != -1 {
			t.Fatal("Backward stops early")
		}
	}
	if elems, ok := chunked.Flat(); ok || elems != nil {
		t.Fatal("Flat reports a chunked list as flat")
	}
	if elems, ok := flat.Flat(); !ok || len(elems) != len(want) {
		t.Fatal("Flat does not return the flat elements")
	}
	// A shared tree stays as it was when one holder replaces an element.
	other := Data[elem]{Kind: ListKind}
	other.InitElemsOf(&chunked)
	other.SetElem(5, nil)
	if chunked.Elem(5) != want[5] || other.Elem(5) != nil {
		t.Fatal("SetElem on a chunked list changes the shared tree")
	}
	// A tuple that takes the elements of a chunked list holds them flat.
	tuple := Data[elem]{Kind: TupleValueKind}
	tuple.InitElemsOf(&chunked)
	if tuple.Chunked() != nil || !slices.Equal(tuple.MaterializeElems(), want) {
		t.Fatal("a tuple holds a chunked list")
	}
	// A box holds its value in Box, which is never read as a chunked list.
	box := Data[elem]{Kind: BoxKind, Box: NewChunked(want)}
	if box.Chunked() != nil || box.Len() != 0 {
		t.Fatal("a box is read as a chunked list")
	}
	chunked.SetElems(want[:3])
	if chunked.Chunked() != nil || chunked.Box != nil || chunked.Len() != 3 {
		t.Fatal("SetElems leaves the tree")
	}
	chunked.SetChunked(nil)
	if chunked.Len() != 0 || chunked.Box != nil {
		t.Fatal("an empty tree is not an empty flat list")
	}
	defer func() {
		if recover() == nil {
			t.Error("SetChunked on a tuple does not panic")
		}
	}()
	tuple.SetChunked(NewChunked(want))
}
