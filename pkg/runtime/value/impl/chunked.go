package valueimpl

import "iter"

// The fill of the nodes of a chunked list: every node but the root holds chunkMin to chunkMax
// entries, a root inner node 2 to chunkMax and a root leaf at most chunkMax.
const (
	chunkMin = 16
	chunkMax = 32
)

// Chunked is a persistent chunked list: a balanced tree whose leaves, all at the same depth, hold
// consecutive elements and whose inner nodes hold their children with the number of elements below
// each. It is immutable once built, so lists built from one another by Split and Join share every
// node off the paths those copy. The zero value and nil are the empty list.
//
// A list and each entry of an inner node carry a distance, which is added to every range of the
// elements below them (record 082, Chunked Lists): the distance of an element is the sum of those
// on its path from the root. A distance stays on the entry that carries it and is never pushed into
// the nodes below, which stay shared. An element that moves between leaves reached at different
// distances takes the difference as a shift of its slot, which the caller's Shifter makes.
type Chunked[N any] struct {
	root   *chunkNode[N]
	height int   // the number of inner levels: 0 when the root is a leaf
	dist   int32 // the distance of the root
}

// chunkNode is a node of a Chunked: a leaf holds elems, an inner node kids, each reached at the
// distance of dists, which is nil when every one is 0.
type chunkNode[N any] struct {
	size  int // the number of elements below the node
	elems []*N
	kids  []*chunkNode[N]
	dists []int32
}

// Ref is an element of a list as a reader reaches it: the slot's value and the distance of its
// path, which is added to every range of the value.
type Ref[N any] struct {
	Node *N
	Dist int32
}

// A Shifter returns the value x of a slot with every range increased by d, in the normal form of
// shifts: a shift of the stored node that x holds or is. x is not nil and d is not 0.
type Shifter[N any] func(x *N, d int32) *N

func (c *chunkNode[N]) entries() int {
	if c.kids != nil {
		return len(c.kids)
	}
	return len(c.elems)
}

// kidDist returns the distance of the entry j of the inner node c.
func (c *chunkNode[N]) kidDist(j int) int32 {
	if c.dists == nil {
		return 0
	}
	return c.dists[j]
}

// sub is a node reached at an absolute distance d, which the algorithms below carry so that the
// entries of the nodes they build take the differences.
type sub[N any] struct {
	n *chunkNode[N]
	d int32
}

// subs returns the children of the inner node n, reached at d, at their absolute distances.
func subs[N any](n *chunkNode[N], d int32) []sub[N] { return subsOf(n, d, 0, len(n.kids)) }

// subsOf returns the children lo to hi, hi excluded, of the inner node n as subs returns them all.
func subsOf[N any](n *chunkNode[N], d int32, lo, hi int) []sub[N] {
	out := make([]sub[N], hi-lo)
	for j := range out {
		out[j] = sub[N]{n.kids[lo+j], d + n.kidDist(lo+j)}
	}
	return out
}

func newLeaf[N any](elems []*N) *chunkNode[N] {
	return &chunkNode[N]{size: len(elems), elems: elems}
}

func newInner[N any](kids []*chunkNode[N]) *chunkNode[N] {
	n := &chunkNode[N]{kids: kids}
	for _, k := range kids {
		n.size += k.size
	}
	return n
}

// newInnerAt returns the inner node, reached at base, of the nodes kids at their absolute distances.
func newInnerAt[N any](kids []sub[N], base int32) *chunkNode[N] {
	n := &chunkNode[N]{kids: make([]*chunkNode[N], len(kids))}
	for j, k := range kids {
		n.kids[j] = k.n
		n.size += k.n.size
		if k.d != base {
			if n.dists == nil {
				n.dists = make([]int32, len(kids))
			}
			n.dists[j] = k.d - base
		}
	}
	return n
}

