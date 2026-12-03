package document

import (
	"testing"
	"unsafe"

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

// The estimate of a run record is its element count times the element size, as the memory limit counts
// it (spec/runtime/parsing.md, Memory Limit), not the capacity that a tree of parts does not have.
func TestCacheStatsCountRunElementsNotCapacity(t *testing.T) {
	d := &Document{memo: state.NewMemoTable()}
	base := d.CacheStats().EstimatedBytes
	d.runs = map[state.RunKey]*state.RunRecord{{Site: 1}: {Elems: state.NewRunParts(make([]state.RunElem, 7, 11))}}
	if got, want := d.CacheStats().EstimatedBytes-base, uint64(unsafe.Sizeof(state.RunRecord{}))+7*uint64(unsafe.Sizeof(state.RunElem{})); got != want {
		t.Fatalf("7 elements with room for 11: %d bytes, want %d", got, want)
	}
}
