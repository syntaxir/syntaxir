package core

import (
	"slices"
	"testing"
)

// TestTriviaGuardOf checks the guards through leading trivia: the way to a sequence that begins with
// the call of a scan rule and goes on with a literal, a class or a choice of them, through captures
// and calls of rules that may be passed, and none where the way meets a rule that is memoized, a
// leader, reads variables or is called at a binding level, or where the scan rule or the terminal has
// another form. The scan rule must make no value, whatever its action is: the skip would leave out
// what the rule does after its walk. It must be no threshold rule, as the value-free twin of a scan rule
// with an action is one: the skip would leave out the entry of a long evaluation. An action of another rule on the way never runs, since the rule
// fails with the terminal, so it keeps the guard.
func TestTriviaGuardOf(t *testing.T) {
	sp := class(' ', ' ')
	digit := class('0', '9')
	m := module(
		rule(0, "ws", &Scan{Class: sp.Class, Max: -1}),
		rule(1, "neg", seq(&Call{Rule: 0}, &Capture{Slot: 0, Name: "op", Body: &Text{Body: choice(lit("-"), lit("+"))}}, &Call{Rule: 1}), "op"),
		rule(2, "sign", &Call{Rule: 1}),
		rule(3, "digits", seq(&Call{Rule: 0}, digit)),
		rule(4, "memo", &Call{Rule: 3}),
		rule(5, "plus", &Scan{Class: sp.Class, Min: 1, Max: -1}),
		rule(6, "plusway", seq(&Call{Rule: 5}, lit("x"))),
		rule(7, "empty", seq(&Call{Rule: 0}, lit(""))),
		rule(8, "call", seq(&Call{Rule: 0}, &Call{Rule: 3})),
		rule(9, "vars", &Call{Rule: 3}),
		rule(10, "alone", &Call{Rule: 0}),
		rule(11, "mixed", seq(&Call{Rule: 0}, choice(lit("a"), &Call{Rule: 3}))),
		rule(12, "constant", &Scan{Class: sp.Class, Max: -1}),
		rule(13, "constantway", seq(&Call{Rule: 12}, lit("x"))),
		rule(14, "scoped", &Scan{Class: sp.Class, Max: -1}),
		rule(15, "scopedway", seq(&Call{Rule: 14}, lit("x"))),
		rule(16, "actionway", seq(&Call{Rule: 0}, lit("x"))),
		rule(17, "threshold", &Scan{Class: sp.Class, Max: -1}),
		rule(18, "thresholdway", seq(&Call{Rule: 17}, lit("x"))),
	)
	m.Rules[1].Policy.Rec = true
	m.Rules[4].Policy.Memo = true
	m.Rules[9].Policy.Vars = []string{"v"}
	for _, id := range []int{12, 16} {
		m.Rules[id].Finish = Finish{Kind: FinishAction, Action: &Const{Value: 1}}
	}
	m.Rules[14].Finish = Finish{Kind: FinishScope}
	m.Rules[17].Policy.Threshold = true
	analyzed(t, m)
	for _, c := range []struct {
		name  string
		n     Node
		calls []int
		terms int
		depth int
	}{
		{"a choice through a capture", m.Rules[1].Body, []int{0}, 2, 0},
		{"a chain through a recursive rule", &Call{Rule: 2}, []int{2, 1, 0}, 2, 1},
		{"a class", &Capture{Slot: 0, Body: &Call{Rule: 3}}, []int{3, 0}, 1, 0},
		{"a memoized rule", &Call{Rule: 4}, nil, 0, 0},
		{"a scan with a minimum", &Call{Rule: 6}, nil, 0, 0},
		{"an empty literal", &Call{Rule: 7}, nil, 0, 0},
		{"a call after the scan", &Call{Rule: 8}, nil, 0, 0},
		{"a rule that reads variables", &Call{Rule: 9}, nil, 0, 0},
		{"a binding level", &Call{Rule: 3, Level: 1}, nil, 0, 0},
		{"nothing after the scan", &Call{Rule: 10}, nil, 0, 0},
		{"a choice with a call", &Call{Rule: 11}, nil, 0, 0},
		{"a scan rule with an action", &Call{Rule: 13}, nil, 0, 0},
		{"a scan rule that makes a value", &Call{Rule: 15}, nil, 0, 0},
		{"a scan rule that is a threshold rule", &Call{Rule: 18}, nil, 0, 0},
		{"an action of a rule on the way", &Call{Rule: 16}, []int{16, 0}, 1, 0},
	} {
		g := TriviaGuardOf(m, c.n)
		if c.calls == nil {
			if g != nil {
				t.Errorf("%s: guard %s, want none", c.name, TriviaGuardString(m, g))
			}
			continue
		}
		if g == nil {
			t.Errorf("%s: no guard, want calls %v", c.name, c.calls)
			continue
		}
		if !slices.Equal(g.Calls, c.calls) || len(g.Terms) != c.terms || g.Depth() != c.depth || g.Scan != sp.Class {
			t.Errorf("%s: guard %s depth %d, want calls %v, %d terms, depth %d", c.name, TriviaGuardString(m, g), g.Depth(), c.calls, c.terms, c.depth)
		}
	}
}
