package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestListCheckLengthLimit checks list.check at a lowered maximum length: a list at the limit passes, a list one
// element longer fails with LimitLength and the length it would have, and the mark leaves the kids below it out.
func TestListCheckLengthLimit(t *testing.T) {
	saved := maxListLen
	maxListLen = 3
	t.Cleanup(func() { maxListLen = saved })

	p := &Parser{KidStack: make([]*valueimpl.Node, 2)}
	p.ListCheck(0, 1) // 2+1 = 3, at the limit
	p.ListCheck(1, 2) // 2-1+2 = 3, at the limit: the mark leaves one kid out

	defer func() {
		r := recover()
		f, ok := r.(Fatal)
		if !ok {
			t.Fatalf("ListCheck(0, 2) panicked with %v, want Fatal", r)
		}
		le, ok := f.Err.(*runtime.LimitError)
		if !ok || le.Kind != runtime.LimitLength || le.Limit != 3 || le.Requested != 4 {
			t.Fatalf("got %v, want LimitLength with limit 3 and requested 4", f.Err)
		}
	}()
	p.ListCheck(0, 2) // 2+2 = 4, past the limit
	t.Fatal("ListCheck(0, 2) did not panic")
}

// TestPushItemsChecksLengthFirst checks that concat checks the length of the list that it makes before it copies the
// elements: a push that passes a lowered maximum length fails with the kid stack as it was. A push that reaches the
// limit does not fail.
func TestPushItemsChecksLengthFirst(t *testing.T) {
	saved := maxListLen
	maxListLen = 3
	t.Cleanup(func() { maxListLen = saved })

	p := &Parser{}
	c := &EvalCtx{P: p}
	list := c.ListNode(make([]*valueimpl.Node, 2))
	for mark := range 2 { // 2 elements, then 2-1+2 = 3, at the limit
		if err := p.actionPushItems(c, mark, "concat", list); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(p.KidStack); n != 4 {
		t.Fatalf("the pushes up to the limit left %d kids, want 4", n)
	}
	defer func() {
		if f, ok := recover().(Fatal); !ok || !isLengthLimit(f.Err) {
			t.Errorf("the push past the limit did not fail with LimitLength: %v", f.Err)
		}
		if n := len(p.KidStack); n != 4 {
			t.Errorf("the push past the limit left %d kids, want the 4 before it", n)
		}
	}()
	_ = p.actionPushItems(c, 2, "concat", list) // 4-2+2 = 4, past the limit
}

// isLengthLimit reports whether err is the LimitLength error of a list of 4 elements at the limit 3.
func isLengthLimit(err error) bool {
	le, ok := err.(*runtime.LimitError)
	return ok && le.Kind == runtime.LimitLength && le.Limit == 3 && le.Requested == 4
}

// TestWalkListLengthLimit checks the length of the list that a walk of a run site joins at a lowered maximum length:
// a walk whose own elements and those of the record it takes reach the limit passes, and one element more fails with
// LimitLength before the list is built.
func TestWalkListLengthLimit(t *testing.T) {
	saved := maxListLen
	maxListLen = 3
	t.Cleanup(func() { maxListLen = saved })

	p := &Parser{}
	walk := func(pos, n int) *valueimpl.Node {
		p.Pos = pos
		p.SkipBeginList(1, false)
		for k := 0; k == 0 || !p.SkipHit(); k++ {
			p.SkipVisit()
			if k == n {
				break // the iteration fails at its start
			}
			p.SkipValue(p.NewNode(valueimpl.NewString(valueimpl.MatchKind, int32(p.Pos), int32(p.Pos+1), "a", 0)))
			p.Pos++
		}
		return p.SkipList(pos)
	}
	walk(10, 2) // marks 10 and 11
	walk(10, 2) // records them
	if n := nodes.D(walk(9, 3)).Len(); n != 3 {
		t.Fatalf("the walk that takes the record gathers %d elements, want 3", n)
	}
	bytes := p.skipBytes
	defer func() {
		if f, ok := recover().(Fatal); !ok || !isLengthLimit(f.Err) {
			t.Errorf("the walk past the limit did not fail with LimitLength: %v", f.Err)
		}
		if p.skipBytes != bytes {
			t.Errorf("the walk past the limit counted %d bytes of chunk nodes, want none", p.skipBytes-bytes)
		}
	}()
	walk(8, 4) // the elements at 8 and 9 and the 2 of the record of 10
}