// NewChunked returns the chunked list of elems, with every node as full as the fill allows to be
// even. It copies elems.
func NewChunked[N any](elems []*N) *Chunked[N] {
	if len(elems) == 0 {
		return nil
	}
	level := make([]*chunkNode[N], 0, (len(elems)+chunkMax-1)/chunkMax)
	for _, part := range evenParts(len(elems)) {
		level = append(level, newLeaf(append([]*N(nil), elems[part[0]:part[1]]...)))
	}
	return fromLeaves(level)
}

// fromLeaves returns the list whose leaves are level, which holds at least one leaf, every one
// within the fill, and builds the levels above them with every node as full as the fill allows to
// be even.
func fromLeaves[N any](level []*chunkNode[N]) *Chunked[N] {
	height := 0
	for len(level) > 1 {
		next := make([]*chunkNode[N], 0, (len(level)+chunkMax-1)/chunkMax)
		for _, part := range evenParts(len(level)) {
			next = append(next, newInner(append([]*chunkNode[N](nil), level[part[0]:part[1]]...)))
		}
		level, height = next, height+1
	}
	return &Chunked[N]{root: level[0], height: height}
}

// ChunkedBuilder builds a Chunked from elements appended one at a time, in constant amortized time
// per element: it fills the last leaf and starts the next when that is full. The elements are
// appended at distance 0. The zero value is an empty builder.
type ChunkedBuilder[N any] struct {
	leaves []*chunkNode[N] // the full leaves, in order
	cur    []*N            // the elements of the leaf being filled
}

// Len returns the number of elements appended since the last Finish.
func (b *ChunkedBuilder[N]) Len() int { return len(b.leaves)*chunkMax + len(b.cur) }

// Append adds x after the elements appended so far.
func (b *ChunkedBuilder[N]) Append(x *N) {
	if b.cur == nil {
		b.cur = make([]*N, 0, chunkMax)
	}
	b.cur = append(b.cur, x)
	if len(b.cur) == chunkMax {
		b.leaves = append(b.leaves, newLeaf(b.cur))
		b.cur = nil
	}
}

// Finish returns the list of the elements appended, or nil if there are none, and empties the
// builder for reuse. The list takes over the leaves the builder filled, so it shares them with
// nothing the builder holds afterwards. A last leaf below the fill takes elements from the leaf
// before it, as Join does.
func (b *ChunkedBuilder[N]) Finish() *Chunked[N] {
	leaves, cur := b.leaves, b.cur
	b.leaves, b.cur = nil, nil
	switch {
	case len(cur) == 0 && len(leaves) == 0:
		return nil
	case len(cur) == 0:
	case len(cur) >= chunkMin || len(leaves) == 0:
		leaves = append(leaves, newLeaf(cur))
	default:
		last := leaves[len(leaves)-1]
		elems := append(append(make([]*N, 0, len(last.elems)+len(cur)), last.elems...), cur...)
		h := evenCut(len(elems))
		leaves = append(leaves[:len(leaves)-1], newLeaf(elems[:h:h]), newLeaf(elems[h:]))
	}
	return fromLeaves(leaves)
}

// Shifted returns the list c with every range of its elements increased by d. It shares every node
// of c and is constant work.
func (c *Chunked[N]) Shifted(d int32) *Chunked[N] {
	if c.Len() == 0 || d == 0 {
		return c
	}
	return &Chunked[N]{root: c.root, height: c.height, dist: c.dist + d}
}

// evenParts divides n entries into ceil(n/chunkMax) consecutive parts of sizes that differ by at
// most one. With more than one part, each holds more than chunkMax/2 entries.
func evenParts(n int) [][2]int {
	k := (n + chunkMax - 1) / chunkMax
	parts := make([][2]int, k)
	start := 0
	for i := range k {
		size := n / k
		if i < n%k {
			size++
		}
		parts[i] = [2]int{start, start + size}
		start += size
	}
	return parts
}

