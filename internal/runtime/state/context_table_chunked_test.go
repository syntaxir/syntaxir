package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestNodesEqualChunkedList checks that the context table compares a chunked list and a flat list
// by their elements: equal elements make equal lists in either form, and one element that differs
// makes them differ.
func TestNodesEqualChunkedList(t *testing.T) {
	leaves := func(n int, last string) []*valueimpl.Node {
		out := make([]*valueimpl.Node, n)
		for i := range out {
			text := "x"
			if i == n-1 {
				text = last
			}
			out[i] = nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, int32(i), int32(i+1), text, valueimpl.FlagTerminal))
		}
		return out
	}
	list := func(elems []*valueimpl.Node, chunked bool) *valueimpl.Node {
		d := valueimpl.NewData(valueimpl.ListKind, 0, int32(len(elems)), 0)
		if chunked {
			d.SetChunked(valueimpl.NewChunked(elems))
		} else {
			d.SetElems(elems)
		}
		return nodes.Ptr(d)
	}
	var p Parser
	for _, c := range []struct {
		a, b  *valueimpl.Node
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

// TestNodesEqualValuesOnlyStruct checks that the context table compares a struct held as values only
// and the same struct held as pairs by their names and values in written order, not by their
// kinds' layouts: the same fields in the same order are equal in either form, and another order, name
// or value differs.
func TestNodesEqualValuesOnlyStruct(t *testing.T) {
	plain := valueimpl.KindOf("S", "")
	leaf := nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, 0, 1, "x", valueimpl.FlagTerminal))
	values := func(names ...string) *valueimpl.Node {
		vs := []any{leaf, "v"}[:len(names)]
		return nodes.Ptr(valueimpl.NewData(plain.WithLayout(names), 0, 1, 0).WithValues(vs))
	}
	pairs := func(names ...string) *valueimpl.Node {
		fs := valueimpl.Fields{{Name: names[0], Value: leaf}, {Name: names[1], Value: "v"}}
		return nodes.Ptr(valueimpl.NewData(plain, 0, 1, 0).WithFields(fs))
	}
	var p Parser
	for _, c := range []struct {
		name  string
		a, b  *valueimpl.Node
		equal bool
	}{
		{"values and pairs", values("a", "b"), pairs("a", "b"), true},
		{"pairs and values", pairs("a", "b"), values("a", "b"), true},
		{"values and values", values("a", "b"), values("a", "b"), true},
		{"another order", values("a", "b"), pairs("b", "a"), false},
		{"another layout", values("a", "b"), values("b", "a"), false},
		{"another name", values("a", "b"), pairs("a", "c"), false},
	} {
		budget := 1000
		if got := p.nodesEqual(c.a, c.b, &budget); got != c.equal {
			t.Errorf("%s: nodesEqual = %v, want %v", c.name, got, c.equal)
		}
	}
}
