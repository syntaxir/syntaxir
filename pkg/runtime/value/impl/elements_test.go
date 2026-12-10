package valueimpl

import (
	"slices"
	"testing"
)

// TestDataElems checks the element methods on a flat and a chunked list with the same elements,
// and that only a list or a list value is read as chunked.
func TestDataElems(t *testing.T) {
	want := elems(0, 100)
	flat := Data[elem]{kind: ListKind}.WithElems(slices.Clone(want))
	var chunked Data[elem]
	chunked.kind = ListValueKind
	chunked.SetChunked(NewChunked(want))
	if flat.Chunked() != nil || chunked.Chunked() == nil {
		t.Fatal("Chunked does not tell the two forms apart")
	}
	for _, d := range []*Data[elem]{&flat, &chunked} {
		if d.Len() != len(want) || !slices.Equal(d.MaterializeElems(shiftElem), want) || !slices.Equal(d.AppendElems(nil, shiftElem), want) {
			t.Fatalf("the elements of %v differ", d.kind.Type)
		}
		for i, r := range d.All() {
			if e, dist := d.Elem(i); e != r.Node || dist != r.Dist || e != want[i] || dist != 0 {
				t.Fatalf("element %d differs", i)
			}
		}
		cur, back := d.Cursor(), len(want)-1
		for i, r := range d.All() {
			if c, dist, ok := cur.Next(); !ok || c != r.Node || dist != r.Dist {
				t.Fatalf("Cursor element %d differs", i)
			}
		}
		if _, _, ok := cur.Next(); ok {
			t.Fatal("Cursor reads past the end")
		}
		for i, r := range d.Backward() {
			if e := r.Node; i != back || e != want[i] {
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
	other := Data[elem]{kind: ListKind}
	other.InitElemsOf(&chunked, shiftElem)
	other.SetElem(5, nil, shiftElem)
	if e, _ := chunked.Elem(5); e != want[5] {
		t.Fatal("SetElem on a chunked list changes the shared tree")
	}
	if e, _ := other.Elem(5); e != nil {
		t.Fatal("SetElem on a chunked list changes the shared tree")
	}
	// A tuple that takes the elements of a chunked list holds them flat.
	tuple := Data[elem]{kind: TupleValueKind}
	tuple.InitElemsOf(&chunked, shiftElem)
	if tuple.Chunked() != nil || !slices.Equal(tuple.MaterializeElems(shiftElem), want) {
		t.Fatal("a tuple holds a chunked list")
	}
	// The elements of a list under a distance are read at it, and a flat copy of them holds
	// shifts of them.
	var shifted Data[elem]
	shifted.kind = ListValueKind
	shifted.SetChunked(NewChunked(want).Shifted(3))
	for i, r := range shifted.All() {
		if e, dist := shifted.Elem(i); e != want[i] || dist != 3 || r.Node != e || r.Dist != 3 {
			t.Fatalf("element %d of a shifted list is %v at %d", i, e, dist)
		}
	}
	flatShifted := Data[elem]{kind: TupleValueKind}
	flatShifted.InitElemsOf(&shifted, shiftElem)
	for i, x := range flatShifted.MaterializeElems(shiftElem) {
		if resolved(x, 0) != (eref{want[i], 3}) {
			t.Fatalf("flat element %d is %v", i, x)
		}
	}
	// A box holds its value in Box, which is never read as a chunked list.
	box := Data[elem]{kind: BoxKind}.WithBox(NewChunked(want))
	if box.Chunked() != nil || box.Len() != 0 {
		t.Fatal("a box is read as a chunked list")
	}
	chunked.SetElems(want[:3])
	if chunked.Chunked() != nil || chunked.form() != formElems || chunked.Len() != 3 {
		t.Fatal("SetElems leaves the tree")
	}
	chunked.SetChunked(nil)
	if chunked.Len() != 0 || chunked.form() != formNone {
		t.Fatal("an empty tree is not an empty flat list")
	}
	defer func() {
		if recover() == nil {
			t.Error("SetChunked on a tuple does not panic")
		}
	}()
	tuple.SetChunked(NewChunked(want))
}

// TestDataElemsAt checks the elements of a list reached at a distance: each is the shift of the
// element under that distance plus the one its list places it at, in a new slice, and at the
// distance 0 they are the elements as MaterializeElems and AppendElems give them.
func TestDataElemsAt(t *testing.T) {
	want := elems(0, 100)
	flat := Data[elem]{kind: ListKind}.WithElems(slices.Clone(want))
	var chunked Data[elem]
	chunked.kind = ListValueKind
	chunked.SetChunked(NewChunked(want).Shifted(3))
	for _, c := range []struct {
		d    *Data[elem]
		list int32 // the distance at which the list places every element
	}{{&flat, 0}, {&chunked, 3}} {
		for _, dist := range []int32{0, 4, -3} {
			got := c.d.MaterializeElemsAt(dist, shiftElem)
			appended := c.d.AppendElemsAt([]*elem{nil}, dist, shiftElem)[1:]
			for i, w := range want {
				if r := resolved(got[i], 0); r != resolved(w, c.list+dist) {
					t.Fatalf("list at %d, distance %d: element %d is %v", c.list, dist, i, r)
				}
				if resolved(appended[i], 0) != resolved(got[i], 0) {
					t.Fatalf("list at %d, distance %d: AppendElemsAt differs at %d", c.list, dist, i)
				}
			}
			if dist != 0 && c.d == &flat && &got[0] == &flat.flat()[0] {
				t.Fatal("MaterializeElemsAt returns the node's own slice under a distance")
			}
		}
	}
}

// elemShifter is a Shifter that is a method value, as the shifter of a parser is: it allocates when
// the function it is passed to keeps it.
type elemShifter struct{ calls int }

func (s *elemShifter) shift(x *elem, d int32) *elem {
	s.calls++
	return x
}

// TestElemsAtKeepNoShifter checks that reading the elements of a list at a distance keeps neither
// the Shifter nor anything else: with room for the elements and a Shifter that allocates nothing,
// AppendElemsAt allocates nothing for a flat and for a chunked list, at the distance 0 and at
// another one. A read that kept the Shifter would allocate the method value on every call.
func TestElemsAtKeepNoShifter(t *testing.T) {
	want := elems(0, 100)
	flat := Data[elem]{kind: ListKind}.WithElems(slices.Clone(want))
	var chunked Data[elem]
	chunked.kind = ListValueKind
	chunked.SetChunked(NewChunked(want).Shifted(3))
	s := &elemShifter{}
	dst := make([]*elem, 0, len(want))
	for _, c := range []struct {
		name string
		d    *Data[elem]
	}{{"flat", &flat}, {"chunked", &chunked}} {
		for _, dist := range []int32{0, 4} {
			got := testing.AllocsPerRun(20, func() {
				dst = c.d.AppendElemsAt(dst[:0], dist, s.shift)
			})
			if got != 0 {
				t.Errorf("%s list at the distance %d: AppendElemsAt allocates %v times, want 0", c.name, dist, got)
			}
			if len(dst) != len(want) {
				t.Fatalf("%s list at the distance %d: %d elements, want %d", c.name, dist, len(dst), len(want))
			}
		}
	}
	if s.calls == 0 {
		t.Fatal("no element was shifted")
	}
}
