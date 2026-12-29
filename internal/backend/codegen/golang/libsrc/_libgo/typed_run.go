package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The list of a typed walk that shares it with the records of its run site (spec/runtime/parsing.md#run-sites).
// Every other list of a typed parse is a TSeq, which holds its elements as a slice. A list that is shared has a
// type of its own rather than a second form of TSeq, so that a reader of a TSeq reads the slice without a test: it
// asks for a *TSeq first, and only a value that is none can be a TRun.

// TRun is a list whose elements are a chunked list that the walk that made it shares with the records of its
// site, and so with the lists of other walks. Its Kids are nil. Its elements never change, and are never shifted:
// a typed Document moves a copy (TMove).
//
// TRun is for generated parsers; not a stable API.
type TRun struct {
	TSeq
	list *valueimpl.Chunked[any]
}

// TKids returns the elements of n in a new slice: for a reader of all of them, whose work is proportional to
// their number anyway. count and at read without one.
func (n *TRun) TKids() []any {
	out := n.appendTo(make([]any, 0, n.list.Len()))
	if kidsMaterialized != nil {
		kidsMaterialized(len(out))
	}
	return out
}

// appendTo appends the elements of n to dst: for TKids, and for a new list that an action makes of them.
func (n *TRun) appendTo(dst []any) []any {
	for _, r := range n.list.All() {
		if r.Dist != 0 {
			typedShift(r.Node, r.Dist)
		}
		dst = append(dst, r.Node)
	}
	return dst
}

// kidsMaterialized, if set, is told the number of elements that TKids copies out of a TRun. It is a test hook, nil in
// production: the tests of the shared lists count the copies of a parse.
var kidsMaterialized func(n int)

// at returns element i of n, in time proportional to the height of its chunked list. i is in [0, count of n).
func (n *TRun) at(i int) any {
	x, _ := n.list.Elem(i)
	return x
}

// valueType returns the type of the value of n: a list value for a list node, and a tuple value otherwise.
func (n *TRun) valueType() string {
	if n.Typ == valueimpl.TypeList {
		return TypeListValue
	}
	return TypeTupleValue
}

// newRun returns a TRun of the elements of list, whose header is that of s, from the parser's arena.
func (p *TParser) newRun(s TSeq, list *valueimpl.Chunked[any]) *TRun {
	n := p.runs.one()
	*n = TRun{TSeq: s, list: list}
	return n
}

// flat returns n as a TSeq with the elements in a slice of its own.
func (n *TRun) flat() *TSeq {
	c := n.TSeq
	c.Kids = n.TKids()
	return &c
}

// TFlat returns the TSeq of a list v that is shared, with its elements in a slice, and nil for any other value.
// A converter calls it for a value that is no TSeq.
//
// TFlat is for generated parsers; not a stable API.
func TFlat(v any) *TSeq {
	if r, ok := v.(*TRun); ok {
		return r.flat()
	}
	return nil
}

// tkidsLen returns the number of children of v.
func tkidsLen(v TVal) int {
	if n, ok := v.(*TSeq); ok {
		return len(n.Kids)
	}
	if r, ok := v.(*TRun); ok {
		return r.list.Len()
	}
	return len(v.TKids())
}

// tvalLen returns the number of the elements that tvalItems returns for x, and whether it returns them.
func tvalLen(x any) (int, bool) {
	if n, ok := x.(*TSeq); ok {
		return len(n.Kids), true
	}
	if x == nil {
		return 0, true
	}
	if n, ok := x.(TVal); ok {
		return tkidsLen(n), true
	}
	return 0, false
}

// tvalElem returns element i of the list or the tuple x, for i in [0, tvalLen(x)).
func tvalElem(x any, i int) any {
	if r, ok := x.(*TRun); ok {
		return r.at(i)
	}
	return x.(TVal).TKids()[i]
}

// treaderOf is the operation node.reader in the typed library: a reader of the elements of n, a list or a tuple.
func treaderOf(n TVal) TActionView {
	if r, ok := n.(*TRun); ok {
		return TActionView{list: r, f: r.list.Finger()}
	}
	return TActionView{flat: n.TKids()}
}

// placedHook, if set, is told each time a walk's values are placed as a typed list (valPlace). It is a test hook
// like kidsMaterialized (the fixtures read it through X_placedHook): it is nil in production.
var placedHook func()
