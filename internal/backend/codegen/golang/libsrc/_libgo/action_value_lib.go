package libgo

import (
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The value primitives of action expressions that only the library has: those of the typed library, and act.made,
// whose context differs from the engine's (action_value.go holds the shared ones).

// tvalItems is the operation seq.items in the typed library.
func tvalItems(x any) ([]any, bool) {
	if n, ok := x.(*TSeq); ok {
		return n.Kids, true
	}
	return tvalOtherItems(x)
}

// tvalOtherItems is tvalItems for a value that is no TSeq, which nearly every list and tuple is.
func tvalOtherItems(x any) ([]any, bool) {
	if x == nil {
		return nil, true
	}
	if n, ok := x.(TVal); ok {
		return n.TKids(), true
	}
	return nil, false
}

// tvalFlat is the operation seq.flat, and node.flat, in the typed library: only the elements of a TRun would be copied.
func tvalFlat(x any) ([]any, bool) {
	if n, ok := x.(*TSeq); ok {
		return n.Kids, true
	}
	if _, shared := x.(*TRun); shared {
		return nil, false
	}
	return tvalOtherItems(x)
}

// elemSpan is the operation seq.span in the typed library: a node adds its range, and an int, a string or a
// bool adds the build range of c. The library's own nodes that elements most often are, match cells and
// sequences, are matched by their concrete types before TVal: they need neither the interface switch nor the dynamic
// TSpan call.
func (c *TActCtx) elemSpan(it any) (int, int, bool) {
	switch t := it.(type) {
	case *TMatch:
		return int(t.start), int(t.end), true
	case *TSeq:
		return int(t.Start), int(t.End), true
	case TVal:
		s, e := t.TSpan()
		return s, e, true
	case int, string, bool:
		s, e := c.span()
		return s, e, true
	}
	return 0, 0, false
}

// elemSpan is the operation seq.span.
func (c *ActCtx) elemSpan(it *valueimpl.Node) (int, int, bool) {
	s, e, box, has := elemSpan(it)
	if box {
		s, e = c.span()
	}
	return s, e, has
}

// span is the operation act.span: the build range of c, the range of the rule until setSpan sets it.
func (c *ActCtx) span() (int, int) {
	if c.built {
		return c.bs, c.be
	}
	return c.rng()
}

// setSpan is the operation act.setSpan.
func (c *ActCtx) setSpan(start, end int) { c.bs, c.be, c.built = start, end, true }

// box is the operation val.box: x in a box with the build range of c.
func (c *ActCtx) box(x any) *valueimpl.Node {
	s, e := c.span()
	return c.P.NewBox(x, int32(s), int32(e))
}

// span is the operation act.span in the typed library.
func (c *TActCtx) span() (int, int) {
	if c.built {
		return c.bs, c.be
	}
	return c.Range()
}

// setSpan is the operation act.setSpan in the typed library.
func (c *TActCtx) setSpan(start, end int) { c.bs, c.be, c.built = start, end, true }

// ActionSetSpan is the operation act.setSpan in generated code.
func (c *ActCtx) ActionSetSpan(start, end int) { c.setSpan(start, end) }

// ActionSetSpan is the operation act.setSpan in the generated code of the typed library.
func (c *TActCtx) ActionSetSpan(start, end int) { c.setSpan(start, end) }

// made is the operation act.made.
func (c *ActCtx) made(n *valueimpl.Node) { c.P.created = append(c.P.created, n) }

// made is the operation act.made in the typed library.
func (c *TActCtx) made(n TVal) { c.P.Created = append(c.P.Created, n) }

// tnodeOf is the operation node.of in the typed library.
func tnodeOf(x any) (TVal, bool) {
	n := AsTval(x)
	return n, n != nil
}

// tnodeStart and tnodeEnd are the operations node.start and node.end in the typed library.
func tnodeStart(n TVal) any {
	s, _ := n.TSpan()
	return s
}

func tnodeEnd(n TVal) any {
	_, e := n.TSpan()
	return e
}

// tnodeHasText is the operation node.hasText in the typed library.
func tnodeHasText(n TVal) bool {
	_, ok := n.TText()
	return ok
}

// tnodeWidth is the operation node.width in the typed library.
//
// A string node of a parser without ranges (TMatchV) has none: its width is that of its text, which is
// the input it covers, in the position unit, and counts nothing, as the width of a range does not.
func (p *TParser) tnodeWidth(n TVal) any {
	if m, ok := n.(*TMatchV); ok {
		if p.unit == sxirinput.Bytes {
			return len(m.Value)
		}
		return utf8.RuneCountInString(m.Value)
	}
	start, end := n.TSpan()
	return end - start
}
