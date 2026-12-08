package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Matcher tries to match at the current position and returns the value and whether it
// succeeded. On failure the position is unspecified; the caller restores it.
type Matcher func(p *Parser) (*valueimpl.Node, bool)

// Tracked runs m with a separate record of expectations. It returns the farthest position and
// the expectations of that separate record (the expectations are valid only until the next
// recording; see unisolate).
func Tracked(p *Parser, m Matcher) (v *valueimpl.Node, ok bool, far int, expected []ExpID) {
	mark := p.Isolate(p.Pos)
	v, ok = m(p)
	far, expected = p.Unisolate(mark)
	return v, ok, far, expected
}

func RenamedExpected(p *Parser, expected []ExpID, name ExpID) []ExpID {
	// unisolate leaves this record beyond the active expectation stack. Rename it
	// before MergeExpected reuses the stack; this avoids an unbounded copy.
	for i, id := range expected {
		if id&MsgBit == 0 {
			expected[i] = name
		}
	}
	return expected
}

// ShapeTuple returns the tuple node, shaped by s, of the result v of a match of [start, p.pos).
func ShapeTuple(p *Parser, s program.Shaper, v *valueimpl.Node, start int) *valueimpl.Node {
	if s.Elems {
		if s.Shared && v != nil {
			// The copy of a shifted result is made of its target and stands at its distance.
			t, dist := valueimpl.Follow(v, 0)
			d := nodes.Data{Kind: valueimpl.SeqKind, Start: nodes.D(t).Start, End: nodes.D(t).End, Fresh: true}
			d.InitElemsOf(nodes.D(t), p.shift)
			return p.shift(p.NewNode(d), dist)
		}
		return v
	}
	var kids []*valueimpl.Node
	if s.K == 1 {
		kids = p.Nodes(1)
		kids[0] = v
	}
	nd := nodes.Data{Kind: valueimpl.SeqKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
	nd.InitElems(kids)
	return p.NewNode(nd)
}

// ShapeSingle returns the value, shaped by s, of the result v where the expression takes one
// element; ok is false when it has no value.
func ShapeSingle(p *Parser, s program.Shaper, mode program.SingleMode, v *valueimpl.Node, start int) (*valueimpl.Node, bool) {
	switch mode {
	case program.SinglePass:
		if x, ok := s.OneFlat(v); ok {
			return x, true
		}
		return s.One(v, p.shift), true
	case program.SingleTuple:
		return ShapeTuple(p, s, v, start), true
	}
	return nil, false
}
