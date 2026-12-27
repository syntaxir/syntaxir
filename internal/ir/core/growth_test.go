package core

import (
	"slices"
	"testing"
)

// leader returns r as a left-recursion leader.
func leader(r *Rule) *Rule {
	r.Policy.Leader = true
	return r
}

// memoized returns r as a rule that an ordinary parse memoizes.
func memoized(r *Rule) *Rule {
	r.Policy.Memo = true
	return r
}

// TestGrowthShapes checks the shape of the growth of a leader, rule 0 of each module, with and
// without the inline form: its step rules, the number of its inline step alternatives and its left
// calls, and that a leader outside the shape has none.
func TestGrowthShapes(t *testing.T) {
	left := func() *Call { return &Call{Rule: 0} }
	captured := func(n Node) Node { return &Capture{Slot: 0, Name: "l", Body: n} }
	for _, c := range []struct {
		name string
		m    func() *Module
		// steps are the step rules and inline the inline step alternatives with the inline form;
		// without it, the shape is the same if inline is 0 and there is none otherwise.
		steps  []int
		inline int
	}{
		{"step rules", func() *Module {
			return module(
				leader(rule(0, "a", choice(&Call{Rule: 1}, captured(&Call{Rule: 2}), lit("y")), "l")),
				rule(1, "b", seq(captured(left()), lit("x")), "l"),
				rule(2, "c", seq(left(), lit("z"), left())))
		}, []int{1, 2}, 0},
		{"inline", func() *Module {
			return module(leader(rule(0, "a", choice(seq(captured(left()), lit("x")), captured(seq(left(), lit("z"), left())), lit("y")), "l")))
		}, nil, 2},
		{"inline and a step rule", func() *Module {
			return module(leader(rule(0, "a", choice(seq(left(), lit("x")), &Call{Rule: 1}, lit("y")))), rule(1, "b", seq(left(), lit("z"))))
		}, []int{1}, 1},
		{"base alternative first", func() *Module {
			return module(leader(rule(0, "a", choice(lit("y"), seq(left(), lit("x"))))))
		}, nil, 1},
		{"base alternative that calls the leader later", func() *Module {
			return module(leader(rule(0, "a", choice(seq(left(), lit("x")), seq(lit("("), left(), lit(")")), lit("y")))))
		}, nil, 1},
		{"no choice", func() *Module {
			return module(leader(rule(0, "a", seq(&Opt{Body: left()}, lit("x")))))
		}, nil, 0},
		{"nullable leader", func() *Module {
			return module(leader(rule(0, "a", choice(seq(left(), lit("x")), &Opt{Body: lit("y")}))))
		}, nil, 0},
		{"base alternative that reaches the leader", func() *Module {
			return module(leader(rule(0, "a", choice(seq(left(), lit("x")), &Call{Rule: 1}, lit("y")))), rule(1, "b", seq(&Opt{Body: lit("-")}, left())))
		}, nil, 0},
		{"suffix that reaches the leader through a nullable item", func() *Module {
			// The rest of the sequence begins with a left call of a again.
			return module(leader(rule(0, "a", choice(seq(left(), &Opt{Body: lit("-")}, left()), lit("y")))))
		}, nil, 0},
		{"step rule called twice", func() *Module {
			return module(leader(rule(0, "a", choice(&Call{Rule: 1}, lit("y")))), rule(1, "b", seq(left(), lit("x"))), rule(2, "c", &Call{Rule: 1}))
		}, nil, 0},
		{"memoized step rule", func() *Module {
			return module(leader(rule(0, "a", choice(&Call{Rule: 1}, lit("y")))), memoized(rule(1, "b", seq(left(), lit("x")))))
		}, nil, 0},
		{"call with a binding level", func() *Module {
			return module(leader(rule(0, "a", choice(seq(&Call{Rule: 0, Level: 1}, lit("x")), lit("y")))))
		}, nil, 0},
		{"no leader", func() *Module {
			return module(rule(0, "a", choice(seq(lit("x"), left()), lit("y"))))
		}, nil, 0},
	} {
		m := c.m()
		analyzed(t, m)
		g, ok := m.GrowthShapes(true)[0]
		if ok != (len(c.steps) > 0 || c.inline > 0) || !slices.Equal(g.Steps, c.steps) || g.Inline != c.inline {
			t.Errorf("%s: shape %+v, %t, want steps %v and %d inline alternatives", c.name, g, ok, c.steps, c.inline)
		}
		if len(g.Left) != len(c.steps)+c.inline {
			t.Errorf("%s: %d left calls, want one for each step alternative", c.name, len(g.Left))
		}
		for _, l := range g.Left {
			if l.Rule != 0 {
				t.Errorf("%s: a left call of rule %d", c.name, l.Rule)
			}
		}
		if _, plain := m.GrowthShapes(false)[0]; plain != (len(c.steps) > 0 && c.inline == 0) {
			t.Errorf("%s: a shape without the inline form: %t", c.name, plain)
		}
	}
}
