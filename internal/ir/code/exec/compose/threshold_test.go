package compose

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// thresholdRule returns a threshold rule whose body advances over n units, with a repetition that stops
// there after an iteration, recovers the errors errs and records the expectation exp at its end, and
// succeeds if ok.
func thresholdRule(n int64, ok bool, exp string, errs ...string) *trule {
	return &trule{id: 1, threshold: true, body: func(m *machine) (any, bool) {
		for _, e := range errs {
			m.recover(e)
		}
		m.advance(n)
		m.reach()
		if exp != "" {
			m.expect(exp)
		}
		return "v", ok
	}}
}

// entryAt returns the entry that the memo holds for the rule 1 at pos, and whether it holds one.
func entryAt(m *machine, pos int64) (*ref.Entry, bool) {
	res := m.Model.Call(&code.Op{Name: "memo.lookup"}, []any{int64(1), pos, int64(0), int64(0)})
	e, _ := res[0].(*ref.Entry)
	return e, res[1].(bool)
}

// TestThresholdStoresLongEvaluations checks the threshold policy of the calls (spec/runtime/parsing.md,
// Evaluations of Rules): an evaluation that ends less than the threshold past its start stores nothing
// and marks nothing, so the next call evaluates the body again and looks nothing up; one that ends at
// the threshold or later stores its result, success or failure, on its first evaluation, and marks its
// start, so the next call reuses it.
func TestThresholdStoresLongEvaluations(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		for _, c := range []struct {
			name   string
			n      int64
			ok     bool
			stored bool
		}{
			{"one unit", 1, true, false},
			{"one unit under the threshold", ref.ThresholdUnits - 1, true, false},
			{"the threshold", ref.ThresholdUnits, true, true},
			{"one unit over the threshold", ref.ThresholdUnits + 1, true, true},
			{"failure under the threshold", ref.ThresholdUnits - 1, false, false},
			{"failure at the threshold", ref.ThresholdUnits, false, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				m := newMachine()
				r := thresholdRule(c.n, c.ok, "x", "skipped")
				for i := range 3 {
					m.rec = nil
					v, ok := callAt(t, mod, m, f, r, 5)
					if ok != c.ok || ok && v != "v" {
						t.Fatalf("call %d: %v %v", i, v, ok)
					}
					wantPos, wantRec := int64(5), []string(nil)
					if c.ok {
						wantPos, wantRec = 5+c.n, []string{"skipped"}
					}
					if m.pos() != wantPos || !slices.Equal(m.rec, wantRec) {
						t.Errorf("call %d: position %d, recovered %v; want %d and %v", i, m.pos(), m.rec, wantPos, wantRec)
					}
					// The expectations of the call join the record whether the result is stored or reused.
					if m.farthest() != 5+c.n || !slices.Equal(m.expected(), []string{"x"}) {
						t.Errorf("call %d: the record holds %d %v", i, m.farthest(), m.expected())
					}
					if len(m.saved) != 0 {
						t.Errorf("call %d: %d records left set aside", i, len(m.saved))
					}
				}
				wantRuns, wantLookups := 3, 0
				if c.stored {
					wantRuns, wantLookups = 1, 2
				}
				if r.runs != wantRuns || m.lookups != wantLookups {
					t.Errorf("%d evaluations and %d lookups, want %d and %d", r.runs, m.lookups, wantRuns, wantLookups)
				}
				if m.marked[5] != c.stored {
					t.Errorf("the start table marks the start: %v, want %v", m.marked[5], c.stored)
				}
				if _, found := entryAt(m, 5); found != c.stored {
					t.Errorf("an entry is stored: %v, want %v", found, c.stored)
				}
			})
		}
	})
}

// TestThresholdLooksUpOnlyMarkedStarts checks that a call of a threshold rule looks its key up only at a
// position that the start table marks, and that an entry of another start is not found there.
func TestThresholdLooksUpOnlyMarkedStarts(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		m := newMachine()
		r := thresholdRule(ref.ThresholdUnits, true, "")
		callAt(t, mod, m, f, r, 0)
		callAt(t, mod, m, f, r, 1)
		if r.runs != 2 || m.lookups != 0 {
			t.Fatalf("%d evaluations and %d lookups at two starts, want 2 and 0", r.runs, m.lookups)
		}
		callAt(t, mod, m, f, r, 0)
		callAt(t, mod, m, f, r, 1)
		if r.runs != 2 || m.lookups != 2 {
			t.Errorf("%d evaluations and %d lookups after the calls at the marked starts, want 2 and 2", r.runs, m.lookups)
		}
		// A start that another rule's entry marks is looked up and evaluated.
		other := thresholdRule(1, true, "")
		other.id = 2
		callAt(t, mod, m, f, other, 0)
		if other.runs != 1 || m.lookups != 3 {
			t.Errorf("another rule at a marked start: %d evaluations and %d lookups, want 1 and 3", other.runs, m.lookups)
		}
	})
}

