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

// valItems is the operation seq.items in the node library.
func (p *Parser) valItems(x any) ([]*valueimpl.Node, bool) {
	switch x := x.(type) {
	case nil:
		return nil, true
	case *valueimpl.Node:
		if x == nil {
			return nil, true
		}
		// The operations on the elements take a slice, so a chunked list, or a list at a distance, is
		// materialized here.
		t, d := valueimpl.Follow(x, 0)
		// A flat list at distance 0 is its own slice: MaterializeElems returns it without calling the Shifter,
		// which is nil here, so no shifter (a function value that escapes at each call) is made for it.
		if d == 0 && D(t).Chunked() == nil {
			return D(t).MaterializeElems(nil), true
		}
		return D(t).MaterializeElemsAt(d, p.shift), true
	}
	return nil, false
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

// openList is a list or a tuple that list.open opened: the node that holds its elements and the distance at
// which the value places them. The zero openList has no elements.
type openList struct {
	list *valueimpl.Node
	dist int32
}

// valOpen is the operation list.open in the node library: the list or the tuple x, whose target it follows once
// for every read of the list, and whether x is one or nil, as valItems tells. It places no element.
func valOpen(x any) (openList, bool) {
	n, ok := x.(*valueimpl.Node)
	if !ok {
		return openList{}, x == nil
	}
	if n == nil {
		return openList{}, true
	}
	t, d := valueimpl.Follow(n, 0)
	return openList{t, d}, true
}

// size is the operation list.len in the node library: the number of the elements of l.
func (l openList) size() int {
	if l.list == nil {
		return 0
	}
	return D(l.list).Len()
}

// listAt is the operation list.at in the node library: element i of l, placed at the distance of the list and of
// its path in the list, without placing any other element. It reads the element of a flat list in constant time
// and descends a chunked list (valueimpl.Data.Elem), so that an index into a list takes no time in proportion to
// its length, where valItems materializes every element.
func (p *Parser) listAt(l openList, i int) *valueimpl.Node {
	e, ed := D(l.list).Elem(i)
	return p.shift(e, l.dist+ed)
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

// elemReader reads the elements of a list or a tuple in order, as readerOf opens it. It places an element when it
// is read, so a reader that stops early leaves the others where they are.
type elemReader struct {
	flat []*valueimpl.Node // the elements, if they stand where the value has them
	list openList          // the list, if its elements have to be placed
	cur  valueimpl.ElemCursor[valueimpl.Node]
	next int // the element that cur reads next
}

// readerOf is the operation node.reader in the node library: a reader of the elements of the node n at its distance.
func readerOf(n *valueimpl.Node) elemReader {
	t, d := valueimpl.Follow(n, 0)
	if elems, ok := D(t).Flat(); ok && d == 0 {
		return elemReader{flat: elems}
	}
	return elemReader{list: openList{t, d}}
}

// size is the operation reader.len in the node library: the number of the elements that r reads.
func (r *elemReader) size() int {
	if r.list.list == nil {
		return len(r.flat)
	}
	return r.list.size()
}

// readElem is the operation reader.at in the node library: element i of r, which takes no call if the elements
// of r stand where the value has them.
func (p *Parser) readElem(r *elemReader, i int) *valueimpl.Node {
	if i < len(r.flat) {
		return r.flat[i]
	}
	return p.placeElem(r, i)
}

// placeElem is readElem for a list whose elements have to be placed. The elements read in order come from a
// cursor in constant amortized time; any other element is found from the root of the list.
func (p *Parser) placeElem(r *elemReader, i int) *valueimpl.Node {
	if i != r.next {
		return p.listAt(r.list, i)
	}
	if i == 0 {
		r.cur = D(r.list.list).Cursor()
	}
	r.next++
	e, d, _ := r.cur.Next()
	return p.shift(e, r.list.dist+d)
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
