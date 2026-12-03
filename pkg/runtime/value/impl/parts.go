package valueimpl

import "iter"

// Parts is a persistent tree of the elements of a recorded run of a repetition in a Document: the
// positions, the input examined and the expectations that each element of the run recorded, in
// order. Like Chunked it is a balanced tree with the fill of chunk.go, immutable once built, so the
// runs built from one another by Split and Join share every node off the paths those copy.
//
// Unlike Chunked, each part of the tree carries a summary of the elements below it (PartSummary),
// which answers the questions of a resumed run about a whole span of elements without reading them:
// how many there are, where the first and last start, the least start of the input any of them
// examined, the greatest end of it, and the expectations at the greatest far position. A search
// for the first element that satisfies one of these uses the summaries to skip every part that
// holds none, so it reads one path of the tree.
//
// A part also carries a shift: Shift moves every position of every element below it in constant
// time, by recording the shift in the entry that refers to the part and in its summary. The shift
// of a summary is the one function PartSummary.Shifted and the combination of two adjacent
// summaries the one function PartSummary.Then; both are the single places where a summary learns
// of a new field.
//
// The element type E is a struct that holds a value besides its positions, so a tree holds
// element values, not pointers, and the library's two trees (this one and Chunked, which holds
// the values of a list) are separate: a Go generic instantiated for a pointer type reads its
// elements through a dictionary, which the one-step reads of Chunked.Elem avoid.
type Parts[E PartElem[E, X], X comparable] struct {
	top    partEntry[E, X]
	height int // the number of inner levels: 0 when the top is a leaf
}

// PartElem is an element of a Parts tree: a recorded element of a run, whose positions the tree
// summarizes and shifts. X is the type of the expectations of the element.
type PartElem[E any, X comparable] interface {
	// Summarize returns the summary of the one element.
	Summarize() PartSummary[X]
	// Shifted returns the element with every position moved by delta. It leaves its value as it is.
	Shifted(delta int) E
}

// PartSummary is what a Parts tree knows about a span of consecutive elements without reading
// them. The zero value is the summary of no element.
type PartSummary[X comparable] struct {
	// Count is the number of elements.
	Count int
	// Start is where the first element started, and LastStart where the last did. The starts of
	// consecutive elements of a run increase.
	Start, LastStart int
	// From is the least start of the input that an element examined, and Examined the greatest end
	// of it, exclusive.
	From, Examined int
	// Far is the greatest position at which an element that recorded expectations recorded them,
	// and Exp the union of the expectations of the elements recorded at Far, in the order the
	// elements recorded them. Exp is empty, and Far meaningless, when no element recorded any.
	Far int
	Exp []X
}

// Shifted returns the summary of the same elements with every position moved by delta. It is the
// one function that moves a summary.
func (s PartSummary[X]) Shifted(delta int) PartSummary[X] {
	if delta == 0 || s.Count == 0 {
		return s
	}
	s.Start += delta
	s.LastStart += delta
	s.From += delta
	s.Examined += delta
	if len(s.Exp) > 0 {
		s.Far += delta
	}
	return s
}

// Then returns the summary of the elements of s followed by those of t. It is the one function
// that combines two summaries, and it is associative: the summary of a span is the same however
// the span is divided into parts. A field of a summary that the span of two parts needs from the
// two of them, such as the distance that record 082 adds, is combined here.
func (s PartSummary[X]) Then(t PartSummary[X]) PartSummary[X] {
	switch {
	case s.Count == 0:
		return t
	case t.Count == 0:
		return s
	}
	r := PartSummary[X]{
		Count: s.Count + t.Count, Start: s.Start, LastStart: t.LastStart,
		From: min(s.From, t.From), Examined: max(s.Examined, t.Examined),
	}
	switch {
	case len(s.Exp) == 0:
		r.Far, r.Exp = t.Far, t.Exp
	case len(t.Exp) == 0 || s.Far > t.Far:
		r.Far, r.Exp = s.Far, s.Exp
	case s.Far < t.Far:
		r.Far, r.Exp = t.Far, t.Exp
	default:
		r.Far, r.Exp = s.Far, unionExp(s.Exp, t.Exp)
	}
	return r
}

