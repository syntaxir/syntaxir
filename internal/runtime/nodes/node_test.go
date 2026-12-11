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
		if got := KindOfShape(ShapeOf(n)); got != k || value.NodeOf(n, nil).Kind() != k {
			t.Errorf("node of kind %v: KindOfShape = %v, Kind = %v", k, got, value.NodeOf(n, nil).Kind())
		}
	}
	n := Ptr(Data{Kind: valueimpl.MissingKind})
	if KindOfShape(ShapeOf(n)) != value.NodeOf(n, nil).Kind() {
		t.Errorf("missing token: KindOfShape = %v, Kind = %v", KindOfShape(ShapeOf(n)), value.NodeOf(n, nil).Kind())
	}
}

// D converts a *core.Node to the representation that it holds as its only field.
func TestDataConversion(t *testing.T) {
	if unsafe.Sizeof(valueimpl.Node{}) != unsafe.Sizeof(Data{}) {
		t.Fatalf("core.Node is %d bytes, Data %d", unsafe.Sizeof(valueimpl.Node{}), unsafe.Sizeof(Data{}))
	}
	n := NewNode(value.KindString, 3, 5, "ab", nil, "", nil, nil)
	if d := D(n); d.Start != 3 || d.End != 5 || d.Text != "ab" || n.Text() != "ab" || n.Start() != 3 {
		t.Fatalf("D(n) = %+v, n = %v [%d,%d)", *d, n, n.Start(), n.End())
	}
	c := Of(*D(n))
	if c.Text() != "ab" || c.End() != 5 {
		t.Fatalf("Of: %v [%d,%d)", &c, c.Start(), c.End())
	}
}
