package valueimpl

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

type elem struct{ v int }

// elems returns n distinct elements numbered from start.
func elems(start, n int) []*elem {
	out := make([]*elem, n)
	for i := range out {
		out[i] = &elem{start + i}
	}
	return out
}

// checkChunked fails unless c holds want in order and keeps the shape of a chunked list: every
// leaf at the same depth, the fill of every node, the sizes of the inner nodes, and a height of at
// most 1 + log16 of the length.
func checkChunked(t *testing.T, c *Chunked[elem], want []*elem) {
	t.Helper()
	if c.Len() != len(want) {
		t.Fatalf("Len %d, want %d", c.Len(), len(want))
	}
	var got []*elem
	for i, e := range c.All() {
		if i != len(got) {
			t.Fatalf("All yields index %d at %d", i, len(got))
		}
		got = append(got, e)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("All yields %v, want %v", values(got), values(want))
	}
	for i, w := range want {
		if e := c.Elem(i); e != w {
			t.Fatalf("Elem(%d) = %v, want %v", i, e.v, w.v)
		}
	}
	if !slices.Equal(c.AppendTo(nil), want) {
		t.Fatal("AppendTo differs from All")
	}
	next := len(want) - 1
	for i, e := range c.Backward() {
		if i != next || e != want[i] {
			t.Fatalf("Backward yields element %d at %d", i, next)
		}
		next--
	}
	if next != -1 {
		t.Fatalf("Backward stops at %d", next)
	}
	cur := c.Cursor()
	for i, w := range want {
		if e, ok := cur.Next(); !ok || e != w {
			t.Fatalf("Cursor element %d: %v, %v", i, e, ok)
		}
	}
	if e, ok := cur.Next(); ok || e != nil {
		t.Fatal("Cursor reads past the end")
	}
	if _, ok := cur.Next(); ok {
		t.Fatal("Cursor revives after the end")
	}
	if len(want) == 0 {
		if c != nil && c.root != nil {
			t.Fatal("an empty list has a root")
		}
		return
	}
	var walk func(n *chunkNode[elem], depth int, root bool) int
	walk = func(n *chunkNode[elem], depth int, root bool) int {
		entries := n.entries()
		lo := chunkMin
		switch {
		case root && n.kids != nil:
			lo = 2
		case root:
			lo = 1
		}
		if entries < lo || entries > chunkMax {
			t.Fatalf("a node at depth %d holds %d entries, want %d to %d", depth, entries, lo, chunkMax)
		}
		if n.kids == nil {
			if depth != c.height {
				t.Fatalf("a leaf at depth %d, the height is %d", depth, c.height)
			}
			if n.size != len(n.elems) {
				t.Fatalf("a leaf of %d elements has size %d", len(n.elems), n.size)
			}
			return n.size
		}
		size := 0
		for _, k := range n.kids {
			size += walk(k, depth+1, false)
		}
		if size != n.size {
			t.Fatalf("an inner node of %d elements has size %d", size, n.size)
		}
		return size
	}
	walk(c.root, 0, true)
	// A tree of height h ≥ 1 has a root of at least 2 children, and every other node holds at least
	// chunkMin entries, so it holds at least 2·16^h elements.
	if least := 2 << (4 * c.height); c.height > 0 && len(want) < least {
		t.Fatalf("height %d for %d elements, which needs at least %d", c.height, len(want), least)
	}
}

func values(es []*elem) []int {
	out := make([]int, len(es))
	for i, e := range es {
		out[i] = e.v
	}
	return out
}

func TestChunkedBuild(t *testing.T) {
	for _, n := range []int{0, 1, 15, 16, 31, 32, 33, 64, 512, 1023, 1024, 1025, 16384, 65536, 70000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			want := elems(0, n)
			c := NewChunked(want)
			checkChunked(t, c, want)
			if n > 0 && n <= chunkMax && c.height != 0 {
				t.Fatalf("a list of %d elements has height %d, want a root leaf", n, c.height)
			}
			if n == 65536 && c.height > 3 {
				t.Fatalf("65,536 elements take %d levels of descent, want at most 4 nodes", c.height+1)
			}
		})
	}
}