// unionExp returns the entries of a followed by those of b that a lacks, in order. Each of them
// holds an entry once. It shares a when b adds none.
func unionExp[X comparable](a, b []X) []X {
	var out []X
	for _, x := range b {
		if containsExp(a, x) {
			continue
		}
		if out == nil {
			out = append(make([]X, 0, len(a)+len(b)), a...)
		}
		out = append(out, x)
	}
	if out == nil {
		return a
	}
	return out
}

func containsExp[X comparable](s []X, x X) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

// partNode is a node of a Parts tree: a leaf holds elems, an inner node kids. Its positions are in
// the frame of the node, that is, relative to the shift that the entry referring to it records.
type partNode[E PartElem[E, X], X comparable] struct {
	sum   PartSummary[X] // of the elements below, in the frame of the node
	elems []E
	kids  []partEntry[E, X]
}

// partEntry is a reference to a node with its shift. sum is the summary of the node moved by
// offset, which is the summary in the frame of the node that holds the entry.
type partEntry[E PartElem[E, X], X comparable] struct {
	node   *partNode[E, X]
	offset int
	sum    PartSummary[X]
}

func (e partEntry[E, X]) entries() int {
	if e.node.kids != nil {
		return len(e.node.kids)
	}
	return len(e.node.elems)
}

// reframe returns the entry with its node moved by d more.
func (e partEntry[E, X]) reframe(d int) partEntry[E, X] {
	if d == 0 {
		return e
	}
	return partEntry[E, X]{node: e.node, offset: e.offset + d, sum: e.sum.Shifted(d)}
}

func leafEntry[E PartElem[E, X], X comparable](elems []E) partEntry[E, X] {
	n := &partNode[E, X]{elems: elems}
	for _, e := range elems {
		n.sum = n.sum.Then(e.Summarize())
	}
	return partEntry[E, X]{node: n, sum: n.sum}
}

func innerEntry[E PartElem[E, X], X comparable](kids []partEntry[E, X]) partEntry[E, X] {
	n := &partNode[E, X]{kids: kids}
	for _, k := range kids {
		n.sum = n.sum.Then(k.sum)
	}
	return partEntry[E, X]{node: n, sum: n.sum}
}

// NewParts returns the tree of elems, with every node as full as the fill allows to be even. It
// copies elems.
func NewParts[E PartElem[E, X], X comparable](elems []E) Parts[E, X] {
	if len(elems) == 0 {
		return Parts[E, X]{}
	}
	level := make([]partEntry[E, X], 0, (len(elems)+chunkMax-1)/chunkMax)
	for _, part := range evenParts(len(elems)) {
		level = append(level, leafEntry[E, X](append([]E(nil), elems[part[0]:part[1]]...)))
	}
	height := 0
	for len(level) > 1 {
		next := make([]partEntry[E, X], 0, (len(level)+chunkMax-1)/chunkMax)
		for _, part := range evenParts(len(level)) {
			next = append(next, innerEntry(append([]partEntry[E, X](nil), level[part[0]:part[1]]...)))
		}
		level, height = next, height+1
	}
	return Parts[E, X]{top: level[0], height: height}
}

// Len returns the number of elements of p.
func (p Parts[E, X]) Len() int {
	if p.top.node == nil {
		return 0
	}
	return p.top.sum.Count
}

// At returns the element i of p, with the shifts of the parts above it applied, descending one
// node per level. It panics if i is out of the range [0, Len()).
func (p Parts[E, X]) At(i int) E {
	if i < 0 || i >= p.Len() {
		panic("valueimpl: parts index out of range")
	}
	shift := p.top.offset
	n := p.top.node
	for n.kids != nil {
		for _, k := range n.kids {
			if i < k.sum.Count {
				shift += k.offset
				n = k.node
				break
			}
			i -= k.sum.Count
		}
	}
	e := n.elems[i]
	if shift != 0 {
		e = e.Shifted(shift)
	}
	return e
}

