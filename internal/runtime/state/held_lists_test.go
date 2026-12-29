package state

import (
	"slices"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// heldElems returns the elements of the held list l.
func heldElems(t *testing.T, l *valueimpl.Node) []*valueimpl.Node {
	t.Helper()
	elems, ok := nodes.D(l).Flat()
	if !ok {
		t.Fatal("a held list is not flat")
	}
	return elems
}

// pushNew pushes n new nodes onto the stack of gathered values and returns them.
func pushNew(p *Parser, n int) []*valueimpl.Node {
	out := make([]*valueimpl.Node, n)
	for i := range out {
		out[i] = new(valueimpl.Node)
	}
	p.KidStack = append(p.KidStack, out...)
	return out
}

// TestHeldListIsCapped checks that an append to the elements that a reader takes from a held list does
// not write over the values gathered after them.
func TestHeldListIsCapped(t *testing.T) {
	p := &Parser{KidStack: make([]*valueimpl.Node, 0, 16)}
	want := pushNew(p, 2)
	l := p.HoldKids(0, 0)
	above := pushNew(p, 1)
	elems := heldElems(t, l)
	if !slices.Equal(elems, want) || cap(elems) != len(elems) {
		t.Fatalf("%d elements with the capacity %d, want the 2 held", len(elems), cap(elems))
	}
	_ = append(elems, new(valueimpl.Node))
	if p.KidStack[2] != above[0] {
		t.Error("an append to the elements of a held list wrote over the stack")
	}
}

// TestHeldListsNest checks that lists held at once have nodes of their own, that dropping one gives back
// its elements and those gathered since, and that the next list at that depth takes its node again.
func TestHeldListsNest(t *testing.T) {
	p := &Parser{}
	pushNew(p, 1)
	outer := pushNew(p, 2)
	a := p.HoldKids(0, 1)
	mark := p.HeldLen()
	pushNew(p, 3)
	b := p.HoldKids(0, 3)
	empty := p.HoldKids(0, len(p.KidStack))
	if a == b || b == empty || len(heldElems(t, empty)) != 0 {
		t.Fatal("lists held at once share a node")
	}
	pushNew(p, 1)
	p.DropHeld(mark)
	if p.HeldLen() != 1 || len(p.KidStack) != 3 || !slices.Equal(heldElems(t, a), outer) {
		t.Fatalf("%d lists and %d values after the drop, want 1 and 3", p.HeldLen(), len(p.KidStack))
	}
	inner := pushNew(p, 1)
	if c := p.HoldKids(0, 3); !FramePoison && c != b || !slices.Equal(heldElems(t, c), inner) {
		t.Error("the next list does not take the node that was dropped")
	}
	if want := 3 * (ptrBytes + uint64(unsafe.Sizeof(heldList{}))); p.held.bytes() != want {
		t.Errorf("the held lists have %d bytes, want the %d of the three held at once", p.held.bytes(), want)
	}
	p.DropHeld(0)
	if len(p.KidStack) != 1 {
		t.Errorf("%d values, want the one below the first list", len(p.KidStack))
	}
}

// TestHeldListOutlivesGrowth checks that a held list keeps its elements when the stack moves to a larger
// array, and that dropping it leaves nothing that holds the old array, also at the end of a parse that
// ended early.
func TestHeldListOutlivesGrowth(t *testing.T) {
	for _, end := range []struct {
		name string
		drop func(p *Parser)
	}{
		{"drop", func(p *Parser) { p.DropHeld(0) }},
		{"release", func(p *Parser) { p.ReleaseScratch() }},
	} {
		t.Run(end.name, func(t *testing.T) {
			p := AcquirePooledParser(&SharedProgram{})
			want := pushNew(p, 4)
			l := p.HoldKids(0, 0)
			old := &p.KidStack[0]
			pushNew(p, 4*cap(p.KidStack))
			if &p.KidStack[0] == old {
				t.Fatal("the stack did not move")
			}
			if !slices.Equal(heldElems(t, l), want) {
				t.Fatal("the held list lost its elements when the stack moved")
			}
			made := p.held.made
			end.drop(p)
			for _, h := range made {
				if !FramePoison && h.node != (valueimpl.Node{}) {
					t.Error("a dropped list keeps its elements")
				}
			}
			if FramePoison {
				elems := heldElems(t, l)
				if len(elems) != len(want) || slices.ContainsFunc(elems, func(n *valueimpl.Node) bool { return slices.Contains(want, n) }) {
					t.Error("a dropped list is not poisoned")
				}
			}
		})
	}
}

// TestInvokeDropsHeldLists checks that the end of a call drops the lists that the call held, whether its
// body matched or failed: when it failed, undoing the captures has emptied the slots of the lists before.
func TestInvokeDropsHeldLists(t *testing.T) {
	for _, ok := range []bool{true, false} {
		p := &Parser{MaxDepth: DefaultMaxDepth}
		pushNew(p, 1)
		p.HoldKids(0, 0)
		r := &Rule{}
		r.Scope, r.Novalue = program.ScopeOf([]string{"xs"}), true
		st := p.InvokeBegin(r)
		pushNew(p, 2)
		m := p.Mark()
		p.SetCapture(0, p.HoldKids(0, 1))
		if !ok {
			p.Reset(m)
		}
		p.InvokeEnd(r, &st, nil, ok)
		if p.HeldLen() != 1 || len(p.KidStack) != 1 {
			t.Errorf("ok=%t: %d lists and %d values after the call, want the 1 and 1 of the caller", ok, p.HeldLen(), len(p.KidStack))
		}
	}
}
