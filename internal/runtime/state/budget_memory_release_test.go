package state_test

import (
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestMemoryReleaseRequested checks the counts of the memory stop of a recovery pass whose strict
// pass released cached entries (BudgetControl.SetRelease) before it dropped what it kept for that
// pass (spec/runtime/parsing.md#memory-limit). Used is the count without the entries, just before
// the drop. Requested is what the count that the check found before any release is above the count
// that the previous check left after its own releases. The entries are released in the check that
// drops, or in an earlier check, after which the parse went on.
func TestMemoryReleaseRequested(t *testing.T) {
	t.Parallel()
	const limit, entries = 100_000, 40_000
	for _, c := range []struct {
		name string
		// held is what the strict pass itself holds at each check, above what the parser holds at
		// its start; the last check stops the parse.
		held      []uint64
		requested uint64
	}{
		{"released in the same check", []uint64{10_000, 120_000}, 110_000},
		{"released in an earlier check", []uint64{10_000, 80_000, 110_000}, 30_000},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctl := state.NewBudgetControl(nil, runtime.Limits{Memory: limit})
			p := &state.Parser{}
			p.KeepForReread(true, nil, nil)
			ctl.AttachMemory(p)
			start := ctl.MemoryUsed()
			if start > 10_000 {
				t.Fatalf("the parser holds %d bytes at its start; the counts of the test need room under the limit", start)
			}
			ctl.SetRetained(entries)
			released := 0
			ctl.SetRelease(func() {
				released++
				ctl.SetRetained(0)
			})
			last := len(c.held) - 1
			for _, held := range c.held[:last] {
				p.MemUsed = held
				ctl.Check()
				if p.RecoveryStop() != nil {
					t.Fatalf("the check at %d bytes dropped what the recovery pass needs", held)
				}
			}
			p.MemUsed = c.held[last]
			var stop *runtime.LimitError
			if err := statetest.CatchFatal(t, ctl.Check); !errors.As(err, &stop) || stop.Kind != runtime.LimitMemory {
				t.Fatalf("the last check returned %v; want a memory stop", err)
			}
			if want := start + c.held[last]; stop.Used != want || stop.Requested != 0 {
				t.Errorf("the strict pass stopped with %+v; want %d used and none requested", stop, want)
			}
			if released != 1 {
				t.Errorf("the entries were released %d times; want once", released)
			}
			if got := p.RecoveryStop(); got == nil || got.Limit != limit || got.Used != start+c.held[last] || got.Requested != c.requested {
				t.Errorf("the stop of the recovery pass is %+v; want %d used and %d requested", got, start+c.held[last], c.requested)
			}
		})
	}
}