// Window returns the leaf of p that holds the element i: its elements win, whose first is the element
// base of p, with the shifts of the parts above it applied. Where a shift applies, win is a copy that
// the caller owns; where none does it is the leaf itself, which the caller must not change. A caller
// that reads consecutive elements reads a slice instead of descending the tree for each. It panics
// if i is out of the range [0, Len()).
func (p Parts[E, X]) Window(i int) (win []E, base int, owned bool) {
	if i < 0 || i >= p.Len() {
		panic("valueimpl: parts index out of range")
	}
	shift := p.top.offset
	n := p.top.node
	for n.kids != nil {
		for _, k := range n.kids {
			if i < k.sum.Count {
				shift += k.offset
				n = k.node
				break
			}
			i -= k.sum.Count
			base += k.sum.Count
		}
	}
	if shift == 0 {
		return n.elems, base, false
	}
	win = make([]E, len(n.elems))
	for j, e := range n.elems {
		win[j] = e.Shifted(shift)
	}
	return win, base, true
}

// Range returns the summary of the n elements of p from the index from, with the shifts of the parts
// above them applied, reading only the nodes on the two paths to the ends of the range and the summaries
// of the nodes between them. It panics unless 0 <= from and from+n <= Len().
func (p Parts[E, X]) Range(from, n int) PartSummary[X] {
	if from < 0 || n < 0 || from+n > p.Len() {
		panic("valueimpl: parts range out of range")
	}
	if n == 0 {
		return PartSummary[X]{}
	}
	return rangePart(p.top.node, p.top.offset, from, from+n)
}

// rangePart returns the summary of the elements [lo, hi) of the node n, 0 <= lo < hi <= its element
// count, moved by shift.
func rangePart[E PartElem[E, X], X comparable](n *partNode[E, X], shift, lo, hi int) PartSummary[X] {
	if lo == 0 && hi == n.sum.Count {
		return n.sum.Shifted(shift)
	}
	var sum PartSummary[X]
	if n.kids == nil {
		for _, e := range n.elems[lo:hi] {
			sum = sum.Then(e.Summarize())
		}
		return sum.Shifted(shift)
	}
	base := 0
	for _, k := range n.kids {
		end := base + k.sum.Count
		if end > lo && base < hi {
			sum = sum.Then(rangePart(k.node, shift+k.offset, max(lo-base, 0), min(hi-base, k.sum.Count)))
		}
		base = end
		if base >= hi {
			break
		}
	}
	return sum
}

// Shift returns p with every position of every element moved by delta, in constant time.
func (p Parts[E, X]) Shift(delta int) Parts[E, X] {
	if p.top.node == nil {
		return p
	}
	p.top = p.top.reframe(delta)
	return p
}

// All returns the elements of p in order, with the index of each.
func (p Parts[E, X]) All() iter.Seq2[int, E] {
	return func(yield func(int, E) bool) {
		if p.top.node != nil {
			i := 0
			eachPart(p.top.node, p.top.offset, &i, yield)
		}
	}
}

func eachPart[E PartElem[E, X], X comparable](n *partNode[E, X], shift int, i *int, yield func(int, E) bool) bool {
	if n.kids == nil {
		for _, e := range n.elems {
			if shift != 0 {
				e = e.Shifted(shift)
			}
			if !yield(*i, e) {
				return false
			}
			*i++
		}
		return true
	}
	for _, k := range n.kids {
		if !eachPart(k.node, shift+k.offset, i, yield) {
			return false
		}
	}
	return true
}

// Split returns the elements of p before i and those from i. It copies only the nodes on the path
// to i and the nodes that rebalancing touches beside it. It panics if i is out of the range
// [0, Len()].
func (p Parts[E, X]) Split(i int) (Parts[E, X], Parts[E, X]) {
	if i < 0 || i > p.Len() {
		panic("valueimpl: parts split out of range")
	}
	if i == 0 {
		return Parts[E, X]{}, p
	}
	if i == p.Len() {
		return p, Parts[E, X]{}
	}
	l, r := splitPart(p.top.node, p.height, i)
	return l.Shift(p.top.offset), r.Shift(p.top.offset)
}

