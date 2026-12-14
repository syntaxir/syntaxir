package libgo

import "unsafe"

// editIndex is the composed shift index of the edit log of a Document (see "Reuse" in
// spec/runtime/documents.md): what a lookup needs of the edits that a memo entry does not account for,
// so that it applies any number of them at a cost logarithmic in the cap of the log instead of one step
// for each.
//
// The edits that an entry does not account for apply to it one by one: an edit of [a, b) keeps the entry
// unchanged when its examined end h is at most a, shifts it when its examined start is at least b and
// its evaluation is position-free, and drops it otherwise. An edit applies itself at once to the entries
// at its positions a to b (memo splice), so for every edit that a lookup applies later, the entry lies
// either before a or after b. The index therefore keeps one point for each edit: its start a, labeled
// with the number of the edit (its gen, from 1), and moved by every later edit as a position of the
// text is. A later edit of [a', b') removes the points in [a', b'], since for every entry that the later
// edit leaves to a lookup the later edit lies on the same side as the earlier one and decides at least
// as much: it is newer, and its start is at most theirs. The points that remain are at distinct
// positions, at most one for each edit, and an entry that accounts for g edits, at position pos with
// examined end h:
//
//   - lies after an edit that it does not account for and that changed the length of the text exactly
//     when a point of a moving gen above g lies before pos (left), which drops it if its evaluation read a
//     position;
//   - is kept by every edit after it exactly when h is at most the first point after pos of a gen above
//     g (next).
//
// The moving gen of a point is the gen of its edit if that changed the length of the text, and
// otherwise the greatest moving gen of the points it removed, or 0: an edit that removes the point of one
// that moved the entries after it lies on the same side of every entry that the earlier one moved and
// does not account for, so it carries the earlier one's moving gen, which an entry that accounts for that
// edit ignores.
//
// The points form a B+ tree of fan-out editFan. Each leaf item holds the distance of its point from the
// point before it (from 0 for the first), its gen and its moving gen; each inner item holds the sum of
// the distances and the greatest gens of its child, so a point's position is the sum of the distances up to it. Nodes split
// when they overflow and are removed when they empty; no node merges, so the tree has at most
// editIndexDepth levels for the points of 65,536 edits, and each operation visits at most editFan items
// on each level.
type editIndex struct {
	root *editNode
	// nodes and inner count the nodes of the tree and those of them that are inner nodes, for the bytes
	// it holds (bytes).
	nodes, inner int
	// cutMove is the greatest moving gen of the points that the running cut removed.
	cutMove uint32
}

// editFan is the fan-out of the nodes of the edit index.
const editFan = 16

// editIndexDepth bounds the levels of the edit index of a log of at most 65,536 edits: a node that
// splits keeps at least editFan/2 items, so a tree of d levels holds at least 2·(editFan/2)^(d-1) points.
const editIndexDepth = 6

// editNode is a node of the edit index: n items, each the distance from the point before it to the last
// point of the item, and the greatest gen and moving gen of the item. kids holds the children of an inner node and is
// nil in a leaf.
type editNode struct {
	n     int
	width [editFan]int32
	gen   [editFan]uint32
	move  [editFan]uint32
	kids  *[editFan]*editNode
}

// editNodeBytes and editKidsBytes are the bytes of a node of the edit index and of the array of children
// of an inner node.
const (
	editNodeBytes = uint64(unsafe.Sizeof(editNode{}))
	editKidsBytes = uint64(unsafe.Sizeof([editFan]*editNode{}))
)

// bytes returns the bytes that the index holds: a function of its points and of the order of the edits
// that made them, which a Document counts in its memory.
func (x *editIndex) bytes() uint64 {
	return uint64(x.nodes)*editNodeBytes + uint64(x.inner)*editKidsBytes
}

// reset empties the index.
func (x *editIndex) reset() { *x = editIndex{} }

// add records the edit gen, which replaced the offsets [a, b) of the text, given in the offsets before
// it, with delta more offsets, and changed the length of the text in positions if moves: it removes the
// points in [a, b], moves the points after b by delta and adds the point a of gen.
func (x *editIndex) add(gen uint32, a, b, delta int, moves bool) {
	x.cutMove = 0
	if x.root != nil {
		x.cut(x.root, int32(a), int32(b), 0)
		x.settle()
	}
	if x.root != nil && delta != 0 {
		x.shiftAfter(x.root, int32(b), int32(delta))
	}
	move := x.cutMove
	if moves {
		move = gen
	}
	x.insert(int32(a), gen, move)
}

// left reports whether a point of a moving gen above g lies before pos: whether an edit after the first
// g that changed the length of the text lies before an entry at pos that its splice did not decide.
func (x *editIndex) left(g uint32, pos int) bool { return x.before(g, pos, true) }

