//go:build !sxir_budget_controls_reference

package state

import "testing"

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
// by the old run (spec/runtime/documents.md, "Work of a Document Parse"): the search and the scan are each
// one search of the tree of parts of the old run, so a look takes at most two steps (budget.poll)
// however long the old run is and however many evaluated elements look again. Here every old element
// after the edit starts where an evaluated element would, and only the last examined input before the end
// of the edit, so each look would scan the rest of the old run again if the scan were not remembered.
func TestRunResyncStepsDoNotGrowWithTheOldRun(t *testing.T) {
	t.Parallel()
	const n = 1000
	// run returns a run whose old elements start from 10 and are changed by edit.
	run := func(edit func(old []RunElem)) *RunState {
		old := oldRun(n, nil)
		for i := range old {
			old[i].Start += 10
			old[i].From += 10
		}
		if edit != nil {
			edit(old)
		}
		return RunWithOldPtr(RunState{J: -1, Max: -1, Shiftable: true, EditStart: 0, EditEnd: 1}, NewRunParts(old))
	}
	at := make([]int, n)
	for i := range at {
		at[i] = 10 + 2*i
	}

	// Barred by the last old element: no look resyncs. The first look takes a search and a scan; the
	// scan is remembered, so each later look takes the search only.
	r := run(func(old []RunElem) { old[n-1].From = 0 })
	polls, resynced := resyncPolls(t, r, at)
	if resynced || len(polls) != n || polls[0] != 2 {
		t.Fatalf("resynced %t after %d looks, the first with %d steps: %v", resynced, len(polls), polls[0], polls[:3])
	}
	for i, k := range polls[1:] {
		if k > 1 {
			t.Fatalf("look %d took %d steps, want the search only", i+1, k)
		}
	}

	// Not barred: the first look resyncs at the first old element, in a search and a scan.
	r = run(nil)
	polls, resynced = resyncPolls(t, r, at)
	if !resynced || len(polls) != 1 || polls[0] != 2 || r.J != 0 {
		t.Fatalf("resynced %t at %d after the steps %v", resynced, r.J, polls)
	}

	// Barred in the middle: the looks before the bar fail without a second scan; the first look past
	// it scans once and resyncs there.
	r = run(func(old []RunElem) { old[n/2].From = 0 })
	polls, resynced = resyncPolls(t, r, at)
	scans := 0
	for _, k := range polls {
		if k > 2 {
			t.Fatalf("a look took %d steps: %v", k, polls)
		}
		scans += k - 1
	}
	if !resynced || r.J != n/2+1 || scans != 2 {
		t.Fatalf("resynced %t at %d, %d scans: %v", resynced, r.J, scans, polls)
	}
}