// evenCut returns where to cut n entries into two nodes of even fill, each above chunkMin, when they
// do not fit in one node. Every tree of this package that joins nodes (Chunked, Parts) cuts through
// it, and with the fill constants it is what they share.
func evenCut(n int) int { return (n + 1) / 2 }

// Len returns the number of elements of c.
func (c *Chunked[N]) Len() int {
	if c == nil || c.root == nil {
		return 0
	}
	return c.root.size
}

// Elem returns the element i of c and the distance of its path, descending one node per level. It
// panics if i is out of the range [0, Len()).
func (c *Chunked[N]) Elem(i int) (*N, int32) {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	n, d := c.root, c.dist
	for n.kids != nil {
		for j, k := range n.kids {
			if i < k.size {
				d += n.kidDist(j)
				n = k
				break
			}
			i -= k.size
		}
	}
	return n.elems[i], d
}

// All returns the elements of c in order, each with the distance of its path, in constant time per
// element.
func (c *Chunked[N]) All() iter.Seq2[int, Ref[N]] {
	return func(yield func(int, Ref[N]) bool) { c.Each(yield) }
}

// Each calls yield with the elements of c in order, as All gives them, until yield returns false,
// and reports whether it reached the end.
func (c *Chunked[N]) Each(yield func(int, Ref[N]) bool) bool {
	if c.Len() == 0 {
		return true
	}
	i := 0
	return c.root.each(&i, c.dist, yield)
}

func (n *chunkNode[N]) each(i *int, d int32, yield func(int, Ref[N]) bool) bool {
	if n.kids == nil {
		for _, e := range n.elems {
			if !yield(*i, Ref[N]{e, d}) {
				return false
			}
			*i++
		}
		return true
	}
	for j, k := range n.kids {
		if !k.each(i, d+n.kidDist(j), yield) {
			return false
		}
	}
	return true
}

// Backward returns the elements of c from the last to the first, with the index of each, in
// constant time per element.
func (c *Chunked[N]) Backward() iter.Seq2[int, Ref[N]] {
	return func(yield func(int, Ref[N]) bool) {
		if c.Len() > 0 {
			i := c.Len() - 1
			c.root.eachBackward(&i, c.dist, yield)
		}
	}
}

func (n *chunkNode[N]) eachBackward(i *int, d int32, yield func(int, Ref[N]) bool) bool {
	if n.kids == nil {
		for j := len(n.elems) - 1; j >= 0; j-- {
			if !yield(*i, Ref[N]{n.elems[j], d}) {
				return false
			}
			*i--
		}
		return true
	}
	for j := len(n.kids) - 1; j >= 0; j-- {
		if !n.kids[j].eachBackward(i, d+n.kidDist(j), yield) {
			return false
		}
	}
	return true
}

// ElemCursor reads the elements of a list in order, one call at a time, in constant time per
// element: the pull form of All, for a reader that walks a list while it does other work between
// elements or walks two lists in step, without the coroutine switch of a pulled iterator. The zero
// value reads no elements.
type ElemCursor[N any] struct {
	leaf []*N // the elements of the leaf being read, from pos
	pos  int
	dist int32           // the distance of the leaf
	path []cursorStep[N] // the inner nodes above the leaf, each with the next child to read
}

type cursorStep[N any] struct {
	n    *chunkNode[N]
	d    int32 // the distance of n
	next int
}

// Cursor returns a cursor at the first element of c.
func (c *Chunked[N]) Cursor() ElemCursor[N] {
	var cur ElemCursor[N]
	if c.Len() > 0 {
		cur.descend(c.root, c.dist)
	}
	return cur
}

// descend goes down the first children from n, reached at d, to its first leaf.
func (cur *ElemCursor[N]) descend(n *chunkNode[N], d int32) {
	for n.kids != nil {
		cur.path = append(cur.path, cursorStep[N]{n: n, d: d, next: 1})
		d += n.kidDist(0)
		n = n.kids[0]
	}
	cur.leaf, cur.pos, cur.dist = n.elems, 0, d
}

