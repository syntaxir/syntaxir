package state

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// SummarizeAll gives a leaf the summary that combining those of its elements gives.
func TestRunElemsSummary(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 22))
	for range 2000 {
		elems := make([]RunElem, 1+rng.IntN(32))
		var want valueimpl.PartSummary[ExpID]
		for i := range elems {
			e := RunElem{Start: 10 * i, end: 10*i + 5, From: 10*i - rng.IntN(30), examined: 10*i + rng.IntN(40), far: rng.IntN(4)}
			for range rng.IntN(3) {
				e.exp = append(e.exp, ExpID(rng.IntN(5)))
			}
			if len(e.exp) == 2 && e.exp[0] == e.exp[1] {
				e.exp = e.exp[:1] // a set holds an item once
			}
			elems[i] = e
			want = want.Then(e.Summarize())
		}
		if got := elems[0].SummarizeAll(elems); !reflect.DeepEqual(got, want) {
			t.Fatalf("the summary of %+v is %+v, want %+v", elems, got, want)
		}
	}
}

// A record takes the form that a run searches once, with the list of the values if the run built one: a run of more
// elements than a leaf holds is recorded in it, and that of a shorter run gets it at the first search, not at the
// start of the run that takes it over. Another run that takes the same record over makes nothing.
func TestRunRecordTakenOverOnce(t *testing.T) {
	for _, list := range []bool{false, true} {
		for _, n := range []int{8, 32, 33, 64, 65, 5000} {
			p := &Parser{Runs: map[RunKey]*RunRecord{}}
			first := &RunState{J: -1, Count: n, Key: RunKey{1, 0}}
			for i := range n {
				p.runAdd(first, false, 2*i, 2*i+2, 2*i, 2*i+2, 0, nil, nil)
			}
			p.runRecord(first)
			rec, values := p.Runs[first.Key], 0
			if list {
				rec.setValues(make([]*valueimpl.Node, n))
				values = n
			}
			if inTree := rec.Spans != nil; inTree != (n > 32) || rec.Len() != n || rec.listLen() != values {
				t.Fatalf("%d elements: recorded %d and %d values, in a tree %v", n, rec.Len(), rec.listLen(), inTree)
			}
			if rec.Spans != nil && (rec.Vals != nil || runListLen(rec.Spans.List) != values) {
				t.Fatalf("%d elements: the record keeps %d values outside the form that a run searches", n, len(rec.Vals))
			}
			take := func() *RunSpans {
				r := &RunState{J: -1, Key: first.Key, spare: new(runOld)}
				before := rec.Spans
				if started := testing.AllocsPerRun(1, func() { p.runTakeHere(r) }); started != 0 || rec.Spans != before || r.OldLen() != n {
					t.Fatalf("%d elements: taking the record over made %v objects", n, started)
				}
				if at := r.oldSeek(0, 2*(n-1)); at != n-1 {
					t.Fatalf("%d elements: the last is found at %d", n, at)
				}
				if got := runListLen(rec.taken().List); got != values || rec.Vals != nil {
					t.Fatalf("%d elements: the form that a run searches has %d values, want %d", n, got, values)
				}
				return rec.Spans
			}
			spans := take()
			if made := testing.AllocsPerRun(1, func() { rec.taken() }); take() != spans || made != 0 {
				t.Fatalf("%d elements: another run that takes the record over makes %v objects", n, made)
			}
		}
	}
}

// The memory count of a parse counts the list of a run once, as the flat list of its length, both when the run
// evaluated every element and when it reused them: the values that its record keeps in nodes of its own, and the
// spans that it shares, count nothing there.
func TestRunListCountsAsFlatList(t *testing.T) {
	for _, own := range []bool{false, true} {
		for _, n := range []int{1, 8, 32, 33, 400, 5000} {
			parser := func() *Parser {
				p := &Parser{Runs: map[RunKey]*RunRecord{}}
				if own {
					p.own = &ownValues{}
				}
				return p
			}
			p := parser()
			vals := make([]*valueimpl.Node, n)
			for i := range vals {
				vals[i] = new(valueimpl.Node)
			}
			flat := parser()
			flat.Nodes(n)

			first := &RunState{J: -1, Count: n, Key: RunKey{1, 0}}
			for i := range n {
				p.runAdd(first, false, 2*i, 2*i+2, 2*i, 2*i+2, 0, nil, nil)
			}
			p.runRecord(first)
			rec := p.Runs[first.Key]
			p.KidStack = append(p.KidStack, vals...)
			p.RunList(first, 0, false)
			if p.MemUsed != flat.MemUsed {
				t.Fatalf("%d values, own %v: the list of a run that evaluated them counts %d bytes, a flat list %d", n, own, p.MemUsed, flat.MemUsed)
			}

			p = parser()
			again := &RunState{K: n, J: -1, Count: n, Key: first.Key}
			again.takeOver(rec)
			p.RunList(again, 0, false)
			if p.MemUsed != flat.MemUsed {
				t.Fatalf("%d values, own %v: the list of a run that reused them counts %d bytes, a flat list %d", n, own, p.MemUsed, flat.MemUsed)
			}
		}
	}
}

// Two spans of the same length in one run, as the elements before an edit and those after it can be, have each its
// own summary, in either order and when asked for again.
func TestRunSpanSummary(t *testing.T) {
	const n = 100
	elems := make([]RunElem, n)
	for i := range elems {
		elems[i] = RunElem{Start: 2 * i, end: 2*i + 2, From: 2 * i, examined: 2*i + 3, far: 2*i + 2, exp: []ExpID{ExpID(i % 7)}}
	}
	r := &RunState{J: -1}
	r.takeOver(&RunRecord{Spans: &RunSpans{Parts: NewRunParts(elems)}})
	for _, i := range []int{0, n / 2, 0, 0, n/2 - 1, n / 2} {
		want := elems[0].SummarizeAll(elems[i : i+n/2])
		if got := *r.spanSummary(i, n/2); got.Count != want.Count || got.Start != want.Start || got.From != want.From ||
			got.Examined != want.Examined || got.Far != want.Far || !slices.Equal(got.Exp, want.Exp) {
			t.Fatalf("the summary of %d elements from %d is %+v, want %+v", n/2, i, got, want)
		}
	}
}
