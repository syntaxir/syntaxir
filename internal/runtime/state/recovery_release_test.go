//go:build !sxir_budget_controls_reference

package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestReleaseKeptForRecovery checks a memory check of a strict pass that keeps input units, strict
// entries and a checkpoint for its recovery pass (spec/runtime/parsing.md#memory-limit). Where the
// count passes the limit only with the entries, they alone go, and the recovery pass stays possible.
// Where it passes the limit without them too, the same check then releases the units and the
// checkpoint together: the memory stop of the recovery pass has as Used the count just before that
// release, without the entries, and as Requested the rise of the count that the check found, entries
// included, since the previous check. The strict pass goes on, with the count of a parse that keeps
// nothing.
func TestReleaseKeptForRecovery(t *testing.T) {
	const entries = 400
	for _, joint := range []bool{false, true} {
		p := &Parser{Memo: &MemoTable{}}
		p.SetTuning(Tuning{})
		c := &BudgetControl{Limits: runtime.Limits{Memory: 1 << 30}}
		c.AttachMemory(p)
		c.checkMemory()
		alone := c.MemoryUsed()

		p.reread = &rereadUnits{units: true, bs: make([]byte, 300), end: 300, keep: []bool{true}, keyBytes: entries}
		p.ck, p.ckMode = &StreamCheckpoint{pos: 10, count: 5, elems: make([]*valueimpl.Node, 5)}, checkpointRecord
		full := c.MemoryUsed()
		c.Limits.Memory = full - entries
		if joint {
			c.Limits.Memory--
		}
		c.checkMemory()

		if !joint {
			if p.reread == nil || p.reread.keep != nil || p.reread.keyBytes != 0 || p.ck == nil || p.RecoveryStop() != nil || c.MemoryUsed() != full-entries {
				t.Errorf("within the limit without the entries: kept %+v, checkpoint %v, stop %v, count %d of %d", p.reread, p.ck, p.RecoveryStop(), c.MemoryUsed(), full)
			}
			continue
		}
		if p.reread != nil || p.ck != nil || c.MemoryUsed() != alone || c.memSeen != alone {
			t.Errorf("past the limit without the entries: kept %+v, checkpoint %v, count %d, seen %d, want %d", p.reread, p.ck, c.MemoryUsed(), c.memSeen, alone)
		}
		want := runtime.LimitError{Kind: runtime.LimitMemory, Limit: full - entries - 1, Used: full - entries, Requested: full - alone}
		if stop := p.RecoveryStop(); stop == nil || *stop != want {
			t.Errorf("the stop of the recovery pass is %+v, want %+v", stop, want)
		}
		p.Checkpoint(6, false, nil, true)
		if c.checkMemory(); p.ck != nil {
			t.Error("a commit point after the release records a checkpoint")
		}
	}
}
