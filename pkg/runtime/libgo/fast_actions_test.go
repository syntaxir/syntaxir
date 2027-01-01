package libgo

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFastListAndStruct checks that FastElems, FastList and FastStruct make the elements, the list and the struct that
// the general operations of an action make: ActionItems with ActionPushAll, ActionHull, and ActionStruct with its fields set and the
// range of the rule. The lists hold nodes in and out of the order of the input, boxes, which add the range of the rule
// whatever range they hold, and nothing.
func TestFastListAndStruct(t *testing.T) {
	const start, end = 4, 40
	p := &Parser{g: &grammar{}}
	node := func(s, e int32) *valueimpl.Node { return p.NewTerminalOrdinary(s, e, "x", 0) }
	box := p.NewBox(1, 90, 95)
	text := func(n *valueimpl.Node) string {
		s := fmt.Sprintf("%p %v [%d:%d] fresh %t:", D(n).Kind(), D(n).Kind().TypeName(), D(n).Start, D(n).End, D(n).Fresh())
		for _, x := range D(n).MaterializeElems(nil) {
			s += fmt.Sprintf(" %p", x)
		}
		return s
	}
	for i, kids := range [][]*valueimpl.Node{
		{}, {nil}, {node(6, 9)}, {node(6, 9), node(10, 12)}, {node(10, 12), node(6, 9)}, {node(6, 30), node(7, 8)},
		{box}, {node(6, 9), box}, {box, node(2, 50)}, {nil, node(8, 9), nil}, {nil, box, nil},
	} {
		want := p.ActionHull(p.LineCtx(start, end), false, kids)
		got := p.FastList(start, end, kids)
		if g, w := text(got), text(want); g != w {
			t.Errorf("list %d: FastList makes %s, and ActionHull %s", i, g, w)
		}
		items, failure := p.ActionItems("concat", got)
		if failure != nil {
			t.Fatal(failure)
		}
		p.ActionPushAll(items)
		if g, w := fmt.Sprint(FastElems(got)), fmt.Sprint(p.Kids(0)); g != w {
			t.Errorf("list %d: FastElems returns %s, and ActionPushAll pushes %s", i, g, w)
		}
	}
	if got := FastElems(nil); len(got) != 0 {
		t.Errorf("FastElems of nil returns %v", got)
	}
	k := StructKind("T", "A", "B", "C")
	x := node(6, 9)
	want := p.LineCtx(start, end).ActionStruct(k, 3)
	for i, name := range []string{"A", "B", "C"} {
		p.LineCtx(start, end).ActionSetField(want, name, []any{x, nil, "s"}[i])
	}
	want = p.FinishMade(want, start, end)
	got := p.FastStruct(k, start, end, x, nil, "s")
	fields := func(n *valueimpl.Node) string { return text(n) + fmt.Sprint(D(n).AppendFields(nil)) }
	if g, w := fields(got), fields(want); g != w {
		t.Errorf("FastStruct makes %s, and the general operations %s", g, w)
	}
}
