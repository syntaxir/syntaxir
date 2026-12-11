package value

import (
	"testing"
	"unsafe"
)

// TestNodeHandleSize keeps the handle at or below 32 bytes: a value.Node is copied by every walk and
// every field read, and its converter is one pointer beside the stored node and the distance.
func TestNodeHandleSize(t *testing.T) {
	if s := unsafe.Sizeof(Node{}); s > 32 {
		t.Fatalf("value.Node is %d bytes, want at most 32", s)
	}
}
