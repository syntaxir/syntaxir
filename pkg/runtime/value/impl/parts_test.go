package valueimpl

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// pelem is the element of the trees under test: the positions of a recorded element, and an
// identity that no shift changes.
type pelem struct {
	id                              int
	start, end, from, examined, far int
	exp                             []int
}

func (e pelem) Summarize() PartSummary[int] {
	s := PartSummary[int]{Count: 1, Start: e.start, LastStart: e.start, From: e.from, Examined: e.examined}
	if len(e.exp) > 0 {
		s.Far, s.Exp = e.far, e.exp
	}
	return s
}

func (pelem) SummarizeAll(elems []pelem) PartSummary[int] {
	var s PartSummary[int]
	for _, e := range elems {
		s = s.Then(e.Summarize())
	}
	return s
}

func (e pelem) Shifted(d int) pelem {
	e.start += d
	e.end += d
	e.from += d
	e.examined += d
	e.far += d
	return e
}

type ptree = Parts[pelem, int]

// randElems returns n elements numbered from id whose starts increase from start. Their examined
// ranges, fars and expectations vary, with ties, so that every field of a summary is exercised.
func randElems(rng *rand.Rand, id, start, n int) []pelem {
	out := make([]pelem, n)
	pos := start
	for i := range out {
		e := pelem{id: id + i, start: pos}
		e.end = pos + rng.IntN(4)
		e.from = pos - rng.IntN(6)
		e.examined = e.end + rng.IntN(8)
		if rng.IntN(3) > 0 {
			e.far = e.end + rng.IntN(3)
			for range 1 + rng.IntN(3) {
				if x := rng.IntN(6); !slices.Contains(e.exp, x) {
					e.exp = append(e.exp, x)
				}
			}
		}
		out[i] = e
		pos = e.end + 1 + rng.IntN(2)
	}
	return out
}

// modelSummary is the summary of want computed element by element, apart from the tree: the
// expectations at the greatest far are merged as a parse merges them one element at a time.
func modelSummary(want []pelem) PartSummary[int] {
	var s PartSummary[int]
	if len(want) == 0 {
		return s
	}
	s.Count, s.Start, s.LastStart = len(want), want[0].start, want[len(want)-1].start
	s.From, s.Examined = want[0].from, want[0].examined
	have := false
	for _, e := range want {
		s.From, s.Examined = min(s.From, e.from), max(s.Examined, e.examined)
		if len(e.exp) == 0 {
			continue
		}
		if !have || e.far > s.Far {
			s.Far, s.Exp, have = e.far, nil, true
		}
		if e.far == s.Far {
			for _, x := range e.exp {
				if !slices.Contains(s.Exp, x) {
					s.Exp = append(s.Exp, x)
				}
			}
		}
	}
	return s
}

func sumEqual(a, b PartSummary[int]) bool {
	if a.Count != b.Count || a.Count == 0 {
		return a.Count == b.Count
	}
	if a.Start != b.Start || a.LastStart != b.LastStart || a.From != b.From || a.Examined != b.Examined || len(a.Exp) != len(b.Exp) {
		return false
	}
	return len(a.Exp) == 0 || (a.Far == b.Far && slices.Equal(a.Exp, b.Exp))
}

// checkParts fails unless p holds want, shifted by nothing more, and keeps the shape of a tree:
// every leaf at the same depth, the fill of every node, and the summary of every node and entry
// the fold of what is below it.
func checkParts(t *testing.T, p ptree, want []pelem) {
	t.Helper()
	if p.Len() != len(want) {
		t.Fatalf("Len %d, want %d", p.Len(), len(want))
	}
	next := 0
	for i, e := range p.All() {
		if i != next || e.id != want[i].id || e.start != want[i].start || e.far != want[i].far || e.examined != want[i].examined {
			t.Fatalf("All yields %+v at %d, want %+v", e, i, want[i])
		}
		next++
	}
	if next != len(want) {
		t.Fatalf("All yields %d elements, want %d", next, len(want))
	}
	for i, w := range want {
		if e := p.At(i); e.id != w.id || e.start != w.start || e.end != w.end || e.from != w.from ||
			e.examined != w.examined || e.far != w.far {
			t.Fatalf("At(%d) = %+v, want %+v", i, e, w)
		}
	}
	if got := p.Range(0, p.Len()); !sumEqual(got, modelSummary(want)) {
		t.Fatalf("Range of all %+v, want %+v", got, modelSummary(want))
	}
	checkShape(t, p, want)
}

