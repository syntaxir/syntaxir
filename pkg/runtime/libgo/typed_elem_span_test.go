package libgo

import (
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// elemSpanByInterface is the operation elem.span read only through TVal, as the typed library read it
// before it matched its own nodes by their concrete types.
func elemSpanByInterface(c *TActCtx, it any) (int, int, bool) {
	switch t := it.(type) {
	case TVal:
		s, e := t.TSpan()
		return s, e, true
	case int, string, bool:
		s, e := c.span()
		return s, e, true
	}
	return 0, 0, false
}

// TestTypedElemSpanConcreteNodes is the proof that the concrete-type cases of the typed elem.span agree with
// the operation read through TVal for every kind of element: match cells (with and without a range),
// sequences, error and missing values, the scalars that add the build range, before and after setSpan, and the
// values that add none. ActionHull and ActionEnter, which read it, then give the hull and the lambda range
// they gave before.
func TestTypedElemSpanConcreteNodes(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	elems := []any{
		p.NewMatch(3, 5, "ab", true),
		p.NewMatchV(4, 9, "cd", true),
		p.NewNode(TypeListValue, 7, 11, nil, false),
		p.NewNode(TypeTupleValue, 1, 2, []any{p.NewMatch(1, 2, "x", true)}, false),
		&TError{TErrorValue: TErrorValue{Span: sxirinput.Span{Start: 12, End: 13}, Message: "e"}},
		&TMissing{TMissingValue: TMissingValue{Start: 14, End: 14}},
		42, "s", true,
		nil, 1.5, []any{},
	}
	for _, built := range []bool{false, true} {
		c := &TActCtx{P: p, Start: 20, End: 30}
		if built {
			c.setSpan(21, 22)
		}
		for i, it := range elems {
			s, e, has := c.elemSpan(it)
			ws, we, whas := elemSpanByInterface(c, it)
			if s != ws || e != we || has != whas {
				t.Errorf("built %v, element %d (%T): elem.span (%d, %d, %v), want (%d, %d, %v)", built, i, it, s, e, has, ws, we, whas)
			}
		}
	}

	// The hull of the elements, as ActionHull builds it, covers their ranges and the build range the scalars add.
	c := &TActCtx{P: p, Start: 20, End: 30}
	kids := []any{p.NewMatch(8, 9, "y", true), p.NewNode(TypeListValue, 2, 4, nil, false), 7}
	n := p.ActionHull(c, false, kids)
	if s, e := n.TSpan(); s != 2 || e != 30 {
		t.Errorf("hull (%d, %d), want (2, 30)", s, e)
	}
	c = &TActCtx{P: p, Start: 20, End: 30}
	n = p.ActionHull(c, true, []any{p.NewMatch(8, 9, "y", true), p.NewNode(TypeListValue, 5, 6, nil, false)})
	if s, e := n.TSpan(); s != 5 || e != 9 {
		t.Errorf("hull of nodes (%d, %d), want (5, 9)", s, e)
	}
	c = &TActCtx{P: p, Start: 20, End: 30}
	items := []any{p.NewMatch(8, 9, "y", true), p.NewNode(TypeListValue, 5, 6, nil, false)}
	for i, want := range [][2]int{{8, 9}, {5, 6}} {
		rs, re := p.ActionEnter(c, items[i])
		if s, e := c.span(); s != want[0] || e != want[1] || rs != 20 || re != 30 {
			t.Errorf("enter element %d: range (%d, %d) from (%d, %d), want (%d, %d) from (20, 30)", i, s, e, rs, re, want[0], want[1])
		}
		c.setSpan(rs, re)
	}
}
