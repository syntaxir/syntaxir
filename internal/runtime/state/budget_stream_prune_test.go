//go:build !sxir_budget_controls_reference

package state

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestStreamPruneStepsWithSurvivors checks the prunes of the engine's own holders, which the library's test of
// the same name does not have: its memo, and the records of its scan sites with their elements. The memo holds an
// error list and a key at every position of n, and the scan site a record. Each prune keeps the count of a walk over
// what stays, all prunes together take a constant number of steps for each position, and one takes no more when
// twice as many records stay.
func TestStreamPruneStepsWithSurvivors(t *testing.T) {
	const window, most = 1024, 16
	run := func(n int) (all, one int) {
		p := &Parser{Input: Input{Control: NewBudgetControl(nil, runtime.Limits{Memory: 1 << 60})}, Memo: NewMemoTable()}
		p.Eof, p.Pos = true, n
		errs := make([]RecEntry, n)
		for pos := range n {
			errs[pos] = recEntry{list: &errList{entries: []recEntry{{err: &value.SyntaxError{Pos: pos}}}, n: 1}}
			p.Memo.Store(MemoStored{Key: MemoKey{Rule: 1, Pos: pos, Env: []any{pos}}, CtxResult: CtxResult{Errs: errs[pos]}})
			p.ScanStore(0, pos, pos, 1, make([]*valueimpl.Node, 3))
		}
		p.Control.memoHeld = 1 // the stores above charge nothing
		for pos := window; pos <= n; pos += window {
			steps := p.pruneSkipRecords(pos) + p.Memo.prune(pos-p.Memo.base) + p.Control.releaseRetired(pos) + p.recountMemoHeld()
			all += steps
			if pos > window && pos < n/4 {
				one = max(one, steps)
			}
			stay := uint64(n - pos)
			held := stay * (errListBytes + recEntryBytes + uint64(unsafe.Sizeof(any(nil))))
			if p.Control.memoHeld != held || p.skipBytes != stay*3*ptrBytes {
				t.Fatalf("after the prune at %d of %d the count holds %d and %d bytes, want %d and %d", pos, n, p.Control.memoHeld, p.skipBytes, held, stay*3*ptrBytes)
			}
		}
		return all, one
	}
	const n = 32 * window
	all, one := run(n)
	twice, oneOfTwice := run(2 * n)
	if all > most*n || twice > most*2*n {
		t.Errorf("the prunes of %d and %d positions take %d and %d steps, more than %d for each", n, 2*n, all, twice, most)
	}
	// The slots that stay move when as many were dropped, which the prunes in between pay for.
	if oneOfTwice > one {
		t.Errorf("a prune takes %d steps, and %d with twice the records", one, oneOfTwice)
	}
	if all < n {
		t.Errorf("the prunes of %d positions count %d steps", n, all)
	}
}
