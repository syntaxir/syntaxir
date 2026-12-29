package core

import (
	"slices"
	"testing"
)

func TestReach(t *testing.T) {
	// 0 -> 1, 2; 1 -> 3; 2 -> 3; 3 -> 3 (cycle); 4 -> 1; 5 unreferenced.
	m := &Module{Rules: make([]*Rule, 6), Calls: [][]int{{1, 2}, {3}, {3}, {3}, {1}, nil}}
	enter := func(rule int) Entry {
		if rule == 2 {
			return EnterWrapper
		}
		return EnterSlot
	}
	got := m.Reach([]Root{{0, EnterSlot}}, enter, false)
	want := []Entry{EnterSlot, EnterSlot, EnterWrapper, EnterSlot, 0, 0}
	if !slices.Equal(got, want) {
		t.Errorf("one root: got %v, want %v", got, want)
	}
	// A rule entered both ways has both entries, and a root's own entry is kept.
	got = m.Reach([]Root{{0, EnterSlot}, {2, EnterSlot}, {4, EnterWrapper}}, enter, false)
	want = []Entry{EnterSlot, EnterSlot, EnterSlot | EnterWrapper, EnterSlot, EnterWrapper, 0}
	if !slices.Equal(got, want) {
		t.Errorf("several roots: got %v, want %v", got, want)
	}
	if got := m.Reach(nil, enter, false); !slices.Equal(got, make([]Entry, 6)) {
		t.Errorf("no roots: got %v", got)
	}
}

// A text capture calls the twin of the rule whose value it builds, in every table: the call graph
// holds the twin, and the rule is not reached through the capture.
func TestReachTextCaptures(t *testing.T) {
	// 0 captures a call of 3, the twin of 1, as text and calls 2; 4 is unreferenced.
	twin := &Rule{ID: 3}
	body := &Seq{Items: []Node{&Capture{Name: "n", Body: &Call{Rule: 3}, Text: true, Of: 1}, &Call{Rule: 2}}}
	m := &Module{Rules: []*Rule{{ID: 0, Body: body, Scope: []Slot{{Name: "n", Text: true}}}, {ID: 1, Twin: twin}, {ID: 2}, twin, {ID: 4}}}
	CallGraph(m)
	enter := func(int) Entry { return EnterSlot }
	want := []Entry{EnterSlot, 0, EnterSlot, EnterSlot, 0}
	if got := m.Reach([]Root{{0, EnterSlot}}, enter, false); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// In a parser of Documents a reached twin of a merged rule enters its rule, in the way of a call, and
// what the rule calls; in other parsers it does not, nor does the twin of a rule that is not merged.
func TestReachMergedRules(t *testing.T) {
	// 0 calls the twins 3 and 4 of 1 and 2, of which 1 is merged; 1 calls 5 and 2 calls 6.
	merged, twin := &Rule{ID: 3, Policy: Policy{Merged: true}}, &Rule{ID: 4}
	m := &Module{Rules: []*Rule{{ID: 0}, {ID: 1, Twin: merged}, {ID: 2, Twin: twin}, merged, twin, {ID: 5}, {ID: 6}},
		Calls: [][]int{{3, 4}, {5}, {6}, nil, nil, nil, nil}}
	enter := func(rule int) Entry {
		if rule == 1 {
			return EnterWrapper
		}
		return EnterSlot
	}
	for document, want := range map[bool][]Entry{
		false: {EnterSlot, 0, 0, EnterSlot, EnterSlot, 0, 0},
		true:  {EnterSlot, EnterWrapper, 0, EnterSlot, EnterSlot, EnterSlot, 0},
	} {
		if got := m.Reach([]Root{{0, EnterSlot}}, enter, document); !slices.Equal(got, want) {
			t.Errorf("document %v: got %v, want %v", document, got, want)
		}
	}
}