// TestThresholdLongTest checks what makes an evaluation long: the end of a repetition, not the end of
// the evaluation. A body that advances past the threshold with terminals alone, or whose repetition
// stopped before the threshold, stores nothing; one whose repetition stopped past it stores even when
// the evaluation fails and ends at its start.
func TestThresholdLongTest(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		for _, c := range []struct {
			name          string
			before, after int64
			stored        bool
		}{
			{"terminals alone", 0, 40, false},
			{"a short repetition before terminals", 3, 40, false},
			{"a long repetition", 16, 0, true},
			{"terminals before a repetition", 16, 0, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				m := newMachine()
				r := &trule{id: 1, threshold: true, body: func(m *machine) (any, bool) {
					m.advance(c.before)
					if c.before > 0 {
						m.reach()
					}
					m.advance(c.after)
					return nil, false
				}}
				callAt(t, mod, m, f, r, 2)
				if m.pos() != 2 {
					t.Errorf("a failed call ends at %d, want its start 2", m.pos())
				}
				if _, found := entryAt(m, 2); found != c.stored || m.marked[2] != c.stored {
					t.Errorf("stored %v and marked %v, want %v", found, m.marked[2], c.stored)
				}
			})
		}
	})
}

// TestThresholdLookaheadStates checks that threshold entries follow the lookahead rule of memo entries:
// an entry computed in a lookahead answers only calls in one, and the store joins as the memo's does.
func TestThresholdLookaheadStates(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		for _, c := range []struct {
			states string
			runs   int
		}{{"OIOI", 1}, {"IOIO", 2}, {"IIII", 1}, {"OOOO", 1}} {
			t.Run(c.states, func(t *testing.T) {
				m := newMachine()
				r := thresholdRule(ref.ThresholdUnits, true, "", "skipped")
				m.regs = map[string]any{}
				for _, s := range c.states {
					m.regs[exec.Silent] = map[rune]int64{'O': 0, 'I': 1}[s]
					if v, ok := callAt(t, mod, m, f, r, 0); !ok || v != "v" {
						t.Fatalf("call %c: %v %v", s, v, ok)
					}
				}
				if r.runs != c.runs {
					t.Errorf("%d evaluations, want %d", r.runs, c.runs)
				}
			})
		}
	})
}

// thresholdUnitsForms are the calls of unitsForms of a rule that may be a threshold rule.
var thresholdUnitsForms = []struct {
	name, fn string
	on       []string
}{
	{"call", "thresholdCall", []string{exec.Units}},
	{"engine", "engineThresholdCall", []string{exec.Document, exec.Missing, exec.Units}},
}

// TestThresholdCallOfAnotherRule checks that the call of a rule that is no threshold rule through the
// call that tests for one, as the entry of a parse makes it, runs and counts what the call that does not
// test does.
func TestThresholdCallOfAnotherRule(t *testing.T) {
	for i, c := range thresholdUnitsForms {
		t.Run(c.name, func(t *testing.T) {
			mod := Build()
			var got [2]string
			for k, f := range []*code.Func{composition(t, mod, unitsForms[i].fn, unitsForms[i].on...), composition(t, mod, c.fn, c.on...)} {
				m := newMachine()
				r := &trule{id: 1, memo: true, defer_: true, cyclic: true, body: func(m *machine) (any, bool) {
					m.advance(ref.ThresholdUnits)
					m.reach()
					return "v", true
				}}
				// Unmemoized while deferred, evaluated through the memo, then reused.
				for range 3 {
					v, ok := callAt(t, mod, m, f, r, 0)
					got[k] += fmt.Sprintf("%v %t; ", v, ok)
				}
				got[k] += fmt.Sprintf("units %d, checks %d, keys %d, evaluations %d", m.units, m.checks, m.keys, r.runs)
			}
			if got[0] != got[1] {
				t.Errorf("the call that tests for a threshold rule: %s; the other: %s", got[1], got[0])
			}
		})
	}
}

