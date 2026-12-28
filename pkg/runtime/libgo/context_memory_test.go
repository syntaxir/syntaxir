package libgo

import (
	"testing"
	"unsafe"
)

// TestContextResultRecordCounted checks that the memory count of a context table includes each
// result it holds (spec/runtime/parsing.md#memory-limit). The seed of a growth in progress is
// counted in the record of the growth.
func TestContextResultRecordCounted(t *testing.T) {
	t.Parallel()
	stored := func(e *ctxResult) uint64 {
		p := &Parser{}
		p.ctxStore(0, 0, ctxHeadKey{kind: ctxCall}, nil, &ctxSlot{e: e})
		return p.ctxs[0].bytes
	}
	want := uint64(unsafe.Sizeof(ctxResult{}))
	if got := stored(&ctxResult{}) - stored(nil); got != want {
		t.Errorf("a result counts %d bytes, want %d", got, want)
	}
}
