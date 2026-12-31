//go:build !sxir_reference_flat_document_runs

package libgo

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// chargeNodes counts a list as Nodes counts a slice of its length, whatever is left of the chunk that slices come
// from and whether the values of the parse own their storage, and leaves as much of the chunk.
func TestChargeNodesCountsAsNodes(t *testing.T) {
	for _, own := range []bool{false, true} {
		for _, left := range []int{0, 1, 10, 100, ptrChunk} {
			for _, n := range []int{0, 1, 9, 10, 11, 100, 101, ptrChunk / 4, ptrChunk/4 + 1, ptrChunk, 5000} {
				var a, b Parser
				a.ptrSlab, b.ptrSlab = make([]*valueimpl.Node, left), make([]*valueimpl.Node, left)
				if own {
					a.own, b.own = &ownValues{}, &ownValues{}
				}
				a.Nodes(n)
				b.chargeNodes(n)
				if a.memUsed != b.memUsed || len(a.ptrSlab) != len(b.ptrSlab) {
					t.Fatalf("%d of %d slots left, own %v: Nodes counts %d bytes and leaves %d slots, chargeNodes %d and %d",
						n, left, own, a.memUsed, len(a.ptrSlab), b.memUsed, len(b.ptrSlab))
				}
			}
		}
	}
}
