package valueimpl

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// elem is a test element. A shift of an element, which shiftElem makes, is an elem whose target is
// the element and whose d is the distance; a shift never targets a shift.
type elem struct {
	v      int
	target *elem
	d      int32
}

// shiftElem is the Shifter of the test elements.
func shiftElem(x *elem, d int32) *elem {
	t, d := resolve(x, d)
	if d == 0 {
		return t
	}
	return &elem{v: t.v, target: t, d: d}
}

// resolve returns the element that a slot holding x denotes at the distance d, and its distance.
func resolve(x *elem, d int32) (*elem, int32) {
	if x != nil && x.target != nil {
		return x.target, d + x.d
	}
	return x, d
}

// eref is an element of the model of a list: an element that is not a shift, at a distance.
type eref struct {
	e *elem
	d int32
}

func refs(es []*elem) []eref {
	out := make([]eref, len(es))
	for i, e := range es {
		out[i] = eref{e, 0}
	}
	return out
}

func resolved(x *elem, d int32) eref {
	e, d := resolve(x, d)
	if e == nil {
		d = 0
	}
	return eref{e, d}
}

// elems returns n distinct elements numbered from start.
func elems(start, n int) []*elem {
	out := make([]*elem, n)
	for i := range out {
		out[i] = &elem{v: start + i}
	}
	return out
}

// checkChunked fails unless c holds want in order and keeps the shape of a chunked list: every
// leaf at the same depth, the fill of every node, the sizes of the inner nodes, and a height of at
// most 1 + log16 of the length.
func checkChunked(t *testing.T, c *Chunked[elem], want []*elem) {
	t.Helper()
	checkRefs(t, c, refs(want))
}

