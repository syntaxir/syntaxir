package document

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestCacheControlsRetiredAndRunAccounting(t *testing.T) {
	d := &Document{memo: state.NewDocumentMemo()}
	live := state.MemoStored{Key: state.MemoKey{Rule: 1}, CtxResult: state.CtxResult{Ok: true, End: 3}}
	valued := live
	valued.Node = &valueimpl.Node{}
	d.memo.Store(valued)
	d.memo.Store(live) // retires the entry of the first store: an entry without a value has another cell
	d.runs = map[state.RunKey]*state.RunRecord{{Site: 1}: {Elems: make([]state.RunElem, 7, 11)}}
	got := d.CacheStats()
	if got.LiveMemoEntries != 1 || got.RetiredMemoEntries != 1 || got.RepetitionElements != 7 || got.EstimatedBytes == 0 {
		t.Fatalf("stats: %+v", got)
	}
	if e, ok := d.memo.Load(live.Key); !ok || e.End != live.End || d.CacheStats().RetiredMemoEntries != 1 {
		t.Fatal("inspection mutated cache")
	}
	d.ResetHistory()
	if got := d.CacheStats(); got != (runtime.CacheStats{}) {
		t.Fatalf("reset: %+v", got)
	}
}
