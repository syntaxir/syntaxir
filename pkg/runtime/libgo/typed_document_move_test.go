package libgo

import (
	"runtime/debug"
	"testing"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// movePair is a struct value of a grammar for the move tests: a string node in its public form and
// a list.
type movePair struct {
	sxirinput.Span
	Name  *TNode[string]
	Items *TSeq
}

func (v *movePair) TSpan() (int, int)         { return v.Range() }
func (v *movePair) TSetSpan(start, end int)   { v.Start, v.End = int32(start), int32(end) }
func (v *movePair) TName() string             { return "Pair" }
func (v *movePair) TText() (string, bool)     { return "", false }
func (v *movePair) TKids() []any              { return nil }
func (v *movePair) TField(string) (any, bool) { return nil, false }
func (v *movePair) TStruct() bool             { return true }
func (v *movePair) TFresh() bool              { return false }
func (v *movePair) TSetFresh(bool)            {}
func (v *movePair) moved(m *TMove) *movePair {
	return &movePair{m.Span(v.Span), TMoveMatch(m, v.Name), m.Value(v.Items).(*TSeq)}
}
func (v *movePair) equalSpan(start, end int) bool { s, e := v.Range(); return s == start && e == end }

// pairMover is the TMover of movePair, as the generated typedDocumentMove is of the structs of a
// grammar: it copies a struct once at each shift until the parse ends.
type pairMover struct {
	seen    map[pairAt]*movePair
	forgets int
}

// pairAt is a struct value and the shift of its move.
type pairAt struct {
	v     *movePair
	shift int
}

func (c *pairMover) TMoveStruct(m *TMove, v TVal) TVal {
	x := v.(*movePair)
	key := pairAt{x, m.Shift}
	if out, ok := c.seen[key]; ok {
		return out
	}
	if c.seen == nil {
		c.seen = map[pairAt]*movePair{}
	}
	out := x.moved(m)
	c.seen[key] = out
	return out
}

func (c *pairMover) TMoveForget() {
	clear(c.seen)
	c.forgets++
}

// TestTypedMoveSharing is the proof that the moves of a typed Document parse keep the sharing of the
// values that they copy across the memo entries and run elements that reuse them: a string node held
// twice in a list, in its public form by a struct, and the list and the node by entries and an
// element of their own, each have one copy in the parse, with its positions moved, while the
// originals, which published results share, stay as they are.
func TestTypedMoveSharing(t *testing.T) {
	mover := &pairMover{}
	p := &TParser{Parser: &Parser{g: &grammar{}}, mover: mover}
	m := p.NewMatch(1, 2, "a", true)
	list := p.NewNode("List", 1, 4, []any{m, m})
	pair := &movePair{sxirinput.Span{Start: 0, End: 4}, m.publish(nil), list}
	const shift = 5
	entries := []*tmemoEntry{{val: pair, memoSide: memoSide{x: &memoExt{shift: shift}}}, {val: list, memoSide: memoSide{x: &memoExt{shift: shift}}}, {val: m, memoSide: memoSide{x: &memoExt{shift: shift}}}, {val: list, memoSide: memoSide{x: &memoExt{shift: shift}}}}
	for _, e := range entries {
		if !p.typedMove(e) || e.shift() != 0 {
			t.Fatalf("the entry of %T did not move", e.val)
		}
	}
	run := &TRunState{old: []runElemOf[any]{{start: 1, end: 4, v: list}}}
	element := p.runTake(run, 0, shift, shift, 0)

	cp, cl, cm := entries[0].val.(*movePair), entries[1].val.(*TSeq), entries[2].val.(*TMatch)
	switch {
	case cp == pair || cl == list || cm == m:
		t.Fatal("a move wrote to a value instead of copying it")
	case cp.Items != cl || entries[3].val != cl || element != cl:
		t.Error("the list has more than one copy in the parse")
	case cl.Kids[0] != cm || cl.Kids[1] != cm:
		t.Error("the string node of the list has more than one copy in the parse")
	case cm.pub == nil || cp.Name != cm.pub:
		t.Error("the public form of the string node is not the published node of its copy")
	}
	if !cp.equalSpan(5, 9) || cl.Start != 6 || cl.End != 9 || cm.start != 6 || cm.end != 7 || cp.Name.Start != 6 || cp.Name.End != 7 || run.old[0].start != 6 {
		t.Errorf("moved positions: pair %v, list %v, node %v, published %v, element %d", cp.Span, cl.Span, cm.span(), cp.Name.Span, run.old[0].start)
	}
	if !pair.equalSpan(0, 4) || list.Start != 1 || m.start != 1 || pair.Name != m.pub || m.pub.Start != 1 || list.Kids[0] != m {
		t.Error("a move changed the original values")
	}
	// Another shift of the parse has copies of its own, shared as those of the first, and the first
	// shift finds its copies again.
	const other = 9
	op, ol, om := p.tmove(pair, other).(*movePair), p.tmove(list, other).(*TSeq), p.tmove(m, other).(*TMatch)
	if op == cp || ol == cl || om == cm || op.Name == cp.Name {
		t.Error("two shifts share a copy")
	}
	if op.Items != ol || ol.Kids[0] != om || ol.Kids[1] != om || op.Name != om.pub {
		t.Error("a value has more than one copy at the second shift")
	}
	if !op.equalSpan(9, 13) || ol.Start != 10 || ol.End != 13 || om.start != 10 || om.end != 11 || op.Name.Start != 10 || op.Name.End != 11 {
		t.Errorf("positions moved by the second shift: pair %v, list %v, node %v, published %v", op.Span, ol.Span, om.span(), op.Name.Span)
	}
	if p.tmove(pair, shift) != any(cp) || p.tmove(list, shift) != any(cl) || p.tmove(m, shift) != any(cm) {
		t.Error("the first shift lost its copies to the second")
	}
	if !cp.equalSpan(5, 9) || cl.Start != 6 || cm.start != 6 || cp.Name.Start != 6 {
		t.Error("the second shift changed the copies of the first")
	}
	if mover.forgets != 0 {
		t.Error("the moves forgot their copies before the parse ended")
	}
}

// TestTypedMoveNestedSharedLists is the proof that a move of lists that walks share, each directly in another, uses a Go
// stack whose depth does not depend on their nesting, which the input controls: 200,000 of them move with a stack of
// 1 MiB, each as a list with elements of its own, and the originals stay as they are.
func TestTypedMoveNestedSharedLists(t *testing.T) {
	const depth, shift = 200_000, 5
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	leaf := p.NewMatch(1, 2, "a", true)
	var v any = leaf
	for range depth {
		v = p.newRun(TSeq{Span: sxirinput.Span{Start: 1, End: 2}, Typ: "list"}, valueimpl.NewChunked([]any{v}))
	}
	done := make(chan any)
	defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))
	go func() { done <- p.tmove(v, shift) }()
	got := <-done
	for i := range depth {
		c, ok := got.(*TSeq)
		if !ok || len(c.Kids) != 1 || c.Start != 1+shift || c.End != 2+shift {
			t.Fatalf("level %d: %T, want a moved list of one element", i, got)
		}
		x := v.(*TRun)
		if x.Start != 1 || x.list.Len() != 1 {
			t.Fatalf("level %d: the move changed the original list", i)
		}
		got, v = c.Kids[0], x.at(0)
	}
	if c, ok := got.(*TMatch); !ok || c.start != 1+shift || leaf.start != 1 {
		t.Fatalf("the element is %v, want the moved copy of the string node", got)
	}
}

