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
type Chunked[N any] struct {
	root   *chunkNode[N]
	height int // the number of inner levels: 0 when the root is a leaf
}

// chunkNode is a node of a Chunked: a leaf holds elems, an inner node kids.
type chunkNode[N any] struct {
	size  int // the number of elements below the node
	elems []*N
	kids  []*chunkNode[N]
}

func (c *chunkNode[N]) entries() int {
	if c.kids != nil {
		return len(c.kids)
	}
	return len(c.elems)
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
// per element: it fills the last leaf and starts the next when that is full. The zero value is an
// empty builder.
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

// Elem returns the element i of c, descending one node per level. It panics if i is out of the
// range [0, Len()).
func (c *Chunked[N]) Elem(i int) *N {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	n := c.root
	for n.kids != nil {
		for _, k := range n.kids {
			if i < k.size {
				n = k
				break
			}
			i -= k.size
		}
	}
	return n.elems[i]
}

// All returns the elements of c in order, in constant time per element.
func (c *Chunked[N]) All() iter.Seq2[int, *N] {
	return func(yield func(int, *N) bool) {
		if c.Len() > 0 {
			i := 0
			c.root.each(&i, yield)
		}
	}
}

func (n *chunkNode[N]) each(i *int, yield func(int, *N) bool) bool {
	if n.kids == nil {
		for _, e := range n.elems {
			if !yield(*i, e) {
				return false
			}
			*i++
		}
		return true
	}
	for _, k := range n.kids {
		if !k.each(i, yield) {
			return false
		}
	}
	return true
}

// Backward returns the elements of c from the last to the first, with the index of each, in
// constant time per element.
func (c *Chunked[N]) Backward() iter.Seq2[int, *N] {
	return func(yield func(int, *N) bool) {
		if c.Len() > 0 {
			i := c.Len() - 1
			c.root.eachBackward(&i, yield)
		}
	}
}

func (n *chunkNode[N]) eachBackward(i *int, yield func(int, *N) bool) bool {
	if n.kids == nil {
		for j := len(n.elems) - 1; j >= 0; j-- {
			if !yield(*i, n.elems[j]) {
				return false
			}
			*i--
		}
		return true
	}
	for j := len(n.kids) - 1; j >= 0; j-- {
		if !n.kids[j].eachBackward(i, yield) {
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
	path []cursorStep[N] // the inner nodes above the leaf, each with the next child to read
}

type cursorStep[N any] struct {
	kids []*chunkNode[N]
	next int
}

// Cursor returns a cursor at the first element of c.
func (c *Chunked[N]) Cursor() ElemCursor[N] {
	var cur ElemCursor[N]
	if c.Len() > 0 {
		cur.descend(c.root)
	}
	return cur
}

// descend goes down the first children from n to its first leaf.
func (cur *ElemCursor[N]) descend(n *chunkNode[N]) {
	for n.kids != nil {
		cur.path = append(cur.path, cursorStep[N]{kids: n.kids, next: 1})
		n = n.kids[0]
	}
	cur.leaf, cur.pos = n.elems, 0
}

// Next returns the next element and true, or nil and false after the last. An element can be nil.
func (cur *ElemCursor[N]) Next() (*N, bool) {
	for cur.pos >= len(cur.leaf) {
		for len(cur.path) > 0 && cur.path[len(cur.path)-1].next == len(cur.path[len(cur.path)-1].kids) {
			cur.path = cur.path[:len(cur.path)-1]
		}
		if len(cur.path) == 0 {
			return nil, false
		}
		s := &cur.path[len(cur.path)-1]
		k := s.kids[s.next]
		s.next++
		cur.descend(k)
	}
	x := cur.leaf[cur.pos]
	cur.pos++
	return x, true
}

// AppendTo appends the elements of c to dst in order.
func (c *Chunked[N]) AppendTo(dst []*N) []*N {
	for _, e := range c.All() {
		dst = append(dst, e)
	}
	return dst
}

// Split returns the list of the elements of c before i and the list of those from i. It copies
// only the nodes on the path to i and the nodes that rebalancing touches beside it. It panics if i
// is out of the range [0, Len()].
func (c *Chunked[N]) Split(i int) (*Chunked[N], *Chunked[N]) {
	if i < 0 || i > c.Len() {
		panic("valueimpl: chunked list split out of range")
	}
	if i == 0 {
		return nil, c
	}
	if i == c.Len() {
		return c, nil
	}
	return split(c.root, c.height, i)
}

func split[N any](n *chunkNode[N], height, i int) (*Chunked[N], *Chunked[N]) {
	if n.kids == nil {
		return chunkedOf(newLeaf(n.elems[:i:i]), 0), chunkedOf(newLeaf(n.elems[i:]), 0)
	}
	j := 0
	for i >= n.kids[j].size {
		i -= n.kids[j].size
		j++
	}
	var left, right *Chunked[N]
	if i > 0 {
		left, right = split(n.kids[j], height-1, i)
	} else {
		right = chunkedOf(n.kids[j], height-1)
	}
	return Join(ofKids(n.kids[:j], height), left), Join(right, ofKids(n.kids[j+1:], height))
}

// ofKids returns the list whose root holds kids, nodes one level below height.
func ofKids[N any](kids []*chunkNode[N], height int) *Chunked[N] {
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return chunkedOf(kids[0], height-1)
	}
	return chunkedOf(newInner(append([]*chunkNode[N](nil), kids...)), height)
}

func chunkedOf[N any](root *chunkNode[N], height int) *Chunked[N] {
	if root.size == 0 {
		return nil
	}
	return &Chunked[N]{root: root, height: height}
}

// Join returns the list of the elements of a followed by those of b. It descends the taller of the
// two along its edge to the height of the other and copies a bounded number of nodes per level.
func Join[N any](a, b *Chunked[N]) *Chunked[N] {
	switch {
	case a.Len() == 0:
		return b
	case b.Len() == 0:
		return a
	case a.height == b.height:
		return rooted(merge(a.root, b.root), a.height)
	case a.height > b.height:
		return rooted(joinRight(a.root, a.height, b.root, b.height), a.height)
	default:
		return rooted(joinLeft(a.root, a.height, b.root, b.height), b.height)
	}
}

// rooted returns the list whose top level, at height, holds the one or two nodes of top.
func rooted[N any](top []*chunkNode[N], height int) *Chunked[N] {
	if len(top) == 1 {
		return &Chunked[N]{root: top[0], height: height}
	}
	return &Chunked[N]{root: newInner(top), height: height + 1}
}

// merge returns the entries of x followed by those of y, nodes of the same height, as one node when
// they fit in one and otherwise as two nodes of even fill, each above chunkMin.
func merge[N any](x, y *chunkNode[N]) []*chunkNode[N] {
	if x.kids == nil {
		elems := append(append(make([]*N, 0, len(x.elems)+len(y.elems)), x.elems...), y.elems...)
		if len(elems) <= chunkMax {
			return []*chunkNode[N]{newLeaf(elems)}
		}
		h := evenCut(len(elems))
		return []*chunkNode[N]{newLeaf(elems[:h:h]), newLeaf(elems[h:])}
	}
	kids := append(append(make([]*chunkNode[N], 0, len(x.kids)+len(y.kids)), x.kids...), y.kids...)
	return splitKids(kids)
}

// splitKids returns an inner node of kids, or two of even fill when they are more than chunkMax.
func splitKids[N any](kids []*chunkNode[N]) []*chunkNode[N] {
	if len(kids) <= chunkMax {
		return []*chunkNode[N]{newInner(kids)}
	}
	h := evenCut(len(kids))
	return []*chunkNode[N]{newInner(kids[:h:h]), newInner(kids[h:])}
}

// joinRight places the tree b of height hb at the right edge of the node n of height h > hb and
// returns the one or two nodes of height h that hold the result.
func joinRight[N any](n *chunkNode[N], h int, b *chunkNode[N], hb int) []*chunkNode[N] {
	last := len(n.kids) - 1
	var tail []*chunkNode[N]
	if h-1 == hb {
		if b.entries() >= chunkMin {
			tail = []*chunkNode[N]{n.kids[last], b}
		} else {
			tail = merge(n.kids[last], b)
		}
	} else {
		tail = joinRight(n.kids[last], h-1, b, hb)
	}
	kids := append(append(make([]*chunkNode[N], 0, last+len(tail)), n.kids[:last]...), tail...)
	return splitKids(kids)
}

// joinLeft places the tree a of height ha at the left edge of the node n of height h > ha and
// returns the one or two nodes of height h that hold the result.
func joinLeft[N any](a *chunkNode[N], ha int, n *chunkNode[N], h int) []*chunkNode[N] {
	var head []*chunkNode[N]
	if h-1 == ha {
		if a.entries() >= chunkMin {
			head = []*chunkNode[N]{a, n.kids[0]}
		} else {
			head = merge(a, n.kids[0])
		}
	} else {
		head = joinLeft(a, ha, n.kids[0], h-1)
	}
	kids := append(append(make([]*chunkNode[N], 0, len(head)+len(n.kids)-1), head...), n.kids[1:]...)
	return splitKids(kids)
}

// With returns the list c with x as its element i, copying the path from the root to that element
// and sharing every other node. It panics if i is out of the range [0, Len()).
func (c *Chunked[N]) With(i int, x *N) *Chunked[N] {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	return &Chunked[N]{root: c.root.with(i, x), height: c.height}
}

func (n *chunkNode[N]) with(i int, x *N) *chunkNode[N] {
	if n.kids == nil {
		elems := append([]*N(nil), n.elems...)
		elems[i] = x
		return newLeaf(elems)
	}
	kids := append([]*chunkNode[N](nil), n.kids...)
	for j, k := range kids {
		if i < k.size {
			kids[j] = k.with(i, x)
			break
		}
		i -= k.size
	}
	return &chunkNode[N]{size: n.size, kids: kids}
}
