package valueimpl

import (
	"slices"
	"testing"
)

// TestShiftObjects checks the normal form of shift objects and that the methods of a stored node
// read a shift object as its target at its distance.
func TestShiftObjects(t *testing.T) {
	leaf := &Node{d: Data[Node]{Kind: MatchKind, Start: 2, End: 5, Text: "abc", Terminal: true}}
	tuple := &Node{d: Data[Node]{Kind: SeqKind, Start: 1, End: 6}.WithElems([]*Node{leaf, nil})}
	s := ShiftHeap(tuple, 10)
	if !s.IsShift() || Target(s) != tuple || Target(tuple) != tuple || Target(nil) != nil {
		t.Fatal("Target does not give the target of a shift object")
	}
	if x, d := Follow(s, 1); x != tuple || d != 11 {
		t.Fatalf("Follow = %p, %d", x, d)
	}
	// Normal form: no shift of a shift, and none at the distance 0.
	if ss := ShiftHeap(s, 5); Target(ss) != tuple || ss.d.Start != 15 {
		t.Fatal("a shift of a shift is not a shift of the target")
	}
	if ShiftHeap(s, -10) != tuple || ShiftHeap(tuple, 0) != tuple || ShiftHeap(nil, 3) != nil {
		t.Fatal("a distance of 0 does not give the node itself")
	}
	if s.Start() != 11 || s.End() != 16 || s.Len() != 2 || s.Type() != tuple.Type() || s.Rule() != tuple.Rule() || s.Shape() != tuple.Shape() || s.IsTerminal() {
		t.Fatalf("shifted tuple: [%d, %d) len %d type %q shape %v", s.Start(), s.End(), s.Len(), s.Type(), s.Shape())
	}
	sl := ShiftHeap(leaf, -2)
	if sl.Start() != 0 || sl.End() != 3 || sl.Text() != "abc" || sl.Value() != "abc" || !sl.IsTerminal() || sl.FieldsVisible() {
		t.Fatalf("shifted leaf: [%d, %d) %q", sl.Start(), sl.End(), sl.Text())
	}
}

// TestElementPathByReference checks that a capture is located by the reference it denotes, the
// stored node and the distance, and not by the pointer that a slot holds: two shift objects of the
// same node at the same distance are the same element, and a node and its shift are not.
func TestElementPathByReference(t *testing.T) {
	leaf := &Node{d: Data[Node]{Kind: MatchKind, Start: 2, End: 5, Text: "abc", Terminal: true}}
	other := &Node{d: Data[Node]{Kind: MatchKind, Start: 5, End: 6, Text: "d", Terminal: true}}
	inner := &Node{d: Data[Node]{Kind: SeqKind, Start: 2, End: 5}.WithElems([]*Node{leaf})}
	// The nested tuple is reached through a shift, so its element is at the distance 3.
	outer := &Node{d: Data[Node]{Kind: SeqKind, Start: 5, End: 9}.WithElems([]*Node{ShiftHeap(other, 1), ShiftHeap(inner, 3)})}
	cases := []struct {
		name  string
		x     *Node
		path  []int
		found bool
	}{
		{"another shift object of the same reference", ShiftHeap(other, 1), []int{0}, true},
		{"the stored node at another distance", other, nil, false},
		{"an element of a shifted nested tuple", ShiftHeap(leaf, 3), []int{1, 0}, true},
		{"the nested element without its distance", leaf, nil, false},
		{"the shifted nested tuple", ShiftHeap(inner, 3), []int{1}, true},
	}
	for _, c := range cases {
		path, found := ElementPathOf(outer, c.x)
		if found != c.found || !slices.Equal(path, c.path) {
			t.Errorf("%s: path %v, %v; want %v, %v", c.name, path, found, c.path, c.found)
		}
	}
	// A capture whose value is a fresh shift object of an element is located at that element.
	outer.d.Fields = Fields{{Name: "x", Value: ShiftHeap(leaf, 3)}}
	if locs := CaptureLocationsOf(ShiftHeap(outer, 7)); len(locs) != 1 || locs[0].Side || !slices.Equal(locs[0].Path, []int{1, 0}) {
		t.Fatalf("capture locations of a shifted node = %+v", locs)
	}
}
