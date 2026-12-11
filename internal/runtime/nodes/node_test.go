package nodes

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// KindOfShape and core.Node.Kind map shapes to kinds by separate copies of one table.
func TestKindOfShape(t *testing.T) {
	kinds := []value.NodeKind{value.KindString, value.KindTuple, value.KindList, value.KindError, value.KindStruct, value.KindTupleValue, value.KindListValue, value.KindValue}
	for _, k := range kinds {
		n := NewNode(k, 0, 0, "", nil, "T", nil, 1)
		if got := KindOfShape(ShapeOf(n)); got != k || value.NodeOf(n).Kind() != k {
			t.Errorf("node of kind %v: KindOfShape = %v, Kind = %v", k, got, value.NodeOf(n).Kind())
		}
	}
	n := Ptr(valueimpl.NewData(valueimpl.MissingKind, 0, 0, 0))
	if KindOfShape(ShapeOf(n)) != value.NodeOf(n).Kind() {
		t.Errorf("missing token: KindOfShape = %v, Kind = %v", KindOfShape(ShapeOf(n)), value.NodeOf(n).Kind())
	}
}

// D converts a *core.Node to the representation that it holds as its only field.
func TestDataConversion(t *testing.T) {
	if unsafe.Sizeof(valueimpl.Node{}) != unsafe.Sizeof(Data{}) {
		t.Fatalf("core.Node is %d bytes, Data %d", unsafe.Sizeof(valueimpl.Node{}), unsafe.Sizeof(Data{}))
	}
	n := NewNode(value.KindString, 3, 5, "ab", nil, "", nil, nil)
	if d := D(n); d.Start != 3 || d.End != 5 || d.Text() != "ab" || n.Text() != "ab" || n.Start() != 3 {
		t.Fatalf("D(n) = %+v, n = %v [%d,%d)", *d, n, n.Start(), n.End())
	}
	c := Of(*D(n))
	if c.Text() != "ab" || c.End() != 5 {
		t.Fatalf("Of: %v [%d,%d)", &c, c.Start(), c.End())
	}
}

// ConvertOwned converts a string, tuple or list node in place and reports false for any other node,
// a shift object included: its kind has no base, so it is left as it is and the caller copies it.
func TestConvertOwnedRejectsShift(t *testing.T) {
	ks := NewNodeTypeKinds("T")
	n := Ptr(valueimpl.NewString(valueimpl.MatchKind, 1, 3, "ab", 0))
	if !ks.ConvertOwned(n) || D(n).Kind() != ks[valueimpl.BaseString] {
		t.Fatalf("string node: kind %v after ConvertOwned, want %v", D(n).Kind(), ks[valueimpl.BaseString])
	}
	s := valueimpl.ShiftHeap(Ptr(valueimpl.NewString(valueimpl.MatchKind, 1, 3, "ab", 0)), 2)
	if !s.IsShift() {
		t.Fatal("ShiftHeap gave no shift object")
	}
	if ks.ConvertOwned(s) {
		t.Fatal("ConvertOwned converted a shift object")
	}
	if D(s).Kind() != valueimpl.ShiftKind || !s.IsShift() {
		t.Fatalf("shift object changed: kind %v", D(s).Kind())
	}
	if ks.ConvertOwned(nil) {
		t.Fatal("ConvertOwned converted nil")
	}
}

// NewNode gives a struct the elements it is given beside its fields, as the library's NewNode does: a walk
// of the tree reaches them, though Len does not report the elements of a struct.
func TestNewNodeStructElems(t *testing.T) {
	a := NewNode(value.KindString, 0, 1, "a", nil, "", nil, nil)
	b := NewNode(value.KindString, 1, 2, "b", nil, "", nil, nil)
	st := NewNode(value.KindStruct, 0, 2, "", []*valueimpl.Node{a, b}, "T", valueimpl.Fields{{Name: "f", Value: a}}, nil)
	n, elems := value.NodeOf(st), D(st).Len()
	if n.Kind() != value.KindStruct || n.Type() != "T" || elems != 2 || n.Field("f").Text() != "a" {
		t.Fatalf("a struct with two elements and a field: kind %v, type %q, %d elements, field f %q", n.Kind(), n.Type(), elems, n.Field("f").Text())
	}
}
