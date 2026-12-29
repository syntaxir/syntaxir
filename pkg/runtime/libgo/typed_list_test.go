package libgo

import (
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestTypedListSplitJoinAtZeroDistance checks the chunked lists of typed walks: a split and a join keep
// the elements in order, create their chunk nodes within the bounds of the linear-cost proof, and never
// shift a slot, since the typed values of a parse are not moved by distance (typedShift).
func TestTypedListSplitJoinAtZeroDistance(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	values := func(n, base int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = base + i
		}
		return out
	}
	list := func(vals []any) *valueimpl.Chunked[any] {
		c, _ := valueimpl.NewChunkedCounted(vals)
		return c
	}
	elems := func(c *valueimpl.Chunked[any]) []any { return c.AppendTo(nil, typedShift) }
	for range 200 {
		n := 1 + rng.IntN(600)
		vals := values(n, 0)
		c := list(vals)
		i := rng.IntN(n + 1)
		l, r, made := c.SplitCounted(i, typedShift)
		if got := l.Len(); got != i {
			t.Fatalf("split of %d at %d: the left list has %d elements", n, i, got)
		}
		if got := r.Len(); got != n-i {
			t.Fatalf("split of %d at %d: the right list has %d elements", n, i, got)
		}
		// A list of at most 2^32−1 elements has height at most 7 (spec/runtime/parsing.md), so a split creates
		// at most 4·7+2 nodes.
		if made.Nodes > 4*7+2 {
			t.Fatalf("split of %d elements created %d nodes, the bound is %d", n, made.Nodes, 4*7+2)
		}
		if got := elems(l); len(got) != i || (i > 0 && got[i-1] != vals[i-1]) {
			t.Fatalf("split at %d: the left elements are %v", i, got)
		}
		j, joined := valueimpl.JoinCounted(l, r, typedShift)
		if got := elems(j); len(got) != n {
			t.Fatalf("join of a split of %d: %d elements", n, len(got))
		} else {
			for k := range got {
				if got[k] != vals[k] {
					t.Fatalf("join of a split of %d: element %d is %v, not %v", n, k, got[k], vals[k])
				}
			}
		}
		// Heights differ by at most 7, so a join creates at most 2·7+3 nodes.
		if joined.Nodes > 2*7+3 {
			t.Fatalf("join created %d nodes, the bound is %d", joined.Nodes, 2*7+3)
		}
	}
}

// TestTypedShiftPanicsOnAnyDistance pins the invariant of typedShift: a shift of a typed slot is a bug of the
// chunk algorithms, and the parse stops at it. The test reaches the panic directly, since no list of a
// parse is shifted.
func TestTypedShiftPanicsOnAnyDistance(t *testing.T) {
	for _, d := range []int32{1, -1} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("typedShift by %d did not panic", d)
				}
			}()
			typedShift(1, d)
		}()
	}
}

// TestTypedSharedListReaders checks the children of the list that a typed walk shares: the length is read without
// copying them, and concurrent readers of one list, under -race, each get the children in a slice of their own, so
// that none can change what another reads.
func TestTypedSharedListReaders(t *testing.T) {
	const n = 500
	vals := make([]any, n)
	for i := range vals {
		vals[i] = i
	}
	c, _ := valueimpl.NewChunkedCounted(vals)
	node := &TRun{list: c}
	var calls atomic.Int32
	kidsMaterialized = func(int) { calls.Add(1) }
	defer func() { kidsMaterialized = nil }()
	if got := tkidsLen(node); got != n || calls.Load() != 0 {
		t.Fatalf("the length is %d after %d copies, want %d and none", got, calls.Load(), n)
	}
	const readers = 8
	out := make([][]any, readers)
	var wg sync.WaitGroup
	for g := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[g] = node.TKids()
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != readers {
		t.Fatalf("%d concurrent readers made %d copies, want one each", readers, got)
	}
	for g := range out {
		if len(out[g]) != n || g > 0 && &out[g][0] == &out[0][0] {
			t.Fatalf("reader %d got %d children, or the slice of another reader", g, len(out[g]))
		}
		for i := range out[g] {
			if out[g][i] != vals[i] {
				t.Fatalf("reader %d: child %d is %v, want %v", g, i, out[g][i], vals[i])
			}
		}
	}
}
