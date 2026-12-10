package valueimpl

import (
	"errors"
	"unsafe"
)

// Node is a stored node: a node, a box, a struct or a tuple or list value as a parse builds and
// holds it, in the coordinates of the text of the parse that built it. The runtime packages, the
// engine and generated parsers keep pointers to stored nodes; programs read them through the
// value.Node handle (value.NodeOf), which never exposes a stored node. Its representation is its
// only field, so that a *Node converts to a *Data[Node] and back.
type Node struct {
	d Data[Node]
}

// D returns the representation of n.
func (n *Node) D() *Data[Node] { return &n.d }

// A shift object is a stored node of the kind ShiftKind that stands for its target, a stored node
// that is not a shift, with every range that the target and the values it reaches hold increased by
// its distance (record 082). Only a Document places shifts, when it reuses a value after an edit
// that moved it, so a parse outside a Document holds none. A slot of a node, an element or a field,
// can hold a shift object, and every reader of a slot follows it (Follow). The payload is the target and
// Start and End the distance. A shift object is never changed after it is made.

// IsShift reports whether n is a shift object.
func (n *Node) IsShift() bool { return n != nil && n.d.flags&payloadMask == formTarget }

// Follow returns the reference that a slot holding x denotes when the slot is reached at the
// distance d: the stored node x at d, or, if x is a shift object, its target at d plus its
// distance. A nil x gives nil.
func Follow(x *Node, d int32) (*Node, int32) {
	if x != nil && x.d.flags&payloadMask == formTarget {
		return (*Node)(x.d.p), d + x.d.Start
	}
	return x, d
}

// Shift returns the value of a slot that stands for x with every range increased by d, in normal
// form: x itself when the sum of the distances is 0, and otherwise a shift object of the stored node
// that x is or targets, which new allocates. A shift object never targets a shift object. A nil x
// gives nil.
func Shift(x *Node, d int32, new func() *Node) *Node {
	if x == nil || d == 0 {
		return x
	}
	t, d := Follow(x, d)
	if d == 0 {
		return t
	}
	s := new()
	s.d = Data[Node]{p: unsafe.Pointer(t), kind: ShiftKind, Start: d, End: d, flags: formTarget}
	return s
}

// Target returns the stored node that x stands for: the target of a shift object, and x itself
// otherwise. Reads of what a node is (its kind, its text, its number of elements) read the target;
// reads of positions add the distance that Follow gives.
func Target(x *Node) *Node {
	if x != nil && x.d.flags&payloadMask == formTarget {
		return (*Node)(x.d.p)
	}
	return x
}

// Unbox returns the value of the box node that the slot value n denotes, and n itself if it is not
// a box node (of the kind BoxKind) or nil.
func Unbox(n *Node) any {
	if n == nil {
		return nil
	}
	d := &n.d
	if d.flags&payloadMask == formTarget {
		d = &(*Node)(d.p).d
	}
	if d.kind != BoxKind {
		return n
	}
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	if d.flags&formMask != formBox {
		return nil
	}
	return *(*any)(p)
}

// ShiftHeap is Shift with a shift object from the heap, for a reader outside a parse.
func ShiftHeap(x *Node, d int32) *Node { return Shift(x, d, newHeapNode) }

func newHeapNode() *Node { return new(Node) }

// ShiftField returns the value v of a field of a stored node, read at the distance d of the slot
// that reached the node: a node under d (shift), and a slice of nodes or a []any, which only a graph
// built by hand holds, as a new slice of its elements read at d, nested []any included. A slice of
// either kind that the value holds more than once, or a []any that holds itself, is read once, so
// the result shares and cycles as v does. Other values, and every value at distance 0, are returned
// as they are.
func ShiftField(v any, d int32, shift Shifter[Node]) any {
	if d == 0 {
		return v
	}
	r := fieldShifter{d: d, shift: shift}
	return r.value(v)
}

// fieldShifter reads the values of a field at one distance (ShiftField).
type fieldShifter struct {
	d      int32
	shift  Shifter[Node]
	slices map[sliceKey]any
}

// sliceKey identifies a []any or a []*Node by the address of its first element (a *any or a
// **Node, so that slices of the two kinds never share a key), its length and its capacity.
type sliceKey struct {
	first            any
	length, capacity int
}

