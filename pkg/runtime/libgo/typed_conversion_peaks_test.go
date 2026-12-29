package libgo

import (
	"testing"
	"unsafe"
)

type idleFiller struct{}

func (idleFiller) TFill(any) {}

// TestTypedConversionStacksCountAtTheirPeak checks that the memory count holds the two lists of what a
// conversion has left to do as working stacks: at the most entries that each has held at once, after the
// conversion ends and after a smaller one, and nothing for the room that they have.
func TestTypedConversionStacksCountAtTheirPeak(t *testing.T) {
	const fillers, elems = 40, 7
	var c TConversion
	convert := func(f, e int) {
		for range f {
			c.Later(idleFiller{})
		}
		for range e {
			c.elems = append(c.elems, telemsFill{})
		}
		c.Finish(nil)
		if len(c.fillers) != 0 || len(c.elems) != 0 {
			t.Fatalf("%d and %d entries are left", len(c.fillers), len(c.elems))
		}
	}
	want := fillers*uint64(unsafe.Sizeof(TFiller(nil))) + elems*uint64(unsafe.Sizeof(telemsFill{}))
	convert(fillers, elems)
	if got := c.MemoryBytes(); got != want {
		t.Fatalf("after the conversion the stacks hold %d bytes, want %d", got, want)
	}
	c.fillers, c.elems = make([]TFiller, 0, 4*fillers), make([]telemsFill, 0, 4*elems)
	convert(1, 1)
	if got := c.MemoryBytes(); got != want {
		t.Fatalf("after a smaller conversion the stacks hold %d bytes, want the peaks, %d", got, want)
	}
}
