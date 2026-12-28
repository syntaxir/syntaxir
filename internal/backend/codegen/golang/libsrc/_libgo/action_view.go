package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The elements that map, filter and a fold visit in a predicate or a binding of a grammar whose run sites share lists.
// Such a loop can end at an element, by an error that fails the predicate and lets the parse go on, so many of them may
// begin over one shared list: they read its elements in place, one at a time. Every other loop visits each element or
// ends the parse, and takes the elements as a slice (ActionItems).

// ActionView is the elements of a list or a tuple that a loop of a predicate visits: its slice, or the list that is
// read in place because gathering its elements would copy them.
//
// ActionView is for generated parsers; not a stable API.
type ActionView struct {
	flat []*valueimpl.Node
	list *valueimpl.Node
}

// Len returns the number of elements.
func (v ActionView) Len() int {
	if v.list != nil {
		return nodeCount(v.list)
	}
	return len(v.flat)
}

func (p *Parser) viewElem(v ActionView, i int) *valueimpl.Node {
	if v.list != nil {
		return p.nodeItem(v.list, i)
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
		return ActionView{list: n}, nil
	}
	items, f := p.ActionItems(fn, x)
	return ActionView{flat: items}, f
}

// ActionViewAt is ActionItemAt of a view.
//
// ActionViewAt is for generated parsers; not a stable API.
func (p *Parser) ActionViewAt(v ActionView, i int, right bool) any {
	if right {
		i = v.Len() - 1 - i
	}
	return UnboxNode(p.viewElem(v, i))
}

// ActionEnterView is ActionEnter for element i of a view.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *Parser) ActionEnterView(c *ActCtx, v ActionView, i int) (int, int) {
	return p.ActionEnter(c, []*valueimpl.Node{p.viewElem(v, i)}, 0)
}

// ActionKeepView pushes element i of a view, which filter keeps.
//
// ActionKeepView is for generated parsers; not a stable API.
func (p *Parser) ActionKeepView(v ActionView, i int) {
	p.KidStack = append(p.KidStack, p.viewElem(v, i))
}

// ActionViewSlice returns every element of a view, for a reader of all of them.
//
// ActionViewSlice is for generated parsers; not a stable API.
func (p *Parser) ActionViewSlice(v ActionView) []*valueimpl.Node {
	if v.list != nil {
		return p.nodeElems(v.list)
	}
	return v.flat
}

// TActionView is ActionView in the typed library.
//
// TActionView is for generated parsers; not a stable API.
type TActionView struct {
	flat []any
	list *TRun
}

// Len returns the number of elements.
func (v TActionView) Len() int {
	if v.list != nil {
		return v.list.list.Len()
	}
	return len(v.flat)
}

func (v TActionView) at(i int) any {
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
		return TActionView{list: r}, nil
	}
	items, f := p.ActionItems(fn, x)
	return TActionView{flat: items}, f
}

// ActionViewAt is ActionItemAt of a view.
//
// ActionViewAt is for generated parsers; not a stable API.
func (p *TParser) ActionViewAt(v TActionView, i int, right bool) any {
	if right {
		i = v.Len() - 1 - i
	}
	return v.at(i)
}

// ActionEnterView is ActionEnter for element i of a view.
//
// ActionEnterView is for generated parsers; not a stable API.
func (p *TParser) ActionEnterView(c *TActCtx, v TActionView, i int) (int, int) {
	return p.ActionEnter(c, []any{v.at(i)}, 0)
}

// ActionKeepView pushes element i of a view, which filter keeps.
//
// ActionKeepView is for generated parsers; not a stable API.
func (p *TParser) ActionKeepView(v TActionView, i int) { p.KidStack = append(p.KidStack, v.at(i)) }

// ActionViewSlice returns every element of a view, for a reader of all of them.
//
// ActionViewSlice is for generated parsers; not a stable API.
func (p *TParser) ActionViewSlice(v TActionView) []any {
	if v.list != nil {
		return v.list.TKids()
	}
	return v.flat
}
