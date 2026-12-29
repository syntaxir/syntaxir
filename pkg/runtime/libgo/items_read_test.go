package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// sharedTestList returns a list of n children, the ints 0 to n-1, that shares its chunked list as the walk of
// a keyed run does.
func sharedTestList(n int) *TRun {
	elems := make([]any, n)
	for i := range elems {
		elems[i] = i
	}
	return &TRun{TSeq: TSeq{Typ: "list"}, list: valueimpl.NewChunked(elems)}
}

// TestTypedReadsMaterializeNothing is the proof that a reader of the typed library that may not visit every child of
// a shared list reads them in place: the count, one element, the loops of a predicate (TActionView), the check of
// the element types and of a tuple, the shapes of a result (tuple, one element), the Value of a node and a
// conversion copy no child, and each reads the children right. So do concat and the list that map makes, which take the
// children from their places. The readers that gather every child first (ActionItems, TKids) run last, as the control that
// the hook counts: each copies the list once.
func TestTypedReadsMaterializeNothing(t *testing.T) {
	const n = 300
	var count int
	kidsMaterialized = func(k int) { count += k }
	defer func() { kidsMaterialized = nil }()
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	c := &TActCtx{P: p}
	x := sharedTestList(n)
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
	readAll := func(v any) []any {
		s, f := p.ActionItemsView("map", v)
		if f != nil {
			t.Fatalf("ActionItemsView: %v", f)
		}
		out := make([]any, s.Len())
		for i := s.Len() - 1; i >= 0; i-- {
			out[i] = s.At(i)
		}
		return out
	}
	want("loop", readAll(x))
	if got, ok := tvalLen(x); got != n || !ok {
		t.Fatalf("tvalLen: %d %v, want %d", got, ok, n)
	}
	if got := tkidsLen(x); got != n {
		t.Fatalf("tkidsLen: %d, want %d", got, n)
	}
	if got := tvalElem(x, n-1); got != any(n-1) {
		t.Fatalf("tvalElem: %v, want %d", got, n-1)
	}
	if got, f := p.actionIndex(x, n-1); got != any(n-1) || f != nil {
		t.Fatalf("actionIndex: %v, %v, want %d", got, f, n-1)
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
		{"conversion", p.tretype(x, 1)},
	}
	for _, s := range shared {
		y, ok := s.v.(*TRun)
		if !ok || y == x {
			t.Fatalf("%s: %T, want a new shared list", s.name, s.v)
		}
		if y.list != x.list {
			t.Fatalf("%s: the node does not share the children of the list", s.name)
		}
		want(s.name, readAll(y))
	}
	if f := p.ActionPushItems(c, 0, "concat", x); f != nil {
		t.Fatalf("ActionPushItems: %v", f)
	}
	want("concat", p.KidStack)
	view, f := p.ActionItemsView("map", x)
	if f != nil {
		t.Fatalf("ActionItemsView: %v", f)
	}
	want("map in place", c.NewListView(view).(*TSeq).Kids)
	if count != 0 {
		t.Fatalf("the readers copied %d children, want 0", count)
	}
	for _, r := range []struct {
		name string
		read func() []any
	}{
		{"map copy", func() []any {
			items, f := p.ActionItems("map", x)
			if f != nil {
				t.Fatalf("ActionItems: %v", f)
			}
			return c.NewList(items).(*TSeq).Kids
		}},
		{"TKids", x.TKids},
	} {
		count = 0
		want(r.name, r.read())
		if count != n {
			t.Fatalf("%s copied %d children, want %d: the hook does not count", r.name, count, n)
		}
	}
}

