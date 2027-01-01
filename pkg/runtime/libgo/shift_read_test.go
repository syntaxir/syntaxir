package libgo

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// shiftLeaf returns a string node of the text at [start, start+1).
func shiftLeaf(start int32, text string) *valueimpl.Node {
	return nodeOfData(new(valueimpl.NewString(valueimpl.MatchKind, start, start+1, text, valueimpl.FlagTerminal)))
}

// shiftTuple returns a tuple node over [start, end) with the elements and the field f.
func shiftTuple(start, end int32, f any, elems ...*valueimpl.Node) *valueimpl.Node {
	d := new(valueimpl.NewData(valueimpl.SeqKind, start, end, 0).WithFields(valueimpl.Fields{{Name: "f", Value: f}}))
	d.SetElems(elems)
	return nodeOfData(d)
}

// TestNodesEqualShifts checks the growth comparison of record 082: two values that denote the same
// reference are one value and cost no pair, a shift object costs the pair of the nodes it denotes
// and no more, and positions compare resolved.
func TestNodesEqualShifts(t *testing.T) {
	var p Parser
	x := shiftLeaf(0, "a")
	tuple := shiftTuple(0, 2, x, x, shiftLeaf(1, "b"))
	// moved is tuple as a parse from scratch builds it 5 further.
	moved := func() *valueimpl.Node {
		y := shiftLeaf(5, "a")
		return shiftTuple(5, 7, y, y, shiftLeaf(6, "b"))
	}
	for _, c := range []struct {
		name  string
		a, b  *valueimpl.Node
		equal bool
		pairs int
	}{
		{"same reference", valueimpl.ShiftHeap(x, 3), valueimpl.ShiftHeap(x, 3), true, 0},
		{"same node at another distance", valueimpl.ShiftHeap(x, 3), valueimpl.ShiftHeap(x, 2), false, 1},
		{"shift and node at the resolved range", valueimpl.ShiftHeap(x, 3), shiftLeaf(3, "a"), true, 1},
		{"shift and node at the stored range", valueimpl.ShiftHeap(x, 3), shiftLeaf(0, "a"), false, 1},
		// The tuple, its two elements and its field: the pairs that moved against moved costs.
		{"shifted tuple", valueimpl.ShiftHeap(tuple, 5), moved(), true, 4},
		{"tuple and moved tuple", moved(), moved(), true, 4},
		{"elements under a shift", shiftTuple(0, 2, nil, valueimpl.ShiftHeap(x, 5)), shiftTuple(0, 2, nil, shiftLeaf(5, "a")), true, 2},
	} {
		budget := 64
		if got := p.nodesEqual(c.a, c.b, &budget); got != c.equal {
			t.Errorf("%s: nodesEqual = %v, want %v", c.name, got, c.equal)
		}
		if used := 64 - budget; used != c.pairs {
			t.Errorf("%s: %d pairs compared, want %d", c.name, used, c.pairs)
		}
	}
}

// TestNodesEqualChunkDistances checks that an element that a chunked list places at a distance
// compares by its resolved range, against a flat list of the moved elements.
func TestNodesEqualChunkDistances(t *testing.T) {
	var p Parser
	var stored, moved []*valueimpl.Node
	for i := range int32(100) {
		stored = append(stored, shiftLeaf(i, "x"))
		moved = append(moved, shiftLeaf(i+7, "x"))
	}
	list := func(c *valueimpl.Chunked[valueimpl.Node], start, end int32) *valueimpl.Node {
		d := new(valueimpl.NewData(valueimpl.ListKind, start, end, 0))
		d.SetChunked(c)
		return nodeOfData(d)
	}
	flat := nodeOfData(new(valueimpl.NewData(valueimpl.ListKind, 7, 107, 0)))
	D(flat).SetElems(moved)
	shifted := list(valueimpl.NewChunked(stored).Shifted(7), 7, 107)
	budget := 1000
	if !p.nodesEqual(shifted, flat, &budget) {
		t.Fatal("a chunked list under a distance differs from the moved flat list")
	}
	budget = 1000
	if p.nodesEqual(list(valueimpl.NewChunked(stored).Shifted(6), 7, 107), flat, &budget) {
		t.Fatal("a chunked list under another distance equals the moved flat list")
	}
}

