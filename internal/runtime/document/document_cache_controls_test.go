package document

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

func TestCacheControlsRetiredAndRunAccounting(t *testing.T) {
	d := &Document{strict: pass{memo: state.NewDocumentMemo()}}
	live := d.strict.memo.Alloc()
	d.strict.memo.Put(state.MemoKey{Rule: 1, Pos: 0}, live)
	retired := d.strict.memo.Alloc()
	d.strict.memo.Retire(retired)
	d.strict.runs = map[state.RunKey]*state.RunRecord{{Site: 1}: {Elems: make([]state.RunElem, 7, 11)}}
	got := d.CacheStats()
	if got.LiveMemoEntries != 1 || got.RetiredMemoEntries != 1 || got.RepetitionElements != 7 || got.EstimatedBytes == 0 ||
		got.Strict.LiveMemoEntries != 1 || got.Strict.RetiredMemoEntries != 1 || got.Strict.RepetitionElements != 7 || got.Strict.EstimatedBytes == 0 || got.Recovery != (runtime.MemoCacheStats{}) {
		t.Fatalf("stats: %+v", got)
	}
	if e, _ := d.strict.memo.Get(state.MemoKey{Rule: 1, Pos: 0}); d.strict.memo.Free != retired || e != live {
		t.Fatal("inspection mutated cache")
	}
	d.ResetHistory()
	if got := d.CacheStats(); got != (runtime.CacheStats{}) {
		t.Fatalf("reset: %+v", got)
	}
}