func TestPartsBuild(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, n := range []int{0, 1, 2, 31, 32, 33, 64, 65, 100, 1023, 1024, 1025, 5000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			want := randElems(rng, 0, 10, n)
			checkParts(t, NewParts[pelem, int](want), want)
		})
	}
}

// gather returns a builder that holds the elements elems, added one by one as a run adds them.
func gather(elems []pelem) *PartsBuilder[pelem, int] {
	b := new(PartsBuilder[pelem, int])
	for _, e := range elems {
		if len(b.Last) == PartsFull {
			b.Cut()
		}
		b.Last = append(b.Last, e)
	}
	return b
}

// TestPartsBuilder checks that the elements added one by one make the tree of the same elements, with the
// fill of every node, at the lengths around those at which a leaf or an inner node is cut, that Leaf gives them
// just when one leaf holds them, and that a builder that was reset holds none of them.
func TestPartsBuilder(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	lengths := []int{1023, 1024, 1025, 2047, 2048, 2049, 2079, 2080, 2081, 2111, 2112, 2113, 3105, 5000, 66000, 70000}
	for n := range 200 {
		lengths = append(lengths, n)
	}
	for _, n := range lengths {
		want := randElems(rng, 0, 10, n)
		b := gather(want)
		if b.Len() != n {
			t.Fatalf("%d elements: Len %d", n, b.Len())
		}
		elems, ok := b.Leaf()
		if ok != (n <= chunkMax) || ok && len(elems) != n {
			t.Fatalf("%d elements: Leaf gives %d, %v", n, len(elems), ok)
		}
		if n <= 5000 {
			checkParts(t, b.Finish(), want)
		} else {
			checkShape(t, b.Finish(), want)
		}
		clear(b.Last)
		b.Reset()
		if b.Len() != 0 || b.Finish().Len() != 0 {
			t.Fatalf("%d elements: a builder that was reset holds %d", n, b.Len())
		}
		for _, e := range b.Last[:cap(b.Last)] {
			if e.exp != nil {
				t.Fatalf("%d elements: the storage of a builder that was reset refers to an element", n)
			}
		}
	}
}

func TestPartsSplitJoin(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	want := randElems(rng, 0, 0, 3000)
	p := NewParts[pelem, int](want)
	for _, i := range []int{0, 1, 15, 16, 17, 31, 32, 33, 1000, 2999, 3000} {
		l, r := p.Split(i)
		checkParts(t, l, want[:i])
		checkParts(t, r, want[i:])
		checkParts(t, JoinParts(l, r), want)
		moved := make([]pelem, i)
		for j := range moved {
			moved[j] = want[j].Shifted(7)
		}
		for _, m := range []int{1, 15, 16, 33, 100} {
			then := randElems(rng, 3000, 30000, m)
			checkParts(t, p.Before(i, then), append(slices.Clone(want[:i]), then...))
			checkParts(t, p.Shift(7).Before(i, then), append(slices.Clone(moved), then...))
		}
		checkParts(t, p, want) // no cut changes the tree
	}
}

