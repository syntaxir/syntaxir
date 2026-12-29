package valueimpl

import (
	"iter"
	"unsafe"
)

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
//
// S is the type of a slot, a pointer or an interface, whose zero value is an element that is absent.
// The leaves hold the slots themselves, each in an array of its own size, so a list keeps alive its
// own elements and no other element of the lists it was built from.
type Chunked[S comparable] struct {
	root   *chunkNode[S]
	height int   // the number of inner levels: 0 when the root is a leaf
	dist   int32 // the distance of the root
}

// chunkNode is a node of a Chunked: a leaf holds elems, an inner node kids, each reached at the
// distance of dists, which is nil when every one is 0.
type chunkNode[S comparable] struct {
	size  int // the number of elements below the node
	elems []S
	kids  []*chunkNode[S]
	dists []int32
}

// Ref is an element of a list as a reader reaches it: the slot's value and the distance of its
// path, which is added to every range of the value.
type Ref[S comparable] struct {
	Node S
	Dist int32
}

// A Shifter returns the value x of a slot with every range increased by d, in the normal form of
// shifts: a shift of the stored node that x holds or is. x is not the zero slot and d is not 0.
type Shifter[S comparable] func(x S, d int32) S

func (c *chunkNode[S]) entries() int {
	if c.kids != nil {
		return len(c.kids)
	}
	return len(c.elems)
}

// kidDist returns the distance of the entry j of the inner node c.
func (c *chunkNode[S]) kidDist(j int) int32 {
	if c.dists == nil {
		return 0
	}
	return c.dists[j]
}

// sub is a node reached at an absolute distance d, which the algorithms below carry so that the
// entries of the nodes they build take the differences.
type sub[S comparable] struct {
	n *chunkNode[S]
	d int32
}

// subs returns the children of the inner node n, reached at d, at their absolute distances.
func subs[S comparable](n *chunkNode[S], d int32) []sub[S] {
	out := make([]sub[S], len(n.kids))
	for j, k := range n.kids {
		out[j] = sub[S]{k, d + n.kidDist(j)}
	}
	return out
}

// Made counts chunk nodes, those that a split, a join or a constructor creates or that a list holds
// (Unseen), and their entries: the memory a list takes in its own size model is that of its entries.
type Made struct {
	Nodes   int    // the nodes
	Entries int    // the entries of the nodes: elements of leaves, children of inner nodes
	Bytes   uint64 // the size of the entries: a slot for each element, a pointer for each child
}

// add adds one node of n entries to made, when made is not nil: a leaf of slots or, if leaf is false,
// an inner node.
func add[S comparable](made *Made, n int, leaf bool) {
	if made == nil {
		return
	}
	size := unsafe.Sizeof((*chunkNode[S])(nil))
	if leaf {
		var slot S
		size = unsafe.Sizeof(slot)
	}
	made.Nodes++
	made.Entries += n
	made.Bytes += uint64(n) * uint64(size)
}

// newLeaf returns a leaf of the elements a followed by b, copied to an array of its own: a leaf that
// shared the array of another would keep that one's elements alive.
func newLeaf[S comparable](made *Made, a, b []S) *chunkNode[S] {
	n := len(a) + len(b)
	add[S](made, n, true)
	return &chunkNode[S]{size: n, elems: append(append(make([]S, 0, n), a...), b...)}
}

func newInner[S comparable](kids []*chunkNode[S]) *chunkNode[S] {
	n := &chunkNode[S]{kids: kids}
	for _, k := range kids {
		n.size += k.size
	}
	return n
}

