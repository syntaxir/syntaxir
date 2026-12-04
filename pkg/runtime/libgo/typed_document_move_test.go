package libgo

import (
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// movePair is a struct value of a grammar for the move tests: a string node in its public form and
// a list.
type movePair struct {
	sxirinput.Span
	Name  *TNode[string]
	Items *TSeq
}

func (v *movePair) TSpan() (int, int)         { return v.Start, v.End }
func (v *movePair) TSetSpan(start, end int)   { v.Start, v.End = start, end }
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
func (v *movePair) equalSpan(start, end int) bool { return v.Start == start && v.End == end }

// pairMover is the TMover of movePair, as the generated typedDocumentMove is of the structs of a
// grammar: it copies a struct once until the parse ends.
type pairMover struct {
	seen    map[*movePair]*movePair
	forgets int
}

func (c *pairMover) TMoveStruct(m *TMove, v TVal) TVal {
	x := v.(*movePair)
	if out, ok := c.seen[x]; ok {
		return out
	}
	if c.seen == nil {
		c.seen = map[*movePair]*movePair{}
	}
	out := x.moved(m)
	c.seen[x] = out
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
	pair := &movePair{sxirinput.Span{Start: 0, End: 4}, &m.TNode, list}
	const shift = 5
	entries := []*tmemoEntry{{val: pair, shift: shift}, {val: list, shift: shift}, {val: m, shift: shift}, {val: list, shift: shift}}
	for _, e := range entries {
		if !p.typedMove(e) || e.shift != 0 {
			t.Fatalf("the entry of %T did not move", e.val)
		}
	}
	run := &TRunState{old: valueimpl.NewParts[runElemOf[any], ExpID]([]runElemOf[any]{{start: 1, end: 4, v: list}})}
	p.runTakeSpan(run, 0, 1, shift, 0)
	element := run.handOut()
	run.J, run.T, run.EditDelta = 0, 1, shift
	recorded := movedTailOf(run).At(0)

	cp, cl, cm := entries[0].val.(*movePair), entries[1].val.(*TSeq), entries[2].val.(*TMatch)
	switch {
	case cp == pair || cl == list || cm == m:
		t.Fatal("a move wrote to a value instead of copying it")
	case cp.Items != cl || entries[3].val != cl || element != cl:
		t.Error("the list has more than one copy in the parse")
	case cl.Kids[0] != cm || cl.Kids[1] != cm:
		t.Error("the string node of the list has more than one copy in the parse")
	case cp.Name != &cm.TNode:
		t.Error("the public form of the string node is not the TNode of its copy")
	}
	if !cp.equalSpan(5, 9) || cl.Start != 6 || cl.End != 9 || cm.Start != 6 || cm.End != 7 || recorded.start != 6 || recorded.v != cl {
		t.Errorf("moved positions: pair %v, list %v, node %v, element %d", cp.Span, cl.Span, cm.Span, recorded.start)
	}
	if run.oldAt(0).start != 1 || run.oldAt(0).v != list {
		t.Error("the take changed the old run")
	}
	if !pair.equalSpan(0, 4) || list.Start != 1 || m.Start != 1 || pair.Name != &m.TNode || list.Kids[0] != m {
		t.Error("a move changed the original values")
	}
	if mover.forgets != 0 {
		t.Error("the moves forgot their copies before the parse ended")
	}
}
