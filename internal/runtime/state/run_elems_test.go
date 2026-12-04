package state

import (
	"testing"

	allocsof "syntaxir.dev/sxir/internal/bench/allocs"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// runOf returns a repetition site whose elements each advance the position by one, until it has
// advanced n times from the position that the run started at, which ends the run with a failed element.
func runOf(id, n int, inner func(p *Parser) bool) *RunSite {
	count := 0
	return &RunSite{Id: id, Min: 0, Max: -1, M: func(p *Parser) (*value.Node, bool) {
		if count++; count > n {
			count = 0
			return nil, false
		}
		if inner != nil && !inner(p) {
			return nil, false
		}
		p.Pos++
		return nil, true
	}}
}

// TestRunElementsAreNotAllocatedForEachRun holds the new elements of the runs of a parse to one stack:
// the objects that a parse allocates for runs that are not recorded do not grow with their number, only
// with the depth and length of the runs, and the stack is empty after each run, whether it ended, failed
// or was abandoned.
func TestRunElementsAreNotAllocatedForEachRun(t *testing.T) {
	objects := func(runs int) uint64 {
		p := docParser()
		rs := runOf(1, minRecordedLen-1, nil)
		o, _ := allocsof.Count(func() {
			p.Pos = 0
			for range runs {
				if _, ok := p.ResumeRepeat(rs); !ok {
					t.Fatal("the repetition failed")
				}
				if len(p.runElems) != 0 {
					t.Fatalf("%d elements left on the stack", len(p.runElems))
				}
			}
		})
		return o
	}
	one, two, four := objects(1000), objects(2000), objects(4000)
	t.Logf("objects at 1x, 2x, 4x: %d, %d, %d", one, two, four)
	if two > one+8 || four > two+8 {
		t.Fatalf("objects at 1x, 2x, 4x: %d, %d, %d; the runs allocate in proportion to their number", one, two, four)
	}
}

// TestRunElementsOfNestedRuns checks the records of a run whose elements each run a nested repetition,
// some of which end the nested run with a cut and so abandon it without a finish: the stack of run elements
// holds the new elements of the outer run intact, and is empty at the end.
func TestRunElementsOfNestedRuns(t *testing.T) {
	p := docParser()
	p.SetTuning(Tuning{MinRec: 1})
	elem := 0
	var outer *RunSite
	inner := func(p *Parser) bool {
		elem++
		site := runOf(2, 3, nil)
		if elem%3 == 0 {
			// An element of the nested run that cuts: the run is abandoned, its elements not recorded.
			site.M = func(p *Parser) (*value.Node, bool) { p.Pos++; p.Cut = true; return nil, false }
			site.Min = 1
		}
		_, ok := p.ResumeRepeat(site)
		return ok || p.Cut
	}
	outer = runOf(1, 9, inner)
	var ends []int
	m := outer.M
	outer.M = func(p *Parser) (*value.Node, bool) {
		v, ok := m(p)
		if ok {
			ends = append(ends, p.Pos)
		}
		return v, ok
	}
	if _, ok := p.ResumeRepeat(outer); !ok {
		t.Fatal("the outer repetition failed")
	}
	if len(p.runElems) != 0 {
		t.Fatalf("%d elements left on the stack", len(p.runElems))
	}
	rec := p.Runs[RunKey{Site: 1}]
	if rec == nil || rec.Elems.Len() != len(ends) || len(ends) == 0 {
		t.Fatalf("the outer run recorded %v for the elements ending at %v", rec, ends)
	}
	for i, end := range ends {
		if got := rec.Elems.At(i); got.end != end {
			t.Fatalf("element %d = %+v, want the end %d", i, got, end)
		}
	}
}