// TestActionReadsFollowShifts checks the operations that actions apply to node values on a shift
// object: what the node is reads from its target, its range is resolved, and a member or an
// element of it stands at its distance.
func TestActionReadsFollowShifts(t *testing.T) {
	p := &Parser{}
	a, b := shiftLeaf(0, "a"), shiftLeaf(1, "b")
	tuple := shiftTuple(0, 2, a, a, b)
	s := p.shift(tuple, 10)
	if !s.IsShift() {
		t.Fatal("no shift object")
	}
	if st, en := nodeSpan(s); st != 10 || en != 12 {
		t.Errorf("nodeSpan = [%d, %d), want [10, 12)", st, en)
	}
	if s.Start() != 10 || s.End() != 12 || s.Type() != tuple.Type() || s.Len() != 2 {
		t.Errorf("stored-node methods: [%d, %d) %q len %d", s.Start(), s.End(), s.Type(), s.Len())
	}
	if w, n := nodeWidth(s), nodeCount(s); w != 2 || n != 2 {
		t.Errorf("nodeWidth, nodeCount = %d, %d, want 2, 2", w, n)
	}
	if !isNode(s) || !hasBase(s) || shape(s) != valueimpl.ShapeTuple {
		t.Errorf("isNode %v hasBase %v shape %v", isNode(s), hasBase(s), shape(s))
	}
	f, ok := p.nodeField(s, "f")
	if fn, _ := f.(*valueimpl.Node); !ok || fn.Start() != 10 || valueimpl.Target(fn) != a {
		t.Errorf("nodeField = %v, %v: want a at 10", f, ok)
	}
	elems := elemsRead(p, s)
	if len(elems) != 2 || elems[0].Start() != 10 || elems[1].Start() != 11 || valueimpl.Target(elems[1]) != b {
		t.Errorf("elements read: %v", elems)
	}
	if r, ok := openReader(s); !ok || r.Size() != 2 || p.ActionElem(r, 1).Start() != 11 || valueimpl.Target(p.ActionElem(r, 1)) != b {
		t.Errorf("openReader: %d elements, %v", r.Size(), ok)
	}
	if n, _ := valLen(s); n != 2 {
		t.Errorf("valLen = %d, want 2", n)
	}
	if st, en, box, ok := elemSpan(s); !ok || box || st != 10 || en != 12 {
		t.Errorf("elemSpan = [%d, %d) box %v %v", st, en, box, ok)
	}
	// elem.span in a context: a node adds its range at its distance, a box, shifted or not, adds the
	// build range whatever range it holds, and nil adds none.
	c := &ActCtx{P: p, start: 3, end: 9, conv: true}
	boxed := p.NewBox(1, 4, 5)
	for _, tc := range []struct {
		name   string
		it     *valueimpl.Node
		st, en int
		has    bool
	}{
		{"node", tuple, 0, 2, true},
		{"shifted node", s, 10, 12, true},
		{"box", boxed, 3, 9, true},
		{"shifted box", p.shift(boxed, 20), 3, 9, true},
		{"nil", nil, 0, 0, false},
	} {
		if st, en, ok := c.elemSpan(tc.it); st != tc.st || en != tc.en || ok != tc.has {
			t.Errorf("%s: elemSpan = [%d, %d) %v, want [%d, %d) %v", tc.name, st, en, ok, tc.st, tc.en, tc.has)
		}
	}
	c.setSpan(5, 7)
	if st, en, _ := c.elemSpan(boxed); st != 5 || en != 7 {
		t.Errorf("box after setSpan: elemSpan = [%d, %d), want [5, 7)", st, en)
	}
	// The value of a shifted node is the value of its target at its distance.
	v, _ := p.nodeValue(s).(*valueimpl.Node)
	if v == nil || v.Start() != 10 || v.Shape() != valueimpl.ShapeTupleValue || elemsRead(p, v)[1].Start() != 11 {
		t.Errorf("nodeValue = %v", v)
	}
	// The element of a shifted result that an expression takes as its value.
	sh := Shaper{Elems: true, K: 1, Mode: singlePass}
	if _, ok := sh.oneFlat(s); ok {
		t.Error("oneFlat read a shift object as an empty tuple")
	}
	if one := p.one(sh, s); one == nil || one.Start() != 10 || valueimpl.Target(one) != a {
		t.Errorf("one = %v, want a at 10", one)
	}
	if x, ok := p.ShapeSingle(sh, s, 0); !ok || x.Start() != 10 {
		t.Errorf("ShapeSingle = %v, %v", x, ok)
	}
	// A box under a shift unboxes to its value.
	box := p.shift(nodeOfData(new(valueimpl.NewData(valueimpl.BoxKind, 0, 1, 0).WithBox(7))), 3)
	if UnboxNode(box) != 7 || typeName(box) != "int" {
		t.Errorf("UnboxNode = %v, typeName %q", UnboxNode(box), typeName(box))
	}
	// A conversion copies the target, and the copy stands at the distance.
	ks := NewNodeTypeKinds("T")
	if r := ks.retype(s); r.Start() != 10 || r.Type() != "T" || valueimpl.Target(r) == tuple {
		t.Errorf("retype: [%d] %q", r.Start(), r.Type())
	}
	if f := RawField(s, "f").(*valueimpl.Node); f.Start() != 10 {
		t.Errorf("RawField at %d, want 10", f.Start())
	}
}

