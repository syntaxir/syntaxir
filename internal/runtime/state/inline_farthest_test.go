package state_test

import (
	"math"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestInlineFarthestRecord pins the farthest failure position of the record, in parses that record
// expectations and parses that do not: an isolation starts with no failure (-1) and gives -1 back when
// nothing failed in it, a failure at or past the position moves it, one before it changes nothing, a
// lookahead silences the record, a failure inside an isolation in a lookahead only moves the
// isolation's position, a merge past the position moves it even with no expectation, and a failure
// past the position drops the entries at the old one. The position is the same in both kinds of parse;
// only a recording parse keeps entries.
func TestInlineFarthestRecord(t *testing.T) {
	t.Parallel()
	const a, b = state.ExpID(3), state.ExpID(4)
	for _, recording := range []bool{false, true} {
		keeps := recording || !state.InlineFarthest
		p := farthestParser()
		p.Expectations = recording
		entries := func(want ...state.ExpID) []state.ExpID {
			if !keeps {
				return nil
			}
			return want
		}
		check := func(what string, far int, exp []state.ExpID) {
			t.Helper()
			if p.Farthest != far || !slices.Equal(p.Exp[p.ExpBase:], exp) {
				t.Errorf("recording %v: %s: far %d exp %v, want %d %v", recording, what, p.Farthest, p.Exp[p.ExpBase:], far, exp)
			}
		}

		m := p.Isolate()
		check("a new isolation", -1, nil)
		if far, ids := p.Unisolate(m); far != -1 || len(ids) != 0 {
			t.Errorf("recording %v: an isolation with no failure ended at %d with %v", recording, far, ids)
		}

		p.Expect(5, a)
		check("a failure at a new farthest position", 5, entries(a))
		p.Expect(4, b)
		check("a failure before the farthest position", 5, entries(a))
		p.Expect(5, b)
		check("a failure at the farthest position", 5, entries(a, b))

		p.Silent++
		far := p.Silence()
		if far != 5 || p.Farthest != math.MaxInt {
			t.Errorf("recording %v: Silence returned %d and left %d", recording, far, p.Farthest)
		}
		p.Expect(9, a)
		p.MergeExpected(9, []state.ExpID{a})
		check("a failure in a lookahead", math.MaxInt, entries(a, b))
		m = p.Isolate()
		p.Expect(7, a)
		check("a failure inside an isolation in a lookahead", 7, nil)
		in, ids := p.Unisolate(m)
		if in != 7 || len(ids) != 0 {
			t.Errorf("recording %v: the isolation in a lookahead ended at %d with %v", recording, in, ids)
		}
		p.MergeExpected(in, ids)
		p.Unsilence(far)
		p.Silent--
		check("the end of the lookahead", 5, entries(a, b))

		p.MergeExpected(6, nil)
		check("a merge of no expectation past the farthest position", 6, nil)
		p.MergeExpected(6, []state.ExpID{b})
		check("a merge at the farthest position", 6, entries(b))
		p.Expect(8, a)
		check("a failure past the farthest position", 8, entries(a))
	}
}

// farthestParser is a parser that records expectations under a compute limit of 100. It builds in
// every build of the budget controls, the reference build included.
func farthestParser() *state.Parser {
	return &state.Parser{Expectations: true, Input: state.Input{Control: state.NewBudgetControl(nil, runtime.Limits{Compute: 100})}}
}

// TestMakeErrorWithoutExpectations checks that the error of a parse that does not record expectations
// lists none, also in the reference build of InlineFarthest, whose records hold them.
func TestMakeErrorWithoutExpectations(t *testing.T) {
	t.Parallel()
	p := farthestParser()
	p.Descs = []string{"a", "b", "c", "d", "e"}
	p.Expectations = false
	if e := p.MakeError(0, []state.ExpID{3, 4 | state.MsgBit}); len(e.Expected) != 0 || len(e.Messages) != 0 {
		t.Errorf("the error lists %v and %v", e.Expected, e.Messages)
	}
	p.Expectations = true
	if e := p.MakeError(0, []state.ExpID{3, 4 | state.MsgBit}); len(e.Expected) != 1 || len(e.Messages) != 1 {
		t.Errorf("the error of a recording parse lists %v and %v", e.Expected, e.Messages)
	}
}
