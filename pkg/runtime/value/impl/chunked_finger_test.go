package valueimpl

import (
	"math/rand/v2"
	"testing"
)

// checkFinger fails unless one finger on c reads the elements of want in order, then from the last to
// the first, then at random, each at its distance: a finger reads right wherever its last read left it.
func checkFinger(t *testing.T, c *Chunked[*elem], want []eref) {
	t.Helper()
	f := c.Finger()
	if f.Len() != len(want) {
		t.Fatalf("Finger Len %d, want %d", f.Len(), len(want))
	}
	at := func(how string, i int) {
		t.Helper()
		if e := resolved(f.At(i)); e != want[i] {
			t.Fatalf("Finger.At(%d) %s = %v, want %v", i, how, e, want[i])
		}
	}
	for i := range want {
		at("in order", i)
	}
	for i := len(want) - 1; i >= 0; i-- {
		at("backward", i)
	}
	rng := rand.New(rand.NewPCG(uint64(len(want)), 3))
	for range min(len(want), 200) {
		at("at random", rng.IntN(len(want)))
	}
}

// TestFingerOutOfRange checks that a finger panics on an index outside the list, as Elem does.
func TestFingerOutOfRange(t *testing.T) {
	c := NewChunked(elems(0, 100))
	for _, i := range []int{-1, 100} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("At(%d) did not panic", i)
				}
			}()
			f := c.Finger()
			f.At(i)
		}()
	}
	var empty *Chunked[*elem]
	f := empty.Finger()
	if f.Len() != 0 {
		t.Fatalf("the finger of an empty list has %d elements", f.Len())
	}
}

// fingerLen is the length of the longest list of the bounds tests, which has inner levels
// whose scans and descents the reads in order amortize.
const fingerLen = 1 << 16

// TestFingerInOrderLinear checks the bound of a finger that reads a list in order, either way: the nodes
// that the reads enter (Finger.Steps) are at most a constant per element, at every length, while one
// read of a single element enters O(height) nodes.
func TestFingerInOrderLinear(t *testing.T) {
	for _, n := range []int{1 << 12, 1 << 14, fingerLen} {
		c := NewChunked(elems(0, n))
		if c.height < 2 {
			t.Fatalf("n=%d: height %d, want an inner level to amortize", n, c.height)
		}
		forward, backward := 0, 0
		f := c.Finger()
		f.Steps = &forward
		for i := range n {
			f.At(i)
		}
		f = c.Finger()
		f.Steps = &backward
		for i := n - 1; i >= 0; i-- {
			f.At(i)
		}
		// A read inside the leaf of the last read enters no node; the reads of each node of the tree
		// scan its parent's entries once, and every node but the root holds at least chunkMin
		// entries, so the reads in order enter fewer than 3 nodes per element.
		for _, s := range []struct {
			how   string
			steps int
		}{{"in order", forward}, {"backward", backward}} {
			if s.steps > 3*n {
				t.Errorf("n=%d: the reads %s enter %d nodes, more than 3 per element", n, s.how, s.steps)
			}
		}
		one := 0
		f = c.Finger()
		f.Steps = &one
		f.At(n / 2)
		if bound := (c.height + 1) * (chunkMax + 1); one > bound {
			t.Errorf("n=%d: one read enters %d nodes, more than (height+1)·(chunkMax+1) = %d", n, one, bound)
		}
	}
}

// TestFingerPathHoldsLongestList checks that the path of a finger has room for the path of every list that the length
// limit admits: a list with fingerPath inner levels, one more than fit, holds more than 2^32-1 elements.
func TestFingerPathHoldsLongestList(t *testing.T) {
	least := uint64(2)
	for range fingerPath {
		least *= chunkMin
	}
	if least <= 1<<32-1 {
		t.Fatalf("a list of %d elements can have %d nodes on a path, more than the %d of a finger", least, fingerPath+1, fingerPath)
	}
}

// TestFingerAllocatesNothing checks that making a finger and reading a list through it allocates nothing.
func TestFingerAllocatesNothing(t *testing.T) {
	c := NewChunked(elems(0, 1<<12))
	if got := testing.AllocsPerRun(10, func() {
		f := c.Finger()
		for i := range f.Len() {
			f.At(i)
		}
	}); got != 0 {
		t.Errorf("reading a list through a finger allocates %v times, want 0", got)
	}
}

// TestFingerRestartMutantQuadratic is the negative control of TestFingerInOrderLinear: a reader that
// starts every read at the root, which is what a finger without its path does, enters more than 3
// nodes per element in order, so the bound of that test rejects it.
func TestFingerRestartMutantQuadratic(t *testing.T) {
	c := NewChunked(elems(0, fingerLen))
	steps := 0
	for i := range fingerLen {
		f := c.Finger()
		f.Steps = &steps
		f.At(i)
	}
	if steps <= 3*fingerLen {
		t.Fatalf("a finger that starts at the root enters only %d nodes for %d reads in order: the bound cannot fail", steps, fingerLen)
	}
}
