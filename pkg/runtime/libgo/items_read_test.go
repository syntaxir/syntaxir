package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// lazyTestNode returns a lazy list node of n children, the ints 0 to n-1, held in a chunked list as the
// walk of a keyed run holds them.
func lazyTestNode(n int) *TSeq {
	elems := make([]*any, n)
	for i := range elems {
		v := any(i)
		elems[i] = &v
	}
	x := &TSeq{Typ: "list"}
	x.setLazy(&lazyKids{list: valueimpl.NewChunked(elems)})
	return x
}

// TestTypedReadsMaterializeNothing is the proof that every reader of the children of a lazy node in the typed
// library reads them in place: the readers of action expressions (TItems, node.children, act.pushAll, the
// copy of a map projection), the spread of a sequence, the shapes of a result (tuple, one element), the Value
// of a node and a conversion leave the node unmaterialized, and each reads the children right. TKids, the
// one reader that materializes, which only the conversion of the result calls, runs last as the control that
// the hook counts.
func TestTypedReadsMaterializeNothing(t *testing.T) {
	const n = 300
	var count int
	kidsMaterialized = func(k int) { count += k }
	defer func() { kidsMaterialized = nil }()
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	c := &TActCtx{P: p}
	x := lazyTestNode(n)
	want := func(name string, got []any) {
		t.Helper()
		if len(got) != n {
			t.Fatalf("%s: %d children, want %d", name, len(got), n)
		}
		for i, v := range got {
			if v != any(i) {
				t.Fatalf("%s: child %d is %v", name, i, v)
			}
		}
	}
	readAll := func(s TItems) []any {
		out := make([]any, s.Len())
		for i := s.Len() - 1; i >= 0; i-- {
			out[i] = s.At(i)
		}
		return out
	}
	want("TItems", readAll(x.TItems()))
	want("node.children", readAll(titemsOf(x)))
	want("act.pushAll", appendTItemsSpend(p.Parser, nil, x.TItems()))
	want("spread", TAppendKids(nil, x))
	want("map copy", c.NewList(x.TItems()).(*TSeq).Kids)
	if got := tkidsLen(x); got != n {
		t.Fatalf("tkidsLen: %d, want %d", got, n)
	}
	if got := tone(Shaper{Elems: true}, x); got != any(0) {
		t.Fatalf("tone: %v, want 0", got)
	}
	shared := []struct {
		name string
		v    any
	}{
		{"tuple shape", p.shapeTuple(Shaper{Elems: true, Shared: true}, x, 0)},
		{"Value", p.nodeValue(x)},
		{"public Value", tnodeValue(x)},
		{"conversion", p.tretype(x, 1)},
	}
	for _, s := range shared {
		y, ok := s.v.(*TSeq)
		if !ok || y == x {
			t.Fatalf("%s: %T, want a new node", s.name, s.v)
		}
		if y.lazyCell() != x.lazyCell() {
			t.Fatalf("%s: the node does not share the children of the lazy node", s.name)
		}
		want(s.name, readAll(y.TItems()))
	}
	if count != 0 {
		t.Fatalf("the readers materialized %d children, want 0", count)
	}
	want("TKids", x.TKids())
	if count != n {
		t.Fatalf("TKids materialized %d children, want %d: the hook does not count", count, n)
	}
}

// TestItemsReadChunkedInPlace is the proof that the untyped Items reads a chunked list in place: once the
// view is made, reading every element, in either order, and appending them all to a slice with room
// allocates nothing. The copy that the reads replace, measured the same way, allocates: the control that
// the measure sees a copy.
func TestItemsReadChunkedInPlace(t *testing.T) {
	p := &Parser{}
	const n = 1000
	var elems []*valueimpl.Node
	for i := range int32(n) {
		elems = append(elems, shiftLeaf(i, "x"))
	}
	d := &Data{Start: 0, End: n}
	d.SetKind(valueimpl.ListKind)
	d.SetChunked(valueimpl.NewChunked(elems))
	list := nodeOfData(d)
	items := p.nodeItems(list)
	if items.view == nil {
		t.Fatal("nodeItems of a chunked list is not a view")
	}
	dst := make([]*valueimpl.Node, 0, n)
	for _, c := range []struct {
		name string
		op   func() int
	}{
		{"forward", func() int {
			k := 0
			for i := range items.Len() {
				if items.At(i) == elems[i] {
					k++
				}
			}
			return k
		}},
		{"backward", func() int {
			k := 0
			for i := items.Len() - 1; i >= 0; i-- {
				if items.At(i) == elems[i] {
					k++
				}
			}
			return k
		}},
		{"appendItemsSpend", func() int { dst = appendItemsSpend(p, dst[:0], items); return len(dst) }},
	} {
		got := 0
		if allocs := testing.AllocsPerRun(20, func() { got = c.op() }); allocs != 0 {
			t.Errorf("%s allocates %v times per pass, want 0", c.name, allocs)
		}
		if got != n {
			t.Errorf("%s reads %d elements right, want %d", c.name, got, n)
		}
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = D(list).MaterializeElemsAt(0, p.shift) }); allocs == 0 {
		t.Fatal("the copy of the chunked list allocates nothing: the measure cannot see a copy")
	}
}