// TestTypedMoveStackCountsAtItsPeak checks that the memory count holds the lists that a move has yet to
// fill as a working stack: at the most that they have been at once in the parse, after the move ended and
// after a smaller one, and nothing for the room that the stack has.
func TestTypedMoveStackCountsAtItsPeak(t *testing.T) {
	const width, shift = 40, 5
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	list := func(n int) *TSeq {
		kids := make([]any, n)
		for i := range kids {
			kids[i] = p.NewNode("list", 1, 2, nil)
		}
		return p.NewNode("list", 1, 2, kids)
	}
	moved := func(v *TSeq) uint64 {
		p.tmove(v, shift)
		if len(p.move.rest) != 0 {
			t.Fatalf("%d lists are left to fill", len(p.move.rest))
		}
		moves := p.tpeaks.moves
		p.tpeaks.moves = 0
		without := p.heldBytes()
		p.tpeaks.moves = moves
		return p.heldBytes() - without
	}
	wide, narrow := list(width), list(1)
	// The list itself is filled before its elements are reached, so the stack holds the elements.
	want := uint64(width) * uint64(unsafe.Sizeof(tseqMove{}))
	if got := moved(wide); got != want {
		t.Fatalf("after the move the stack holds %d bytes, want %d", got, want)
	}
	p.move.rest = make([]tseqMove, 0, 4*width)
	if got := moved(narrow); got != want {
		t.Fatalf("after a smaller move the stack holds %d bytes, want the peak, %d", got, want)
	}
}
