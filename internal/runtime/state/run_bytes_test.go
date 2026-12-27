//go:build !sxir_budget_controls_reference

package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
)

// A Document parse under a memory limit charges the run records it makes (spec/runtime/parsing.md, Memory
// Limit): each element where the run evaluates it (runAdd), and each record it stores with its entry in the
// map when the key has none (chargeRun). A record that takes elements over replaces the one that held them,
// so what was charged covers it. A parse without a memory limit charges nothing.
func TestRunRecordsCharged(t *testing.T) {
	for _, limited := range []bool{false, true} {
		p := &Parser{Runs: map[RunKey]*RunRecord{}}
		if limited {
			p.Control = NewBudgetControl(nil, runtime.Limits{Memory: 1 << 60})
		}
		var want uint64
		charged := func(what string, n uint64) {
			t.Helper()
			if limited {
				want += n
			}
			if p.runBytes != want {
				t.Fatalf("limit %t: %s: %d bytes, want %d", limited, what, p.runBytes, want)
			}
		}
		key := RunKey{1, 0}
		first := &RunState{Key: key, J: -1}
		for i := range 5 {
			p.runAdd(first, false, i, i+1, i, i+1, i, nil, nil)
			charged("an element", runElemBytes)
		}
		p.runRecord(first)
		charged("a record at a new key", runRecordBytes+runEntryBytes)
		if got := p.Runs[key].Bytes(); limited && got != want {
			t.Fatalf("the record counts %d bytes retained, the parse charged %d", got, want)
		}

		next := &RunState{Key: key, J: -1}
		if !p.runTakeHere(next) {
			t.Fatal("the run takes no record over")
		}
		next.K = 3
		for i := 3; i < 5; i++ {
			p.runAdd(next, false, i, i+1, i, i+1, i, nil, nil)
			charged("an element after the reused ones", runElemBytes)
		}
		p.runRecord(next)
		charged("a record that replaces the one it took", runRecordBytes)
		if got := p.Runs[key].Bytes(); limited && want < got {
			t.Fatalf("the record counts %d bytes retained, the parse charged %d", got, want)
		}
	}
}
