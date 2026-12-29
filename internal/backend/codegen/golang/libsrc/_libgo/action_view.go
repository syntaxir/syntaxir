package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The elements that map, filter and a fold visit in the action expressions of a grammar whose run sites share lists. Such a
// loop reads them in place, one at a time: gathering them first would copy the list, although the loop of a predicate can
// end at any element, by an error that fails the predicate and lets the parse go on, so that many loops may begin over
// one shared list. The loops of any other grammar take the elements as a slice (ActionItems).

// ActionView is the elements of a list or a tuple that a loop visits: its slice, or the list that is
// read in place because gathering its elements would copy them. A loop makes a view of its own, which keeps the place of the
// last read, so that the loop takes amortized constant time for each element.
//
// ActionView is for generated parsers; not a stable API.
type ActionView struct {
	flat []*valueimpl.Node
	list *valueimpl.Node
	r    elemReader // of list
}

// Len returns the number of elements.
func (v *ActionView) Len() int {
	if v.list != nil {
		return v.r.Len()
	}
	return len(v.flat)
}

func (p *Parser) viewElem(v *ActionView, i int) *valueimpl.Node {
	if v.list != nil {
		return p.readElem(&v.r, i)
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
		return ActionView{list: n, r: readerOf(n)}, nil
	}
	items, f := p.ActionItems(fn, x)
	return ActionView{flat: items}, f
}

// ActionViewAt is ActionItemAt of a view.
//
// ActionViewAt is for generated parsers; not a stable API.
func (p *Parser) ActionViewAt(v *ActionView, i int, right bool) any {
	if right {
		i = v.Len() - 1 - i
	}
	return UnboxNode(p.viewElem(v, i))
}

// ActionEnterView is ActionEnter for element i of a view.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *Parser) ActionEnterView(c *ActCtx, v *ActionView, i int) (int, int) {
	return p.ActionEnter(c, []*valueimpl.Node{p.viewElem(v, i)}, 0)
}

// ActionKeepView pushes element i of a view, which filter keeps.
//
// ActionKeepView is for generated parsers; not a stable API.
func (p *Parser) ActionKeepView(v *ActionView, i int) {
	p.KidStack = append(p.KidStack, p.viewElem(v, i))
}

// NewListView is NewList for the elements of a view, which it takes from their places into the list that it makes.
//
// NewListView is for generated parsers; not a stable API.
func (c *ActCtx) NewListView(v *ActionView) *valueimpl.Node {
	if v.list == nil {
		return c.NewList(v.flat)
	}
	return c.listNode(v.r.AppendTo(c.P.Nodes(v.Len())[:0], c.P.shift))
}

// NewListViewLogical is NewListView that counts as NewListLogical does, before it takes an element.
//
// NewListViewLogical is for generated parsers; not a stable API.
func (c *ActCtx) NewListViewLogical(v *ActionView) *valueimpl.Node {
	c.P.unitsSized(2 * v.Len())
	return c.NewListView(v)
}

// TActionView is ActionView in the typed library.
//
// TActionView is for generated parsers; not a stable API.
type TActionView struct {
	flat []any
	list *TRun
	f    valueimpl.Finger[any] // on list
}

// Len returns the number of elements.
func (v *TActionView) Len() int {
	if v.list != nil {
		return v.list.list.Len()
	}
	return len(v.flat)
}

func (v *TActionView) at(i int) any {
	if v.list != nil {
		x, _ := v.f.At(i)
		return x
	}
	return v.flat[i]
}

// ActionItemsView is ActionItems for a loop that may end before the last element.
//
// ActionItemsView is for generated parsers; not a stable API.
func (p *TParser) ActionItemsView(fn string, x any) (TActionView, any) {
	if items, flat := tvalFlat(x); flat {
		return TActionView{flat: items}, nil
	}
	if r, ok := x.(*TRun); ok {
		return TActionView{list: r, f: r.list.Finger()}, nil
	}
	items, f := p.ActionItems(fn, x)
	return TActionView{flat: items}, f
}

// ActionViewAt is ActionItemAt of a view.
//
// ActionViewAt is for generated parsers; not a stable API.
func (p *TParser) ActionViewAt(v *TActionView, i int, right bool) any {
	if right {
		i = v.Len() - 1 - i
	}
	return v.at(i)
}

// ActionEnterView is ActionEnter for element i of a view.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *TParser) ActionEnterView(c *TActCtx, v *TActionView, i int) (int, int) {
	return p.ActionEnter(c, []any{v.at(i)}, 0)
}

// ActionKeepView pushes element i of a view, which filter keeps.
//
// ActionKeepView is for generated parsers; not a stable API.
func (p *TParser) ActionKeepView(v *TActionView, i int) { p.KidStack = append(p.KidStack, v.at(i)) }

// NewListView is NewList for the elements of a view, which it takes from their places into the list that it makes.
//
// NewListView is for generated parsers; not a stable API.
func (c *TActCtx) NewListView(v *TActionView) any {
	if v.list == nil {
		return c.NewList(v.flat)
	}
	return c.listNode(v.list.appendTo(c.P.NewVals(v.Len())[:0]))
}

// NewListViewLogical is NewListView that counts as NewListLogical does, before it takes an element.
//
// NewListViewLogical is for generated parsers; not a stable API.
func (c *TActCtx) NewListViewLogical(v *TActionView) any {
	c.P.unitsSized(2 * v.Len())
	return c.NewListView(v)
}