// TestChunkedBuilder appends lists of many lengths, joined from several builds, and checks the shape and
// the elements of the result against the list that NewChunked makes, and that a builder is empty and
// independent after Finish.
func TestChunkedBuilder(t *testing.T) {
	var b ChunkedBuilder[elem]
	if b.Finish() != nil {
		t.Fatal("an empty builder finished to a list")
	}
	for _, n := range []int{1, 2, 15, 16, 17, 31, 32, 33, 47, 48, 49, 63, 64, 65, 100, 511, 512, 513, 1023, 1024, 1025, 5000, 16384, 70000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			want := elems(0, n)
			for i, e := range want {
				b.Append(e)
				if b.Len() != i+1 {
					t.Fatalf("Len = %d after %d appends", b.Len(), i+1)
				}
			}
			c := b.Finish()
			checkChunked(t, c, want)
			if b.Len() != 0 || b.Finish() != nil {
				t.Fatal("Finish left elements in the builder")
			}
			other := elems(n, 3)
			for _, e := range other {
				b.Append(e)
			}
			checkChunked(t, b.Finish(), other)
			checkChunked(t, c, want) // the later build did not change the earlier list
		})
	}
}

// TestChunkedBuilderJoin joins built lists of every length around a list of another height, as a resumed
// run joins what it evaluated to the spans it keeps.
func TestChunkedBuilderJoin(t *testing.T) {
	var b ChunkedBuilder[elem]
	for _, na := range []int{0, 1, 17, 40, 1000} {
		for _, nb := range []int{1, 15, 33, 700} {
			midElems := elems(1000, 2000)
			mid := NewChunked(midElems)
			head, tail := elems(0, na), elems(5000, nb)
			for _, e := range head {
				b.Append(e)
			}
			a := b.Finish()
			for _, e := range tail {
				b.Append(e)
			}
			z := b.Finish()
			want := append(append(append([]*elem(nil), head...), midElems...), tail...)
			checkChunked(t, Join(Join(a, mid), z), want)
		}
	}
}

// TestChunkedSplitJoin splits lists of many lengths at every index, or at sampled ones for long
// lists, and joins the parts back, also in other orders and with lists of other heights, checking
// the shape and the elements of every result.
func TestChunkedSplitJoin(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, n := range []int{1, 2, 15, 16, 17, 31, 32, 33, 47, 48, 63, 64, 65, 100, 511, 512, 513, 1000, 1024, 1025, 5000, 16384, 20000} {
		all := elems(0, n)
		c := NewChunked(all)
		at := make([]int, 0, n+1)
		if n <= 1100 {
			for i := 0; i <= n; i++ {
				at = append(at, i)
			}
		} else {
			at = append(at, 0, 1, 15, 16, 17, 32, 33, n/2, n-33, n-1, n)
			for range 40 {
				at = append(at, rng.IntN(n+1))
			}
		}
		for _, i := range at {
			l, r := c.Split(i)
			checkChunked(t, l, all[:i])
			checkChunked(t, r, all[i:])
			checkChunked(t, Join(l, r), all)
			checkChunked(t, Join(r, l), append(slices.Clone(all[i:]), all[:i]...))
		}
		checkChunked(t, c, all) // the parts share the nodes of c, which no split or join changes
	}
}

// TestChunkedJoinHeights joins lists of every pair of lengths from a set that covers each height
// with its fewest and most elements, in both orders.
func TestChunkedJoinHeights(t *testing.T) {
	lengths := []int{0, 1, 2, 15, 16, 31, 32, 33, 34, 63, 64, 512, 1024, 1025, 1100, 16384, 32768, 33000}
	for _, a := range lengths {
		for _, b := range lengths {
			x, y := elems(0, a), elems(a, b)
			checkChunked(t, Join(NewChunked(x), NewChunked(y)), append(slices.Clone(x), y...))
		}
	}
}

