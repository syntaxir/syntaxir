package document

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

func TestCacheControlsRetiredAndRunAccounting(t *testing.T) {
	d := &Document{memo: state.NewMemoTable()}
	live := d.memo.Alloc()
	d.memo.Put(state.MemoKey{Rule: 1, Pos: 0}, live)
	retired := d.memo.Alloc()
	d.memo.Retire(retired)
	d.runs = map[state.RunKey]*state.RunRecord{{Site: 1}: {Elems: state.NewRunParts(make([]state.RunElem, 7))}}
	got := d.CacheStats()
	if got.LiveMemoEntries != 1 || got.RetiredMemoEntries != 1 || got.RepetitionElements != 7 || got.EstimatedBytes == 0 {
		t.Fatalf("stats: %+v", got)
	}
	if d.memo.Free != retired || d.memo.Slots[0] != live {
		t.Fatal("inspection mutated cache")
	}
	d.ResetHistory()
	if got := d.CacheStats(); got != (runtime.CacheStats{}) {
		t.Fatalf("reset: %+v", got)
	}
}
