package valueimpl

// Seq reads the elements of a list or a tuple value as the slot that holds it reaches the value, or
// the elements of a value that an action makes, without a slice of them: a read of one element
// and the number of elements are constant work, whatever the length, also for a value under a
// shift (record 082, Action Values). It is the representation of the handle that the operation
// seq.items returns in the node library (internal/ir/code/action) and that the operations on
// elements take.
//
// A Seq holds the flat elements of the value with the distance of the slot that reached it, or the
// tree of a chunked list with that distance, and Ref returns an element as its slot holds it with
// the distance at which the reader reads it: the reader places the shift (Shift) only for the
// element it reads, so that reading k elements makes at most k shift objects and no slice. An
// element of a chunked list is found by descending the tree once for each leaf of consecutive
// reads, forward or backward, so that a pass over the list is constant work per element and a
// read at an index takes time logarithmic in the length.
//
// The zero Seq holds no elements. A Seq is a value that is copied freely; the copies of a Seq of a
// chunked list share the leaf of the last read, which is a cache only.
type Seq struct {
	flat []*Node
	d    int32
	c    *seqLeaf
}

// seqLeaf is the tree of a chunked list that a Seq reads and the leaf of the last read.
type seqLeaf struct {
	list *Chunked[Node]
	d    int32   // the distance of the slot that reached the list
	leaf []*Node // the elements of the leaf of the last read, from the element first
	// first is the index of leaf[0], and ld the distance at which its elements are read: d plus
	// the distances on the path to the leaf.
	first int
	ld    int32
}

// SeqOf returns the Seq of elems, the elements of a value being made, which are read at the
// distance 0. It does not copy elems.
func SeqOf(elems []*Node) Seq { return Seq{flat: elems} }

// ElemsOf returns the Seq of the elements of the node that the slot value x denotes, read at the
// distance of the slot: none for nil and for a node that holds no elements. It is constant work.
func ElemsOf(x *Node) Seq {
	t, d := Follow(x, 0)
	if t == nil {
		return Seq{}
	}
	if c := t.d.Chunked(); c != nil {
		return chunkedSeq(c, d)
	}
	return Seq{flat: t.d.flat(), d: d}
}

//go:noinline
func chunkedSeq(c *Chunked[Node], d int32) Seq {
	return Seq{d: d, c: &seqLeaf{list: c, d: d}}
}

// Len returns the number of the elements of s.
func (s Seq) Len() int {
	if s.c != nil {
		return s.c.list.Len()
	}
	return len(s.flat)
}

// Ref returns the element i of s as its slot holds it, which can be nil or a shift object, and the
// distance at which it is read, which is added to every range of the value the slot holds. It
// panics if i is out of the range [0, Len()).
func (s Seq) Ref(i int) (*Node, int32) {
	if s.c != nil {
		return s.c.ref(i)
	}
	return s.flat[i], s.d
}

func (c *seqLeaf) ref(i int) (*Node, int32) {
	if j := i - c.first; j >= 0 && j < len(c.leaf) {
		return c.leaf[j], c.ld
	}
	leaf, first, d := c.list.Leaf(i)
	c.leaf, c.first, c.ld = leaf, first, c.d+d
	return leaf[i-first], c.ld
}

// Slice returns the elements of s as the slice they are in and true when they read as they are: the
// flat elements of a value at the distance 0. It returns nil and false otherwise.
func (s Seq) Slice() ([]*Node, bool) {
	if s.c != nil || s.d != 0 {
		return nil, false
	}
	return s.flat, true
}

// Flat returns the elements of s, the Seq of a value being made (SeqOf), as the slice they are in.
// It panics for the elements of a chunked list or of a value under a distance, which no slice
// holds as they read.
func (s Seq) Flat() []*Node {
	if s.c != nil || s.d != 0 {
		panic("valueimpl: Flat of the elements of a chunked list or of a value under a distance")
	}
	return s.flat
}

// Leaf returns the elements of the leaf of c that holds the element i, the index of the first of
// them in c, and the distance of the path to the leaf, descending one node per level. It panics if
// i is out of the range [0, Len()).
func (c *Chunked[N]) Leaf(i int) ([]*N, int, int32) {
	if i < 0 || i >= c.Len() {
		panic("valueimpl: chunked list index out of range")
	}
	n, d, first := c.root, c.dist, 0
	for n.kids != nil {
		for j, k := range n.kids {
			if i-first < k.size {
				d += n.kidDist(j)
				n = k
				break
			}
			first += k.size
		}
	}
	return n.elems, first, d
}
