//go:build !sxir_reference_flat_document_runs

package valueimpl

import "testing"

// TestPartsBuilderStepsAreBounded counts the elements and the entries that a builder copies at each element and
// at the end of a run. An element copies nothing but at a cut, which comes once for chunkMax elements and copies
// at most 2*chunkMax of a level and, where that level cuts a node too, of the next. The end copies at most
// 2*chunkMax+3 of each level. None of them grows with the length of the run but by the number of levels,
// which a run of 70,000 elements has four of.
func TestPartsBuilderStepsAreBounded(t *testing.T) {
	const n = 70000
	var b PartsBuilder[pelem, int]
	nodes := func() []int {
		if b.cut == nil {
			return nil
		}
		var out []int
		for _, level := range b.cut.levels {
			out = append(out, len(level))
		}
		return out
	}
	cuts := 0
	for i := range n {
		if len(b.Last) == PartsFull {
			before := nodes()
			b.Cut()
			cuts++
			after := nodes()
			steps := 2 * chunkMax // the elements of the leaf and those moved down
			for h := range before {
				if after[h] <= before[h] {
					steps += 2 * chunkMax
				}
			}
			if limit := 2 * chunkMax * len(after); steps > limit || len(after) > 4 {
				t.Fatalf("the cut at element %d copies %d of %v entries, want at most %d", i, steps, after, limit)
			}
		}
		b.Last = append(b.Last, pelem{id: i, start: i})
		if len(b.Last) > 2*chunkMax || cap(b.Last) > 4*chunkMax {
			t.Fatalf("a builder keeps %d elements apart from its leaves in storage for %d", len(b.Last), cap(b.Last))
		}
		for h, m := range nodes() {
			if m > 2*chunkMax {
				t.Fatalf("a builder of %d elements holds %d nodes of height %d", i+1, m, h)
			}
		}
	}
	if want := (n - chunkMax - 1) / chunkMax; cuts > want {
		t.Fatalf("%d elements took %d cuts, want at most %d", n, cuts, want)
	}
}
