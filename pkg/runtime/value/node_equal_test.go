package value

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// equalTree builds, with new allocations on every call, a struct P{A: "a", B: ["b", 7]} over
// [0, 4) whose fields are held as values in the layout A, B, and whose list holds a string and a
// box. variant changes one aspect of the tree, which Equal must see.
func equalTree(variant string) Node {
	str := func(s string, start, end int32) *valueimpl.Node {
		return stored(valueimpl.NewString(valueimpl.MatchKind, start, end, s, 0))
	}
	a := str("a", 0, 1)
	if variant == "terminal" {
		a = stored(valueimpl.NewString(valueimpl.MatchKind, 0, 1, "a", valueimpl.FlagTerminal))
	}
	text, boxed := "b", any(7)
	start, end := int32(0), int32(4)
	rule := ""
	switch variant {
	case "text":
		text = "c"
	case "box":
		boxed = 8
	case "start":
		start = 1
	case "end":
		end = 5
	}
	b := str(text, 2, 3)
	if variant == "element distance" {
		// The same stored element, placed one further by its list.
		b = valueimpl.ShiftHeap(str(text, 1, 2), 1)
		b = valueimpl.ShiftHeap(b, 1)
	}
	box := stored(valueimpl.NewData(valueimpl.BoxKind, 3, 4, 0).WithBox(boxed))
	elems := []*valueimpl.Node{b, box}
	if variant == "element order" {
		elems = []*valueimpl.Node{box, b}
	}
	if variant == "rule" {
		rule = "r"
	}
	listType := valueimpl.TypeList
	if variant == "kind" {
		listType = valueimpl.TypeTuple
	}
	list := stored(valueimpl.NewElems(valueimpl.KindOf(listType, rule), 2, 4, elems, 0))
	typ := "P"
	if variant == "type" {
		typ = "Q"
	}
	k := valueimpl.KindOf(typ, "").WithLayout([]string{"A", "B"})
	d := valueimpl.NewData(k, start, end, 0)
	switch variant {
	case "pairs":
		d = valueimpl.NewData(k.Plain(), start, end, 0).WithFields(valueimpl.Fields{{Name: "A", Value: a}, {Name: "B", Value: list}})
	case "field order":
		d = valueimpl.NewData(k.Plain(), start, end, 0).WithFields(valueimpl.Fields{{Name: "B", Value: list}, {Name: "A", Value: a}})
	case "field name":
		d = valueimpl.NewData(k.Plain(), start, end, 0).WithFields(valueimpl.Fields{{Name: "A", Value: a}, {Name: "C", Value: list}})
	case "field value":
		d = d.WithValues([]any{a, 7})
	default:
		d = d.WithValues([]any{a, list})
	}
	return NodeOf(stored(d))
}

// Equal compares what a reader sees: two trees built apart are equal, the struct held as values in
// its layout is equal to the same struct held as pairs, and a change of any one aspect (kind, rule,
// range, text, whether a node is a leaf, box, elements and their distances, field names, order and
// values) is seen.
func TestEqualComparesEachAspect(t *testing.T) {
	x, y := equalTree(""), equalTree("")
	if x == y || !Equal(x, y) {
		t.Fatalf("two trees built apart: same handle %v, Equal %v", x == y, Equal(x, y))
	}
	if !Equal(x, x) || !Equal(Node{}, Node{}) || Equal(x, Node{}) || Equal(Node{}, x) {
		t.Fatal("Equal of a node with itself or of the zero Node")
	}
	if p := equalTree("pairs"); !Equal(x, p) || !Equal(p, x) {
		t.Fatal("the struct held as values differs from the struct held as pairs")
	}
	for _, v := range []string{"text", "box", "start", "end", "element distance", "element order", "rule", "type", "terminal", "kind", "field order", "field name", "field value"} {
		z := equalTree(v)
		if Equal(x, z) || Equal(z, x) {
			t.Errorf("a tree with another %s compares equal", v)
		}
	}
	// Nodes of one named node type, one converted from a tuple and one from a list, differ by their
	// kind alone.
	elems := []*valueimpl.Node{stored(valueimpl.NewString(valueimpl.MatchKind, 0, 1, "a", 0))}
	tuple := NodeOf(stored(valueimpl.NewElems(valueimpl.NodeTypeKind("L", valueimpl.BaseTuple), 0, 1, elems, 0)))
	list := NodeOf(stored(valueimpl.NewElems(valueimpl.NodeTypeKind("L", valueimpl.BaseList), 0, 1, elems, 0)))
	if tuple.Type() != list.Type() || Equal(tuple, list) {
		t.Errorf("a tuple and a list of the type L: types %q and %q, Equal %v", tuple.Type(), list.Type(), Equal(tuple, list))
	}
	// A handle places its node at a distance: the same tree placed further is another value.
	if s, _ := StoredOf(x); Equal(x, NodeAt(s, 1)) {
		t.Error("a tree placed one further compares equal")
	}
}

// Equal compares the visible fields only: the captures of a node without source information are
// not read, and a node that shows its captures differs from one that does not.
func TestEqualReadsVisibleFields(t *testing.T) {
	node := func(capture string, labeled bool) Node {
		d := valueimpl.NewString(valueimpl.MatchKind, 0, 1, "a", 0)
		d.AttachFields([]string{"x"}, []*valueimpl.Node{stored(valueimpl.NewString(valueimpl.MatchKind, 0, 1, capture, 0))}, make(valueimpl.Fields, 0, 1), nil)
		d.SetLabeled(labeled)
		return NodeOf(stored(d))
	}
	if !Equal(node("a", false), node("b", false)) {
		t.Error("hidden captures take part")
	}
	if Equal(node("a", true), node("b", true)) {
		t.Error("visible captures do not take part")
	}
	if Equal(node("a", true), node("a", false)) {
		t.Error("a node that shows its captures equals one that does not")
	}
}

// Equal compares a cyclic graph as the graph it forms, and a list deeper than the goroutine stack
// would hold in a recursion.
func TestEqualCyclesAndDepth(t *testing.T) {
	cycle := func(text string) Node {
		k := valueimpl.KindOf("C", "").WithLayout([]string{"Next", "Text"})
		n := stored(valueimpl.NewData(k, 0, 0, 0))
		*n.D() = n.D().WithValues([]any{n, text})
		return NodeOf(n)
	}
	if !Equal(cycle("a"), cycle("a")) || Equal(cycle("a"), cycle("b")) {
		t.Error("cyclic structs")
	}
	deep := func(leaf string) Node {
		n := stored(valueimpl.NewString(valueimpl.MatchKind, 0, 1, leaf, 0))
		for range 300_000 {
			n = stored(valueimpl.NewElems(valueimpl.SeqKind, 0, 1, []*valueimpl.Node{n}, 0))
		}
		return NodeOf(n)
	}
	if !Equal(deep("a"), deep("a")) || Equal(deep("a"), deep("b")) {
		t.Error("deep tuples")
	}
}

// A list in a graph built by hand may hold nodes, which print as they do elsewhere.
func TestStringOfNodesInList(t *testing.T) {
	leaf := stored(valueimpl.NewString(valueimpl.MatchKind, 0, 1, "a", 0))
	box := stored(valueimpl.NewData(valueimpl.BoxKind, 0, 1, 0).WithBox([]any{leaf, 7, []any{leaf, "b"}}))
	a := NodeOf(leaf).String()
	if got, want := NodeOf(box).String(), "["+a+" 7 ["+a+` "b"]]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
