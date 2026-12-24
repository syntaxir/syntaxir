package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestListOperationsAllocateNoShifter checks that the list operations of the engine, which are its copy of
// those of the library of generated parsers, make no shifter per call and no slice of the elements:
// valItems and nodeElems of a flat list allocate nothing at distance 0, where the elements are the
// node's own slice, nor under a shift, whose elements they read one at a time (valueimpl.Seq).
func TestListOperationsAllocateNoShifter(t *testing.T) {
	const n = 100
	var elems []*valueimpl.Node
	for i := range int32(n) {
		elems = append(elems, nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, i, i+1, "x", valueimpl.FlagTerminal)))
	}
	list := nodes.Ptr(valueimpl.NewData(valueimpl.ListKind, 0, n, 0).WithElems(elems))
	shifted := valueimpl.ShiftHeap(list, 3)
	for _, c := range []struct {
		name string
		op   func() int
	}{
		{"valItems", func() int { items, _ := valItems(list); return items.Len() }},
		{"nodeElems", func() int { return nodeElems(list).Len() }},
		{"valItems at a distance", func() int { items, _ := valItems(shifted); return items.Len() }},
		{"nodeElems at a distance", func() int { return nodeElems(shifted).Len() }},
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
