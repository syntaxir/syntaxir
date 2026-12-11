package value

import (
	"bytes"
	"fmt"
	"iter"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Node is a value produced by parsing: a CST node, a terminal, a list, or a struct built by an
// action. It is a handle, a comparable value that refers to a node of a parse's result; programs
// pass it by value. Its zero value is invalid: it refers to no node and stands where a value is
// nil (IsValid). Two handles are equal exactly when they refer to the same node, so a handle is a
// valid map key. Reading through a handle never allocates and never changes the graph, so a
// result can be read from several goroutines.
//
// In JSON a string, tuple or list node is an object with the members start, end and value, and,
// with source information, rule and captures; an error value is one with start, end and error,
// and a struct one with type, start, end and fields.
type Node struct {
	p *valueimpl.Node
	// dist is added to every range that p and the values it reaches hold.
	dist int32
	// field is 0 for the node p itself, and 1 plus the index of a field of p that holds a scalar
	// for the handle of that scalar (Field).
	field int32
	// pos converts the byte offsets of the parse that built p to the position unit of the parse: nil
	// under the byte unit, and the converter of the result under the code-point unit (Start, End).
	pos *valueimpl.Positions
}

// NodeOf returns the handle of the stored node p, which the runtime packages and generated parsers
// build, and the zero Node for nil.
//
// NodeOf is for the runtime and generated parsers; not a stable API.
func NodeOf(p *valueimpl.Node, pos *valueimpl.Positions) Node { return Node{pos: pos}.at(p, 0) }

// ResultNodeAt returns the handle of the stored node c with every range increased by dist, within
// the result that n belongs to: it converts positions as n does. It is for the walkers of a result;
// not a stable API.
func (n Node) ResultNodeAt(c *valueimpl.Node, dist int32) Node {
	return Node{pos: n.pos}.at(c, dist)
}

// NodeAt returns the handle of the stored node p with every range that p and the values it reaches
// hold increased by dist, and the zero Node for nil.
//
// NodeAt is for the runtime; not a stable API.
func NodeAt(p *valueimpl.Node, dist int32, pos *valueimpl.Positions) Node {
	return Node{pos: pos}.at(p, dist)
}

// StoredOf returns the stored node that n refers to and the distance added to its ranges. n must
// not be the handle of a scalar in a field, which refers to the node that holds the field.
//
// StoredOf is for the runtime; not a stable API.
func StoredOf(n Node) (*valueimpl.Node, int32) {
	if n.field != 0 {
		panic("sxir: StoredOf of a scalar field handle")
	}
	return n.p, n.dist
}

// at returns the handle of the value that n reaches by an edge to the slot c, which an entry of a
// chunked list places d further: the stored node of c, or the target of the shift object c, at the
// sum of the distances.
func (n Node) at(c *valueimpl.Node, d int32) Node {
	if c == nil {
		return Node{}
	}
	t, d := valueimpl.Follow(c, n.dist+d)
	return Node{p: t, dist: d, pos: n.pos}
}

// d returns the representation of the stored node of n.
func (n Node) d() *valueimpl.Data[valueimpl.Node] { return n.p.D() }

// scalar returns the scalar of a field handle.
func (n Node) scalar() any { return n.d().Fields[n.field-1].Value }

// IsValid reports whether n refers to a node. The zero Node does not.
func (n Node) IsValid() bool { return n.p != nil }

// Type returns the node's type name: the kind of a node of the value model (string, tuple, list,
// error, or Missing for an inserted literal), or otherwise the name of a type defined in the grammar.
func (n Node) Type() string {
	if n.field != 0 {
		return valueimpl.BoxKind.TypeName()
	}
	return n.p.Type()
}

// Rule returns the name of the rule that produced the node, if it was produced by a rule without
// an action, or "".
func (n Node) Rule() string {
	if n.field != 0 {
		return ""
	}
	return n.p.Rule()
}

// MarshalJSON encodes the node as an object (see Node).
func (n Node) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if err := n.WriteJSON(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// IsTerminal reports whether the node holds text: a string node or an error value.
func (n Node) IsTerminal() bool { return n.field == 0 && n.p.IsTerminal() }

// NodeKind is what a Node stands for in the value model.
type NodeKind uint8

const (
	// KindString is a node whose value is a string, the text it matched: Text.
	KindString NodeKind = iota
	// KindTuple is a node whose value is a tuple: Len and Elem.
	KindTuple
	// KindList is a node whose value is a list: Len and Elem.
	KindList
	// KindError is an error value of recovery: its range is the skipped input and its Text() is its
	// message. It stores no text of the range.
	KindError
	// KindStruct is a struct built by an action: Type and Field.
	KindStruct
	// KindTupleValue is a tuple built by an action, without a range: Len and Elem.
	KindTupleValue
	// KindListValue is a list built by an action, without a range: Len and Elem.
	KindListValue
	// KindValue is any other value built by an action, such as an int or a bool: Value.
	KindValue
)

var kindNames = [...]string{"string", "tuple", "list", "error", "struct", "tuple value", "list value", "value"}

func (k NodeKind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("NodeKind(%d)", k)
}

// Kind returns what the node stands for.
func (n Node) Kind() NodeKind {
	if n.field != 0 {
		return KindValue
	}
	return kindOfShape(n.p.Shape())
}

// kindOfShape returns the NodeKind of a node that has the shape.
func kindOfShape(shape valueimpl.Shape) NodeKind {
	switch shape {
	case valueimpl.ShapeString:
		return KindString
	case valueimpl.ShapeTuple:
		return KindTuple
	case valueimpl.ShapeList:
		return KindList
	case valueimpl.ShapeError:
		return KindError
	case valueimpl.ShapeBox:
		return KindValue
	case valueimpl.ShapeTupleValue:
		return KindTupleValue
	case valueimpl.ShapeListValue:
		return KindListValue
	}
	return KindStruct
}

// Start returns the start of the range of the input that the node spans, in the position unit of
// the parse. The handle of a scalar in a field reports the range of the node that holds the field.
func (n Node) Start() int { return n.position(n.bytesStart()) }

// bytesStart is the start of the range in the byte offsets of the parse that built the node.
func (n Node) bytesStart() int { return n.p.Start() + int(n.dist) }

// End returns the end of the range of the input that the node spans (exclusive), in the position
// unit of the parse.
func (n Node) End() int { return n.position(n.bytesEnd()) }

// bytesEnd is the end of the range in the byte offsets of the parse that built the node.
func (n Node) bytesEnd() int { return n.p.End() + int(n.dist) }

// position converts the byte offset off to the position unit of the parse. Under the byte unit (pos
// nil) it is off itself, and a converter is only read under the code-point unit.
func (n Node) position(off int) int {
	if n.pos == nil {
		return off
	}
	return n.pos.PositionOf(off)
}

// Text returns the string value of a KindString node, and the message of a KindError value; it
// returns "" for other nodes and the zero Node.
func (n Node) Text() string {
	if n.field != 0 {
		return ""
	}
	return n.p.Text()
}

// Len returns the number of elements of a tuple or a list (KindTuple, KindList, KindTupleValue,
// KindListValue), and 0 for other nodes and the zero Node.
func (n Node) Len() int {
	if n.field != 0 {
		return 0
	}
	return n.p.Len()
}

// Elem returns the element i of a tuple or a list: a node, or the zero Node for an optional that
// did not match. It panics if i is out of the range [0, Len()).
func (n Node) Elem(i int) Node {
	if i < 0 || i >= n.Len() {
		panic(fmt.Sprintf("sxir: element %d of a node with %d elements", i, n.Len()))
	}
	return n.at(n.d().Elem(i))
}

// Elems returns the elements of a tuple or a list in order, as Elem does.
func (n Node) Elems() iter.Seq2[int, Node] {
	return func(yield func(int, Node) bool) {
		if n.Len() == 0 {
			return
		}
		for i, c := range n.d().All() {
			if !yield(i, n.at(c.Node, c.Dist)) {
				return
			}
		}
	}
}

// Value returns the value of a KindValue node (such as an int, a string or a bool) and the string
// of a KindString node; it returns nil for other nodes and the zero Node.
func (n Node) Value() any {
	if n.field != 0 {
		return n.scalar()
	}
	return n.p.Value()
}

// fieldsVisible reports whether n has public fields: a struct, and, with source information, a
// node with captures.
func (n Node) fieldsVisible() bool { return n.field == 0 && n.p.FieldsVisible() }

// fieldAt returns the handle of the value of the field i of n: the node it holds, the handle of
// the scalar it holds, or the zero Node for nil.
func (n Node) fieldAt(i int) Node {
	switch v := n.d().Fields[i].Value.(type) {
	case nil:
		return Node{}
	case *valueimpl.Node:
		return n.at(v, 0)
	default:
		return Node{p: n.p, dist: n.dist, field: int32(i + 1), pos: n.pos}
	}
}

// Field returns the value of the field name of a struct, and, with source information, the value
// of the capture name of a node. A field that holds a node gives that node, and one that holds an
// int, a string or a bool gives a KindValue handle whose Value is the scalar and whose range is
// that of n. It returns the zero Node for an absent or nil field.
func (n Node) Field(name string) Node {
	if !n.fieldsVisible() {
		return Node{}
	}
	for i, f := range n.d().Fields {
		if f.Name == name {
			return n.fieldAt(i)
		}
	}
	return Node{}
}

// Fields returns the fields of a struct, and, with source information, the captures of a node,
// in the order the action wrote them, as Field returns their values.
func (n Node) Fields() iter.Seq2[string, Node] {
	return func(yield func(string, Node) bool) {
		if !n.fieldsVisible() {
			return
		}
		for i, f := range n.d().Fields {
			if !yield(f.Name, n.fieldAt(i)) {
				return
			}
		}
	}
}

// valueOf returns what a field value v of the node n stands for: the handle of a node, or a
// scalar, or nil.
func (n Node) valueOf(v any) any {
	if x, ok := v.(*valueimpl.Node); ok {
		if x == nil {
			return nil
		}
		return n.at(x, 0)
	}
	return v
}

// captureLocations returns the locations of the captures of the tuple node n, in name order.
func captureLocations(n Node) []valueimpl.CaptureLocation {
	return valueimpl.CaptureLocationsOf(n.p)
}

// Clone returns a deep copy of the tree n, with every range resolved. Values shared within the
// tree, the same node reached by several edges, stay shared in the copy, with their cycles; so do
// the []*valueimpl.Node and []any slices in fields that several places hold, which the copy holds
// once each.
func (n Node) Clone() Node {
	if n.field != 0 {
		// A scalar has no node of its own: its copy is a box of the scalar over its range.
		c := newCloner()
		box := new(valueimpl.Node)
		*box.D() = valueimpl.Data[valueimpl.Node]{Kind: valueimpl.BoxKind, Start: int32(n.bytesStart()), End: int32(n.bytesEnd()), Box: c.value(Node{p: n.p, dist: n.dist}, n.scalar())}
		return NodeOf(box, n.pos)
	}
	c := newCloner()
	return NodeOf(c.node(n), n.pos)
}

// cloner copies a tree once per node, once per chunked list and once per slice view, each at the
// distance it is reached at.
type cloner struct {
	nodes  map[Node]*valueimpl.Node
	chunks map[chunkRef]*valueimpl.Chunked[valueimpl.Node]
	slices map[sliceRef]any
}

func newCloner() cloner {
	return cloner{nodes: map[Node]*valueimpl.Node{}, chunks: map[chunkRef]*valueimpl.Chunked[valueimpl.Node]{}, slices: map[sliceRef]any{}}
}

type chunkRef struct {
	c    *valueimpl.Chunked[valueimpl.Node]
	dist int32
}

// A slice view is identified by its first element, length and capacity, and the distance it is
// reached at. The element pointer keeps the backing array alive while cloning. Empty slices
// without capacity have nothing to share.
type sliceRef struct {
	first            any
	length, capacity int
	dist             int32
}

func (c *cloner) node(n Node) *valueimpl.Node {
	if !n.IsValid() {
		return nil
	}
	if out, ok := c.nodes[n]; ok {
		return out
	}
	out := new(valueimpl.Node)
	d, od := n.d(), out.D()
	*od = *d
	od.Start, od.End = d.Start+n.dist, d.End+n.dist
	c.nodes[n] = out
	if ch := d.Chunked(); ch != nil {
		od.SetChunked(c.chunked(n, ch))
	} else if elems, _ := d.Flat(); elems != nil {
		od.SetElems(c.value(n, elems).([]*valueimpl.Node))
	}
	if d.Fields != nil {
		od.Fields = make(valueimpl.Fields, len(d.Fields))
		for i, f := range d.Fields {
			f.Value = c.value(n, f.Value)
			od.Fields[i] = f
		}
	}
	return out
}

// chunked copies the chunked list ch of n into a chunked list of the copies of its elements. A
// list reached again on a cycle through its elements before its copy is built is copied again,
// with the same elements.
func (c *cloner) chunked(n Node, ch *valueimpl.Chunked[valueimpl.Node]) *valueimpl.Chunked[valueimpl.Node] {
	key := chunkRef{ch, n.dist}
	if out, ok := c.chunks[key]; ok {
		return out
	}
	elems := make([]*valueimpl.Node, 0, ch.Len())
	for _, e := range ch.All() {
		elems = append(elems, c.node(n.at(e.Node, e.Dist)))
	}
	out := valueimpl.NewChunked(elems)
	c.chunks[key] = out
	return out
}

// value copies the Go value v that the node n holds in its elements or a field: a stored node, a
// slice of stored nodes or a []any is copied with every range resolved at the distance of n, and
// other values are kept.
func (c *cloner) value(n Node, v any) any {
	switch v := v.(type) {
	case *valueimpl.Node:
		if v == nil {
			return v
		}
		return c.node(n.at(v, 0))
	case []*valueimpl.Node:
		if v == nil {
			return v
		}
		out := make([]*valueimpl.Node, len(v))
		if cap(v) > 0 {
			key := sliceRef{&v[:1][0], len(v), cap(v), n.dist}
			if prev, ok := c.slices[key]; ok {
				return prev
			}
			c.slices[key] = out // before the elements, which can lead back to it
		}
		for i, e := range v {
			if e != nil {
				out[i] = c.node(n.at(e, 0))
			}
		}
		return out
	case []any:
		if v == nil {
			return v
		}
		out := make([]any, len(v))
		if cap(v) > 0 {
			key := sliceRef{&v[:1][0], len(v), cap(v), n.dist}
			if prev, ok := c.slices[key]; ok {
				return prev
			}
			c.slices[key] = out
		}
		for i, item := range v {
			out[i] = c.value(n, item)
		}
		return out
	default:
		return v
	}
}

// String renders the value as an S-expression of its shape, without positions, for tests and
// debugging: a string is quoted, a tuple is ( ), a list [ ], nil is nil, a struct is
// Name{Field: value}, and an error is error("message"). A node of a named node type N is written
// with N before its brackets: N("text"), N( ) and N[ ]. With source information, a node is
// followed by @rule, a captured element is preceded by name:, and a capture whose value is not an
// element is written after the elements as &name:value. The zero Node is nil.
func (n Node) String() string {
	var b strings.Builder
	writeValue(&b, n)
	return b.String()
}

// sexprFrame is a step of writeValue, which keeps its own stack for deep trees. It writes the node
// n, or, when n is not valid, the scalar v.
type sexprFrame struct {
	n     Node
	v     any
	i     int
	enter bool
	// elems are the elements of a tuple or a list, taken once so that each is read in constant time.
	elems []valueimpl.Ref[valueimpl.Node]
	// labels maps the elements of the tuples being written to the names that capture them.
	labels map[Node][]string
	side   []valueimpl.CaptureLocation
	close  string
}

// frameOf returns the frame that writes the field or capture value v of the node n.
func frameOf(n Node, v any) sexprFrame {
	if x, ok := n.valueOf(v).(Node); ok {
		return sexprFrame{n: x, enter: true}
	}
	return sexprFrame{v: v, enter: true}
}

func writeValue(b *strings.Builder, root Node) {
	stack := []sexprFrame{{n: root, enter: true}}
	for len(stack) > 0 {
		f := &stack[len(stack)-1]
		n := f.n
		if !n.IsValid() {
			writeScalar(b, f.v)
			stack = stack[:len(stack)-1]
			continue
		}
		if n.field != 0 {
			writeScalar(b, n.scalar())
			stack = stack[:len(stack)-1]
			continue
		}
		d := n.d()
		sh := n.p.Shape()
		if f.enter {
			f.enter = false
			switch sh {
			case valueimpl.ShapeBox:
				writeScalar(b, d.Box)
				stack = stack[:len(stack)-1]
				continue
			case valueimpl.ShapeString:
				if d.Kind.IsNodeType() {
					b.WriteString(n.Type() + "(" + strconv.Quote(d.Text))
					f.close = ")" + ruleSuffix(n)
				} else {
					b.WriteString(strconv.Quote(d.Text))
					f.close = ruleSuffix(n)
				}
				f.i = -1
			case valueimpl.ShapeError:
				msg, _ := d.Fields.Get("message")
				b.WriteString("error(" + strconv.Quote(fmt.Sprint(msg)))
				if expected, ok := d.Fields.Get("expected"); ok {
					b.WriteString(" expected " + strconv.Quote(fmt.Sprint(expected)))
				}
				b.WriteString(")")
				f.i = -1
			case valueimpl.ShapeTuple, valueimpl.ShapeTupleValue:
				f.elems = refsOf(d)
				b.WriteString(nodeTypePrefix(n) + "(")
				f.close = ")" + ruleSuffix(n)
				if sh == valueimpl.ShapeTuple && d.Labeled {
					f.labels = map[Node][]string{}
					for _, c := range captureLocations(n) {
						if c.Side {
							f.side = append(f.side, c)
							continue
						}
						// One element for each step of the capture's path, which the grammar bounds, so the
						// indexed read of a chunked list is no walk of a list.
						x := n
						for _, i := range c.Path {
							x = x.Elem(i)
						}
						f.labels[x] = append(f.labels[x], c.Name)
					}
				}
			case valueimpl.ShapeList, valueimpl.ShapeListValue:
				f.elems = refsOf(d)
				b.WriteString(nodeTypePrefix(n) + "[")
				f.close = "]" + ruleSuffix(n)
			case valueimpl.ShapeStruct:
				b.WriteString(n.Type() + "{")
				f.close = "}"
			}
		}
		if f.i < 0 {
			b.WriteString(f.close)
			stack = stack[:len(stack)-1]
			continue
		}
		if sh == valueimpl.ShapeStruct {
			fields := d.Fields.Sorted()
			if f.i == len(fields) {
				b.WriteString(f.close)
				stack = stack[:len(stack)-1]
				continue
			}
			if f.i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(fields[f.i].Name + ": ")
			f.i++
			stack = append(stack, frameOf(n, fields[f.i-1].Value))
			continue
		}
		if f.i == len(f.elems) {
			for j, c := range f.side {
				if f.i > 0 || j > 0 {
					b.WriteString(" ")
				}
				b.WriteString("&" + c.Name + ":")
				var side strings.Builder
				if x, ok := n.valueOf(c.Value).(Node); ok {
					writeValue(&side, x)
				} else {
					writeScalar(&side, c.Value)
				}
				b.WriteString(side.String())
			}
			b.WriteString(f.close)
			stack = stack[:len(stack)-1]
			continue
		}
		if f.i > 0 {
			b.WriteString(" ")
		}
		c := n.at(f.elems[f.i].Node, f.elems[f.i].Dist)
		f.i++
		labels := f.labels
		for _, name := range labels[c] {
			b.WriteString(name + ":")
		}
		next := sexprFrame{n: c, enter: true}
		if c.IsValid() && c.p.Shape() == valueimpl.ShapeTuple && c.Rule() == "" {
			// A tuple nested in the node's own tuple holds the node's captures too.
			next.labels = labels
		}
		stack = append(stack, next)
	}
}

// nodeTypePrefix returns the name that a node of a named node type puts before its opening
// bracket, or "".
func nodeTypePrefix(n Node) string {
	if n.d().Kind.IsNodeType() {
		return n.Type()
	}
	return ""
}

func ruleSuffix(n Node) string {
	if r := n.Rule(); r != "" {
		return "@" + r
	}
	return ""
}

func writeScalar(b *strings.Builder, v any) {
	switch v := v.(type) {
	case nil:
		b.WriteString("nil")
	case *valueimpl.Node:
		b.WriteString("nil")
	case string:
		b.WriteString(strconv.Quote(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case bool:
		b.WriteString(strconv.FormatBool(v))
	default:
		fmt.Fprintf(b, "%v", v)
	}
}

// refsOf returns the elements of d with the distances that its list places them at.
func refsOf(d *valueimpl.Data[valueimpl.Node]) []valueimpl.Ref[valueimpl.Node] {
	out := make([]valueimpl.Ref[valueimpl.Node], 0, d.Len())
	for _, r := range d.All() {
		out = append(out, r)
	}
	return out
}