func (r *fieldShifter) value(v any) any {
	switch v := v.(type) {
	case *Node:
		if v == nil {
			return v
		}
		return r.shift(v, r.d)
	case []*Node:
		if v == nil {
			return v
		}
		out := make([]*Node, len(v))
		if cap(v) > 0 {
			key := sliceKey{&v[:1][0], len(v), cap(v)}
			if prev, ok := r.slices[key]; ok {
				return prev
			}
			r.keep(key, out)
		}
		for i, x := range v {
			if x != nil {
				out[i] = r.shift(x, r.d)
			}
		}
		return out
	case []any:
		if v == nil {
			return v
		}
		out := make([]any, len(v))
		if cap(v) > 0 {
			key := sliceKey{&v[:1][0], len(v), cap(v)}
			if prev, ok := r.slices[key]; ok {
				return prev
			}
			r.keep(key, out) // before the elements, which can lead back to it
		}
		for i, x := range v {
			out[i] = r.value(x)
		}
		return out
	}
	return v
}

// keep records out as the result of reading the slice of key.
func (r *fieldShifter) keep(key sliceKey, out any) {
	if r.slices == nil {
		r.slices = map[sliceKey]any{}
	}
	r.slices[key] = out
}

// errStoredJSON is the error of encoding a stored node as JSON.
var errStoredJSON = errors.New("sxir: a stored node has no JSON encoding; encode its value.Node handle")

// MarshalJSON fails: the JSON of a node is that of the value.Node handle that reads it, whose
// distance the stored node does not know. A stored node reached by encoding/json, such as one in a
// Go slice that a program stored in a field, is an error rather than an empty object.
func (n *Node) MarshalJSON() ([]byte, error) { return nil, errStoredJSON }

// The methods of a stored node read the value it stands for: a shift object reads as its target,
// with its positions increased by the distance.

// Shape returns what n stands for in the value model.
func (n *Node) Shape() Shape {
	t := Target(n)
	return ShapeOfKind(t.d.kind, t.d.Terminal())
}

// Type returns the node's type name: the kind of a node of the value model, or otherwise the name
// of a type defined in the grammar.
func (n *Node) Type() string { return Target(n).d.kind.TypeName() }

// Rule returns the name of the rule that produced the node, if it was produced by a rule without
// an action, or "".
func (n *Node) Rule() string { return Target(n).d.kind.RuleName() }

// IsTerminal reports whether the node holds text: a string node or an error value.
func (n *Node) IsTerminal() bool { return n != nil && Target(n).d.Terminal() }

// Start returns the start of the range of the node.
func (n *Node) Start() int {
	t, d := Follow(n, 0)
	return int(t.d.Start + d)
}

// End returns the end of the range of the node (exclusive).
func (n *Node) End() int {
	t, d := Follow(n, 0)
	return int(t.d.End + d)
}

// Text returns the string value of a string node, and the message of an error value; it returns ""
// for other nodes and nil.
func (n *Node) Text() string {
	if n == nil {
		return ""
	}
	n = Target(n)
	switch n.Shape() {
	case ShapeString:
		return n.d.Text()
	case ShapeError:
		msg, _ := n.d.Fields().Get("message")
		s, _ := msg.(string)
		return s
	}
	return ""
}

// Len returns the number of elements of a tuple or a list, and 0 for other nodes and nil.
func (n *Node) Len() int {
	if n == nil {
		return 0
	}
	n = Target(n)
	switch n.Shape() {
	case ShapeTuple, ShapeList, ShapeTupleValue, ShapeListValue:
		return n.d.Len()
	}
	return 0
}

// Value returns the value of a box node (such as an int, a string or a bool) and the string of a
// string node; it returns nil for other nodes and nil.
func (n *Node) Value() any {
	if n == nil {
		return nil
	}
	n = Target(n)
	switch n.Shape() {
	case ShapeBox:
		return n.d.Box()
	case ShapeString:
		return n.d.Text()
	}
	return nil
}

// FieldsVisible reports whether the fields of n are public: those of a struct, and the captures of
// a node with source information.
func (n *Node) FieldsVisible() bool {
	return n != nil && (Target(n).d.Labeled() || n.Shape() == ShapeStruct)
}

// CaptureLocationsOf returns the locations of the captures of the tuple node that the slot value
// n denotes, in name order.
func CaptureLocationsOf(n *Node) []CaptureLocation { return CaptureLocations(&Target(n).d) }

// ElementPathOf returns the path of the slot value x among the elements of the tuple node that the
// slot value n denotes and of the tuple nodes nested in it, breadth first (see ElementPath).
func ElementPathOf(n, x *Node) ([]int, bool) { return ElementPath(&Target(n).d, x) }
