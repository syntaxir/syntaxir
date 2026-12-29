package core

import (
	"maps"
	"testing"
)

// TestInPlaceShapes checks which rules a function can evaluate in place of their call, and that each
// comes with its caller.
func TestInPlaceShapes(t *testing.T) {
	started := func(m *Module, starts ...int) *Module {
		m.Starts = starts
		return m
	}
	policy := func(r *Rule, set func(*Policy)) *Rule {
		set(&r.Policy)
		return r
	}
	for _, c := range []struct {
		name string
		m    func() *Module
		want map[int]int
	}{
		{"one call each, nested", func() *Module {
			return module(rule(0, "a", seq(lit("x"), &Call{Rule: 1})), rule(1, "b", choice(&Call{Rule: 2}, lit("y"))), rule(2, "c", lit("z")))
		}, map[int]int{1: 0, 2: 1}},
		{"two calls", func() *Module {
			return module(rule(0, "a", seq(&Call{Rule: 1}, &Call{Rule: 1})), rule(1, "b", lit("y")))
		}, map[int]int{}},
		{"calls from two rules", func() *Module {
			return module(rule(0, "a", seq(&Call{Rule: 1}, &Call{Rule: 2})), rule(1, "b", lit("y")), rule(2, "c", seq(lit("z"), &Call{Rule: 1})))
		}, map[int]int{2: 0}},
		{"a call of the rule itself", func() *Module {
			return module(rule(0, "a", &Call{Rule: 1}), rule(1, "b", choice(seq(lit("y"), &Call{Rule: 1}), lit("z"))))
		}, map[int]int{}},
		{"a call that closes a cycle through the start rule", func() *Module {
			return module(rule(0, "a", choice(&Call{Rule: 1}, lit("x"))), rule(1, "b", seq(lit("("), &Call{Rule: 0}, lit(")"))))
		}, map[int]int{1: 0}},
		{"a memoized rule", func() *Module {
			return module(rule(0, "a", &Call{Rule: 1}), memoized(rule(1, "b", lit("y"))))
		}, map[int]int{}},
		{"a rule that only Documents memoize", func() *Module {
			return module(rule(0, "a", &Call{Rule: 1}), policy(memoized(rule(1, "b", lit("y"))), func(p *Policy) { p.Transient = true }))
		}, map[int]int{1: 0}},
		{"a leader", func() *Module {
			return module(rule(0, "a", &Call{Rule: 1}), leader(rule(1, "b", lit("y"))))
		}, map[int]int{}},
		{"a rule that reads a variable", func() *Module {
			return module(rule(0, "a", &Call{Rule: 1}), policy(rule(1, "b", lit("y")), func(p *Policy) { p.Vars = []string{"x"} }))
		}, map[int]int{}},
		{"an uncalled rule", func() *Module {
			return module(rule(0, "a", lit("x")), rule(1, "b", lit("y")))
		}, map[int]int{}},
	} {
		m := started(c.m(), 0)
		analyzed(t, m)
		if got := m.InPlaceShapes(); !maps.Equal(got, c.want) {
			t.Errorf("%s: the rules in place and their callers are %v, want %v", c.name, got, c.want)
		}
	}
	m := started(module(rule(0, "a", &Call{Rule: 1}), rule(1, "b", lit("y"))), 0, 1)
	analyzed(t, m)
	if got := m.InPlaceShapes(); len(got) != 0 {
		t.Errorf("a start rule is evaluated in place: %v", got)
	}
}
