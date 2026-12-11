package value

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A Node is a handle of three words: the stored node, the positions of its result (which convert
// its byte offsets to the position unit), and the distance and field index, so that it is cheap to
// pass and to compare. The stored node holds its Data as its only field, which the
// parsers convert a *valueimpl.Node to and back.
func TestNodeLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	if s := unsafe.Sizeof(Node{}); s != 24 {
		t.Errorf("Node is %d bytes, want 24 (the positions pointer was added; the handle must stay at most 32)", s)
	}
	var stored valueimpl.Node
	if unsafe.Sizeof(stored) != unsafe.Sizeof(valueimpl.Data[valueimpl.Node]{}) || uintptr(unsafe.Pointer(stored.D())) != uintptr(unsafe.Pointer(&stored)) {
		t.Fatalf("a stored node is %d bytes with its Data at %d; Data is %d bytes", unsafe.Sizeof(stored), uintptr(unsafe.Pointer(stored.D()))-uintptr(unsafe.Pointer(&stored)), unsafe.Sizeof(valueimpl.Data[valueimpl.Node]{}))
	}
	if s := unsafe.Sizeof(stored); s != 104 {
		t.Errorf("a stored node is %d bytes, want 104", s)
	}
}
