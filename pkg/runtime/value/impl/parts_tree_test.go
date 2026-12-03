//go:build !sxir_reference_flat_document_runs

package valueimpl

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// checkShape fails unless the tree p keeps its shape: every leaf at the same depth, the fill of every node,
// and the summary of every node and entry the fold of what is below it.
func checkShape(t *testing.T, p ptree, want []pelem) {
	t.Helper()
	if got := p.top.sum; !sumEqual(got, modelSummary(want)) {
		t.Fatalf("Summary %+v, want %+v", got, modelSummary(want))
	}
	if len(want) == 0 {
		if p.top.node != nil {
			t.Fatal("an empty tree has a root")
		}
		return
	}
	var walk func(e partEntry[pelem, int], depth int, root bool) int
	leafDepth := -1
	walk = func(e partEntry[pelem, int], depth int, root bool) int {
		n := e.node
		entries := e.entries()
		lo := chunkMin
		switch {
		case root && n.kids != nil:
			lo = 2
		case root:
			lo = 1
		}
		if entries < lo || entries > chunkMax {
			t.Fatalf("a node holds %d entries, want %d to %d", entries, lo, chunkMax)
		}
		if !sumEqual(e.sum, n.sum.Shifted(e.offset)) {
			t.Fatalf("entry summary %+v is not its node's %+v moved by %d", e.sum, n.sum, e.offset)
		}
		var fold PartSummary[int]
		if n.kids == nil {
			if leafDepth >= 0 && leafDepth != depth {
				t.Fatalf("leaves at depths %d and %d", leafDepth, depth)
			}
			leafDepth = depth
			for _, x := range n.elems {
				fold = fold.Then(x.Summarize())
			}
		} else {
			for _, k := range n.kids {
				walk(k, depth+1, false)
				fold = fold.Then(k.sum)
			}
		}
		if !sumEqual(fold, n.sum) {
			t.Fatalf("node summary %+v is not the fold %+v", n.sum, fold)
		}
		return depth
	}
	walk(p.top, 0, true)
	if leafDepth != p.height {
		t.Fatalf("height %d, leaves at depth %d", p.height, leafDepth)
	}
}

// TestPartsWindow checks that the window of an index is the leaf that holds it, with the shifts of
// the parts above applied, and that it is the leaf itself, not a copy, only where no shift applies.
func TestPartsWindow(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	want := randElems(rng, 0, 0, 700)
	p := NewParts[pelem, int](want)
	check := func(p ptree, want []pelem, shifted bool) {
		t.Helper()
		covered := 0
		for i := 0; i < len(want); {
			win, base, owned := p.Window(i)
			if base > i || i >= base+len(win) || len(win) == 0 || len(win) > chunkMax {
				t.Fatalf("Window(%d) is %d elements from %d", i, len(win), base)
			}
			for j, e := range win {
				if e.id != want[base+j].id || e.start != want[base+j].start || e.far != want[base+j].far {
					t.Fatalf("Window(%d)[%d] = %+v, want %+v", i, j, e, want[base+j])
				}
			}
			if owned != shifted {
				t.Fatalf("Window(%d) owned %v, want %v", i, owned, shifted)
			}
			covered += len(win)
			i = base + len(win)
		}
		if covered != len(want) {
			t.Fatalf("the windows cover %d of %d elements", covered, len(want))
		}
	}
	check(p, want, false)
	moved := slices.Clone(want)
	for i := range moved {
		moved[i] = moved[i].Shifted(5)
	}
	check(p.Shift(5), moved, true)
	l, r := p.Split(300)
	r = r.Shift(-3)
	mixed := slices.Clone(want)
	for i := 300; i < len(mixed); i++ {
		mixed[i] = mixed[i].Shifted(-3)
	}
	joined := JoinParts(l, r)
	checkParts(t, joined, mixed)
	for i := range mixed {
		win, base, _ := joined.Window(i)
		if e := win[i-base]; e.id != mixed[i].id || e.start != mixed[i].start {
			t.Fatalf("Window(%d) of a join holds %+v, want %+v", i, e, mixed[i])
		}
	}
}
