package valueimpl

import (
	"math/rand/v2"
	"testing"
)

// sharedChunked returns a list of height h whose nodes share one physical node per level, so that
// heights up to 7 have the logical size of the list of the bound without its storage. The inner
// nodes hold 16 children and the root 2; each leaf holds 16 elements.
func sharedChunked(h int) *Chunked[*elem] {
	leaf := make([]*elem, chunkMin)
	for k := range leaf {
		leaf[k] = &elem{v: k}
	}
	n := newLeaf(nil, leaf, nil)
	for range h {
		kids := make([]*chunkNode[*elem], chunkMin)
		for k := range kids {
			kids[k] = n
		}
		n = newInner(kids)
	}
	if h > 0 {
		n = newInner([]*chunkNode[*elem]{n.kids[0], n.kids[0]})
	}
	return &Chunked[*elem]{root: n, height: h}
}

// splitBound is the number of nodes that Split creates at height h: 4h+2, with only the nodes it
// returns created.
func splitBound(h int) int { return 4*h + 2 }

// suffixBound is the number of nodes that SuffixCounted creates at height h: 2h+1.
func suffixBound(h int) int { return 2*h + 1 }

// joinBound is the number of nodes that Join creates for heights differing by d: 2d+3.
func joinBound(d int) int { return 2*d + 3 }

// TestChunkedNodeBounds counts the nodes that Split, SuffixCounted and Join create at every height up to 7, and the
// nodes that their results reach. Every node created is reachable from a result (none is dropped),
// and the count stays within the bound of the linear-cost proof.
func TestChunkedNodeBounds(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	for h := 0; h <= 7; h++ {
		c := sharedChunked(h)
		maxSplit, maxSuffix := 0, 0
		positions := []int{1, chunkMin - 1, chunkMin, chunkMin + 1, c.Len() - 1}
		for range 400 {
			positions = append(positions, 1+rng.IntN(c.Len()-1))
		}
		for _, at := range positions {
			if at < 1 || at > c.Len()-1 {
				continue
			}
			l, r, madeS := c.SplitCounted(at, shiftElem)
			created := madeS.Nodes
			if reach := fresh([]*Chunked[*elem]{c}, []*Chunked[*elem]{l, r}); created != reach {
				t.Fatalf("Split(%d) at height %d creates %d nodes, %d of them reachable from its results", at, h, created, reach)
			}
			if created > splitBound(h) {
				t.Fatalf("Split(%d) at height %d creates %d nodes, more than the bound %d", at, h, created, splitBound(h))
			}
			maxSplit = max(maxSplit, created)
			tail, madeT := c.SuffixCounted(at, shiftElem)
			if reach := fresh([]*Chunked[*elem]{c}, []*Chunked[*elem]{tail}); madeT.Nodes != reach {
				t.Fatalf("SuffixCounted(%d) at height %d creates %d nodes, %d of them reachable from its result", at, h, madeT.Nodes, reach)
			}
			if madeT.Nodes > suffixBound(h) {
				t.Fatalf("SuffixCounted(%d) at height %d creates %d nodes, more than the bound %d", at, h, madeT.Nodes, suffixBound(h))
			}
			maxSuffix = max(maxSuffix, madeT.Nodes)
			if l != nil && r != nil {
				for g := 0; g <= 7; g++ {
					other := sharedChunked(g)
					for _, pair := range [][2]*Chunked[*elem]{{l, other}, {other, r}} {
						j, madeJ := JoinCounted(pair[0], pair[1], shiftElem)
						jc := madeJ.Nodes
						d := height(pair[0]) - height(pair[1])
						if d < 0 {
							d = -d
						}
						if reach := fresh(pair[:], []*Chunked[*elem]{j}); jc != reach {
							t.Fatalf("Join at heights %d and %d creates %d nodes, %d reachable", height(pair[0]), height(pair[1]), jc, reach)
						}
						if jc > joinBound(d) {
							t.Fatalf("Join at heights %d and %d creates %d nodes, more than the bound %d", height(pair[0]), height(pair[1]), jc, joinBound(d))
						}
					}
				}
			}
		}
		t.Logf("height %d: largest Split creates %d nodes, bound %d; largest SuffixCounted %d, bound %d", h, maxSplit, splitBound(h), maxSuffix, suffixBound(h))
	}
}

// TestChunkedSplitContents checks the contents of the results of Split, SuffixCounted and Join on real lists.
func TestChunkedSplitContents(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for range 200 {
		n := 1 + rng.IntN(3000)
		all := elems(0, n)
		c := NewChunked(all)
		at := rng.IntN(n + 1)
		l, r := c.Split(at, shiftElem)
		checkChunked(t, l, all[:at])
		checkChunked(t, r, all[at:])
		tail, _ := c.SuffixCounted(at, shiftElem)
		checkChunked(t, tail, all[at:])
		checkChunked(t, c, all)
		checkChunked(t, Join(l, r, shiftElem), all)
	}
}

// chainedSplit is the split that the list had before the O(height) split: at each level it joins the
// parts on each side with the parts from below, which makes up to 2h^2+10h+2 nodes. It is the mutant
// that the bound test must reject.
func chainedSplit(made *Made, c *Chunked[*elem], i int, shift Shifter[*elem]) (*Chunked[*elem], *Chunked[*elem]) {
	return chainedSplitAt(made, sub[*elem]{c.root, c.dist}, c.height, i, shift)
}

func chainedSplitAt(made *Made, s sub[*elem], height, i int, shift Shifter[*elem]) (*Chunked[*elem], *Chunked[*elem]) {
	n := s.n
	if n.kids == nil {
		return chunkedOf(newLeaf(made, n.elems[:i], nil), 0, s.d), chunkedOf(newLeaf(made, n.elems[i:], nil), 0, s.d)
	}
	ks := subs(n, s.d)
	j := 0
	for i >= ks[j].n.size {
		i -= ks[j].n.size
		j++
	}
	var left, right *Chunked[*elem]
	if i > 0 {
		left, right = chainedSplitAt(made, ks[j], height-1, i, shift)
	} else {
		right = chunkedOf(ks[j].n, height-1, ks[j].d)
	}
	return join(made, chainedOfKids(made, ks[:j], height, s.d), left, shift), join(made, right, chainedOfKids(made, ks[j+1:], height, s.d), shift)
}

func chainedOfKids(made *Made, kids []sub[*elem], height int, base int32) *Chunked[*elem] {
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return chunkedOf(kids[0].n, height-1, kids[0].d)
	}
	return chunkedOf(newInnerAt(made, kids, base), height, base)
}

// TestChunkedMutantFails checks that the mutant, the chained split, creates more nodes than the bound
// at the height 7, so the bound test rejects it.
func TestChunkedMutantFails(t *testing.T) {
	c := sharedChunked(7)
	worst := 0
	rng := rand.New(rand.NewPCG(7, 8))
	for range 400 { // positions as in TestChunkedNodeBounds
		at := 1 + rng.IntN(c.Len()-1)
		var made Made
		chainedSplit(&made, c, at, shiftElem)
		worst = max(worst, made.Nodes)
	}
	if worst <= splitBound(7) {
		t.Fatalf("the chained split creates at most %d nodes at height 7, which the bound %d would not reject", worst, splitBound(7))
	}
	t.Logf("the chained split creates up to %d nodes at height 7; the bound is %d", worst, splitBound(7))
}