// elemsRead returns the elements of n, as a reader gives them in order.
func elemsRead(p *Parser, n *valueimpl.Node) []*valueimpl.Node {
	r := readerOf(n)
	elems := make([]*valueimpl.Node, r.Size())
	for i := range elems {
		elems[i] = p.ActionElem(r, i)
	}
	return elems
}

// countRead returns the number of the elements of n that a reader gives, none of which is nil.
func countRead(p *Parser, n *valueimpl.Node) int {
	r := readerOf(n)
	read := 0
	for i := range r.Size() {
		if p.ActionElem(r, i) != nil {
			read++
		}
	}
	return read
}

// TestReaderReadsInAnyOrder checks that a reader gives the element of each index whatever it read before: the
// elements in order, from the last to the first, one of them twice, and the rest in order after a read elsewhere.
func TestReaderReadsInAnyOrder(t *testing.T) {
	const n, dist = 1000, 7
	for _, chunked := range []bool{false, true} {
		for _, d := range []int32{0, dist} {
			p := &Parser{}
			r := readerOf(p.shift(listHolding(textNodes(0, n), chunked), d))
			if r.Size() != n {
				t.Fatalf("chunked %v at %d: %d elements, want %d", chunked, d, r.Size(), n)
			}
			read := func(i int) {
				t.Helper()
				if x := p.ActionElem(r, i); x.Start() != i+int(d) {
					t.Fatalf("chunked %v at %d: element %d at %d, want %d", chunked, d, i, x.Start(), i+int(d))
				}
			}
			for i := range n / 2 {
				read(i)
			}
			for i := n - 1; i >= 0; i-- {
				read(i)
			}
			read(3)
			read(3)
			for i := n / 2; i < n; i++ {
				read(i)
			}
		}
	}
}

