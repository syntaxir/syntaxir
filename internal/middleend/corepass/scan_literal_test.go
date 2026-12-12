package corepass

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// TestPassesScanOneCharLiteral checks that a value-free repetition of a literal of one character,
// case-insensitive or not, becomes the Scan of the class of the characters it matches, which records
// the literal's expectation and is interned once for the literal, and that a rule whose body it is
// is a scan rule for the guards through trivia. A literal of more characters keeps its repetition.
func TestPassesScanOneCharLiteral(t *testing.T) {
	fold := func(s string) *core.Lit { l := lit(s); l.Fold = true; return l }
	star := func(n core.Node) *core.Repeat { return &core.Repeat{Max: -1, Body: n} }
	// ws = "x"i*; a = ws "!" / "y"; e = "é"i*; w = "ab"*; ws2 = "x"i*; q = "?"i*
	m := valueFree(module(
		rule(0, "ws", star(fold("x"))),
		rule(1, "a", choice(seq(&core.Call{Rule: 0}, lit("!")), lit("y"))),
		rule(2, "e", star(fold("é"))),
		rule(3, "w", star(lit("ab"))),
		rule(4, "ws2", star(fold("x"))),
		rule(5, "q", star(fold("?"))),
	))
	exps := map[int]core.ExpID{}
	for _, i := range []int{0, 2, 4, 5} {
		exps[i] = m.Rules[i].Body.(*core.Repeat).Body.(*core.Lit).Exp
	}
	passes(t, m, introduceScans, func(m *core.Module) { setTriviaGuards(m) })
	for _, c := range []struct {
		rule   int
		ranges []core.Range
	}{
		{0, []core.Range{{Lo: 'X', Hi: 'X'}, {Lo: 'x', Hi: 'x'}}},
		{2, []core.Range{{Lo: 'é', Hi: 'é'}}},
		{4, []core.Range{{Lo: 'X', Hi: 'X'}, {Lo: 'x', Hi: 'x'}}},
		{5, []core.Range{{Lo: '?', Hi: '?'}}},
	} {
		s, ok := m.Rules[c.rule].Body.(*core.Scan)
		if !ok {
			t.Errorf("rule %s: %T, want *core.Scan", m.Rules[c.rule].Name, m.Rules[c.rule].Body)
			continue
		}
		if s.Class == nil || s.Class.Negated || !slices.Equal(s.Class.Ranges, c.ranges) || s.Class.Exp != exps[c.rule] {
			t.Errorf("rule %s: scan of %+v, want ranges %v recording the literal's expectation %d", m.Rules[c.rule].Name, s.Class, c.ranges, exps[c.rule])
		}
		if !slices.Contains(m.Classes, s.Class) {
			t.Errorf("rule %s: the class of the scan is not a class of the module", m.Rules[c.rule].Name)
		}
	}
	if a, b := m.Rules[0].Body.(*core.Scan), m.Rules[4].Body.(*core.Scan); a.Class != b.Class {
		t.Errorf("the scans of one literal have two classes")
	}
	if _, ok := m.Rules[3].Body.(*core.Repeat); !ok {
		t.Errorf("rule w: %T, want the repetition of a literal of two characters kept", m.Rules[3].Body)
	}
	g := m.Rules[1].Body.(*core.Choice).Alts[0].Trivia
	if g == nil || !slices.Equal(g.Calls, []int{0}) || g.Scan != m.Rules[0].Body.(*core.Scan).Class {
		t.Errorf("alternative through the scan rule ws: guard %v, want one through ws", g)
	}
}
