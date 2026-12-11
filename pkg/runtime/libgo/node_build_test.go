package libgo

import (
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// NewNode gives a struct the elements it is given beside its fields, as the parser state's NewNode does: a walk
// of the tree reaches them, though Len does not report the elements of a struct.
func TestNewNodeStructElems(t *testing.T) {
	a := NewNode(sxirvalue.KindString, 0, 1, "a", nil, "", nil, nil)
	b := NewNode(sxirvalue.KindString, 1, 2, "b", nil, "", nil, nil)
	st := NewNode(sxirvalue.KindStruct, 0, 2, "", []*valueimpl.Node{a, b}, "T", valueimpl.Fields{{Name: "f", Value: a}}, nil)
	n, elems := sxirvalue.NodeOf(st), D(st).Len()
	if n.Kind() != sxirvalue.KindStruct || n.Type() != "T" || elems != 2 || n.Field("f").Text() != "a" {
		t.Fatalf("a struct with two elements and a field: kind %v, type %q, %d elements, field f %q", n.Kind(), n.Type(), elems, n.Field("f").Text())
	}
}