// TestPartsModel applies random splits, joins and shifts to a set of trees and checks each result,
// its summary and its searches against a flat slice.
func TestPartsModel(t *testing.T) {
	for seed := range uint64(40) {
		rng := rand.New(rand.NewPCG(seed, 99))
		n := 1 + rng.IntN(1500)
		if seed%8 == 0 {
			n = 1 + rng.IntN(40)
		}
		want := randElems(rng, 0, 0, n)
		p := NewParts[pelem, int](want)
		id := n
		for step := range 30 {
			switch rng.IntN(4) {
			case 0: // split, keep one side
				i := rng.IntN(len(want) + 1)
				l, r := p.Split(i)
				checkParts(t, l, want[:i])
				checkParts(t, r, want[i:])
				if rng.IntN(2) == 0 {
					p, want = l, slices.Clone(want[:i])
				} else {
					p, want = r, slices.Clone(want[i:])
				}
			case 1: // join with fresh elements, on the right or the left
				m := rng.IntN(200)
				if rng.IntN(5) == 0 {
					m = rng.IntN(2000)
				}
				if rng.IntN(2) == 0 {
					start := 0
					if len(want) > 0 {
						start = want[len(want)-1].start + 8
					}
					more := randElems(rng, id, start, m)
					p, want = JoinParts(p, NewParts[pelem, int](more)), append(slices.Clone(want), more...)
				} else {
					more := randElems(rng, id, 0, m)
					d := 0
					if len(want) > 0 {
						d = want[0].start - 8 - (len(more)*8 + 8)
					}
					for i := range more {
						more[i] = more[i].Shifted(d)
					}
					// keep the starts increasing: more lies wholly before want
					if len(more) > 0 && len(want) > 0 && more[len(more)-1].start >= want[0].start {
						continue
					}
					p, want = JoinParts(NewParts[pelem, int](more), p), append(slices.Clone(more), want...)
				}
				id += m
			case 2: // shift the whole tree
				d := rng.IntN(41) - 20
				p = p.Shift(d)
				want = slices.Clone(want)
				for i := range want {
					want[i] = want[i].Shifted(d)
				}
			case 3: // shift one side of a split and join them again
				i := rng.IntN(len(want) + 1)
				l, r := p.Split(i)
				d := rng.IntN(7) - 3
				r = r.Shift(d)
				want = slices.Clone(want)
				for j := i; j < len(want); j++ {
					want[j] = want[j].Shifted(d)
				}
				p = JoinParts(l, r)
			}
			checkParts(t, p, want)
			checkSearches(t, rng, p, want, fmt.Sprintf("seed %d step %d", seed, step))
		}
	}
}

// checkSearches compares the three searches of p with a scan of want, from random indices and at
// every threshold that changes the answer.
func checkSearches(t *testing.T, rng *rand.Rand, p ptree, want []pelem, at string) {
	t.Helper()
	scan := func(from int, ok func(e pelem) bool) int {
		for i := max(from, 0); i < len(want); i++ {
			if ok(want[i]) {
				return i
			}
		}
		return -1
	}
	for range 25 {
		from := rng.IntN(len(want)+2) - 1
		if len(want) == 0 {
			from = 0
		}
		var limit int
		if len(want) > 0 {
			e := want[rng.IntN(len(want))]
			limit = e.examined + rng.IntN(3) - 1
		}
		if got, w := p.FirstExaminedPast(from, limit), scan(from, func(e pelem) bool { return e.examined > limit }); got != w {
			t.Fatalf("%s: FirstExaminedPast(%d, %d) = %d, want %d", at, from, limit, got, w)
		}
		if len(want) > 0 {
			limit = want[rng.IntN(len(want))].start + rng.IntN(3) - 1
		}
		if got, w := p.FirstStartAtLeast(from, limit), scan(from, func(e pelem) bool { return e.start >= limit }); got != w {
			t.Fatalf("%s: FirstStartAtLeast(%d, %d) = %d, want %d", at, from, limit, got, w)
		}
		if len(want) > 0 {
			limit = want[rng.IntN(len(want))].from + rng.IntN(3) - 1
		}
		if got, w := p.FirstFromBelow(from, limit), scan(from, func(e pelem) bool { return e.from < limit }); got != w {
			t.Fatalf("%s: FirstFromBelow(%d, %d) = %d, want %d", at, from, limit, got, w)
		}
	}
}

