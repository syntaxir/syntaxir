package libgo

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestRunReplayOfASpanMatchesItsElements holds the replay of a span of old elements to what evaluating each of them
// did, merged one by one with the primitives of the parse: the examined input, the start of it, the farthest failure
// with its expectations, the position, the count, the end of the run and the statistics, whether the span is moved or
// not, shorter or longer than a block of 256 moved elements, with an empty last element or a maximum that ends the run.
func TestRunReplayOfASpanMatchesItsElements(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	elems := func(n int, emptyLast bool) []runElem {
		out := make([]runElem, n)
		s := 0
		for i := range out {
			length := 1 + rng.IntN(4)
			e := runElem{start: s, end: s + length, from: max(0, s-rng.IntN(3)), examined: s + length + rng.IntN(5)}
			if i == n-1 && emptyLast {
				e.end = e.start
				e.examined = e.start + rng.IntN(3)
			}
			if rng.IntN(3) > 0 {
				e.far = e.start + rng.IntN(6)
				if rng.IntN(4) == 0 {
					e.far = s + length + 2
				}
				for j := 0; j < 1+rng.IntN(4); j++ {
					e.exp = append(e.exp, ExpID(1+rng.IntN(6)))
				}
			}
			out[i] = e
			s += length
		}
		return out
	}
	type state struct {
		examined, low, far, pos, count, resumed, reused, pending int
		done                                                     bool
		exp                                                      string
	}
	for _, n := range []int{1, 2, 7, 300, 3*256 + 5} {
		for _, shift := range []int{0, 9} {
			for _, mode := range []string{"plain", "empty last", "max"} {
				t.Run(fmt.Sprintf("%d elements, shift %d, %s", n, shift, mode), func(t *testing.T) {
					old := elems(n, mode == "empty last")
					mk := func() (*Parser, *RunState) {
						p := &Parser{g: &grammar{}, Expectations: true, track: true, Document: &documentState{}}
						p.docLow = 1 << 30
						p.units.ctx = context.Background() // the parse observes a context, so that each step counts
						r := &RunState{Max: -1, J: -1, old: valueimpl.NewParts[runElem, ExpID](old)}
						if mode == "max" {
							r.Max = max(1, n-2)
						}
						return p, r
					}
					take := n
					if mode == "max" {
						take = max(1, n-2)
					}
					snap := func(p *Parser, r *RunState) state {
						return state{p.docExamined, p.docLow, p.farthest, p.Pos, r.Count, p.Document.stats.Resumed, p.Document.stats.Reused,
							r.Pending, r.Done, fmt.Sprint(p.exp[p.expBase:])}
					}
					p, r := mk()
					p.runReplay(r, 0, take, shift, 0)
					// A span that no edit moved is one step at which the parse observes its context; the elements that
					// an edit moved are one step for each block of 256.
					steps := 1
					if shift != 0 {
						steps = (take + 255) / 256
					}
					if flatDocumentRuns {
						steps = take // the reference build takes a step for each reused element
					}
					// The count starts again at each interval, at which the parse observes its context.
					if want := uint64(steps) % uint64(budgetCheckInterval); p.units.polls != want {
						t.Fatalf("the replay counted %d steps toward the observation interval, want %d (of %d steps)", p.units.polls, want, steps)
					}
					model, rm := mk()
					for _, e := range old[:take] {
						model.documentTouch(e.examined + shift)
						model.documentTouchFrom(e.from + shift)
						if len(e.exp) > 0 && e.far+shift >= model.farthest {
							model.MergeExpected(e.far+shift, e.exp)
						}
						model.Pos = e.end + shift
					}
					rm.Count, rm.Pending = take, take
					model.Document.stats.Resumed, model.Document.stats.Reused = take, take
					rm.Done = old[take-1].end == old[take-1].start || rm.Max >= 0 && take >= rm.Max
					if a, b := snap(p, r), snap(model, rm); a != b {
						t.Fatalf("a span leaves %+v; the model %+v", a, b)
					}
				})
			}
		}
	}
}

// TestRunPrefixAndTailReplayAtMostTheMaximum holds that the prefix, and the tail after the edit, replay no more
// old elements than the run may still take, and that the run then ends: an old run longer than the maximum of its
// repetition is cut at the maximum.
func TestRunPrefixAndTailReplayAtMostTheMaximum(t *testing.T) {
	old := make([]runElem, 50)
	for i := range old {
		old[i] = runElem{start: 2 * i, end: 2*i + 2, from: 2 * i, examined: 2*i + 2}
	}
	mk := func(max int) (*Parser, *RunState) {
		p := &Parser{g: &grammar{}, Expectations: true, track: true, Document: &documentState{}}
		p.docLow = 1 << 30
		r := &RunState{Max: max, J: -1, EditStart: 1 << 30, EditEnd: 1 << 30, old: valueimpl.NewParts[runElem, ExpID](old)}
		return p, r
	}
	p, r := mk(20)
	if !p.runPrefix(r) || r.Count != 20 || r.K != 20 || r.Pending != 20 || !r.Done || p.Pos != 40 {
		t.Fatalf("prefix: count %d, k %d, pending %d, done %v, at %d", r.Count, r.K, r.Pending, r.Done, p.Pos)
	}
	p, r = mk(20)
	r.J, r.EditDelta, r.Shiftable = 10, 2, true
	if !p.runTail(r) || r.Count != 20 || r.T != 20 || r.Pending != 20 || !r.Done {
		t.Fatalf("tail: count %d, t %d, pending %d, done %v", r.Count, r.T, r.Pending, r.Done)
	}
}