// Next returns the next element, the distance of its path and true, or nil, 0 and false after the
// last. An element can be nil.
func (cur *ElemCursor[N]) Next() (*N, int32, bool) {
	for cur.pos >= len(cur.leaf) {
		for len(cur.path) > 0 && cur.path[len(cur.path)-1].next == len(cur.path[len(cur.path)-1].n.kids) {
			cur.path = cur.path[:len(cur.path)-1]
		}
		if len(cur.path) == 0 {
			return nil, 0, false
		}
		s := &cur.path[len(cur.path)-1]
		j := s.next
		s.next++
		cur.descend(s.n.kids[j], s.d+s.n.kidDist(j))
	}
	x := cur.leaf[cur.pos]
	cur.pos++
	return x, cur.dist, true
}

// AppendTo appends the elements of c to dst in order, an element under a distance as the shift
// that shift makes of it.
func (c *Chunked[N]) AppendTo(dst []*N, shift Shifter[N]) []*N {
	if c.Len() == 0 {
		return dst
	}
	return c.root.appendTo(dst, c.dist, shift)
}

// appendTo appends the elements below n, reached at d, to dst: a leaf under no distance as one copy.
func (n *chunkNode[N]) appendTo(dst []*N, d int32, shift Shifter[N]) []*N {
	switch {
	case n.kids != nil:
		for j, k := range n.kids {
			dst = k.appendTo(dst, d+n.kidDist(j), shift)
		}
	case d == 0:
		dst = append(dst, n.elems...)
	default:
		for _, e := range n.elems {
			dst = append(dst, shiftSlot(e, d, shift))
		}
	}
	return dst
}

// AppendToAt is AppendTo for c reached at the distance dist: every element is the shift that shift
// makes of it under dist plus the distance of its path, the elements under no distance of their
// own included.
func (c *Chunked[N]) AppendToAt(dst []*N, dist int32, shift Shifter[N]) []*N {
	for _, r := range c.All() {
		dst = append(dst, shift(r.Node, r.Dist+dist))
	}
	return dst
}

// shiftSlot returns the value of a slot that holds x with every range increased by d.
func shiftSlot[N any](x *N, d int32, shift Shifter[N]) *N {
	if x == nil || d == 0 {
		return x
	}
	return shift(x, d)
}

// shiftSlots returns elems with every range increased by d: elems itself when d is 0.
func shiftSlots[N any](elems []*N, d int32, shift Shifter[N]) []*N {
	if d == 0 {
		return elems
	}
	out := make([]*N, len(elems))
	for i, e := range elems {
		out[i] = shiftSlot(e, d, shift)
	}
	return out
}

// Split returns the list of the elements of c before i and the list of those from i, those of
// Before and From. A caller that needs one of them asks for that one, which makes no node of the other.
func (c *Chunked[N]) Split(i int, shift Shifter[N]) (*Chunked[N], *Chunked[N]) {
	return c.Before(i, nil, shift), c.From(i, shift)
}

// Before returns the list of the elements of c before i, followed by those of then, which are at
// distance 0. It copies only the nodes on the path to i and the nodes that rebalancing touches beside
// it, and puts the elements of then into the leaf that it cuts at i, so that adding a few costs no
// second path; shift makes the shifts of the elements that move between leaves reached at different
// distances. It panics if i is out of the range [0, Len()].
func (c *Chunked[N]) Before(i int, then []*N, shift Shifter[N]) *Chunked[N] {
	switch {
	case i < 0 || i > c.Len():
		panic("valueimpl: chunked list split out of range")
	case i == 0:
		return NewChunked(then)
	case i == c.Len():
		return Join(c, NewChunked(then), shift)
	}
	return before(sub[N]{c.root, c.dist}, c.height, i, then, shift)
}