// TestElemReadsAtDistance checks the elements that the list operations read, for a flat and a chunked
// list, at distance 0 and at a nonzero distance, against the list a parse from scratch builds at the moved
// positions. At distance 0 a reader reads the slice of a flat list, with no element shifted.
func TestElemReadsAtDistance(t *testing.T) {
	p := &Parser{}
	const n = 100
	var stored, moved []*valueimpl.Node
	for i := range int32(n) {
		stored = append(stored, shiftLeaf(i, "x"))
		moved = append(moved, shiftLeaf(i+7, "x"))
	}
	flatList := func(elems []*valueimpl.Node, start, end int32) *valueimpl.Node {
		d := &Data{Start: start, End: end}
		d.SetKind(valueimpl.ListKind)
		d.SetElems(elems)
		return nodeOfData(d)
	}
	chunkedList := func(elems []*valueimpl.Node, start, end int32) *valueimpl.Node {
		d := &Data{Start: start, End: end}
		d.SetKind(valueimpl.ListKind)
		d.SetChunked(valueimpl.NewChunked(elems))
		return nodeOfData(d)
	}
	check := func(name string, items []*valueimpl.Node) {
		t.Helper()
		if len(items) != n {
			t.Fatalf("%s: %d elements, want %d", name, len(items), n)
		}
		for i, it := range items {
			if it.Start() != moved[i].Start() {
				t.Fatalf("%s: element %d at %d, want %d", name, i, it.Start(), moved[i].Start())
			}
			budget := 1 << 20
			if !p.nodesEqual(it, moved[i], &budget) {
				t.Fatalf("%s: element %d differs from the moved element", name, i)
			}
		}
	}
	pushed := func(r ElemReader) []*valueimpl.Node {
		p.KidStack = nil
		p.ActionPushAll(r)
		return p.Kids(0)
	}
	// Distance 0, flat: the node's own slice, so the elements are the stored nodes themselves.
	own := flatList(moved, 7, 107)
	ownElems, _ := D(own).Flat()
	r, ok := openReader(own)
	if !ok || r.Size() != n || r.walk != nil || &r.elems[0] != &ownElems[0] {
		t.Fatal("a reader of a flat list at distance 0 does not read the node's own slice")
	}
	check("flat at 0", elemsRead(p, own))
	check("flat at 0 pushed", pushed(r))
	// Nonzero distance, flat and chunked, and distance 0 chunked: each element stands at the moved position.
	for _, c := range []struct {
		name string
		node *valueimpl.Node
	}{
		{"flat at 7", valueimpl.ShiftHeap(flatList(stored, 0, n), 7)},
		{"chunked at 7", valueimpl.ShiftHeap(chunkedList(stored, 0, n), 7)},
		{"chunked at 0", chunkedList(moved, 7, 107)},
	} {
		r, ok := openReader(c.node)
		if !ok {
			t.Fatalf("%s: openReader not ok", c.name)
		}
		check(c.name+" pushed", pushed(r))
		check(c.name+" by AppendElemsOf", p.AppendElemsOf(nil, c.node))
		check(c.name+" by a reader", elemsRead(p, c.node))
	}
}

// TestListOperationsAllocateNoShifter checks that the list operations of a parser make no shifter per call:
// on a flat list at distance 0, where no element is shifted, opening a reader,
// reading the elements with it and AppendElemsOf with room for the elements allocate nothing. The reads at a distance and of
// chunked lists go through the same element operations, whose test (TestElemsAtKeepNoShifter of the value
// implementation) holds them to keeping no shifter.
func TestListOperationsAllocateNoShifter(t *testing.T) {
	p := &Parser{}
	const n = 100
	var elems []*valueimpl.Node
	for i := range int32(n) {
		elems = append(elems, shiftLeaf(i, "x"))
	}
	d := &Data{Start: 0, End: n}
	d.SetKind(valueimpl.ListKind)
	d.SetElems(elems)
	list := nodeOfData(d)
	dst := make([]*valueimpl.Node, 0, n)
	for _, c := range []struct {
		name string
		op   func() int
	}{
		{"openReader", func() int { r, _ := openReader(list); return r.Size() }},
		{"reader", func() int { return countRead(p, list) }},
		{"AppendElemsOf", func() int { dst = p.AppendElemsOf(dst[:0], list); return len(dst) }},
	} {
		got := 0
		if allocs := testing.AllocsPerRun(20, func() { got = c.op() }); allocs != 0 {
			t.Errorf("%s allocates %v times per call, want 0", c.name, allocs)
		}
		if got != n {
			t.Errorf("%s reads %d elements, want %d", c.name, got, n)
		}
	}
}