// TestThresholdUnits checks the compute units of the threshold policy: every call counts its unit; the
// key counts at a call at a marked start and at an evaluation that stores, and nowhere else; and a
// store counts one unit for each entry of recovered errors that it takes.
func TestThresholdUnits(t *testing.T) {
	for _, c := range thresholdUnitsForms {
		t.Run(c.name, func(t *testing.T) {
			mod := Build()
			f := composition(t, mod, c.fn, c.on...)
			t.Run("short", func(t *testing.T) {
				m := newMachine()
				r := thresholdRule(1, true, "", "a", "b")
				for range 3 {
					callAt(t, mod, m, f, r, 0)
				}
				if m.units != 3 || m.keys != 0 {
					t.Errorf("units %d, keys %d; want 3 and 0", m.units, m.keys)
				}
			})
			t.Run("long", func(t *testing.T) {
				m := newMachine()
				r := thresholdRule(ref.ThresholdUnits, true, "", "a", "b")
				// The call and the two entries that the store takes, with the key of the store.
				callAt(t, mod, m, f, r, 0)
				if m.units != 3 || m.keys != 1 {
					t.Errorf("after the evaluation: units %d, keys %d; want 3 and 1", m.units, m.keys)
				}
				// The reuse counts the call and the key of its lookup.
				callAt(t, mod, m, f, r, 0)
				if m.units != 4 || m.keys != 2 || r.runs != 1 {
					t.Errorf("after the reuse: units %d, keys %d, evaluations %d; want 4, 2 and 1", m.units, m.keys, r.runs)
				}
			})
		})
	}
}

// thresholdExpectationFailures runs calls of threshold rules around records of every kind and returns
// how their expectations differ from those of a call that records in a record of its own and merges
// it: the record after the call and, for a long evaluation, what its entry keeps. The body records
// at its end, at its start or nothing, outside a lookahead or in one; the record around the call is
// empty, before the start, at the start, between the start and the end, at the end or past it.
func thresholdExpectationFailures(t *testing.T, mod *code.Module, f *code.Func, shareAll bool) []string {
	const start = int64(5)
	var fails []string
	for _, n := range []int64{3, ref.ThresholdUnits + 2} {
		for _, outer := range []record{{}, {far: 2, exps: []string{"o"}}, {far: start, exps: []string{"o"}}, {far: start + 1, exps: []string{"o"}},
			{far: start + n, exps: []string{"o"}}, {far: start + n, exps: []string{"x"}}, {far: start + n + 4, exps: []string{"o"}}} {
			for _, body := range []string{"end", "start", "none"} {
				for _, silent := range []int64{0, 1} {
					m := newMachine()
					m.shareAll = shareAll
					m.cur = record{far: outer.far, exps: slices.Clone(outer.exps)}
					m.regs = map[string]any{exec.Silent: silent}
					r := &trule{id: 1, threshold: true, body: func(m *machine) (any, bool) {
						if body == "start" {
							m.expect("x")
						}
						m.advance(n)
						m.reach()
						if body == "end" {
							m.expect("x")
						}
						return "v", true
					}}
					callAt(t, mod, m, f, r, start)
					// What the call recorded in a record of its own, and that record merged.
					inner := record{far: start}
					if silent == 0 && body == "end" {
						inner = record{far: start + n, exps: []string{"x"}}
					} else if silent == 0 && body == "start" {
						inner.exps = []string{"x"}
					}
					want := record{far: outer.far, exps: slices.Clone(outer.exps)}
					if len(inner.exps) > 0 && inner.far >= want.far {
						if inner.far > want.far {
							want = record{far: inner.far}
						}
						if !slices.Contains(want.exps, "x") {
							want.exps = append(want.exps, "x")
						}
					}
					name := fmt.Sprintf("n=%d outer=%+v body=%s silent=%d", n, outer, body, silent)
					if m.farthest() != want.far || !slices.Equal(m.expected(), want.exps) {
						fails = append(fails, fmt.Sprintf("%s: the record holds %d %v, want %+v", name, m.farthest(), m.expected(), want))
					}
					e, stored := entryAt(m, start)
					if stored != (n >= ref.ThresholdUnits) {
						fails = append(fails, fmt.Sprintf("%s: stored %v", name, stored))
					} else if stored {
						if got := m.exps[e]; got.far != inner.far || !slices.Equal(got.exps, inner.exps) {
							fails = append(fails, fmt.Sprintf("%s: the entry keeps %+v, want %+v", name, got, inner))
						}
					}
				}
			}
		}
	}
	return fails
}

// TestThresholdExpectations checks that a call of a threshold rule leaves the expectations that a call
// with a record of its own leaves, and keeps for its entry what the evaluation recorded, whether the
// call shares the record around it (exp.isolateFrom, where that record is before the start) or sets
// it aside.
func TestThresholdExpectations(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		for _, fail := range thresholdExpectationFailures(t, mod, f, false) {
			t.Error(fail)
		}
	})
}

// TestThresholdSharedRecordMutant is the negative control of TestThresholdExpectations: a model whose
// exp.isolateFrom shares a record that is at the start of the call or later is detected.
func TestThresholdSharedRecordMutant(t *testing.T) {
	forEachThresholdCall(t, func(t *testing.T, mod *code.Module, f *code.Func) {
		if len(thresholdExpectationFailures(t, mod, f, true)) == 0 {
			t.Error("no call detected the record shared at the start or later")
		}
	})
}