// TestSharedListsConvertToNodeTypes is the proof that a list that a walk shares converts to a named node type as every
// list node does, through the operations that an action and the result of a rule call: the result shares the elements,
// has the type and is called by its name, the type of the original stays, and a list value converts to none.
func TestSharedListsConvertToNodeTypes(t *testing.T) {
	const name = "SharedListsConvertToNodeTypes"
	nt := TRegisterNodeType(name, nil)
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	x := sharedTestList(300)
	action, fail := p.ActionConvert(nt, x)
	if fail != nil {
		t.Fatalf("ActionConvert: %v", fail)
	}
	for how, v := range map[string]any{"action": action, "rule": p.TConvertResult(&TRule{Nt: nt}, x)} {
		y, ok := v.(*TRun)
		if !ok || y == x || y.list != x.list {
			t.Fatalf("%s: %T, want a new list that shares the elements", how, v)
		}
		if y.nt != nt || ttypeName(y) != name {
			t.Errorf("%s: the type is %s, want %s", how, ttypeName(y), name)
		}
		if again, ok := p.tconvert(nt, y); !ok || again != any(y) {
			t.Errorf("%s: a list of the type converts to %v, want itself", how, again)
		}
	}
	if x.nt != 0 || ttypeName(x) != "node[[]_]" {
		t.Errorf("the original list became a %s", ttypeName(x))
	}
	if v, ok := p.tconvert(nt, p.nodeValue(x)); ok {
		t.Errorf("a list value converts to %T", v)
	}
}

// TestItemsReadChunkedInPlace is the proof that the loops of a predicate (ActionView) read a chunked list of nodes in place:
// once the view is made, reading every element, in either order, and appending them all to a slice with room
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
	items, f := p.ActionItemsView("map", list)
	if f != nil || items.list == nil {
		t.Fatalf("ActionItemsView of a chunked list is not read in place: %v", f)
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
		{"AppendElemsOf", func() int { dst = p.AppendElemsOf(dst[:0], list); return len(dst) }},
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

// TestEnterViewAgrees is the proof that ActionEnterView does what ActionEnter does: over every kind of element of a list
// held as a slice, and over a shared list, both return the build range before the lambda and leave the same range for
// its body, whether or not the context has a build range of its own.
func TestEnterViewAgrees(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	elems := []any{p.NewMatch(3, 5, "ab", true), p.NewNode(TypeListValue, 7, 11, nil), 42, "s", true, nil, 1.5}
	q := &Parser{g: &grammar{}}
	var stored []*valueimpl.Node
	for i := range int32(4) {
		stored = append(stored, shiftLeaf(i, "x"))
	}
	stored = append(stored, q.NewBox(7, 1, 2))
	d := &Data{Start: 0, End: 5}
	d.SetKind(valueimpl.ListKind)
	d.SetChunked(valueimpl.NewChunked(stored))
	type span [4]int
	for _, built := range []bool{false, true} {
		typed := func(enter func(c *TActCtx) (int, int)) span {
			c := &TActCtx{P: p, Start: 20, End: 30}
			if built {
				c.setSpan(21, 22)
			}
			rs, re := enter(c)
			s, e := c.span()
			return span{rs, re, s, e}
		}
		shared := &TRun{TSeq: TSeq{Typ: "list"}, list: valueimpl.NewChunked(elems)}
		for i := range elems {
			want := typed(func(c *TActCtx) (int, int) { return p.ActionEnter(c, elems, i) })
			for name, v := range map[string]TActionView{"slice": {flat: elems}, "shared": shared.view()} {
				if got := typed(func(c *TActCtx) (int, int) { return p.ActionEnterView(c, v, i) }); got != want {
					t.Errorf("typed, %s, built %v, element %d (%T): %v, want %v", name, built, i, elems[i], got, want)
				}
			}
		}
		untyped := func(enter func(c *ActCtx) (int, int)) span {
			c := &ActCtx{P: q, start: 20, end: 30, conv: true}
			if built {
				c.setSpan(21, 22)
			}
			rs, re := enter(c)
			s, e := c.span()
			return span{rs, re, s, e}
		}
		view, f := q.ActionItemsView("map", nodeOfData(d))
		if f != nil || view.list == nil {
			t.Fatalf("ActionItemsView of a chunked list is not read in place: %v", f)
		}
		for i := range stored {
			want := untyped(func(c *ActCtx) (int, int) { return q.ActionEnter(c, stored, i) })
			for name, v := range map[string]ActionView{"slice": {flat: stored}, "shared": view} {
				if got := untyped(func(c *ActCtx) (int, int) { return q.ActionEnterView(c, v, i) }); got != want {
					t.Errorf("untyped, %s, built %v, element %d: %v, want %v", name, built, i, got, want)
				}
			}
		}
	}
}