// splitPart splits the node n of the given height at i, 0 < i < the number of its elements, into
// two trees in the frame of n.
func splitPart[E PartElem[E, X], X comparable](n *partNode[E, X], height, i int) (Parts[E, X], Parts[E, X]) {
	if n.kids == nil {
		return leafParts(n.elems[:i:i]), leafParts(n.elems[i:])
	}
	j := 0
	for i >= n.kids[j].sum.Count {
		i -= n.kids[j].sum.Count
		j++
	}
	var left, right Parts[E, X]
	if i > 0 {
		left, right = splitPart(n.kids[j].node, height-1, i)
		left, right = left.Shift(n.kids[j].offset), right.Shift(n.kids[j].offset)
	} else {
		right = Parts[E, X]{top: n.kids[j], height: height - 1}
	}
	return JoinParts(partsOfKids(n.kids[:j], height), left), JoinParts(right, partsOfKids(n.kids[j+1:], height))
}

func leafParts[E PartElem[E, X], X comparable](elems []E) Parts[E, X] {
	if len(elems) == 0 {
		return Parts[E, X]{}
	}
	return Parts[E, X]{top: leafEntry[E, X](elems)}
}

// partsOfKids returns the tree whose top holds kids, entries one level below height.
func partsOfKids[E PartElem[E, X], X comparable](kids []partEntry[E, X], height int) Parts[E, X] {
	switch len(kids) {
	case 0:
		return Parts[E, X]{}
	case 1:
		return Parts[E, X]{top: kids[0], height: height - 1}
	}
	return Parts[E, X]{top: innerEntry(kids[:len(kids):len(kids)]), height: height}
}

// JoinParts returns the elements of a followed by those of b. It descends the taller of the two along
// its edge to the height of the other and copies a bounded number of nodes per level.
func JoinParts[E PartElem[E, X], X comparable](a, b Parts[E, X]) Parts[E, X] {
	switch {
	case a.Len() == 0:
		return b
	case b.Len() == 0:
		return a
	case a.height == b.height:
		return rootedParts(mergeParts(a.top, b.top), a.height)
	case a.height > b.height:
		return rootedParts(joinPartsRight(a.top, a.height, b.top, b.height), a.height)
	default:
		return rootedParts(joinPartsLeft(a.top, a.height, b.top, b.height), b.height)
	}
}

// rootedParts returns the tree whose top level, at height, holds the one or two entries of top.
func rootedParts[E PartElem[E, X], X comparable](top []partEntry[E, X], height int) Parts[E, X] {
	if len(top) == 1 {
		return Parts[E, X]{top: top[0], height: height}
	}
	return Parts[E, X]{top: innerEntry(top), height: height + 1}
}

// mergeParts returns the entries of x followed by those of y, entries of the same height held by
// one node, as one node when they fit in one and otherwise as two nodes of even fill. The nodes
// it returns are not shifted.
func mergeParts[E PartElem[E, X], X comparable](x, y partEntry[E, X]) []partEntry[E, X] {
	if x.node.kids == nil {
		elems := make([]E, 0, len(x.node.elems)+len(y.node.elems))
		for _, e := range x.node.elems {
			if x.offset != 0 {
				e = e.Shifted(x.offset)
			}
			elems = append(elems, e)
		}
		for _, e := range y.node.elems {
			if y.offset != 0 {
				e = e.Shifted(y.offset)
			}
			elems = append(elems, e)
		}
		if len(elems) <= chunkMax {
			return []partEntry[E, X]{leafEntry[E, X](elems)}
		}
		h := evenCut(len(elems))
		return []partEntry[E, X]{leafEntry[E, X](elems[:h:h]), leafEntry[E, X](elems[h:])}
	}
	kids := make([]partEntry[E, X], 0, len(x.node.kids)+len(y.node.kids))
	for _, k := range x.node.kids {
		kids = append(kids, k.reframe(x.offset))
	}
	for _, k := range y.node.kids {
		kids = append(kids, k.reframe(y.offset))
	}
	return splitPartKids(kids)
}

// splitPartKids returns an inner node of kids, or two of even fill when they are more than
// chunkMax.
func splitPartKids[E PartElem[E, X], X comparable](kids []partEntry[E, X]) []partEntry[E, X] {
	if len(kids) <= chunkMax {
		return []partEntry[E, X]{innerEntry(kids)}
	}
	h := evenCut(len(kids))
	return []partEntry[E, X]{innerEntry(kids[:h:h]), innerEntry(kids[h:])}
}