// TestChunkedRandomEdits applies random splits and joins, the operations a resumed run makes of a
// recorded list, to one list and to a slice that models it.
func TestChunkedRandomEdits(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	model := elems(0, 3000)
	c := NewChunked(model)
	next := len(model)
	for step := range 400 {
		i, j := rng.IntN(len(model)+1), rng.IntN(len(model)+1)
		if i > j {
			i, j = j, i
		}
		// Replace [i, j) by a fresh run of up to 100 elements.
		fresh := elems(next, rng.IntN(101))
		next += len(fresh)
		left, rest := c.Split(i)
		_, right := rest.Split(j - i)
		c = Join(Join(left, NewChunked(fresh)), right)
		model = append(append(slices.Clone(model[:i]), fresh...), model[j:]...)
		if step%20 == 0 || len(model) < 100 {
			checkChunked(t, c, model)
		}
		if len(model) == 0 {
			model = elems(next, 50)
			next += 50
			c = NewChunked(model)
		}
	}
	checkChunked(t, c, model)
}

func TestChunkedWith(t *testing.T) {
	all := elems(0, 2000)
	c := NewChunked(all)
	x := &elem{-1}
	for _, i := range []int{0, 1, 31, 32, 999, 1999} {
		d := c.With(i, x)
		want := slices.Clone(all)
		want[i] = x
		checkChunked(t, d, want)
		checkChunked(t, c, all)
	}
}

func TestChunkedOutOfRange(t *testing.T) {
	c := NewChunked(elems(0, 40))
	for name, f := range map[string]func(){
		"Elem(-1)":  func() { c.Elem(-1) },
		"Elem(40)":  func() { c.Elem(40) },
		"Split(41)": func() { c.Split(41) },
		"With(40)":  func() { c.With(40, nil) },
		"nil Elem":  func() { (*Chunked[elem])(nil).Elem(0) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s does not panic", name)
				}
			}()
			f()
		}()
	}
}

// nodesOf returns the set of the nodes of the lists cs.
func nodesOf(cs ...*Chunked[elem]) map[*chunkNode[elem]]bool {
	set := map[*chunkNode[elem]]bool{}
	var walk func(n *chunkNode[elem])
	walk = func(n *chunkNode[elem]) {
		if set[n] {
			return
		}
		set[n] = true
		for _, k := range n.kids {
			walk(k)
		}
	}
	for _, c := range cs {
		if c != nil && c.root != nil {
			walk(c.root)
		}
	}
	return set
}

// fresh returns the number of the nodes of the results that are not nodes of the sources.
func fresh(sources, results []*Chunked[elem]) int {
	old, n := nodesOf(sources...), 0
	for x := range nodesOf(results...) {
		if !old[x] {
			n++
		}
	}
	return n
}

// TestChunkedCopiedNodes counts the nodes that With, Split and Join make: With copies exactly the
// path to its element and shares every other node; a split and a join copy at most four nodes per
// level of the taller tree, the rest of the result being nodes of the sources.
func TestChunkedCopiedNodes(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for _, n := range []int{1, 32, 33, 100, 1024, 1025, 5000, 40000, 70000} {
		c := NewChunked(elems(0, n))
		levels := c.height + 1
		for range 30 {
			i := rng.IntN(n)
			d := c.With(i, &elem{-1})
			if got := fresh([]*Chunked[elem]{c}, []*Chunked[elem]{d}); got != levels {
				t.Fatalf("With(%d) of %d elements makes %d nodes, want the %d of its path", i, n, got, levels)
			}
			if shared := len(nodesOf(d)) - levels; shared != len(nodesOf(c))-levels {
				t.Fatalf("With(%d) of %d elements shares %d nodes, want every node off the path", i, n, shared)
			}
			at := rng.IntN(n + 1)
			l, r := c.Split(at)
			if got := fresh([]*Chunked[elem]{c}, []*Chunked[elem]{l, r}); got > 4*levels {
				t.Fatalf("Split(%d) of %d elements makes %d nodes, more than 4 per level of %d", at, n, got, levels)
			}
			other := NewChunked(elems(n, rng.IntN(2*n)+1))
			for _, pair := range [][2]*Chunked[elem]{{c, other}, {other, c}, {l, r}, {r, l}} {
				j := Join(pair[0], pair[1])
				h := max(height(pair[0]), height(pair[1])) + 1
				if got := fresh(pair[:], []*Chunked[elem]{j}); got > 4*h {
					t.Fatalf("Join of %d and %d elements makes %d nodes, more than 4 per level of %d", pair[0].Len(), pair[1].Len(), got, h)
				}
			}
		}
	}
}

func height(c *Chunked[elem]) int {
	if c.Len() == 0 {
		return 0
	}
	return c.height
}
