package state

import (
	"testing"
	"unsafe"
)

// A reader parse prunes the record of first calls with its memo below a commit point: the dense set
// drops its words below the word of the unit before the commit point and the sparse record the
// pages of the regions before its region, the count falls by what they drop, and the calls at and
// after the commit point keep their record. Before the prune, an anchor takes the calls at its
// position from the record (calledAt), and the pages that the sparse record dropped are reused before
// new ones.
func TestFirstCallsPrune(t *testing.T) {
	for _, sparse := range []bool{false, true} {
		if sparse && !sparseMemo {
			continue
		}
		f := &firstCalls{stride: 3, sparse: sparse}
		// mark records a call in the record that the parse selects, as first does, without the
		// counters that make a rule eager.
		mark := f.markSeen
		if sparse {
			mark = f.markSparseSeen
		}
		const n = 8 * 1024
		for pos := range n {
			mark(pos, pos%3)
		}
		full := f.chargedBytes()
		const w = 6 * 1024
		for _, pos := range []int{10, w - 1} {
			if got, want := f.calledAt(pos, nil), uint64(1)<<(pos%3); len(got) != 1 || got[0] != want {
				t.Fatalf("sparse %t: an anchor at %d takes the calls %b, want %b", sparse, pos, got, want)
			}
		}
		f.dropBefore(w)
		pruned := f.chargedBytes()
		if pruned >= full {
			t.Fatalf("sparse %t: the record counts %d bytes after the prune at %d, %d before", sparse, pruned, w, full)
		}
		if sparse {
			page := uint64(unsafe.Sizeof([16]uint64{})) + ptrBytes
			if got, want := full-pruned, 3*(w>>10)*page; got != want {
				t.Fatalf("the prune drops %d bytes of pages, want %d", got, want)
			}
		} else if got, want := full-pruned, uint64((w-1)*3/64)*8; got != want {
			t.Fatalf("the prune drops %d bytes of the dense set, want %d", got, want)
		}
		for pos := w; pos < n; pos++ {
			if mark(pos, pos%3) {
				t.Fatalf("sparse %t: the call of rule %d at %d after the prune is first again", sparse, pos%3, pos)
			}
		}
		if !mark(w+1, 0) {
			t.Fatalf("sparse %t: a new call after the prune is not first", sparse)
		}
		if sparse {
			allocated := f.bitPages.n
			for pos := n; pos < n+2048; pos++ {
				mark(pos, pos%3)
			}
			if f.bitPages.n != allocated {
				t.Fatalf("the record allocated %d new pages while %d dropped ones were free", f.bitPages.n-allocated, len(f.bitPages.free))
			}
		}
	}
}

// A call after a prune that the general function does not decide (firstNew) reads and marks the bit of its
// own position in the dense set, which is indexed from the word base.
func TestFirstCallsNewAfterPrune(t *testing.T) {
	f := &firstCalls{stride: 3}
	f.startCalls()
	for pos := range 4096 {
		f.markSeen(pos, 0)
	}
	f.dropBefore(2048)
	if f.firstNew(3000, 0) {
		t.Error("the recorded call of rule 0 at 3000 is first again")
	}
	if !f.firstNew(3000, 1) {
		t.Fatal("the new call of rule 1 at 3000 is not decided as first")
	}
	if f.markSeen(3000, 1) {
		t.Error("the call of rule 1 at 3000 is first again after firstNew recorded it")
	}
}
