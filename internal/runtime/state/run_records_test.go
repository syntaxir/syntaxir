package state

import (
	"math/rand/v2"
	"reflect"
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

// A record takes the form that a run searches once: a run of more elements than a leaf holds is recorded in
// it, and that of a shorter run gets it at the first search, not at the start of the run that takes it
// over. Another run that takes the same record over makes nothing.
func TestRunRecordTakenOverOnce(t *testing.T) {
	for _, n := range []int{8, 32, 33, 64, 65, 5000} {
		p := &Parser{Runs: map[RunKey]*RunRecord{}}
		first := &RunState{J: -1, Count: n, Key: RunKey{1, 0}}
		for i := range n {
			p.runAdd(first, false, 2*i, 2*i+2, 2*i, 2*i+2, 0, nil, nil)
		}
		p.runRecord(first)
		rec := p.Runs[first.Key]
		if inTree := rec.Spans != nil; inTree != (n > 32) || rec.Len() != n {
			t.Fatalf("%d elements: recorded %d, in a tree %v", n, rec.Len(), inTree)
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
			return rec.Spans
		}
		spans := take()
		if made := testing.AllocsPerRun(1, func() { rec.taken() }); take() != spans || made != 0 {
			t.Fatalf("%d elements: another run that takes the record over makes %v objects", n, made)
		}
	}
}