// newInnerAt returns the inner node, reached at base, of the nodes kids at their absolute distances.
func newInnerAt[S comparable](made *Made, kids []sub[S], base int32) *chunkNode[S] {
	add[S](made, len(kids), false)
	n := &chunkNode[S]{kids: make([]*chunkNode[S], len(kids))}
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
func NewChunked[S comparable](elems []S) *Chunked[S] { return newChunked(nil, elems) }

// NewChunkedCounted is NewChunked, and also returns the chunk nodes that it creates.
func NewChunkedCounted[S comparable](elems []S) (*Chunked[S], Made) {
	var made Made
	return newChunked(&made, elems), made
}

func newChunked[S comparable](made *Made, elems []S) *Chunked[S] {
	if len(elems) == 0 {
		return nil
	}
	level := make([]*chunkNode[S], 0, (len(elems)+chunkMax-1)/chunkMax)
	for _, part := range evenParts(len(elems)) {
		level = append(level, newLeaf(made, elems[part[0]:part[1]], nil))
	}
	height := 0
	for len(level) > 1 {
		next := make([]*chunkNode[S], 0, (len(level)+chunkMax-1)/chunkMax)
		for _, part := range evenParts(len(level)) {
			kids := append([]*chunkNode[S](nil), level[part[0]:part[1]]...)
			add[S](made, len(kids), false)
			next = append(next, newInner(kids))
		}
		level, height = next, height+1
	}
	return &Chunked[S]{root: level[0], height: height}
}

// Unseen counts the chunk nodes of c that seen does not have, and adds them to seen.
// The whole list counts, prefix included: the nodes that the list holds are its memory, whatever the
// elements it is read from. A node counts once for all the lists that share it, so the total of a set
// of lists is the entries of the union of their nodes, whatever the order they are counted in.
func (c *Chunked[S]) Unseen(seen map[any]struct{}) Made {
	var made Made
	if c.Len() > 0 {
		unseen(&made, c.root, seen)
	}
	return made
}

// unseen adds the node n and the nodes below it that seen does not have to made, and adds them to seen.
// A node that seen has is shared with a list counted before, and so are the nodes below it.
func unseen[S comparable](made *Made, n *chunkNode[S], seen map[any]struct{}) {
	if _, met := seen[n]; met {
		return
	}
	seen[n] = struct{}{}
	add[S](made, n.entries(), n.kids == nil)
	for _, kid := range n.kids {
		unseen(made, kid, seen)
	}
}

// Shifted returns the list c with every range of its elements increased by d. It shares every node
// of c and is constant work.
func (c *Chunked[S]) Shifted(d int32) *Chunked[S] {
	if c.Len() == 0 || d == 0 {
		return c
	}
	return &Chunked[S]{root: c.root, height: c.height, dist: c.dist + d}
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

// Len returns the number of elements of c.
func (c *Chunked[S]) Len() int {
	if c == nil || c.root == nil {
		return 0
	}
	return c.root.size
}

// Elem returns the element i of c and the distance of its path, descending one node per level. It
// panics if i is out of the range [0, Len()).
func (c *Chunked[S]) Elem(i int) (S, int32) {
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
func (c *Chunked[S]) All() iter.Seq2[int, Ref[S]] {
	return func(yield func(int, Ref[S]) bool) {
		if c.Len() > 0 {
			i := 0
			c.root.each(&i, c.dist, yield)
		}
	}
}

func (n *chunkNode[S]) each(i *int, d int32, yield func(int, Ref[S]) bool) bool {
	if n.kids == nil {
		for _, e := range n.elems {
			if !yield(*i, Ref[S]{e, d}) {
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
func (c *Chunked[S]) Backward() iter.Seq2[int, Ref[S]] {
	return func(yield func(int, Ref[S]) bool) {
		if c.Len() > 0 {
			i := c.Len() - 1
			c.root.eachBackward(&i, c.dist, yield)
		}
	}
}

func (n *chunkNode[S]) eachBackward(i *int, d int32, yield func(int, Ref[S]) bool) bool {
	if n.kids == nil {
		for j := len(n.elems) - 1; j >= 0; j-- {
			if !yield(*i, Ref[S]{n.elems[j], d}) {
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

// fingerPath is the most nodes on a path of a list from the root to a leaf. A list holds at most 2^32-1 elements
// (spec/runtime/parsing.md#limits), and one with h inner levels at least 2·chunkMin^h, so h is at most 7.
const fingerPath = 8

// Finger reads the elements of a list by index without materializing them. It keeps the path from
// the root to the leaf of the element it read last, so a read of an element of that leaf takes
// constant time, a read that goes up and down the path from there takes time proportional to the
// nodes it passes, and any read takes O(height) nodes. A reader that takes the elements in order,
// either way, therefore takes amortized constant time per element; a reader that takes one element
// takes O(height). The finger holds the path itself, so that making one allocates nothing. The zero
// value reads no elements.
type Finger[S comparable] struct {
	c    *Chunked[S]
	path [fingerPath]fingerStep[S] // path[:k] are the nodes from the root to the leaf of the last read
	k    int
	// Steps, if not nil, counts the nodes that the reads enter. It is for tests of the bounds.
	Steps *int
}

type fingerStep[S comparable] struct {
	n     *chunkNode[S]
	start uint32 // the index of the first element below n
	d     int32  // the distance of n
}

// Finger returns a finger on c that has read nothing yet.
func (c *Chunked[S]) Finger() Finger[S] { return Finger[S]{c: c} }

// Len returns the number of elements of the list of f.
func (f *Finger[S]) Len() int { return f.c.Len() }

// At returns the element i and the distance of its path, as Elem does. It panics if i is out of the
// range [0, Len()).
func (f *Finger[S]) At(i int) (S, int32) {
	if f.k > 0 {
		s := &f.path[f.k-1]
		if j := uint(i) - uint(s.start); j < uint(len(s.n.elems)) {
			return s.n.elems[j], s.d
		}
	}
	return f.seek(i)
}

// seek is At for an element outside the leaf of the last read.
func (f *Finger[S]) seek(i int) (S, int32) {
	if i < 0 || i >= f.c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	// Go up to the lowest node of the path that holds i, or start at the root.
	k := f.k
	for k > 0 && (i < int(f.path[k-1].start) || i >= int(f.path[k-1].start)+f.path[k-1].n.size) {
		k--
	}
	if k == 0 {
		f.path[0] = fingerStep[S]{n: f.c.root, d: f.c.dist}
		k = 1
		f.step()
	}
	s := f.path[k-1]
	for s.n.kids != nil {
		start := int(s.start)
		for j, kid := range s.n.kids {
			if i < start+kid.size {
				s = fingerStep[S]{n: kid, start: uint32(start), d: s.d + s.n.kidDist(j)}
				break
			}
			start += kid.size
			f.step()
		}
		f.path[k] = s
		k++
		f.step()
	}
	f.k = k
	return s.n.elems[i-int(s.start)], s.d
}

func (f *Finger[S]) step() {
	if f.Steps != nil {
		*f.Steps++
	}
}

// ElemCursor reads the elements of a list in order, one call at a time, in constant time per
// element: the pull form of All, for a reader that walks a list while it does other work between
// elements or walks two lists in step, without the coroutine switch of a pulled iterator. The zero
// value reads no elements.
type ElemCursor[S comparable] struct {
	leaf []S // the elements of the leaf being read, from pos
	pos  int
	dist int32           // the distance of the leaf
	path []cursorStep[S] // the inner nodes above the leaf, each with the next child to read
}

type cursorStep[S comparable] struct {
	n    *chunkNode[S]
	d    int32 // the distance of n
	next int
}

// Cursor returns a cursor at the first element of c.
func (c *Chunked[S]) Cursor() ElemCursor[S] {
	var cur ElemCursor[S]
	if c.Len() > 0 {
		cur.descend(c.root, c.dist)
	}
	return cur
}

// descend goes down the first children from n, reached at d, to its first leaf.
func (cur *ElemCursor[S]) descend(n *chunkNode[S], d int32) {
	for n.kids != nil {
		cur.path = append(cur.path, cursorStep[S]{n: n, d: d, next: 1})
		d += n.kidDist(0)
		n = n.kids[0]
	}
	cur.leaf, cur.pos, cur.dist = n.elems, 0, d
}

// Next returns the next element, the distance of its path and true, or the zero slot, 0 and false after
// the last. An element can be the zero slot.
func (cur *ElemCursor[S]) Next() (S, int32, bool) {
	for cur.pos >= len(cur.leaf) {
		for len(cur.path) > 0 && cur.path[len(cur.path)-1].next == len(cur.path[len(cur.path)-1].n.kids) {
			cur.path = cur.path[:len(cur.path)-1]
		}
		if len(cur.path) == 0 {
			var none S
			return none, 0, false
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
func (c *Chunked[S]) AppendTo(dst []S, shift Shifter[S]) []S {
	for _, r := range c.All() {
		dst = append(dst, shiftSlot(r.Node, r.Dist, shift))
	}
	return dst
}

// AppendToAt is AppendTo for c reached at the distance dist: every element is the shift that shift
// makes of it under dist plus the distance of its path, the elements under no distance of their
// own included.
func (c *Chunked[S]) AppendToAt(dst []S, dist int32, shift Shifter[S]) []S {
	for _, r := range c.All() {
		dst = append(dst, shift(r.Node, r.Dist+dist))
	}
	return dst
}

// shiftSlot returns the value of a slot that holds x with every range increased by d.
func shiftSlot[S comparable](x S, d int32, shift Shifter[S]) S {
	var none S
	if x == none || d == 0 {
		return x
	}
	return shift(x, d)
}

// shiftSlots returns elems with every range increased by d: elems itself when d is 0.
func shiftSlots[S comparable](elems []S, d int32, shift Shifter[S]) []S {
	if d == 0 {
		return elems
	}
	out := make([]S, len(elems))
	for i, e := range elems {
		out[i] = shiftSlot(e, d, shift)
	}
	return out
}

// Split returns the list of the elements of c before i and the list of those from i. It creates
// O(height) nodes and shares every other node.
func (c *Chunked[S]) Split(i int, shift Shifter[S]) (*Chunked[S], *Chunked[S]) {
	l, r, _ := c.SplitCounted(i, shift)
	return l, r
}

// SplitCounted is Split, and also returns the number of chunk nodes that it creates: each of them is
// a node of one of the two results, and there are at most 4h+2 of them for a list of height h.
func (c *Chunked[S]) SplitCounted(i int, shift Shifter[S]) (*Chunked[S], *Chunked[S], Made) {
	c.checkCut(i)
	switch i {
	case 0:
		return nil, c, Made{}
	case c.Len():
		return c, nil, Made{}
	}
	var made Made
	path, left, right, b := c.cut(i)
	left.settle(&made, b)
	right.settle(&made, b)
	for t := b + 1; t <= c.height; t++ {
		st := path[c.height-t]
		left.addBefore(&made, st.ks[:st.j:st.j], t, shift)
		right.addAfter(&made, st.ks[st.j+1:], t, shift)
	}
	return left.list(&made), right.list(&made), made
}

// SuffixCounted returns the list of the elements of c from i, the right result of SplitCounted, and the
// number of chunk nodes that it creates: each of them is a node of the result, and there are at most
// 2h+1 of them for a list of height h. It builds nothing for the elements before i.
func (c *Chunked[S]) SuffixCounted(i int, shift Shifter[S]) (*Chunked[S], Made) {
	c.checkCut(i)
	switch i {
	case 0:
		return c, Made{}
	case c.Len():
		return nil, Made{}
	}
	var made Made
	path, _, right, b := c.cut(i)
	right.settle(&made, b)
	for t := b + 1; t <= c.height; t++ {
		st := path[c.height-t]
		right.addAfter(&made, st.ks[st.j+1:], t, shift)
	}
	return right.list(&made), made
}

// checkCut panics if c has no cut at i.
func (c *Chunked[S]) checkCut(i int) {
	if i < 0 || i > c.Len() {
		panic("valueimpl: chunked list split out of range")
	}
}

// cutStep is one inner node on the path of a cut.
type cutStep[S comparable] struct {
	ks []sub[S] // the entries of the node at their absolute distances
	j  int      // the entry the path takes
}

// cut descends to the cut of c at i, 0 < i < c.Len(), and returns the nodes of its path from the root, and
// the forests of the two sides at the height b where the path ends.
//
// It descends one path to the deepest level where the cut falls inside a node: a leaf or an inner
// node whose cut falls between two children. Each side then carries a forest: a nonempty sequence of
// items of one height, all valid non-root nodes, or at height -1 the elements of one leaf. Going up,
// each level adds the path node's entries on that side, which are of the height below. When the
// forest has that height, its items and the entries are concatenated; when it is shorter, the forest
// merges into the adjacent entry along its edge, copying that edge. A forest of 16 or more items is
// wrapped at once into one node of the next height, so an underfull carry is never built as a node:
// it is carried as its items, which are valid nodes, until a sibling of the right height takes them.
func (c *Chunked[S]) cut(i int) (path []cutStep[S], left, right forest[S], b int) {
	path = make([]cutStep[S], 0, c.height)
	s, h := sub[S]{c.root, c.dist}, c.height
	for {
		if s.n.kids == nil {
			left = forest[S]{f: -1, elems: s.n.elems[:i:i], d: s.d}
			right = forest[S]{f: -1, elems: s.n.elems[i:], d: s.d}
			return path, left, right, h
		}
		ks := subs(s.n, s.d)
		j := 0
		for i >= ks[j].n.size {
			i -= ks[j].n.size
			j++
		}
		if i == 0 { // the cut is between the entries j-1 and j, and j >= 1
			left = forest[S]{f: h - 1, items: ks[:j:j]}
			right = forest[S]{f: h - 1, items: ks[j:]}
			return path, left, right, h
		}
		path = append(path, cutStep[S]{ks, j})
		s, h = ks[j], h-1
	}
}

// forest is the carry of one side of a split: items of height f, or at f = -1 the elements elems of
// one leaf, reached at d.
type forest[S comparable] struct {
	f     int
	elems []S
	d     int32
	items []sub[S]
}

func (F *forest[S]) count() int {
	if F.f < 0 {
		return len(F.elems)
	}
	return len(F.items)
}

// settle wraps a forest of chunkMin or more items, of height t-1, into one node of height t.
func (F *forest[S]) settle(made *Made, t int) {
	if F.f != t-1 {
		panic("settle: forest not at t-1")
	}
	n := F.count()
	if n < chunkMin {
		return
	}
	if n > chunkMax {
		panic("settle: forest overflows one node")
	}
	if F.f < 0 {
		F.items = []sub[S]{{newLeaf(made, F.elems, nil), F.d}}
		F.elems = nil
	} else {
		F.items = []sub[S]{{newInnerAt(made, F.items, F.items[0].d), F.items[0].d}}
	}
	F.f = t
}

// addBefore puts the entries L of height t-1 before the forest: the left side at level t.
func (F *forest[S]) addBefore(made *Made, L []sub[S], t int, shift Shifter[S]) {
	if len(L) == 0 {
		return
	}
	var items []sub[S]
	if F.f == t-1 {
		items = append(append(make([]sub[S], 0, len(L)+len(F.items)), L...), F.items...)
	} else {
		last := len(L) - 1
		tops := mergeRight(made, L[last], t-1, F, shift)
		items = append(append(make([]sub[S], 0, last+2), L[:last]...), tops...)
	}
	*F = forest[S]{f: t - 1, items: items}
	F.settle(made, t)
}

// addAfter puts the entries R of height t-1 after the forest: the right side at level t.
func (F *forest[S]) addAfter(made *Made, R []sub[S], t int, shift Shifter[S]) {
	if len(R) == 0 {
		return
	}
	var items []sub[S]
	if F.f == t-1 {
		items = append(append(make([]sub[S], 0, len(R)+len(F.items)), F.items...), R...)
	} else {
		heads := mergeLeft(made, R[0], t-1, F, shift)
		items = append(append(make([]sub[S], 0, len(R)+1), heads...), R[1:]...)
	}
	*F = forest[S]{f: t - 1, items: items}
	F.settle(made, t)
}

// mergeRight appends the forest F to the node x of height h > F.f, along its right edge, and returns
// the one or two nodes of height h that hold the result.
func mergeRight[S comparable](made *Made, x sub[S], h int, F *forest[S], shift Shifter[S]) []sub[S] {
	if h == F.f+1 {
		if F.f < 0 {
			return leaves(made, x.n.elems, shiftSlots(F.elems, F.d-x.d, shift), x.d)
		}
		return splitKids(made, append(subs(x.n, x.d), F.items...), x.d)
	}
	ks := subs(x.n, x.d)
	last := len(ks) - 1
	tail := mergeRight(made, ks[last], h-1, F, shift)
	return splitKids(made, append(ks[:last:last], tail...), x.d)
}

// mergeLeft prepends the forest F to the node y of height h > F.f, along its left edge.
func mergeLeft[S comparable](made *Made, y sub[S], h int, F *forest[S], shift Shifter[S]) []sub[S] {
	if h == F.f+1 {
		if F.f < 0 {
			return leaves(made, shiftSlots(F.elems, F.d-y.d, shift), y.n.elems, y.d)
		}
		return splitKids(made, append(append([]sub[S](nil), F.items...), subs(y.n, y.d)...), y.d)
	}
	ks := subs(y.n, y.d)
	head := mergeLeft(made, ks[0], h-1, F, shift)
	return splitKids(made, append(head, ks[1:]...), y.d)
}

// leaves returns a leaf of the elements a followed by b, reached at d, or two of even fill when they are
// more than chunkMax.
func leaves[S comparable](made *Made, a, b []S, d int32) []sub[S] {
	n := len(a) + len(b)
	if n <= chunkMax {
		return []sub[S]{{newLeaf(made, a, b), d}}
	}
	h := (n + 1) / 2
	if h <= len(a) {
		return []sub[S]{{newLeaf(made, a[:h], nil), d}, {newLeaf(made, a[h:], b), d}}
	}
	h -= len(a)
	return []sub[S]{{newLeaf(made, a, b[:h]), d}, {newLeaf(made, b[h:], nil), d}}
}

// list returns the list the forest makes: its one item, or a root over its items.
func (F *forest[S]) list(made *Made) *Chunked[S] {
	if F.f < 0 {
		return chunkedOf(newLeaf(made, F.elems, nil), 0, F.d)
	}
	if len(F.items) == 1 {
		return chunkedOf(F.items[0].n, F.f, F.items[0].d)
	}
	base := F.items[0].d
	return chunkedOf(newInnerAt(made, F.items, base), F.f+1, base)
}

func chunkedOf[S comparable](root *chunkNode[S], height int, d int32) *Chunked[S] {
	return &Chunked[S]{root: root, height: height, dist: d}
}

// Join returns the list of the elements of a followed by those of b. It descends the taller of the
// two along its edge to the height of the other, and shares every node off that edge.
func Join[S comparable](a, b *Chunked[S], shift Shifter[S]) *Chunked[S] {
	j, _ := JoinCounted(a, b, shift)
	return j
}

// JoinCounted is Join, and also returns the number of chunk nodes that it creates: each of them is a
// node of its result.
func JoinCounted[S comparable](a, b *Chunked[S], shift Shifter[S]) (*Chunked[S], Made) {
	var made Made
	return join(&made, a, b, shift), made
}

func join[S comparable](made *Made, a, b *Chunked[S], shift Shifter[S]) *Chunked[S] {
	switch {
	case a.Len() == 0:
		return b
	case b.Len() == 0:
		return a
	}
	x, y := sub[S]{a.root, a.dist}, sub[S]{b.root, b.dist}
	switch {
	case a.height == b.height:
		return rooted(made, merge(made, x, y, shift), a.height)
	case a.height > b.height:
		return rooted(made, joinRight(made, x, a.height, y, b.height, shift), a.height)
	default:
		return rooted(made, joinLeft(made, x, a.height, y, b.height, shift), b.height)
	}
}

// rooted returns the list whose top level, at height, holds the one or two nodes of top.
func rooted[S comparable](made *Made, top []sub[S], height int) *Chunked[S] {
	if len(top) == 1 {
		return &Chunked[S]{root: top[0].n, height: height, dist: top[0].d}
	}
	return &Chunked[S]{root: newInnerAt(made, top, top[0].d), height: height + 1, dist: top[0].d}
}

// merge returns the entries of x followed by those of y, nodes of the same height, as one node when
// they fit in one and otherwise as two nodes of even fill, each above chunkMin. The nodes it
// returns are reached at the distance of x: the entries of y take the difference, and so do the
// elements of y when they are leaves.
func merge[S comparable](made *Made, x, y sub[S], shift Shifter[S]) []sub[S] {
	if x.n.kids == nil {
		return leaves(made, x.n.elems, shiftSlots(y.n.elems, y.d-x.d, shift), x.d)
	}
	return splitKids(made, append(subs(x.n, x.d), subs(y.n, y.d)...), x.d)
}

// splitKids returns an inner node of kids, reached at base, or two of even fill when they are more
// than chunkMax.
func splitKids[S comparable](made *Made, kids []sub[S], base int32) []sub[S] {
	if len(kids) <= chunkMax {
		return []sub[S]{{newInnerAt(made, kids, base), base}}
	}
	h := (len(kids) + 1) / 2
	return []sub[S]{{newInnerAt(made, kids[:h:h], base), base}, {newInnerAt(made, kids[h:], base), base}}
}

// joinRight places the tree b of height hb at the right edge of the node n of height h > hb and
// returns the one or two nodes of height h that hold the result.
func joinRight[S comparable](made *Made, n sub[S], h int, b sub[S], hb int, shift Shifter[S]) []sub[S] {
	ks := subs(n.n, n.d)
	last := len(ks) - 1
	var tail []sub[S]
	if h-1 == hb {
		if b.n.entries() >= chunkMin {
			tail = []sub[S]{ks[last], b}
		} else {
			tail = merge(made, ks[last], b, shift)
		}
	} else {
		tail = joinRight(made, ks[last], h-1, b, hb, shift)
	}
	return splitKids(made, append(ks[:last:last], tail...), n.d)
}

// joinLeft places the tree a of height ha at the left edge of the node n of height h > ha and
// returns the one or two nodes of height h that hold the result.
func joinLeft[S comparable](made *Made, a sub[S], ha int, n sub[S], h int, shift Shifter[S]) []sub[S] {
	ks := subs(n.n, n.d)
	var head []sub[S]
	if h-1 == ha {
		if a.n.entries() >= chunkMin {
			head = []sub[S]{a, ks[0]}
		} else {
			head = merge(made, a, ks[0], shift)
		}
	} else {
		head = joinLeft(made, a, ha, ks[0], h-1, shift)
	}
	return splitKids(made, append(head, ks[1:]...), n.d)
}

// With returns the list c with x as its element i, copying the path from the root to that element
// and sharing every other node. x is reached at distance 0 from the list: a path under a distance
// d holds it as the shift by −d that shift makes. It panics if i is out of the range [0, Len()).
func (c *Chunked[S]) With(i int, x S, shift Shifter[S]) *Chunked[S] {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	return &Chunked[S]{root: c.root.with(i, x, c.dist, shift), height: c.height, dist: c.dist}
}

func (n *chunkNode[S]) with(i int, x S, d int32, shift Shifter[S]) *chunkNode[S] {
	if n.kids == nil {
		leaf := newLeaf(nil, n.elems, nil)
		leaf.elems[i] = shiftSlot(x, -d, shift)
		return leaf
	}
	kids := append([]*chunkNode[S](nil), n.kids...)
	for j, k := range kids {
		if i < k.size {
			kids[j] = k.with(i, x, d+n.kidDist(j), shift)
			break
		}
		i -= k.size
	}
	return &chunkNode[S]{size: n.size, kids: kids, dists: n.dists}
}
