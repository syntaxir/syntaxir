package libgo

import (
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The functions in this file build and change nodes for the tests of packages outside runtime, which
// cannot reach the fields of a Node. They are for generated parsers and tests; not a stable API.
// They are functions rather than methods so that they are not part of the Node API. Generated
// parsers re-export none of them.

// NewNode returns a node of kind k with the range [start, end). text is the string of a
// KindString node, elems the elements of a tuple or list, typ the type name of a KindStruct node,
// fields its fields (or captures), and value the value of a KindValue node.
//
// NewNode is for generated parsers and tests; not a stable API.
func NewNode(k sxirvalue.NodeKind, start, end int, text string, elems []*valueimpl.Node, typ string, fields valueimpl.Fields, value any) *valueimpl.Node {
	d := new(valueimpl.NewString(nil, int32(start), int32(end), text, 0).WithFields(fields).WithBox(value))
	d.SetElems(elems)
	switch k {
	case sxirvalue.KindString:
		d.SetKind(valueimpl.MatchKind)
		d.SetTerminal(true)
	case sxirvalue.KindTuple:
		d.SetKind(valueimpl.SeqKind)
	case sxirvalue.KindList:
		d.SetKind(valueimpl.ListKind)
	case sxirvalue.KindError:
		d.SetKind(valueimpl.ErrorKind)
	case sxirvalue.KindStruct:
		d.SetKind(KindOf(typ, ""))
	case sxirvalue.KindTupleValue:
		d.SetKind(valueimpl.TupleValueKind)
	case sxirvalue.KindListValue:
		d.SetKind(valueimpl.ListValueKind)
	case sxirvalue.KindValue:
		d.SetKind(valueimpl.BoxKind)
	}
	return nodeOfData(d)
}

// SetNodeElems replaces the elements of the tuple or list n, which can make a cycle.
//
// SetNodeElems is for generated parsers and tests; not a stable API.
func SetNodeElems(n *valueimpl.Node, elems []*valueimpl.Node) { D(n).SetElems(elems) }

// SetNodeText replaces the string of the KindString node n.
//
// SetNodeText is for generated parsers and tests; not a stable API.
func SetNodeText(n *valueimpl.Node, text string) {
	D(n).SetText(text)
}

// SetNodeStart replaces the start of the range of n.
//
// SetNodeStart is for generated parsers and tests; not a stable API.
func SetNodeStart(n *valueimpl.Node, start int) { D(n).Start = int32(start) }

// SetNodeField sets the field name of n to v, adding it if absent.
//
// SetNodeField is for generated parsers and tests; not a stable API.
func SetNodeField(n *valueimpl.Node, name string, v any) {
	for i := range D(n).Fields() {
		if D(n).Fields()[i].Name == name {
			D(n).Fields()[i].Value = v
			return
		}
	}
	D(n).SetFields(append(D(n).Fields(), valueimpl.NodeField{Name: name, Value: v}))
}
