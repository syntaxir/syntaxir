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
	got := m.Reach([]Root{{0, EnterSlot}}, enter, nil)
	want := []Entry{EnterSlot, EnterSlot, EnterWrapper, EnterSlot, 0, 0}
	if !slices.Equal(got, want) {
		t.Errorf("one root: got %v, want %v", got, want)
	}
	// A rule entered both ways has both entries, and a root's own entry is kept.
	got = m.Reach([]Root{{0, EnterSlot}, {2, EnterSlot}, {4, EnterWrapper}}, enter, nil)
	want = []Entry{EnterSlot, EnterSlot, EnterSlot | EnterWrapper, EnterSlot, EnterWrapper, 0}
	if !slices.Equal(got, want) {
		t.Errorf("several roots: got %v, want %v", got, want)
	}
	if got := m.Reach(nil, enter, nil); !slices.Equal(got, make([]Entry, 6)) {
		t.Errorf("no roots: got %v", got)
	}
}

// A text capture calls its rule in a table whose functions call the rule, its twin in a table whose
// functions call the twin, and both in a table that has functions of both kinds; the table says which
// by the rule and the text slot that the capture sets.
func TestReachTextCaptures(t *testing.T) {
	// 0 captures a call of 1 as text and calls 2; 3 is the twin of 1; 4 is unreferenced.
	twin := &Rule{ID: 3}
	body := &Seq{Items: []Node{&Capture{Name: "n", Body: &Call{Rule: 1}, Text: true, Twin: 3}, &Call{Rule: 2}}}
	m := &Module{Rules: []*Rule{{ID: 0, Body: body, Scope: []Slot{{Name: "n", Text: true}}}, {ID: 1, Twin: twin}, {ID: 2}, twin, {ID: 4}}}
	CallGraph(m)
	enter := func(int) Entry { return EnterSlot }
	for _, c := range []struct {
		text TextCalls
		want []Entry
	}{
		{TextRule, []Entry{EnterSlot, EnterSlot, EnterSlot, 0, 0}},
		{TextTwin, []Entry{EnterSlot, 0, EnterSlot, EnterSlot, 0}},
		{TextRule | TextTwin, []Entry{EnterSlot, EnterSlot, EnterSlot, EnterSlot, 0}},
	} {
		text := func(rule, slot int) TextCalls {
			if rule != 0 || slot != 0 {
				t.Fatalf("text asked about the slot %d of the rule %d", slot, rule)
			}
			return c.text
		}
		if got := m.Reach([]Root{{0, EnterSlot}}, enter, text); !slices.Equal(got, c.want) {
			t.Errorf("text %d: got %v, want %v", c.text, got, c.want)
		}
	}
}