// TestPartsSearchesSkipEarlier builds runs whose only qualifying elements lie before the index
// that the search starts from, which a search that trusts a summary that includes them must not
// report.
func TestPartsSearchesSkipEarlier(t *testing.T) {
	want := make([]pelem, 200)
	for i := range want {
		want[i] = pelem{id: i, start: i * 10, end: i*10 + 5, from: i * 10, examined: i*10 + 5}
	}
	want[3].examined = 5000
	want[7].from = -4
	p := NewParts[pelem, int](want)
	if got := p.FirstExaminedPast(4, 4000); got != -1 {
		t.Fatalf("FirstExaminedPast after the only wide element = %d", got)
	}
	// Whole parts lie before the index, and they hold the elements that qualify.
	if got := p.FirstExaminedPast(100, 4000); got != -1 {
		t.Fatalf("FirstExaminedPast from a later part = %d", got)
	}
	if got := p.FirstFromBelow(100, 0); got != -1 {
		t.Fatalf("FirstFromBelow from a later part = %d", got)
	}
	if got := p.FirstStartAtLeast(100, 0); got != 100 {
		t.Fatalf("FirstStartAtLeast from a later part = %d, want 100", got)
	}
	if got := p.FirstExaminedPast(3, 4000); got != 3 {
		t.Fatalf("FirstExaminedPast = %d, want 3", got)
	}
	if got := p.FirstFromBelow(8, 0); got != -1 {
		t.Fatalf("FirstFromBelow after the only low element = %d", got)
	}
	if got := p.FirstFromBelow(0, 0); got != 7 {
		t.Fatalf("FirstFromBelow = %d, want 7", got)
	}
	if got := p.FirstStartAtLeast(0, 1995); got != -1 {
		t.Fatalf("FirstStartAtLeast past every start = %d", got)
	}
	if got := p.FirstStartAtLeast(0, 1990); got != 199 {
		t.Fatalf("FirstStartAtLeast = %d, want 199", got)
	}
}

// TestPartsSummaryExpectations checks the union of the expectations at the greatest far against
// the order in which the elements recorded them, including ties of far across parts.
func TestPartsSummaryExpectations(t *testing.T) {
	a := pelem{start: 0, far: 7, exp: []int{3, 1}, examined: 8}
	b := pelem{start: 1, far: 7, exp: []int{1, 4}, examined: 8}
	c := pelem{start: 2, far: 5, exp: []int{9}, examined: 8}
	d := pelem{start: 3, examined: 8}
	e := pelem{start: 4, far: 7, exp: []int{2, 3}, examined: 8}
	all := []pelem{a, b, c, d, e}
	want := []int{3, 1, 4, 2}
	if got := modelSummary(all).Exp; !slices.Equal(got, want) {
		t.Fatalf("model %v, want %v", got, want)
	}
	for cut := 0; cut <= len(all); cut++ {
		var left, right PartSummary[int]
		for _, x := range all[:cut] {
			left = left.Then(x.Summarize())
		}
		for _, x := range all[cut:] {
			right = right.Then(x.Summarize())
		}
		if got := left.Then(right); got.Far != 7 || !slices.Equal(got.Exp, want) {
			t.Fatalf("cut %d: %+v", cut, got)
		}
	}
	// Shared, not copied, when the later part adds nothing.
	l := a.Summarize()
	r := pelem{far: 7, exp: []int{1}}.Summarize()
	if got := l.Then(r); &got.Exp[0] != &l.Exp[0] {
		t.Fatal("the union copies an unchanged set")
	}
}

