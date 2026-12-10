package valueimpl

import (
	"slices"
	"testing"
)

// TestShiftObjects checks the normal form of shift objects and that the methods of a stored node
// read a shift object as its target at its distance.
func TestShiftObjects(t *testing.T) {
	leaf := &Node{d: Data[Node]{kind: MatchKind, Start: 2, End: 5, text: "abc", flags: FlagTerminal}}
	tuple := &Node{d: Data[Node]{kind: SeqKind, Start: 1, End: 6}.WithElems([]*Node{leaf, nil})}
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
	leaf := &Node{d: Data[Node]{kind: MatchKind, Start: 2, End: 5, text: "abc", flags: FlagTerminal}}
	other := &Node{d: Data[Node]{kind: MatchKind, Start: 5, End: 6, text: "d", flags: FlagTerminal}}
	inner := &Node{d: Data[Node]{kind: SeqKind, Start: 2, End: 5}.WithElems([]*Node{leaf})}
	// The nested tuple is reached through a shift, so its element is at the distance 3.
	outer := &Node{d: Data[Node]{kind: SeqKind, Start: 5, End: 9}.WithElems([]*Node{ShiftHeap(other, 1), ShiftHeap(inner, 3)})}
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
	outer.d.fields = Fields{{Name: "x", Value: ShiftHeap(leaf, 3)}}
	if locs := CaptureLocationsOf(ShiftHeap(outer, 7)); len(locs) != 1 || locs[0].Side || !slices.Equal(locs[0].Path, []int{1, 0}) {
		t.Fatalf("capture locations of a shifted node = %+v", locs)
	}
}

// TestShiftField checks that a field read at a distance gives its node under that distance, and
// each node of a slice of nodes or of a []any, nested ones included, in a new slice that shares and
// cycles as the stored one does, a slice of nodes held twice included, that an empty or nil slice
// never takes the result of another, and that other values and a read at distance 0 keep the value.
func TestShiftField(t *testing.T) {
	leaf := &Node{d: Data[Node]{kind: MatchKind, Start: 2, End: 3}}
	if ShiftField(leaf, 0, ShiftHeap) != leaf || ShiftField(7, 5, ShiftHeap) != 7 || ShiftField((*Node)(nil), 5, ShiftHeap).(*Node) != nil {
		t.Fatal("a read at distance 0, a scalar or a nil node changed")
	}
	if n := ShiftField(leaf, 5, ShiftHeap).(*Node); Target(n) != leaf || n.Start() != 7 {
		t.Fatal("a node field does not read at the distance")
	}
	nodesField := []*Node{leaf, nil}
	got := ShiftField(nodesField, 5, ShiftHeap).([]*Node)
	if len(got) != 2 || got[0].Start() != 7 || got[1] != nil || nodesField[0] != leaf {
		t.Fatal("a slice of nodes does not read at the distance, or the stored one changed")
	}
	inner := []any{leaf, "x"}
	outer := []any{inner, inner, nil}
	outer[2] = outer // a slice that holds itself
	res := ShiftField(outer, 5, ShiftHeap).([]any)
	a, b := res[0].([]any), res[1].([]any)
	if &a[0] != &b[0] || a[0].(*Node).Start() != 7 || a[1] != "x" || &res[2].([]any)[0] != &res[0] {
		t.Fatal("a nested []any does not read at the distance, share or cycle as stored")
	}
	if inner[0] != leaf {
		t.Fatal("the stored []any changed")
	}
	twice := ShiftField([]any{nodesField, nodesField}, 5, ShiftHeap).([]any)
	c, e := twice[0].([]*Node), twice[1].([]*Node)
	if &c[0] != &e[0] || c[0].Start() != 7 {
		t.Fatal("a slice of nodes held twice is not read once at the distance")
	}
	// Empty slices: one without storage has no first element to key it, and one with storage
	// shares its first element's address with a longer slice of the same array, which its length
	// tells apart; neither takes the result of another slice.
	backing := make([]*Node, 1, 2)
	backing[0] = leaf
	anyBacking := make([]any, 1, 2)
	anyBacking[0] = leaf
	mixed := ShiftField([]any{[]*Node{}, []any{}, backing[:0], backing[:1], anyBacking[:0], anyBacking[:1], []*Node(nil)}, 5, ShiftHeap).([]any)
	if n := mixed[0].([]*Node); n == nil || len(n) != 0 {
		t.Fatal("an empty slice of nodes does not read as an empty slice")
	}
	if n := mixed[1].([]any); n == nil || len(n) != 0 {
		t.Fatal("an empty []any does not read as an empty slice")
	}
	if n, m := mixed[2].([]*Node), mixed[3].([]*Node); len(n) != 0 || len(m) != 1 || m[0].Start() != 7 {
		t.Fatal("an empty slice of nodes takes the result of a longer slice of its array, or the other way")
	}
	if n, m := mixed[4].([]any), mixed[5].([]any); len(n) != 0 || len(m) != 1 || m[0].(*Node).Start() != 7 {
		t.Fatal("an empty []any takes the result of a longer slice of its array, or the other way")
	}
	if mixed[6].([]*Node) != nil {
		t.Fatal("a nil slice of nodes does not stay nil")
	}
}
