package libgo

import (
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The value primitives of action expressions (the component values of exec.Parser) that the node library of
// generated parsers and the engine share. The compositions of the operators in action_exec.go decide
// which of them applies; each acts on one kind of value.

// valKind is the operation val.kind: the kind of x. A node, a list, a tuple, a struct and a box are
// valKindOther; a box is opened by the operation val.unbox.
func valKind(x any) int {
	switch x.(type) {
	case nil:
		return valKindNil
	case int:
		return valKindInt
	case string:
		return valKindString
	case bool:
		return valKindBool
	}
	return valKindOther
}

// intCmp is the operation int.cmp: -1, 0 or 1 as the int l is less than, equal to or greater than the int r.
func intCmp(l, r any) int {
	a, b := l.(int), r.(int)
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// intIndex is the operation int.index: the int x and true if it is an index of n elements.
func intIndex(x any, n int) (int, bool) {
	k := x.(int)
	if k < 0 || k >= n {
		return 0, false
	}
	return k, true
}

// Items is the elements of a list or a tuple as the operations of action expressions read and gather
// them: the Seq handle of the action IR. The elements that an action gathers, and those of a flat list
// at distance 0, are a slice; those of a chunked list, or of a list reached at a distance, are read in
// place, one at a time, and never materialized (spec/runtime/parsing.md#run-sites): an element in
// O(height) of the list, and the elements in order in amortized constant time each.
//
// Items is for generated parsers; not a stable API.
type Items struct {
	flat []*valueimpl.Node
	view *itemsView
}

// itemsView is the elements of a list that Items reads in place: a chunked list, or flat elements,
// reached at the distance dist. The finger keeps its place between the reads of a loop.
type itemsView struct {
	p      *Parser
	flat   []*valueimpl.Node
	finger valueimpl.Finger[*valueimpl.Node]
	dist   int32
}

// ItemsOf returns the elements elems as Items, which hold the slice.
//
// ItemsOf is for generated parsers; not a stable API.
func ItemsOf(elems []*valueimpl.Node) Items { return Items{flat: elems} }

// Len returns the number of the elements of s.
func (s Items) Len() int {
	if s.view == nil {
		return len(s.flat)
	}
	return s.view.len()
}

// At returns the element i of s, at the distance it is reached at, as a list holds it: nil, a node,
// or a box. i is in [0, Len()).
func (s Items) At(i int) *valueimpl.Node {
	if s.view == nil {
		return s.flat[i]
	}
	return s.view.at(i)
}

// Slice returns the elements of s as a slice: s's own, or, for elements read in place, a new slice
// built in time proportional to them, for a caller that makes a value of all of them and does that
// work anyway.
func (s Items) Slice() []*valueimpl.Node {
	if s.view == nil {
		return s.flat
	}
	out := make([]*valueimpl.Node, s.view.len())
	for i := range out {
		out[i] = s.view.at(i)
	}
	return out
}

func (v *itemsView) len() int {
	if v.flat != nil {
		return len(v.flat)
	}
	return v.finger.Len()
}

func (v *itemsView) at(i int) *valueimpl.Node {
	if v.flat != nil {
		return v.p.shift(v.flat[i], v.dist)
	}
	x, d := v.finger.At(i)
	return v.p.shift(x, d+v.dist)
}

// appendItemsSpend appends the elements of s to dst, as appendSpend appends a slice: elements read in
// place are appended one at a time, never materialized first.
func appendItemsSpend(p *Parser, dst []*valueimpl.Node, s Items) []*valueimpl.Node {
	if s.view == nil {
		return appendSpend(p, dst, s.flat)
	}
	n := s.view.len()
	for off := 0; off < n; {
		k := min(spendValueChunk, n-off)
		if p.countsMemory() {
			p.spendValue(k)
		}
		for i := off; i < off+k; i++ {
			dst = append(dst, s.view.at(i))
		}
		off += k
	}
	return dst
}

// valItems is the operation seq.items in the node library: the elements of x without materializing them.
func (p *Parser) valItems(x any) (Items, bool) {
	switch x := x.(type) {
	case nil:
		return Items{}, true
	case *valueimpl.Node:
		if x == nil {
			return Items{}, true
		}
		return p.nodeItems(x), true
	}
	return Items{}, false
}

// valLen is the number of the elements that valItems returns for x, and whether it returns them,
// read without materializing a chunked list. It is inlined where the units of the elements are
// counted, which only need their number.
func valLen(x any) (int, bool) {
	n, ok := x.(*valueimpl.Node)
	if !ok {
		return 0, x == nil
	}
	if n == nil {
		return 0, true
	}
	return D(valueimpl.Target(n)).Len(), true
}

// nodeOf is the operation node.of in the node library: x as a node, list, tuple or struct.
func nodeOf(x any) (*valueimpl.Node, bool) {
	n, ok := x.(*valueimpl.Node)
	return n, ok && n != nil
}

// seqKind is the kind of a tuple value or a list value.
func seqKind(tuple bool) *valueimpl.Kind {
	if tuple {
		return valueimpl.TupleValueKind
	}
	return valueimpl.ListValueKind
}

// elemSpan is the operation seq.span without the build range of its context: an element of a list or a tuple
// is a node, boxed if it was a scalar. A node that is not a box adds its range, resolved at its distance; a box
// adds the build range of the context whatever range it holds, which elemSpan reports with box for the caller
// to read; and nil adds no range. The context reads its build range only for a box, so that a hull of many
// nodes resolves each element once and nothing else.
func elemSpan(it *valueimpl.Node) (start, end int, box, has bool) {
	t, d := valueimpl.Follow(it, 0)
	if t == nil {
		return
	}
	if D(t).Kind() == valueimpl.BoxKind {
		return 0, 0, true, true
	}
	return int(D(t).Start + d), int(D(t).End + d), false, true
}

// nodeSpan is the operation node.span: the range of the node n, resolved at its distance.
func nodeSpan(n *valueimpl.Node) (int, int) {
	t, d := valueimpl.Follow(n, 0)
	return int(D(t).Start + d), int(D(t).End + d)
}

// nodeWidth is the operation node.width: the width of the range of the node n.
func nodeWidth(n *valueimpl.Node) int {
	t := valueimpl.Target(n)
	return int(D(t).End - D(t).Start)
}

// nodeCount is the operation node.count: the number of the elements of the node n.
func nodeCount(n *valueimpl.Node) int { return D(valueimpl.Target(n)).Len() }

// nodeItems is the operation node.children: the elements of the node n at its distance, which a flat
// list at distance 0 holds as its own slice and any other list gives in place (Items).
func (p *Parser) nodeItems(n *valueimpl.Node) Items {
	t, d := valueimpl.Follow(n, 0)
	c := D(t).Chunked()
	if d == 0 && c == nil {
		return Items{flat: D(t).MaterializeElems(nil)}
	}
	v := &itemsView{p: p, dist: d}
	if c != nil {
		v.finger = c.Finger()
	} else {
		v.flat = D(t).MaterializeElems(nil)
	}
	return Items{view: v}
}

// nodeField is the operation node.field: the field name of the node n, read at the distance of n
// (valueimpl.ShiftField).
func (p *Parser) nodeField(n *valueimpl.Node, name string) (any, bool) {
	t, d := valueimpl.Follow(n, 0)
	v, ok := D(t).FieldValue(name)
	return valueimpl.ShiftField(v, d, p.shift), ok
}

// setSpan is the operation node.setSpan.
func setSpan(n *valueimpl.Node, start, end int) { D(n).Start, D(n).End = int32(start), int32(end) }

// strAdd is the operation str.add. Under a budget it charges the bytes of the result and copies them
// in chunks, charging each.
func (p *Parser) strAdd(l, r any) any {
	ls, rs := l.(string), r.(string)
	p.valueUnits(len(ls) + len(rs))
	if !p.countsMemory() {
		return ls + rs
	}
	size := checkedTextSize(len(ls), len(rs))
	p.chargeValueBytes(size)
	var out strings.Builder
	out.Grow(size)
	for _, s := range [...]string{ls, rs} {
		for off := 0; off < len(s); {
			n := min(spendValueChunk, len(s)-off)
			p.spendValue(n)
			out.WriteString(s[off : off+n])
			off += n
		}
	}
	return out.String()
}

// strCmp is the operation str.cmp.
func (p *Parser) strCmp(l, r any) int { return p.compareText(l.(string), r.(string)) }

// strEq is the operation str.eq.
func (p *Parser) strEq(l, r any) bool { return p.TextEqual(l.(string), r.(string)) }
