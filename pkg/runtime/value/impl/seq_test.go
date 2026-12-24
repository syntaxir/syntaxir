package valueimpl

import (
	"math/rand/v2"
	"testing"
)

// seqLeaves returns n string nodes, node i at [i, i+1).
func seqLeaves(n int) []*Node {
	out := make([]*Node, n)
	for i := range out {
		out[i] = &Node{d: NewString(MatchKind, int32(i), int32(i+1), "x", FlagTerminal)}
	}
	return out
}

// seqList returns a list node of the kind ListKind over [0, n) holding elems flat or as c.
func seqList(n int, elems []*Node, c *Chunked[Node]) *Node {
	d := NewData(ListKind, 0, int32(n), 0)
	if c != nil {
		d.SetChunked(c)
	} else {
		d.SetElems(elems)
	}
	return &Node{d: d}
}

// TestSeqReadsAtDistance checks that a Seq reads every element of a flat and of a chunked list, at
// distance 0 and under a shift, as the slot holds it and at the distance Elem and the shift give,
// in order, backward and at random, so that the leaf it keeps from the last read never gives an
// element of another leaf.
func TestSeqReadsAtDistance(t *testing.T) {
	const n = 3000
	elems := seqLeaves(n)
	// The chunked list holds its first part under a distance of its own, so that its leaves are
	// reached at different distances.
	chunked := Join(NewChunked(elems[:1100]).Shifted(3), NewChunked(elems[1100:]), ShiftHeap)
	rng := rand.New(rand.NewPCG(1, 2))
	for _, c := range []struct {
		name string
		list *Node
	}{
		{"flat", seqList(n, elems, nil)},
		{"chunked", seqList(n, nil, chunked)},
	} {
		for _, dist := range []int32{0, 7, -2} {
			slot := ShiftHeap(c.list, dist)
			s := ElemsOf(slot)
			if s.Len() != n {
				t.Fatalf("%s at %d: Len = %d, want %d", c.name, dist, s.Len(), n)
			}
			check := func(i int) {
				t.Helper()
				x, d := s.Ref(i)
				want, wd := c.list.d.Elem(i)
				if x != want || d != dist+wd {
					t.Fatalf("%s at %d: element %d is (%p, %d), want (%p, %d)", c.name, dist, i, x, d, want, dist+wd)
				}
			}
			for i := range n {
				check(i)
			}
			for i := n - 1; i >= 0; i-- {
				check(i)
			}
			for range 500 {
				check(rng.IntN(n))
			}
			if _, ok := s.Slice(); ok != (dist == 0 && c.name == "flat") {
				t.Errorf("%s at %d: Slice reports %v", c.name, dist, ok)
			}
		}
	}
	if s := ElemsOf(nil); s.Len() != 0 {
		t.Errorf("the Seq of nil has %d elements", s.Len())
	}
	if s := ElemsOf(elems[0]); s.Len() != 0 {
		t.Errorf("the Seq of a string node has %d elements", s.Len())
	}
}

// TestSeqReadsAllocateNothing checks that reading the elements of a list under a shift makes no
// slice: ElemsOf, Len and Ref of a flat list allocate nothing at any distance, and those of a
// chunked list allocate the leaf that the Seq keeps, once, whatever the length.
func TestSeqReadsAllocateNothing(t *testing.T) {
	for _, n := range []int{100, 10000} {
		elems := seqLeaves(n)
		flat := ShiftHeap(seqList(n, elems, nil), 5)
		chunked := ShiftHeap(seqList(n, nil, NewChunked(elems)), 5)
		for _, c := range []struct {
			name  string
			slot  *Node
			allow float64
		}{{"flat", flat, 0}, {"chunked", chunked, 1}} {
			var sum int32
			allocs := testing.AllocsPerRun(10, func() {
				s := ElemsOf(c.slot)
				x, d := s.Ref(s.Len() / 2)
				y, e := s.Ref(s.Len()/2 + 1)
				sum += x.d.Start + d + y.d.Start + e
			})
			if allocs > c.allow {
				t.Errorf("%s of %d elements: %v allocations per read, want at most %v", c.name, n, allocs, c.allow)
			}
		}
	}
}

// TestSeqFlatRefusesDistance checks that Flat, which gives the elements of a value being made to the
// value that takes them over, refuses elements that no slice holds as they read.
func TestSeqFlatRefusesDistance(t *testing.T) {
	elems := seqLeaves(3)
	if got := SeqOf(elems).Flat(); &got[0] != &elems[0] {
		t.Error("Flat of SeqOf is not the slice itself")
	}
	for _, s := range []Seq{ElemsOf(ShiftHeap(seqList(3, elems, nil), 1)), ElemsOf(seqList(3, nil, NewChunked(elems)))} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("Flat of elements under a distance or chunked does not panic")
				}
			}()
			s.Flat()
		}()
	}
}
