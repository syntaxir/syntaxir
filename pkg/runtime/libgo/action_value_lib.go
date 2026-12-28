package libgo

import (
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The value primitives of action expressions that only the library has: those of the typed library, and act.made,
// whose context differs from the engine's (action_value.go holds the shared ones).

// TItems is the elements of a list or a tuple as the operations of the typed library's action
// expressions read and gather them: the Seq handle of the action IR, as Items is in the node library.
// The elements that an action gathers, and those of a node that holds its children, are a slice; those
// of a node made by a typed walk (a lazy node) are read in place from its chunked list, one at a time,
// and never materialized (spec/runtime/parsing.md#run-sites).
//
// TItems is for generated parsers; not a stable API.
type TItems struct {
	flat []any
	view *titemsView
}

// titemsView is the chunked list of a lazy node that TItems reads in place. The finger keeps its place
// between the reads of a loop.
type titemsView struct {
	finger valueimpl.Finger[any]
}

// TItemsOf returns the elements elems as TItems, which hold the slice.
//
// TItemsOf is for generated parsers; not a stable API.
func TItemsOf(elems []any) TItems { return TItems{flat: elems} }

// Len returns the number of the elements of s.
func (s TItems) Len() int {
	if s.view == nil {
		return len(s.flat)
	}
	return s.view.finger.Len()
}

// At returns the element i of s. i is in [0, Len()).
func (s TItems) At(i int) any {
	if s.view == nil {
		return s.flat[i]
	}
	// The list of a typed walk is never shifted during the parse, so every element is at its own
	// distance (typedShift).
	x, _ := s.view.finger.At(i)
	return *x
}

// Slice returns the elements of s as a slice: s's own, or, for elements read in place, a new slice
// built in time proportional to them, for a caller that makes a value of all of them and does that
// work anyway.
func (s TItems) Slice() []any {
	if s.view == nil {
		return s.flat
	}
	out := make([]any, s.Len())
	for i := range out {
		out[i] = s.At(i)
	}
	return out
}

// TItems returns the children of n as TItems, without materializing those of a lazy node.
//
// TItems is for generated parsers; not a stable API.
func (n *TSeq) TItems() TItems {
	if c := n.lazyCell(); c != nil {
		return TItems{view: &titemsView{finger: c.list.Finger()}}
	}
	return TItems{flat: n.Kids}
}

// titemsOf is the operation node.children in the typed library: the children of v, without
// materializing those of a lazy node.
func titemsOf(v TVal) TItems {
	if n, ok := v.(*TSeq); ok {
		return n.TItems()
	}
	return TItems{flat: v.TKids()}
}

// appendTItemsSpend appends the elements of s to dst, as appendSpend appends a slice: the elements of
// a lazy node are appended one at a time, never materialized first.
func appendTItemsSpend(p *Parser, dst []any, s TItems) []any {
	if s.view == nil {
		return appendSpend(p, dst, s.flat)
	}
	n := s.Len()
	for off := 0; off < n; {
		k := min(spendValueChunk, n-off)
		if p.countsMemory() {
			p.spendValue(k)
		}
		for i := off; i < off+k; i++ {
			dst = append(dst, s.At(i))
		}
		off += k
	}
	return dst
}

// tvalLen is the number of the elements that tvalItems returns for x, and whether it returns them, read
// without materializing a lazy node.
func tvalLen(x any) (int, bool) {
	if x == nil {
		return 0, true
	}
	if n, ok := x.(TVal); ok {
		return tkidsLen(n), true
	}
	return 0, false
}

// tvalItems is the operation seq.items in the typed library.
func tvalItems(x any) (TItems, bool) {
	if x == nil {
		return TItems{}, true
	}
	if n, ok := x.(TVal); ok {
		return titemsOf(n), true
	}
	return TItems{}, false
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
