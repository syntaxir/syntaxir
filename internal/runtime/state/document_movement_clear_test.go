package state

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// resolvedElems returns the elements of the value x as a reader sees them: each under the distance
// at which x and its list place it.
func resolvedElems(x *valueimpl.Node) []*valueimpl.Node {
	t, d := valueimpl.Follow(x, 0)
	if t == nil {
		return nil
	}
	return nodes.D(t).MaterializeElemsAt(d, valueimpl.ShiftHeap)
}

// TestShiftResultCharge places a reused result under its shift on a parser without a control (a parse
// without limits, and every build for the reference) and on one with a control, for values of growing
// size: the shift is one step of the Document's work with a control and none without, whatever the
// value holds, and the parser keeps no state of it for the next one.
func TestShiftResultCharge(t *testing.T) {
	if !DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	value := func(empty int) *valueimpl.Node {
		children := []*valueimpl.Node{nodes.Ptr(nodes.Data{Start: 3, End: 4})}
		for range empty {
			children = append(children, nodes.Ptr(nodes.Data{Start: 3, End: 3}))
		}
		return nodes.Ptr(nodes.Data{Start: 2, End: 5}.WithElems(children))
	}
	for _, empty := range []int{0, 1, 1024, 1025} {
		for _, controlled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d empty children, control %v", empty, controlled), func(t *testing.T) {
				p := &Parser{}
				if controlled {
					p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})
				}
				n := value(empty)
				var used uint64
				if controlled {
					used = p.Control.Used
				}
				e := docEntry(nodeStart(n), CtxResult{Node: n, Ok: true}, 0, 1)
				p.shiftResult(e)
				if controlled {
					want := uint64(0)
					if BudgetControlsEnabled {
						want = 1
					}
					if got := p.Control.Used - used; got != want {
						t.Fatalf("charged %d, want %d", got, want)
					}
				}
				if e.value().Start() != 3 || e.value().End() != 6 || nodes.D(n).Start != 2 || e.shift() != 0 {
					t.Fatalf("the root reads [%d,%d), stored at %d, shift %d left", e.value().Start(), e.value().End(), nodes.D(n).Start, e.shift())
				}
			})
		}
	}
}

// TestDocumentMoveWithoutControl places a reused result under its shift on a parser without a
// control, as a parse without limits does, and checks that every node reads at its new position
// through the shift, the empty ones included, and that no node changed.
func TestDocumentMoveWithoutControl(t *testing.T) {
	if !DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	for _, empty := range []int{1, 1024, 1025} {
		p := &Parser{}
		for range 3 {
			p.Edits = append(p.Edits, DocEdit{Delta: 1})
		}
		p.Gen = 3
		late := nodes.Ptr(nodes.Data{Start: 3, End: 4})
		children := []*valueimpl.Node{late}
		var empties []*valueimpl.Node
		for range empty {
			c := nodes.Ptr(nodes.Data{Start: 3, End: 3})
			empties = append(empties, c)
			children = append(children, c)
		}
		n := nodes.Ptr(nodes.Data{Start: 2, End: 5}.WithElems(children))
		e := docEntry(nodeStart(n), CtxResult{Node: n, Ok: true}, 0, 1)
		p.shiftResult(e)
		if e.value().Start() != 3 || e.value().End() != 6 || nodes.D(n).Start != 2 || nodes.D(n).End != 5 {
			t.Fatalf("%d empty children: the root reads [%d,%d), stored [%d,%d)", empty, e.value().Start(), e.value().End(), nodes.D(n).Start, nodes.D(n).End)
		}
		elems := resolvedElems(e.value())
		if c := elems[0]; c.Start() != 4 || c.End() != 5 || nodes.D(late).Start != 3 {
			t.Fatalf("%d empty children: the first child reads [%d,%d), stored at %d", empty, c.Start(), c.End(), nodes.D(late).Start)
		}
		for i, c := range elems[1:] {
			if valueimpl.Target(c) != empties[i] || c.Start() != 4 || c.End() != 4 || nodes.D(empties[i]).Start != 3 {
				t.Fatalf("%d empty children: child %d reads [%d,%d), want its node at [4,4)", empty, i, c.Start(), c.End())
			}
		}
	}
}
