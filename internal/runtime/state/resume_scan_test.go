//go:build !sxir_budget_controls_reference

package state

import (
	"slices"
	"testing"
)

// resyncPolls returns the steps (budget.poll) of each call of RunResync on r, which a parse makes
// before each element that it evaluates after the edit, at the positions at: each step is an old
// element that the search or the scan of the call passes.
func resyncPolls(t *testing.T, r *RunState, at []int) (polls []int, resynced bool) {
	t.Helper()
	p := docParser()
	for _, pos := range at {
		p.Pos = pos
		p.Control.SinceCheck = 0
		ok := p.RunResync(r)
		polls = append(polls, int(p.Control.SinceCheck))
		if ok {
			return polls, true
		}
	}
	return polls, false
}

// Looking for the old element after the edit to resync at charges nothing, so its work must be bounded
// by the old run (spec/runtime/documents.md, "Work of a Document Parse"): a look is a search of the old
// run for the element that starts where the next element would and, if it finds one past the bar, a
// search for an element after it that examined the edit, each one step over the summaries of the old run
// whatever its length, and a look before the bar that an earlier look set stops after the first. Here
// every old element after the edit starts where an evaluated element would, and only the last examined
// input before the end of the edit, so a look that searched element by element would scan the rest of
// the old run again.
func TestRunResyncTakesAtMostTwoSteps(t *testing.T) {
	t.Parallel()
	const n = 100
	// run returns the run over the old elements, each moved to start 10 further, after change(elems)
	// if change is not nil.
	run := func(change func([]RunElem)) *RunState {
		r := &RunState{J: -1, Max: -1, Shiftable: true, EditStart: 0, EditEnd: 1}
		elems := oldRun(n, nil)
		for i := range elems {
			elems[i].Start += 10
			elems[i].From += 10
		}
		if change != nil {
			change(elems)
		}
		r.SetOld(elems, nil)
		return r
	}
	at := make([]int, n)
	for i := range at {
		at[i] = 10 + 2*i
	}
	// steps returns the steps of the looks that the expected run makes: two for the look that searches
	// for the bar, and one for each look before the bar it found.
	steps := func(barred, looks int) []int {
		s := []int{2}
		for len(s) < looks {
			if len(s) < barred {
				s = append(s, 1)
			} else {
				s = append(s, 2)
			}
		}
		return s
	}

	// Barred by the last old element: no look resyncs; the first finds the bar, and each later look
	// stops at it.
	r := run(func(elems []RunElem) { elems[n-1].From = 0 })
	polls, resynced := resyncPolls(t, r, at)
	if want := steps(n, n); resynced || !slices.Equal(polls, want) {
		t.Fatalf("resynced %t after the steps %v, want %v", resynced, polls, want)
	}

	// Not barred: the first look resyncs at the first old element.
	r = run(nil)
	polls, resynced = resyncPolls(t, r, at)
	if !resynced || !slices.Equal(polls, []int{2}) || r.J != 0 {
		t.Fatalf("resynced %t at %d after the steps %v", resynced, r.J, polls)
	}

	// Barred in the middle: the looks before the bar fail at one step each; the first look past it
	// resyncs there.
	r = run(func(elems []RunElem) { elems[n/2].From = 0 })
	polls, resynced = resyncPolls(t, r, at)
	if want := steps(n/2+1, n/2+2); !resynced || r.J != n/2+1 || !slices.Equal(polls, want) {
		t.Fatalf("resynced %t at %d after the steps %v, want %v", resynced, r.J, polls, want)
	}
}
