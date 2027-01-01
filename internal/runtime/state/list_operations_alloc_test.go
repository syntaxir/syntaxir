package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestListOperationsAllocateNoShifter checks that the list operations of the engine, which are its copy of
// those of the library of generated parsers, make no shifter per call: on a flat list at distance 0, where
// no element is shifted and the slice is the node's own, valItems and a reader of the elements allocate nothing. The
// reads at a distance and of chunked lists go through the same element operations, whose test
// (TestElemsAtKeepNoShifter of the value implementation) holds them to keeping no shifter.
func TestListOperationsAllocateNoShifter(t *testing.T) {
	p := &Parser{}
	const n = 100
	var elems []*valueimpl.Node
	for i := range int32(n) {
		elems = append(elems, nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, i, i+1, "x", valueimpl.FlagTerminal)))
	}
	list := nodes.Ptr(valueimpl.NewData(valueimpl.ListKind, 0, n, 0).WithElems(elems))
	for _, c := range []struct {
		name string
		op   func() int
	}{
		{"valItems", func() int { items, _ := p.valItems(list); return len(items) }},
		{"reader", func() int {
			r, read := readerOf(list), 0
			for i := range r.size() {
				if p.readElem(&r, i) != nil {
					read++
				}
			}
			return read
		}},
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