// anyLeft reports whether a point of a gen above g lies before pos: whether any edit after the first g
// lies before an entry at pos that its splice did not decide.
func (x *editIndex) anyLeft(g uint32, pos int) bool { return x.before(g, pos, false) }

// before reports whether a point before pos has a label above g: its moving gen if moving, and otherwise
// its gen. It visits the items before pos on each level and descends into the one that holds pos.
func (x *editIndex) before(g uint32, pos int, moving bool) bool {
	nd, base, p := x.root, int32(0), int32(pos)
	for nd != nil {
		i := 0
		for ; i < nd.n; i++ {
			last := base + nd.width[i]
			if last >= p {
				break
			}
			label := nd.gen[i]
			if moving {
				label = nd.move[i]
			}
			if label > g {
				return true
			}
			base = last
		}
		if i == nd.n || nd.kids == nil {
			return false
		}
		nd = nd.kids[i]
	}
	return false
}

// next returns the first point after pos of a gen above g, or -1 if there is none: the least start, as
// the later edits moved it, of the edits after the first g that lie after an entry at pos that their
// splices did not decide.
func (x *editIndex) next(g uint32, pos int) int {
	if x.root == nil {
		return -1
	}
	r := x.nextIn(x.root, 0, g, int32(pos))
	return int(r)
}

// nextIn returns the first point after pos of a gen above g in the subtree nd whose points follow base,
// or -1. It descends into at most one child that holds points on both sides of pos on each level, and
// then into the first child after it whose greatest gen is above g, which holds the point.
func (x *editIndex) nextIn(nd *editNode, base int32, g uint32, pos int32) int32 {
	for i := 0; i < nd.n; i++ {
		last := base + nd.width[i]
		if last <= pos || nd.gen[i] <= g {
			base = last
			continue
		}
		if nd.kids == nil {
			return last
		}
		if r := x.nextIn(nd.kids[i], base, g, pos); r >= 0 {
			return r
		}
		base = last
	}
	return -1
}

// insert adds the point pos of gen and moving gen move, where no point lies.
func (x *editIndex) insert(pos int32, gen, move uint32) {
	if x.root == nil {
		x.root = &editNode{n: 1}
		x.root.width[0], x.root.gen[0], x.root.move[0] = pos, gen, move
		x.nodes++
		return
	}
	if sib := x.insertIn(x.root, pos, gen, move); sib != nil {
		old := x.root
		root := &editNode{n: 2, kids: new([editFan]*editNode)}
		root.kids[0], root.kids[1] = old, sib
		root.width[0], root.gen[0], root.move[0] = old.sum()
		root.width[1], root.gen[1], root.move[1] = sib.sum()
		x.root = root
		x.nodes++
		x.inner++
	}
}

// insertIn adds the point pos, relative to the start of nd, of gen and moving gen move to the subtree nd,
// and returns the node that nd split off after it, or nil.
func (x *editIndex) insertIn(nd *editNode, pos int32, gen, move uint32) *editNode {
	i, base := 0, int32(0)
	for i < nd.n-1 && base+nd.width[i] < pos {
		base += nd.width[i]
		i++
	}
	if nd.kids == nil {
		// The point goes before the first item after it, or at the end.
		if base+nd.width[i] < pos {
			base += nd.width[i]
			i++
		}
		gap := pos - base
		if i < nd.n {
			nd.width[i] -= gap
		}
		return x.place(nd, i, gap, gen, move, nil)
	}
	sib := x.insertIn(nd.kids[i], pos-base, gen, move)
	nd.width[i], nd.gen[i], nd.move[i] = nd.kids[i].sum()
	if sib == nil {
		return nil
	}
	w, g, m := sib.sum()
	return x.place(nd, i+1, w, g, m, sib)
}

// place puts the item (width, gen, move, kid) at index i of nd, and splits nd in two halves when it is
// full: it returns the second half, or nil.
func (x *editIndex) place(nd *editNode, i int, width int32, gen, move uint32, kid *editNode) *editNode {
	if nd.n < editFan {
		copy(nd.width[i+1:nd.n+1], nd.width[i:nd.n])
		copy(nd.gen[i+1:nd.n+1], nd.gen[i:nd.n])
		copy(nd.move[i+1:nd.n+1], nd.move[i:nd.n])
		nd.width[i], nd.gen[i], nd.move[i] = width, gen, move
		if nd.kids != nil {
			copy(nd.kids[i+1:nd.n+1], nd.kids[i:nd.n])
			nd.kids[i] = kid
		}
		nd.n++
		return nil
	}
	var ws [editFan + 1]int32
	var gs, ms [editFan + 1]uint32
	var ks [editFan + 1]*editNode
	copy(ws[:i], nd.width[:i])
	copy(gs[:i], nd.gen[:i])
	copy(ms[:i], nd.move[:i])
	ws[i], gs[i], ms[i] = width, gen, move
	copy(ws[i+1:], nd.width[i:])
	copy(gs[i+1:], nd.gen[i:])
	copy(ms[i+1:], nd.move[i:])
	if nd.kids != nil {
		copy(ks[:i], nd.kids[:i])
		ks[i] = kid
		copy(ks[i+1:], nd.kids[i:])
	}
	half := (editFan + 1) / 2
	sib := &editNode{n: editFan + 1 - half}
	x.nodes++
	*nd = editNode{n: half, kids: nd.kids}
	copy(nd.width[:], ws[:half])
	copy(nd.gen[:], gs[:half])
	copy(nd.move[:], ms[:half])
	copy(sib.width[:], ws[half:])
	copy(sib.gen[:], gs[half:])
	copy(sib.move[:], ms[half:])
	if nd.kids != nil {
		clear(nd.kids[:])
		copy(nd.kids[:], ks[:half])
		sib.kids = new([editFan]*editNode)
		copy(sib.kids[:], ks[half:])
		x.inner++
	}
	// The second half starts at the last point of the first.
	return sib
}

