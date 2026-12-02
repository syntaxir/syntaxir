package libgo

import (
	"slices"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestNodeValueKeepsTheTreeOfAChunkedList checks that the value of a chunked list shares the tree of
// its elements, whose chunks later lists share, and that the tuple that a shared splice result
// becomes holds the same elements flat, since a tuple is never chunked.
func TestNodeValueKeepsTheTreeOfAChunkedList(t *testing.T) {
	elems := make([]*sxirvalue.Node, 100)
	for i := range elems {
		elems[i] = nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: int32(i), End: int32(i + 1), Terminal: true})
	}
	d := &Data{Kind: valueimpl.ListKind, End: int32(len(elems))}
	d.SetChunked(valueimpl.NewChunked(elems))
	list := nodeOfData(d)
	var p Parser
	v, ok := p.nodeValue(list).(*sxirvalue.Node)
	if !ok || D(v).Chunked() == nil || D(v).Chunked() != D(list).Chunked() {
		t.Fatal("the value of a chunked list does not share its tree")
	}
	tuple := p.shapeTuple(Shaper{Elems: true, Shared: true}, list, 0)
	if D(tuple).Chunked() != nil || !slices.Equal(D(tuple).MaterializeElems(), elems) {
		t.Fatal("the tuple of a chunked list is chunked or holds other elements")
	}
}
