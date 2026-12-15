package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestListOperationsAllocateNoShifter checks that the list operations of the engine, which are its copy of
// those of the library of generated parsers, make no shifter per call: on a flat list at distance 0, where
// no element is shifted and the slice is the node's own, valItems and nodeElems allocate nothing. The
// reads at a distance and of chunked lists go through the same element operations, whose test
// (TestElemsAtKeepNoShifter of the value implementation) holds them to keeping no shifter.
func TestListOperationsAllocateNoShifter(t *testing.T) {
	p := &Parser{}
	const n = 100
	var elems []*valueimpl.Node
	for i := range int32(n) {
		elems = append(elems, nodes.Ptr(nodes.Data{Kind: valueimpl.MatchKind, Start: i, End: i + 1, Text: "x", Terminal: true}))
	}
	list := nodes.Ptr(nodes.Data{Kind: valueimpl.ListKind, Start: 0, End: n}.WithElems(elems))
	for _, c := range []struct {
		name string
		op   func() int
	}{
		{"valItems", func() int { items, _ := p.valItems(list); return len(items) }},
		{"nodeElems", func() int { return len(p.nodeElems(list)) }},
	} {
		got := 0
		if allocs := testing.AllocsPerRun(20, func() { got = c.op() }); allocs != 0 {
			t.Errorf("%s allocates %v times per call, want 0", c.name, allocs)
		}
		if got != n {
			t.Errorf("%s reads %d elements, want %d", c.name, got, n)
		}
	}
}