// From returns the list of the elements of c from i on, copying what Before copies.
func (c *Chunked[N]) From(i int, shift Shifter[N]) *Chunked[N] {
	switch {
	case i < 0 || i > c.Len():
		panic("valueimpl: chunked list split out of range")
	case i == 0:
		return c
	case i == c.Len():
		return nil
	}
	return from(sub[N]{c.root, c.dist}, c.height, i, shift)
}

// before returns the elements before i of the node s of the given height, 0 < i < their number,
// followed by those of then.
func before[N any](s sub[N], height, i int, then []*N, shift Shifter[N]) *Chunked[N] {
	if s.n.kids == nil {
		if len(then) == 0 {
			return chunkedOf(newLeaf(s.n.elems[:i:i]), 0, s.d)
		}
		elems := append(append(make([]*N, 0, i+len(then)), s.n.elems[:i]...), shiftSlots(then, -s.d, shift)...)
		if len(elems) > chunkMax {
			return NewChunked(elems).Shifted(s.d)
		}
		return chunkedOf(newLeaf(elems), 0, s.d)
	}
	j, i := s.n.kidAt(i)
	left := ofKids(subsOf(s.n, s.d, 0, j), height, s.d)
	if i == 0 {
		return Join(left, NewChunked(then), shift)
	}
	return Join(left, before(sub[N]{s.n.kids[j], s.d + s.n.kidDist(j)}, height-1, i, then, shift), shift)
}

// from returns the elements from i on of the node s of the given height, 0 < i < their number.
func from[N any](s sub[N], height, i int, shift Shifter[N]) *Chunked[N] {
	if s.n.kids == nil {
		return chunkedOf(newLeaf(s.n.elems[i:]), 0, s.d)
	}
	j, i := s.n.kidAt(i)
	if i == 0 {
		return ofKids(subsOf(s.n, s.d, j, len(s.n.kids)), height, s.d)
	}
	right := ofKids(subsOf(s.n, s.d, j+1, len(s.n.kids)), height, s.d)
	return Join(from(sub[N]{s.n.kids[j], s.d + s.n.kidDist(j)}, height-1, i, shift), right, shift)
}

// kidAt returns the child of the inner node c that holds the element i, and the index of that element
// in the child.
func (c *chunkNode[N]) kidAt(i int) (kid, at int) {
	for i >= c.kids[kid].size {
		i -= c.kids[kid].size
		kid++
	}
	return kid, i
}

// ofKids returns the list whose root, reached at base, holds kids, nodes one level below height.
func ofKids[N any](kids []sub[N], height int, base int32) *Chunked[N] {
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return chunkedOf(kids[0].n, height-1, kids[0].d)
	}
	return chunkedOf(newInnerAt(kids, base), height, base)
}

func chunkedOf[N any](root *chunkNode[N], height int, d int32) *Chunked[N] {
	if root.size == 0 {
		return nil
	}
	return &Chunked[N]{root: root, height: height, dist: d}
}

// Join returns the list of the elements of a followed by those of b. It descends the taller of the
// two along its edge to the height of the other and copies a bounded number of nodes per level; an
// element that moves between leaves reached at different distances takes the difference as the
// shift that shift makes.
func Join[N any](a, b *Chunked[N], shift Shifter[N]) *Chunked[N] {
	switch {
	case a.Len() == 0:
		return b
	case b.Len() == 0:
		return a
	}
	x, y := sub[N]{a.root, a.dist}, sub[N]{b.root, b.dist}
	switch {
	case a.height == b.height:
		return rooted(merge(x, y, shift), a.height)
	case a.height > b.height:
		return rooted(joinRight(x, a.height, y, b.height, shift), a.height)
	default:
		return rooted(joinLeft(x, a.height, y, b.height, shift), b.height)
	}
}

// rooted returns the list whose top level, at height, holds the one or two nodes of top.
func rooted[N any](top []sub[N], height int) *Chunked[N] {
	if len(top) == 1 {
		return &Chunked[N]{root: top[0].n, height: height, dist: top[0].d}
	}
	return &Chunked[N]{root: newInnerAt(top, top[0].d), height: height + 1, dist: top[0].d}
}

