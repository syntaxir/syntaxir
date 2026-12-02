//go:build !sxir_budget_controls_reference

package state

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestNodeValueKeepsTheTreeOfAChunkedList checks that the value of a chunked list shares the tree of
// its elements, whose chunks later lists share, and that the tuple that a shared splice result
// becomes holds the same elements flat, since a tuple is never chunked.
func TestNodeValueKeepsTheTreeOfAChunkedList(t *testing.T) {
	t.Parallel()
	elems := make([]*value.Node, 100)
	for i := range elems {
		elems[i] = nodes.Ptr(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(i), End: int32(i + 1), Terminal: true})
	}
	d := nodes.Data{Kind: valueimpl.ListKind, End: int32(len(elems))}
	d.SetChunked(valueimpl.NewChunked(elems))
	list := nodes.Ptr(d)
	p := docParser()
	v, ok := p.nodeValue(list).(*value.Node)
	if !ok || nodes.D(v).Chunked() == nil || nodes.D(v).Chunked() != nodes.D(list).Chunked() {
		t.Fatal("the value of a chunked list does not share its tree")
	}
	tuple := ShapeTuple(p, program.Shaper{Elems: true, Shared: true}, list, 0)
	if nodes.D(tuple).Chunked() != nil || !slices.Equal(nodes.D(tuple).MaterializeElems(), elems) {
		t.Fatal("the tuple of a chunked list is chunked or holds other elements")
	}
}