// joinPartsRight places the tree b of height hb at the right edge of the entry n of height h > hb
// and returns the one or two entries of height h that hold the result. The entries are in the
// frame that holds n and b.
func joinPartsRight[E PartElem[E, X], X comparable](n partEntry[E, X], h int, b partEntry[E, X], hb int) []partEntry[E, X] {
	last := len(n.node.kids) - 1
	b = b.reframe(-n.offset)
	var tail []partEntry[E, X]
	if h-1 == hb {
		if b.entries() >= chunkMin {
			tail = []partEntry[E, X]{n.node.kids[last], b}
		} else {
			tail = mergeParts(n.node.kids[last], b)
		}
	} else {
		tail = joinPartsRight(n.node.kids[last], h-1, b, hb)
	}
	kids := append(append(make([]partEntry[E, X], 0, last+len(tail)), n.node.kids[:last]...), tail...)
	return reframeAll(splitPartKids(kids), n.offset)
}

// joinPartsLeft places the tree a of height ha at the left edge of the entry n of height h > ha
// and returns the one or two entries of height h that hold the result.
func joinPartsLeft[E PartElem[E, X], X comparable](a partEntry[E, X], ha int, n partEntry[E, X], h int) []partEntry[E, X] {
	a = a.reframe(-n.offset)
	var head []partEntry[E, X]
	if h-1 == ha {
		if a.entries() >= chunkMin {
			head = []partEntry[E, X]{a, n.node.kids[0]}
		} else {
			head = mergeParts(a, n.node.kids[0])
		}
	} else {
		head = joinPartsLeft(a, ha, n.node.kids[0], h-1)
	}
	kids := append(append(make([]partEntry[E, X], 0, len(head)+len(n.node.kids)-1), head...), n.node.kids[1:]...)
	return reframeAll(splitPartKids(kids), n.offset)
}

func reframeAll[E PartElem[E, X], X comparable](es []partEntry[E, X], d int) []partEntry[E, X] {
	for i := range es {
		es[i] = es[i].reframe(d)
	}
	return es
}

// A search finds the first element from an index on whose one-element summary satisfies a test
// that holds for a part when it holds for some element of it: the test of a part reads its
// summary, and every test below is monotone in the elements, so no part that holds no such
// element is read. limit is a position, moved into the frame of each node on the way down.
type partTest[X comparable] func(s *PartSummary[X], limit int) bool

// find returns the index, from on, of the first element of n that satisfies test, or -1.
func findPart[E PartElem[E, X], X comparable](n *partNode[E, X], from, limit int, test partTest[X]) int {
	if n.kids == nil {
		for i := max(from, 0); i < len(n.elems); i++ {
			s := n.elems[i].Summarize()
			if test(&s, limit) {
				return i
			}
		}
		return -1
	}
	base := 0
	for _, k := range n.kids {
		next := base + k.sum.Count
		if next > from && test(&k.sum, limit) {
			if r := findPart(k.node, from-base, limit-k.offset, test); r >= 0 {
				return base + r
			}
		}
		base = next
	}
	return -1
}

func (p Parts[E, X]) find(from, limit int, test partTest[X]) int {
	if p.top.node == nil || from >= p.Len() {
		return -1
	}
	return findPart(p.top.node, from, limit-p.top.offset, test)
}

// FirstExaminedPast returns the index of the first element from from on that examined input
// beyond limit (its examined end exceeds limit), or -1 when there is none.
func (p Parts[E, X]) FirstExaminedPast(from, limit int) int {
	return p.find(from, limit, func(s *PartSummary[X], limit int) bool { return s.Examined > limit })
}

// FirstStartAtLeast returns the index of the first element from from on that starts at or after
// at, or -1 when there is none. The starts of the elements must increase.
func (p Parts[E, X]) FirstStartAtLeast(from, at int) int {
	return p.find(from, at, func(s *PartSummary[X], limit int) bool { return s.LastStart >= limit })
}

// FirstFromBelow returns the index of the first element from from on that examined input before
// limit (its least examined start is below limit), or -1 when there is none.
func (p Parts[E, X]) FirstFromBelow(from, limit int) int {
	return p.find(from, limit, func(s *PartSummary[X], limit int) bool { return s.From < limit })
}
