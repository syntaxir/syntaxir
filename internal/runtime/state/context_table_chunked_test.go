package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestNodesEqualChunkedList checks that the context table compares a chunked list and a flat list
// by their elements: equal elements make equal lists in either form, and one element that differs
// makes them differ.
func TestNodesEqualChunkedList(t *testing.T) {
	leaves := func(n int, last string) []*sxirvalue.Node {
		out := make([]*sxirvalue.Node, n)
		for i := range out {
			text := "x"
			if i == n-1 {
				text = last
			}
			out[i] = nodes.Ptr(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(i), End: int32(i + 1), Text: text, Terminal: true})
		}
		return out
	}
	list := func(elems []*sxirvalue.Node, chunked bool) *sxirvalue.Node {
		d := nodes.Data{Kind: valueimpl.ListKind, End: int32(len(elems))}
		if chunked {
			d.SetChunked(valueimpl.NewChunked(elems))
		} else {
			d.SetElems(elems)
		}
		return nodes.Ptr(d)
	}
	var p Parser
	for _, c := range []struct {
		a, b  *sxirvalue.Node
		equal bool
	}{
		{list(leaves(100, "x"), true), list(leaves(100, "x"), false), true},
		{list(leaves(100, "x"), false), list(leaves(100, "x"), true), true},
		{list(leaves(100, "x"), true), list(leaves(100, "x"), true), true},
		{list(leaves(100, "x"), true), list(leaves(100, "y"), false), false},
		{list(leaves(100, "x"), true), list(leaves(99, "x"), false), false},
	} {
		budget := 1000
		if got := p.nodesEqual(c.a, c.b, &budget); got != c.equal {
			t.Errorf("nodesEqual = %v, want %v", got, c.equal)
		}
	}
}
