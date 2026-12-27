package state

import (
	"testing"
	"unsafe"
)

// TestContextResultRecordCounted checks that the memory count of a context table includes the entry
// of each result it holds and the records of that entry, and that the count of the held storage
// includes the seed of each growth in progress (spec/runtime/parsing.md#memory-limit).
func TestContextResultRecordCounted(t *testing.T) {
	t.Parallel()
	stored := func(e *MemoEntry) uint64 {
		p := &Parser{}
		p.ctxStore(0, 0, ctxHeadKey{kind: ctxCall}, nil, &ctxSlot{e: e})
		return p.ctxs[0].bytes
	}
	none := stored(nil)
	if got := stored(&MemoEntry{}) - none; got != memoBytes {
		t.Errorf("a result without records counts %d bytes, want %d", got, memoBytes)
	}
	full := &MemoEntry{}
	full.rare(nil)
	want := memoBytes + uint64(unsafe.Sizeof(memoExt{})) + uint64(unsafe.Sizeof(memoRare{}))
	if got := stored(full) - none; got != want {
		t.Errorf("a result with records counts %d bytes, want %d", got, want)
	}
	p := &Parser{gamma: []growRec{{}}}
	before := p.heldBytes()
	p.gamma[0].seed = full
	if got := p.heldBytes() - before; got != want {
		t.Errorf("the seed of a growth counts %d bytes, want %d", got, want)
	}
}
