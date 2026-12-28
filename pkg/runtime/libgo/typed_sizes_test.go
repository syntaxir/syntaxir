package libgo

import (
	"testing"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestTypedValueSizes pins the sizes of the typed values that a parse allocates per node, so that a
// change that widens them shows here before it shows in the typed bytes of a benchmark. A Span is
// two int32 positions, which the input limit of 2^31−1 position units allows.
func TestTypedValueSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"input.Span", unsafe.Sizeof(sxirinput.Span{}), 8},
		{"TNode[string]", unsafe.Sizeof(TNode[string]{}), 24},
		{"TNode[any]", unsafe.Sizeof(TNode[any]{}), 24},
		{"TNode[[]any]", unsafe.Sizeof(TNode[[]any]{}), 32},
		{"TNode[int]", unsafe.Sizeof(TNode[int]{}), 16},
		{"TErrorValue", unsafe.Sizeof(TErrorValue{}), 24},
		{"TMissingValue", unsafe.Sizeof(TMissingValue{}), 40},
		{"TSeq", unsafe.Sizeof(TSeq{}), 64}, // record fields and the lazy children share one pointer (seqExt)
	} {
		if c.got != c.want {
			t.Errorf("unsafe.Sizeof(%s) = %d, want %d", c.name, c.got, c.want)
		}
	}
}