func TestPartsPanics(t *testing.T) {
	p := NewParts[pelem, int](randElems(rand.New(rand.NewPCG(5, 6)), 0, 0, 40))
	for name, f := range map[string]func(){
		"At low":     func() { p.At(-1) },
		"At high":    func() { p.At(40) },
		"Split low":  func() { p.Split(-1) },
		"Split high": func() { p.Split(41) },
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

// TestPartsRange checks that the summary of a range of elements is the fold of their summaries, over
// trees built by joins and splits with shifts on parts, for every range of small trees and random
// ranges of large ones, and that it panics outside the tree.
func TestPartsRange(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	for _, size := range []int{1, 2, 15, 16, 17, 33, 64, 300, 1200} {
		want := randElems(rng, 0, 0, size)
		p := NewParts[pelem, int](want)
		cut := rng.IntN(size + 1)
		l, r := p.Split(cut)
		r = r.Shift(-4)
		mixed := slices.Clone(want)
		for i := cut; i < len(mixed); i++ {
			mixed[i] = mixed[i].Shifted(-4)
		}
		for _, tree := range []struct {
			p    ptree
			want []pelem
		}{{p, want}, {JoinParts(l, r), mixed}} {
			ranges := [][2]int{{0, len(tree.want)}, {0, 0}, {len(tree.want), 0}}
			if len(tree.want) <= 40 {
				for from := 0; from <= len(tree.want); from++ {
					for n := 0; from+n <= len(tree.want); n++ {
						ranges = append(ranges, [2]int{from, n})
					}
				}
			} else {
				for range 400 {
					from := rng.IntN(len(tree.want))
					ranges = append(ranges, [2]int{from, rng.IntN(len(tree.want) - from + 1)})
				}
			}
			for _, rg := range ranges {
				got := tree.p.Range(rg[0], rg[1])
				if want := modelSummary(tree.want[rg[0] : rg[0]+rg[1]]); !sumEqual(got, want) {
					t.Fatalf("size %d: Range(%d, %d) = %+v, want %+v", size, rg[0], rg[1], got, want)
				}
			}
		}
	}
	p := NewParts[pelem, int](randElems(rng, 0, 0, 20))
	for _, bad := range [][2]int{{-1, 1}, {0, 21}, {20, 1}, {3, -1}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("Range(%d, %d) did not panic", bad[0], bad[1])
				}
			}()
			p.Range(bad[0], bad[1])
		}()
	}
}

// TestPartsSearchesKeepTheUnboundedLimit searches trees that were shifted by negative and by positive
// deltas, on the root and in parts below it, with the limits that stand for no position (the largest
// and the least int, which a run uses for an edit that has not happened). The limit is moved into the
// frame of each node on the way down, and it must stay unbounded there, not wrap around.
func TestPartsSearchesKeepTheUnboundedLimit(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for _, delta := range []int{-1, -7, -100000, 1, 9, 100000} {
		want := randElems(rng, 0, 100, 700)
		p := NewParts[pelem, int](want)
		// Parts of different frames: the middle shifted, the whole shifted again.
		l, rest := p.Split(200)
		m, r := rest.Split(300)
		p = JoinParts(JoinParts(l, m.Shift(delta)), r).Shift(-delta - 3)
		shifted := slices.Clone(want)
		for i := range shifted {
			if i >= 200 && i < 500 {
				shifted[i] = shifted[i].Shifted(delta)
			}
			shifted[i] = shifted[i].Shifted(-delta - 3)
		}
		checkParts(t, p, shifted)
		for _, from := range []int{0, 1, 250, 499, 699} {
			if got := p.FirstExaminedPast(from, math.MaxInt); got != -1 {
				t.Fatalf("delta %d: FirstExaminedPast(%d, MaxInt) = %d, want -1", delta, from, got)
			}
			if got := p.FirstStartAtLeast(from, math.MaxInt); got != -1 {
				t.Fatalf("delta %d: FirstStartAtLeast(%d, MaxInt) = %d, want -1", delta, from, got)
			}
			if got := p.FirstFromBelow(from, math.MaxInt); got != from {
				t.Fatalf("delta %d: FirstFromBelow(%d, MaxInt) = %d, want %d", delta, from, got, from)
			}
			if got := p.FirstExaminedPast(from, math.MinInt); got != from {
				t.Fatalf("delta %d: FirstExaminedPast(%d, MinInt) = %d, want %d", delta, from, got, from)
			}
			if got := p.FirstFromBelow(from, math.MinInt); got != -1 {
				t.Fatalf("delta %d: FirstFromBelow(%d, MinInt) = %d, want -1", delta, from, got)
			}
			if got := p.FirstStartAtLeast(from, math.MinInt); got != from {
				t.Fatalf("delta %d: FirstStartAtLeast(%d, MinInt) = %d, want %d", delta, from, got, from)
			}
		}
	}
}
