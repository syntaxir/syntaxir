//go:build !sxir_budget_controls_reference

package vm

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestBudgetDiagnosticRecoveredLists checks the lists of recovered errors under the controls: a
// snapshot (rec.since) takes the entries after its mark into one list, and a replay (rec.add)
// records the list as one entry, sharing it. Neither counts a unit
// (spec/runtime/parsing.md#compute-units), so neither is a point where a limit or a cancellation
// interrupts the parse: a snapshot completes under the least limit of the operation around it, and
// under a context that cancels at its first check. A replay has nothing to interrupt and runs only to
// completion.
func TestBudgetDiagnosticRecoveredLists(t *testing.T) {
	for _, name := range []string{"memo replay", "memo snapshot", "LR snapshot", "LR replay", "OperatorsRule snapshot", "iterative OperatorsRule snapshot", "OperatorsRule replay"} {
		for _, mode := range []string{"complete", "budget", "cancel"} {
			replay := strings.HasSuffix(name, "replay")
			if replay && mode != "complete" {
				continue
			}
			t.Run(name+"/"+mode, func(t *testing.T) {
				a := &value.SyntaxError{Messages: []string{"retained-a"}}
				b := &value.SyntaxError{Expected: []string{"retained-b"}}
				prefix := &value.SyntaxError{Messages: []string{"prefix"}}
				records := make([]*value.SyntaxError, 320)
				for i := range records {
					records[i] = []*value.SyntaxError{a, b, a}[i%3]
				}
				before, _ := json.Marshal(records)
				retained := nodes.Ptr(nodes.Data{Text: "retained", Fields: valueimpl.Fields{{Name: "keep", Value: "stable"}}})
				p := diagnosticParser(runtime.Limits{})
				list := state.NewErrList(records)
				p.Memo, p.Recovered = state.NewMemoTable(), []state.RecEntry{state.ErrEntry(prefix)}
				p.Memo.Slots = make([]*state.MemoEntry, 1)
				r := &state.Rule{ID: 7}
				key := state.MemoKey{Rule: 7}
				// The units of the operation, none of them for the snapshot or the replay.
				steps := uint64(0)
				var run, completed func()
				assertReplay := func() {
					if len(p.Recovered) != 2 || p.Recovered[0] != state.ErrEntry(prefix) || p.Recovered[1].List() != list.List() {
						t.Fatal("recovered replay changed the prefix or did not share the list")
					}
					if !slices.Equal(p.RecoveredErrors(), append([]*value.SyntaxError{prefix}, records...)) {
						t.Fatal("recovered replay changed pointer order")
					}
				}
				assertSnapshot := func(got state.RecEntry) {
					if got.List() == nil || !slices.Equal(got.Errors(), records) {
						t.Fatal("snapshot lost pointers")
					}
				}
				pushRecords := func() {
					for _, e := range records {
						p.PushRecovered(e)
					}
				}
				switch name {
				case "memo replay":
					p.Memo.Slots[0] = &state.MemoEntry{Rule: 7, Ok: true, End: 1, Node: retained}
					p.Memo.Slots[0].SetRecs(nil, list)
					// The lookup charges nothing: the call paid for its key (budget.chargeKey); the
					// replay is free.
					var ok, hit bool
					var val *valueimpl.Node
					run = func() { val, ok, hit = p.CallBegin(r, 0, &state.CallState{}) }
					completed = func() {
						assertReplay()
						if !ok || !hit || val != retained {
							t.Fatal("memo hit result differs")
						}
					}
				case "memo snapshot":
					// A call at 0 that begins after the prefix and recovers the records.
					var st state.CallState
					p.CallBegin(r, 0, &st)
					p.Pos = 1
					pushRecords()
					// The memo put after the snapshot charges nothing (memo.store).
					run = func() { p.CallEnd(r, &st, retained, true) }
					completed = func() {
						assertSnapshot(p.Memo.Slots[0].Recs())
						if len(p.Recovered) != 2 || p.Recovered[1].List() != p.Memo.Slots[0].Recs().List() {
							t.Fatal("the snapshot did not take the place of the records")
						}
					}
				case "LR snapshot":
					g := p.GrowBegin(key, &state.Rule{})
					p.Pos = 1
					pushRecords()
					steps++ // the growth step
					run = func() {
						if p.GrowStepVM(&g, retained, true); !p.GrowNextVM(&g) {
							t.Fatal("LR seed did not grow")
						}
					}
					completed = func() {
						assertSnapshot(g.Best.Recs())
						if s, _ := p.GrowingSeed(key); s != g.Best || len(p.Recovered) != 1 {
							t.Fatal("LR publication state differs")
						}
					}
				case "LR replay":
					best := &state.MemoEntry{Ok: true, End: 1, Node: retained}
					best.SetRecs(nil, list)
					g := state.GrowState{Rec: 1, Best: best}
					run = func() { p.GrowEndVM(r, &g) }
					completed = assertReplay
				case "OperatorsRule snapshot", "iterative OperatorsRule snapshot":
					op := &state.OperatorsRuleOp{Kind: ast.Prefix, Line: &state.OperatorsRuleLine{Scope: &program.Scope{}}}
					var best state.OperatorsRuleAttempt
					if name == "OperatorsRule snapshot" {
						// The operator that the match tries counts nothing (spec/runtime/parsing.md#compute-units).
						op.Line.M = func(p *state.Parser) (*valueimpl.Node, bool) {
							p.Pos = 1
							pushRecords()
							return retained, true
						}
						run = func() { best = p.Longest([]*state.OperatorsRuleOp{op}) }
					} else {
						p.Pos = 1
						pushRecords()
						f := &longestFrame{started: true, st: state.LongestState{L: []*state.OperatorsRuleOp{op}, M0: state.Mark{Recovered: 1}, F: p.NewFrame(0)}}
						run = func() { f.next(ivmMachineOf(p), nil, iresult{ok: true, v: retained}); best = ivmMachineOf(p).attempt }
					}
					completed = func() {
						assertSnapshot(best.Errs)
						if best.Op != op || best.V != retained || len(p.Recovered) != 1 {
							t.Fatal("OperatorsRule winner or rollback differs")
						}
					}
				case "OperatorsRule replay":
					run = func() { p.ApplyRecovered(&state.OperatorsRuleAttempt{End: 1, Errs: list}) }
					completed = assertReplay
				}
				switch mode {
				case "complete":
					p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 1 << 20})
				case "budget":
					// The least limit: the units of the operation and none for the snapshot. A limit
					// of 0 is no limit, so a free operation runs under a limit of one unit.
					p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: max(steps, 1)})
				default:
					p.Control = state.NewBudgetControl(newPollingContext(1), runtime.Limits{})
				}
				err := catchFatal(t, run)
				if err != nil || p.Control.Used != steps {
					t.Fatalf("%s: error=%v, %d units, want %d", mode, err, p.Control.Used, steps)
				}
				completed()
				after, _ := json.Marshal(records)
				if string(before) != string(after) || records[0] != a || nodes.D(retained).Text != "retained" || nodes.D(retained).Fields[0].Value != "stable" {
					t.Fatal("copy changed retained errors, alias pointers or Node")
				}
			})
		}
	}
}
