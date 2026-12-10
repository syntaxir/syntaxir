package value

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A Node is a handle of two words: the stored node and the distance and field index, so that it
// is cheap to pass and to compare. The stored node holds its Data as its only field, which the
// parsers convert a *valueimpl.Node to and back.
func TestNodeLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	if s := unsafe.Sizeof(Node{}); s != 16 {
		t.Errorf("Node is %d bytes, want 16", s)
	}
	var stored valueimpl.Node
	if unsafe.Sizeof(stored) != unsafe.Sizeof(valueimpl.Data[valueimpl.Node]{}) || uintptr(unsafe.Pointer(stored.D())) != uintptr(unsafe.Pointer(&stored)) {
		t.Fatalf("a stored node is %d bytes with its Data at %d; Data is %d bytes", unsafe.Sizeof(stored), uintptr(unsafe.Pointer(stored.D()))-uintptr(unsafe.Pointer(&stored)), unsafe.Sizeof(valueimpl.Data[valueimpl.Node]{}))
	}
	if s := unsafe.Sizeof(stored); s != 32 {
		t.Errorf("a stored node is %d bytes, want 32", s)
	}
	if s := unsafe.Sizeof(valueimpl.Side{}); s != 24 {
		t.Errorf("a side record is %d bytes, want 24", s)
	}
}