// sum returns the distance from the start of nd to its last point and the greatest gen and moving gen of
// nd.
func (nd *editNode) sum() (int32, uint32, uint32) {
	var w int32
	var g, m uint32
	for i := 0; i < nd.n; i++ {
		w += nd.width[i]
		g = max(g, nd.gen[i])
		m = max(m, nd.move[i])
	}
	return w, g, m
}

// cut removes from the subtree nd the points in [lo, hi], given relative to the start of nd, and returns
// the distance that the removed points after the last point it keeps leave to the point after nd: the
// distance carry, which comes from the removed points before nd, goes to the first point that it keeps,
// so that no other point moves. It records the greatest moving gen of the points it removes in cutMove.
func (x *editIndex) cut(nd *editNode, lo, hi, carry int32) int32 {
	base, k := int32(0), 0
	for i := 0; i < nd.n; i++ {
		w, g, m, kid := nd.width[i], nd.gen[i], nd.move[i], (*editNode)(nil)
		if nd.kids != nil {
			kid = nd.kids[i]
		}
		last := base + w
		switch {
		case last < lo || base > hi && carry == 0:
			// Before the range, or after it with nothing to carry: kept as it is. The points of an item
			// lie after its base, except a first point at 0, which base > hi still places after hi.
		case base > hi:
			// After the range: its first point takes the carry.
			w += carry
			if kid != nil {
				kid.addFirst(carry)
			}
			carry = 0
		case kid == nil:
			// A point of a leaf.
			if last <= hi {
				carry += w
				x.cutMove = max(x.cutMove, m)
				base = last
				continue
			}
			w += carry
			carry = 0
		default:
			carry = x.cut(kid, lo-base, hi-base, carry)
			if kid.n == 0 {
				x.nodes--
				if kid.kids != nil {
					x.inner--
				}
				base = last
				continue
			}
			w, g, m = kid.sum()
		}
		nd.width[k], nd.gen[k], nd.move[k] = w, g, m
		if nd.kids != nil {
			nd.kids[k] = kid
		}
		k++
		base = last
	}
	for i := k; i < nd.n; i++ {
		nd.width[i], nd.gen[i], nd.move[i] = 0, 0, 0
		if nd.kids != nil {
			nd.kids[i] = nil
		}
	}
	nd.n = k
	return carry
}

// addFirst adds d to the distance of the first point of the subtree nd.
func (nd *editNode) addFirst(d int32) {
	for ; nd != nil; nd = nd.kidAt(0) {
		nd.width[0] += d
	}
}

// kidAt returns the child i of nd, or nil in a leaf.
func (nd *editNode) kidAt(i int) *editNode {
	if nd.kids == nil {
		return nil
	}
	return nd.kids[i]
}

// settle removes an empty root and the inner roots of one child after a cut.
func (x *editIndex) settle() {
	for x.root != nil {
		switch {
		case x.root.n == 0:
			x.nodes--
			if x.root.kids != nil {
				x.inner--
			}
			x.root = nil
		case x.root.kids != nil && x.root.n == 1:
			x.nodes--
			x.inner--
			x.root = x.root.kids[0]
		default:
			return
		}
	}
}

// shiftAfter moves the points after pos, relative to the start of nd, by d: the first of them moves by d,
// and the others follow at their distances.
func (x *editIndex) shiftAfter(nd *editNode, pos, d int32) bool {
	base := int32(0)
	for i := 0; i < nd.n; i++ {
		last := base + nd.width[i]
		if last <= pos {
			base = last
			continue
		}
		if nd.kids == nil {
			nd.width[i] += d
			return true
		}
		if x.shiftAfter(nd.kids[i], pos-base, d) {
			nd.width[i] += d
			return true
		}
		base = last
	}
	return false
}
