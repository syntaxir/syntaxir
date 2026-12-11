package libgo

import "testing"

// MarkCalls marks the first calls of its rules at the position, outermost first, and ends at the first
// rule whose call there is not a first call, leaving the rules after it unmarked; MarkCall marks one
// rule. Neither counts a unit or records an expectation.
func TestMarkCallsMarkFirstCalls(t *testing.T) {
	newParser := func() *Parser {
		return &Parser{memo: memoTable{firstCalls: firstCalls{stride: 3}}, deferMemo: true}
	}
	outer, mid, inner := &Rule{Seen: 0, Memo: true}, &Rule{Seen: 1, Memo: true}, &Rule{Seen: 2, Memo: true}

	p := newParser()
	p.MarkCalls(outer, mid, inner)
	for _, r := range []*Rule{outer, mid, inner} {
		if p.FirstCall(r) {
			t.Errorf("rule %d: the call after the marks is a first call", r.Seen)
		}
	}
	if p.Units != 0 || p.farthest != 0 {
		t.Errorf("the marks counted %d units and moved the farthest expectation to %d", p.Units, p.farthest)
	}

	p = newParser()
	p.FirstCall(mid)
	p.MarkCalls(outer, mid, inner)
	if p.FirstCall(outer) {
		t.Error("outer: the call after the marks is a first call")
	}
	if !p.FirstCall(inner) {
		t.Error("inner: marked past a rule whose call was not a first call")
	}

	p = newParser()
	p.MarkCall(inner)
	if p.FirstCall(inner) || !p.FirstCall(outer) {
		t.Error("MarkCall marked other than its rule")
	}
	// A fresh parser, as the repeated call of inner above may turn its memoization eager.
	p = newParser()
	p.MarkCall(inner)
	p.Pos = 1
	if !p.FirstCall(inner) {
		t.Error("MarkCall marked another position")
	}
}
