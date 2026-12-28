package libgo

import (
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestListCheckLengthLimit checks ListCheck of the library at a lowered maximum length: a list at the limit passes,
// and a list one element longer panics with LimitLength and the length it would have. The mark leaves the kids
// below it out. The typed parser has the same check.
func TestListCheckLengthLimit(t *testing.T) {
	saved := maxListLen
	maxListLen = 3
	t.Cleanup(func() { maxListLen = saved })

	p := &Parser{KidStack: make([]*valueimpl.Node, 2)}
	p.ListCheck(0, 1) // 2+1 = 3, at the limit
	p.ListCheck(1, 2) // 2-1+2 = 3, at the limit: the mark leaves one kid out
	expectListLimit(t, func() { p.ListCheck(0, 2) })

	tp := &TParser{Parser: &Parser{KidStack: make([]*valueimpl.Node, 2)}}
	tp.ListCheck(0, 1)
	tp.ListCheck(1, 2)
	expectListLimit(t, func() { tp.ListCheck(0, 2) })
}

// expectListLimit runs f, which must panic with the LimitLength error of a list of 4 elements at the limit 3.
func expectListLimit(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		r := recover()
		fa, ok := r.(fatal)
		if !ok {
			t.Fatalf("panicked with %v, want the fatal LimitLength error", r)
		}
		le, ok := fa.err.(*sxirruntime.LimitError)
		if !ok || le.Kind != sxirruntime.LimitLength || le.Limit != 3 || le.Requested != 4 {
			t.Fatalf("got %v, want LimitLength with limit 3 and requested 4", fa.err)
		}
	}()
	f()
	t.Fatal("did not panic")
}

// TestPushItemsChecksLengthFirst checks that concat checks the length of the list that it makes before it copies the
// elements: a push that passes a lowered maximum length fails with the kid stack as it was, after it counted the
// length of the list as a sized event. A push that reaches the limit counts nothing.
func TestPushItemsChecksLengthFirst(t *testing.T) {
	saved := maxListLen
	maxListLen = 3
	t.Cleanup(func() { maxListLen = saved })

	check := func(name string, p *Parser, kids func() int, push func(mark int)) {
		t.Run(name, func(t *testing.T) {
			push(0) // 2 elements
			push(1) // 2-1+2 = 3, at the limit
			if n := kids(); n != 4 || p.Units != 0 {
				t.Fatalf("the pushes up to the limit left %d kids and counted %d units, want 4 and 0", n, p.Units)
			}
			expectListLimit(t, func() { push(2) }) // 4-2+2 = 4, past the limit
			if n := kids(); n != 4 {
				t.Errorf("the push past the limit left %d kids, want the 4 before it", n)
			}
			if p.Units != 4 {
				t.Errorf("the push past the limit counted %d units, want the 4 of the list", p.Units)
			}
		})
	}
	counting := func() *Parser {
		p := &Parser{}
		p.units.on, p.UnitsCheck = true, ^uint64(0)
		return p
	}
	p := counting()
	c := &ActCtx{P: p}
	list := c.listNode(make([]*valueimpl.Node, 2))
	check("node", p, func() int { return len(p.KidStack) }, func(mark int) { p.ActionPushItems(c, mark, "concat", list) })

	tp := &TParser{Parser: counting()}
	tc := &TActCtx{P: tp}
	tlist := &TSeq{Typ: TypeListValue, Kids: make([]any, 2)}
	check("typed", tp.Parser, func() int { return len(tp.KidStack) }, func(mark int) { tp.ActionPushItems(tc, mark, "concat", tlist) })
}