// checkRefs is checkChunked for a list whose elements are reached at distances: every reader must
// give the elements of want at their distances, the slots and the distances of the paths resolved.
func checkRefs(t *testing.T, c *Chunked[elem], want []eref) {
	t.Helper()
	if c.Len() != len(want) {
		t.Fatalf("Len %d, want %d", c.Len(), len(want))
	}
	var got []eref
	for i, r := range c.All() {
		if i != len(got) {
			t.Fatalf("All yields index %d at %d", i, len(got))
		}
		got = append(got, resolved(r.Node, r.Dist))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("All yields %v, want %v", got, want)
	}
	for i, w := range want {
		if e := resolved(c.Elem(i)); e != w {
			t.Fatalf("Elem(%d) = %v, want %v", i, e, w)
		}
	}
	for i, x := range c.AppendTo(nil, shiftElem) {
		if e := resolved(x, 0); e != want[i] {
			t.Fatalf("AppendTo element %d = %v, want %v", i, e, want[i])
		}
	}
	next := len(want) - 1
	for i, r := range c.Backward() {
		if i != next || resolved(r.Node, r.Dist) != want[i] {
			t.Fatalf("Backward yields element %d at %d", i, next)
		}
		next--
	}
	if next != -1 {
		t.Fatalf("Backward stops at %d", next)
	}
	cur := c.Cursor()
	for i, w := range want {
		if x, d, ok := cur.Next(); !ok || resolved(x, d) != w {
			t.Fatalf("Cursor element %d: %v, %v", i, x, ok)
		}
	}
	if e, d, ok := cur.Next(); ok || e != nil || d != 0 {
		t.Fatal("Cursor reads past the end")
	}
	if _, _, ok := cur.Next(); ok {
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
			for _, e := range n.elems {
				if e != nil && e.target != nil && (e.target.target != nil || e.d == 0) {
					t.Fatal("a slot holds a shift that is not in normal form")
				}
			}
			return n.size
		}
		if n.dists != nil && (len(n.dists) != len(n.kids) || !slices.ContainsFunc(n.dists, func(d int32) bool { return d != 0 })) {
			t.Fatalf("an inner node of %d entries has the distances %v", len(n.kids), n.dists)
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
			checkChunked(t, Join(Join(a, mid, shiftElem), z, shiftElem), want)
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
			l, r := c.Split(i, shiftElem)
			checkChunked(t, l, all[:i])
			checkChunked(t, r, all[i:])
			checkChunked(t, Join(l, r, shiftElem), all)
			checkChunked(t, Join(r, l, shiftElem), append(slices.Clone(all[i:]), all[:i]...))
			for _, m := range []int{1, 16, 33, 100} {
				then := elems(n, m)
				checkChunked(t, c.Before(i, then, shiftElem), append(slices.Clone(all[:i]), then...))
				moved := refs(append(slices.Clone(all[:i]), then...))
				for j := range moved[:i] {
					moved[j].d = 5
				}
				checkRefs(t, c.Shifted(5).Before(i, then, shiftElem), moved)
			}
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
			checkChunked(t, Join(NewChunked(x), NewChunked(y), shiftElem), append(slices.Clone(x), y...))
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
		left, rest := c.Split(i, shiftElem)
		_, right := rest.Split(j-i, shiftElem)
		c = Join(Join(left, NewChunked(fresh), shiftElem), right, shiftElem)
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
	x := &elem{v: -1}
	for _, i := range []int{0, 1, 31, 32, 999, 1999} {
		d := c.With(i, x, shiftElem)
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
		"Split(41)": func() { c.Split(41, shiftElem) },
		"With(40)":  func() { c.With(40, nil, shiftElem) },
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
			d := c.With(i, &elem{v: -1}, shiftElem)
			if got := fresh([]*Chunked[elem]{c}, []*Chunked[elem]{d}); got != levels {
				t.Fatalf("With(%d) of %d elements makes %d nodes, want the %d of its path", i, n, got, levels)
			}
			if shared := len(nodesOf(d)) - levels; shared != len(nodesOf(c))-levels {
				t.Fatalf("With(%d) of %d elements shares %d nodes, want every node off the path", i, n, shared)
			}
			at := rng.IntN(n + 1)
			l, r := c.Split(at, shiftElem)
			if got := fresh([]*Chunked[elem]{c}, []*Chunked[elem]{l, r}); got > 4*levels {
				t.Fatalf("Split(%d) of %d elements makes %d nodes, more than 4 per level of %d", at, n, got, levels)
			}
			other := NewChunked(elems(n, rng.IntN(2*n)+1))
			for _, pair := range [][2]*Chunked[elem]{{c, other}, {other, c}, {l, r}, {r, l}} {
				j := Join(pair[0], pair[1], shiftElem)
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

// TestChunkedDistances places random parts of a list under distances, the way a Document places
// the parts of a resumed run, and splits, joins and rebalances inside and across them, against a
// flat model of the elements at their distances (record 082, Chunked Lists).
func TestChunkedDistances(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	model, next := refs(elems(0, 3000)), 3000
	c := modelList(model)
	for step := range 600 {
		i, j := rng.IntN(len(model)+1), rng.IntN(len(model)+1)
		if i > j {
			i, j = j, i
		}
		left, rest := c.Split(i, shiftElem)
		mid, right := rest.Split(j-i, shiftElem)
		switch step % 3 {
		case 0: // place [i, j) under a distance
			d := int32(rng.IntN(41) - 20)
			shifted := mid.Shifted(d)
			if fresh([]*Chunked[elem]{mid}, []*Chunked[elem]{shifted}) != 0 {
				t.Fatal("Shifted copies nodes")
			}
			c = Join(Join(left, shifted, shiftElem), right, shiftElem)
			for k := i; k < j; k++ {
				model[k].d += d
			}
		case 1: // replace [i, j) by fresh elements
			es := elems(next, rng.IntN(60))
			next += len(es)
			c = Join(Join(left, NewChunked(es), shiftElem), right, shiftElem)
			model = append(append(slices.Clone(model[:i]), refs(es)...), model[j:]...)
		default: // set one element, at distance 0 from the list
			c = Join(Join(left, mid, shiftElem), right, shiftElem)
			if len(model) > 0 {
				k := rng.IntN(len(model))
				x := &elem{v: next}
				next++
				c = c.With(k, x, shiftElem)
				model[k] = eref{x, 0}
			}
		}
		if step%10 == 0 || len(model) < 100 {
			checkRefs(t, c, model)
		}
		if len(model) == 0 {
			model, next = refs(elems(next, 50)), next+50
			c = modelList(model)
		}
	}
	checkRefs(t, c, model)
	// A distance and its opposite give the elements at their distances again.
	checkRefs(t, c.Shifted(9).Shifted(-9), model)
	whole := c.Shifted(5)
	for k := range model {
		model[k].d += 5
	}
	checkRefs(t, whole, model)
}

// modelList builds a list of the elements of model at distance 0.
func modelList(model []eref) *Chunked[elem] {
	es := make([]*elem, len(model))
	for i, r := range model {
		es[i] = r.e
	}
	return NewChunked(es)
}

// TestChunkedModel applies random operations to lists and to slices of resolved references that
// model them: splits, joins in both orders (a rotation), Shifted at distances up to ±1000, With of
// nil, of a node and of a shift, and joins of lists of very different heights, whose elements
// include nil and shifts. Every result keeps the shape and the normal form that checkRefs checks,
// joins are associative in what they hold, and no operation changes a list it reads.
func TestChunkedModel(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	next := 0
	// fresh returns n new elements, some nil and some shifts, with the list and its model.
	fresh := func(n int) (*Chunked[elem], []eref) {
		es := make([]*elem, n)
		model := make([]eref, n)
		for i := range es {
			switch rng.IntN(8) {
			case 0: // nil
			case 1: // a shift of a new element
				e := &elem{v: next}
				d := int32(rng.IntN(2001) - 1000)
				es[i], model[i] = shiftElem(e, d), resolved(e, d)
			default:
				es[i] = &elem{v: next}
				model[i] = eref{es[i], 0}
			}
			next++
		}
		return NewChunked(es), model
	}
	size := func() int {
		if rng.IntN(10) == 0 {
			return rng.IntN(5000) // another height
		}
		return rng.IntN(70)
	}
	shifted := func(m []eref, d int32) []eref {
		out := slices.Clone(m)
		for k := range out {
			if out[k].e != nil {
				out[k].d += d
			}
		}
		return out
	}
	cat := func(ms ...[]eref) []eref {
		var out []eref
		for _, m := range ms {
			out = append(out, m...)
		}
		return out
	}
	c, model := fresh(2000)
	for step := range 500 {
		before := c
		beforeModel := slices.Clone(model)
		i, j := rng.IntN(len(model)+1), rng.IntN(len(model)+1)
		if i > j {
			i, j = j, i
		}
		left, rest := c.Split(i, shiftElem)
		mid, right := rest.Split(j-i, shiftElem)
		switch rng.IntN(5) {
		case 0: // place [i, j) under a distance
			d := int32(rng.IntN(2001) - 1000)
			c = Join(Join(left, mid.Shifted(d), shiftElem), right, shiftElem)
			model = cat(model[:i], shifted(model[i:j], d), model[j:])
		case 1: // replace [i, j) by fresh elements, maybe of another height
			f, fm := fresh(size())
			c = Join(Join(left, f, shiftElem), right, shiftElem)
			model = cat(model[:i], fm, model[j:])
		case 2: // rotate at i
			c = Join(Join(mid, right, shiftElem), left, shiftElem)
			model = cat(model[i:], model[:i])
		case 3: // set one element to nil, a node or a shift
			if len(model) > 0 {
				k := rng.IntN(len(model))
				var x *elem
				if rng.IntN(3) > 0 {
					x = &elem{v: next}
					next++
					if rng.IntN(2) == 0 {
						x = shiftElem(x, int32(rng.IntN(2001)-1000))
					}
				}
				c = c.With(k, x, shiftElem)
				model = slices.Clone(model)
				model[k] = resolved(x, 0)
			}
		default: // join three parts both ways, shifted as a whole
			a := Join(Join(left, mid, shiftElem), right, shiftElem)
			b := Join(left, Join(mid, right, shiftElem), shiftElem)
			checkRefs(t, b, model)
			d := int32(rng.IntN(2001) - 1000)
			c = a.Shifted(d)
			model = shifted(model, d)
		}
		checkRefs(t, before, beforeModel)
		if step%5 == 0 || len(model) < 200 {
			checkRefs(t, c, model)
		}
		if len(model) == 0 {
			c, model = fresh(100)
		}
	}
	checkRefs(t, c, model)
	if c.Shifted(0) != c {
		t.Fatal("Shifted(0) copies the list")
	}
}
