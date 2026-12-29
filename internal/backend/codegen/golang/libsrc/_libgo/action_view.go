package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The elements that map, filter and a fold visit in the action expressions of a grammar whose run sites share lists. Such a
// loop reads them in place, one at a time: gathering them first would copy the list, although the loop of a predicate can
// end at any element, by an error that fails the predicate and lets the parse go on, so that many loops may begin over
// one shared list. The loops of any other grammar take the elements as a slice (ActionItems).
//
// Nearly every list holds its elements as a slice, in these grammars too. A view is therefore no more than that slice and
// a pointer, which is nil: it is passed in registers, and At and Len are inlined into the loop. Only a loop over a
// shared list allocates the reader that the pointer leads to.

// ActionView is the elements of a list or a tuple that a loop visits: its slice, or the reader of a list that is
// read in place because gathering its elements would copy them. The reader keeps the place of the last read, so a loop, which
// makes a view of its own, takes amortized constant time for each element.
//
// ActionView is for generated parsers; not a stable API.
type ActionView struct {
	flat []*valueimpl.Node
	list *sharedElems // nil if flat holds the elements
}

// sharedElems reads the elements of the list or the tuple n in place, for the parser p.
type sharedElems struct {
	p *Parser
	n *valueimpl.Node
	r elemReader // of n
}

func (s *sharedElems) at(i int) *valueimpl.Node { return s.p.readElem(&s.r, i) }

// Len returns the number of elements.
func (v ActionView) Len() int {
	if v.list != nil {
		return v.list.r.Len()
	}
	return len(v.flat)
}

// At returns element i, which may be a box.
func (v ActionView) At(i int) *valueimpl.Node {
	if v.list != nil {
		return v.list.at(i)
	}
	return v.flat[i]
}

// ActionItemsView is ActionItems for a loop that may end before the last element.
//
// ActionItemsView is for generated parsers; not a stable API.
func (p *Parser) ActionItemsView(fn string, x any) (ActionView, any) {
	if items, flat := valFlat(x); flat {
		return ActionView{flat: items}, nil
	}
	if n, ok := x.(*valueimpl.Node); ok {
		return ActionView{list: &sharedElems{p: p, n: n, r: readerOf(n)}}, nil
	}
	items, f := p.ActionItems(fn, x)
	return ActionView{flat: items}, f
}

// ActionEnterView is ActionEnter for element i of a view. It does the same itself, as a call would cost the loop one more
// for each element.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *Parser) ActionEnterView(c *ActCtx, v ActionView, i int) (int, int) {
	rs, re := c.span()
	if es, ee, has := c.elemSpan(v.At(i)); has {
		c.setSpan(es, ee)
	}
	return rs, re
}

// NewListView is NewList for the elements of a view, which it takes from their places into the list that it makes.
//
// NewListView is for generated parsers; not a stable API.
func (c *ActCtx) NewListView(v ActionView) *valueimpl.Node {
	if v.list == nil {
		return c.NewList(v.flat)
	}
	return c.listNode(v.list.r.AppendTo(c.P.Nodes(v.Len())[:0], c.P.shift))
}

// NewListViewLogical is NewListView that counts as NewListLogical does, before it takes an element.
//
// NewListViewLogical is for generated parsers; not a stable API.
func (c *ActCtx) NewListViewLogical(v ActionView) *valueimpl.Node {
	c.P.unitsSized(2 * v.Len())
	return c.NewListView(v)
}

// TActionView is ActionView in the typed library.
//
// TActionView is for generated parsers; not a stable API.
type TActionView struct {
	flat []any
	list *tsharedElems // nil if flat holds the elements
}

// tsharedElems reads the elements of n in place.
type tsharedElems struct {
	n *TRun
	f valueimpl.Finger[any] // on the list of n
}

func (s *tsharedElems) at(i int) any {
	x, _ := s.f.At(i)
	return x
}

// view returns a view of the elements of n.
func (n *TRun) view() TActionView {
	return TActionView{list: &tsharedElems{n: n, f: n.list.Finger()}}
}

// Len returns the number of elements.
func (v TActionView) Len() int {
	if v.list != nil {
		return v.list.f.Len()
	}
	return len(v.flat)
}

// At returns element i.
func (v TActionView) At(i int) any {
	if v.list != nil {
		return v.list.at(i)
	}
	return v.flat[i]
}

// ActionItemsView is ActionItems for a loop that may end before the last element.
//
// ActionItemsView is for generated parsers; not a stable API.
func (p *TParser) ActionItemsView(fn string, x any) (TActionView, any) {
	if r, ok := x.(*TRun); ok {
		return r.view(), nil
	}
	items, f := p.ActionItems(fn, x)
	return TActionView{flat: items}, f
}

// ActionEnterView is ActionEnter for element i of a view. It does the same itself, as a call would cost the loop one more
// for each element.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *TParser) ActionEnterView(c *TActCtx, v TActionView, i int) (int, int) {
	rs, re := c.span()
	if es, ee, has := c.elemSpan(v.At(i)); has {
		c.setSpan(es, ee)
	}
	return rs, re
}

// NewListView is NewList for the elements of a view, which it takes from their places into the list that it makes.
//
// NewListView is for generated parsers; not a stable API.
func (c *TActCtx) NewListView(v TActionView) any {
	if v.list == nil {
		return c.NewList(v.flat)
	}
	return c.listNode(v.list.n.appendTo(c.P.NewVals(v.Len())[:0]))
}

// NewListViewLogical is NewListView that counts as NewListLogical does, before it takes an element.
//
// NewListViewLogical is for generated parsers; not a stable API.
func (c *TActCtx) NewListViewLogical(v TActionView) any {
	c.P.unitsSized(2 * v.Len())
	return c.NewListView(v)
}