// merge returns the entries of x followed by those of y, nodes of the same height, as one node when
// they fit in one and otherwise as two nodes of even fill, each above chunkMin. The nodes it
// returns are reached at the distance of x: the entries of y take the difference, and so do the
// elements of y when they are leaves.
func merge[N any](x, y sub[N], shift Shifter[N]) []sub[N] {
	if x.n.kids == nil {
		elems := append(append(make([]*N, 0, len(x.n.elems)+len(y.n.elems)), x.n.elems...), shiftSlots(y.n.elems, y.d-x.d, shift)...)
		if len(elems) <= chunkMax {
			return []sub[N]{{newLeaf(elems), x.d}}
		}
		h := evenCut(len(elems))
		return []sub[N]{{newLeaf(elems[:h:h]), x.d}, {newLeaf(elems[h:]), x.d}}
	}
	return splitKids(append(subs(x.n, x.d), subs(y.n, y.d)...), x.d)
}

// splitKids returns an inner node of kids, reached at base, or two of even fill when they are more
// than chunkMax.
func splitKids[N any](kids []sub[N], base int32) []sub[N] {
	if len(kids) <= chunkMax {
		return []sub[N]{{newInnerAt(kids, base), base}}
	}
	h := evenCut(len(kids))
	return []sub[N]{{newInnerAt(kids[:h:h], base), base}, {newInnerAt(kids[h:], base), base}}
}

// joinRight places the tree b of height hb at the right edge of the node n of height h > hb and
// returns the one or two nodes of height h that hold the result.
func joinRight[N any](n sub[N], h int, b sub[N], hb int, shift Shifter[N]) []sub[N] {
	ks := subs(n.n, n.d)
	last := len(ks) - 1
	var tail []sub[N]
	if h-1 == hb {
		if b.n.entries() >= chunkMin {
			tail = []sub[N]{ks[last], b}
		} else {
			tail = merge(ks[last], b, shift)
		}
	} else {
		tail = joinRight(ks[last], h-1, b, hb, shift)
	}
	return splitKids(append(ks[:last:last], tail...), n.d)
}

// joinLeft places the tree a of height ha at the left edge of the node n of height h > ha and
// returns the one or two nodes of height h that hold the result.
func joinLeft[N any](a sub[N], ha int, n sub[N], h int, shift Shifter[N]) []sub[N] {
	ks := subs(n.n, n.d)
	var head []sub[N]
	if h-1 == ha {
		if a.n.entries() >= chunkMin {
			head = []sub[N]{a, ks[0]}
		} else {
			head = merge(a, ks[0], shift)
		}
	} else {
		head = joinLeft(a, ha, ks[0], h-1, shift)
	}
	return splitKids(append(head, ks[1:]...), n.d)
}

// With returns the list c with x as its element i, copying the path from the root to that element
// and sharing every other node. x is reached at distance 0 from the list: a path under a distance
// d holds it as the shift by −d that shift makes. It panics if i is out of the range [0, Len()).
func (c *Chunked[N]) With(i int, x *N, shift Shifter[N]) *Chunked[N] {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	return &Chunked[N]{root: c.root.with(i, x, c.dist, shift), height: c.height, dist: c.dist}
}

func (n *chunkNode[N]) with(i int, x *N, d int32, shift Shifter[N]) *chunkNode[N] {
	if n.kids == nil {
		elems := append([]*N(nil), n.elems...)
		elems[i] = shiftSlot(x, -d, shift)
		return newLeaf(elems)
	}
	kids := append([]*chunkNode[N](nil), n.kids...)
	for j, k := range kids {
		if i < k.size {
			kids[j] = k.with(i, x, d+n.kidDist(j), shift)
			break
		}
		i -= k.size
	}
	return &chunkNode[N]{size: n.size, kids: kids, dists: n.dists}
}
