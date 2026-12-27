package core

import "testing"

// TestKeepsCallState checks which bodies need the state that a rule call saves: those with a node that
// writes the cut flag, the captures, the frames or the variables, at any depth, and those with a node
// that the runtime evaluates in a scope of its own.
func TestKeepsCallState(t *testing.T) {
	lit := func() Node { return &Lit{Text: "a"} }
	for _, c := range []struct {
		name string
		body Node
		want bool
	}{
		{"nothing", nil, true},
		{"terminals", &Seq{Items: []Node{lit(), &ClassNode{}, &Any{}, &Anchor{}, &Scan{}, &ClassRun{}}}, true},
		{"structure", &Choice{Alts: []*Alt{{Body: &Opt{Body: lit()}}, {Body: &Look{Body: &Label{Body: lit()}}}, {Body: &Drop{Body: &Text{Body: lit()}}}}}, true},
		{"a call", &Seq{Items: []Node{&Call{}, lit()}}, true},
		{"a predicate", &Seq{Items: []Node{lit(), &Pred{}}}, true},
		{"a repetition", &Repeat{Body: lit(), Max: -1}, true},
		{"a repetition whose element has a scope", &Repeat{Body: lit(), Max: -1, Scope: []Slot{{Name: "x"}}}, false},
		{"a cut", &Seq{Items: []Node{lit(), &Cut{}}}, false},
		{"a cut that a choice confines", &Choice{Alts: []*Alt{{Body: &Seq{Items: []Node{lit(), &Cut{}}}}, {Body: lit()}}}, false},
		{"a capture", &Opt{Body: &Capture{Body: lit()}}, false},
		{"a binding in a lookahead", &Look{Body: &BindNode{}}, false},
		{"a nesting", &Nest{Body: lit()}, false},
		{"a recovery", &Recover{Body: lit(), Skip: &Any{}}, false},
		{"a missing token", &Missing{Body: &Lit{Text: "a"}}, false},
		{"an Operators Rule", &OperatorsRule{}, false},
	} {
		if got := KeepsCallState(c.body); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
