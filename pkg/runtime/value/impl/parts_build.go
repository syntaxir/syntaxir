//go:build !sxir_reference_flat_document_runs

package valueimpl

// PartsFull is the number of elements, those of two leaves, at which a PartsBuilder cuts one.
const PartsFull = 2 * chunkMax

// PartsBuilder gathers the elements of a run in order and builds their Parts. It cuts the leaves while the
// elements are added, so that no step copies more than a bounded number of elements for each level of
// the tree: a level that holds 2*chunkMax entries, the elements being the lowest, gives the first chunkMax of
// them to a node, which it adds to the level above, before it takes another. What stays in a level then
// fills a node in Finish, so every node has the fill of chunk.go. The zero value holds no element.
type PartsBuilder[E PartElem[E, X], X comparable] struct {
	// Last is the elements after those of the leaves that were cut. The caller appends each element to
	// it, which takes no call for an element, and calls Cut before that when Last holds PartsFull.
	Last []E
	cut  *partsCut[E, X]
}

// partsCut is the nodes that a PartsBuilder has cut.
type partsCut[E PartElem[E, X], X comparable] struct {
	count  int                 // the number of elements below them
	levels [][]partEntry[E, X] // the nodes of each height that no node above holds
}

// Cut puts the first chunkMax elements of Last in a leaf.
func (b *PartsBuilder[E, X]) Cut() {
	if b.cut == nil {
		b.cut = new(partsCut[E, X])
	}
	b.cut.count += chunkMax
	b.cut.add(0, leafEntry[E, X](append([]E(nil), b.Last[:chunkMax]...)))
	n := copy(b.Last, b.Last[chunkMax:])
	clear(b.Last[n:])
	b.Last = b.Last[:n]
}

// add adds the node e of the height h after those of that height.
func (c *partsCut[E, X]) add(h int, e partEntry[E, X]) {
	if h == len(c.levels) {
		c.levels = append(c.levels, nil)
	}
	level := c.levels[h]
	if len(level) == 2*chunkMax {
		c.add(h+1, innerEntry(append([]partEntry[E, X](nil), level[:chunkMax]...)))
		level = level[:copy(level, level[chunkMax:])]
	}
	c.levels[h] = append(level, e)
}

// Len returns the number of elements that b holds.
func (b *PartsBuilder[E, X]) Len() int {
	if b.cut != nil {
		return b.cut.count + len(b.Last)
	}
	return len(b.Last)
}

// Leaf returns the elements that b holds when one leaf holds them, and false when they are more. They are
// valid until b changes.
func (b *PartsBuilder[E, X]) Leaf() ([]E, bool) {
	if b.Len() > chunkMax {
		return nil, false
	}
	return b.Last, true
}

// Finish returns the tree of the elements that b holds, which b keeps until Reset. It copies the
// elements that no leaf holds yet and at most 2*chunkMax+3 entries for each level.
func (b *PartsBuilder[E, X]) Finish() Parts[E, X] {
	if b.cut == nil {
		return NewParts[E, X](b.Last)
	}
	return partsOver(leavesOf[E, X](b.Last), b.cut.levels)
}

// Reset empties b, whose storage for the elements stays for the next ones. The caller clears Last before, so
// that the storage refers to nothing.
func (b *PartsBuilder[E, X]) Reset() { b.Last, b.cut = b.Last[:0], nil }
