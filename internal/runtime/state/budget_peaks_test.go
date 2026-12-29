package state

import (
	"reflect"
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestWorkingStacksCountAtTheirPeak checks that the memory count of the engine holds a working stack
// at the most elements that it has held at once, whatever capacity its storage has: two parsers whose
// stacks hold the same elements in turn count the same bytes, though one stack starts with room for
// many more, and the count keeps the peak after the stack shrinks (spec/runtime/parsing.md#memory-limit).
func TestWorkingStacksCountAtTheirPeak(t *testing.T) {
	t.Parallel()
	run := func(room int) uint64 {
		p := &Parser{KidStack: make([]*valueimpl.Node, 0, room), Trail: make([]Undo, 0, room), Recovered: make([]recEntry, 0, room)}
		n := &valueimpl.Node{}
		for range 3 {
			p.KidStack = append(p.KidStack, n)
			p.Trail = append(p.Trail, Undo{})
			p.Recovered = append(p.Recovered, recEntry{})
		}
		p.DropKids(1)
		p.CutTrail(0)
		p.CutRecovered(2)
		p.KidStack = append(p.KidStack, n)
		return p.heldBytes()
	}
	small, large := run(0), run(1000)
	if small != large {
		t.Fatalf("held bytes depend on capacity: %d with no room, %d with room for 1000", small, large)
	}
	if want := 3*ptrBytes + 3*uint64(unsafe.Sizeof(Undo{})) + 3*recEntryBytes; small != want {
		t.Fatalf("held bytes = %d, want the peaks %d", small, want)
	}
}

// TestEveryPeakReachesTheByteCount checks that the high-water mark of each working stack of stackPeaks
// adds the size of one element to the memory count for each element it holds.
func TestEveryPeakReachesTheByteCount(t *testing.T) {
	t.Parallel()
	elements := []struct {
		name string
		mark func(k *stackPeaks) *int
		size uint64
	}{
		{"kids", func(k *stackPeaks) *int { return &k.kids }, ptrBytes},
		{"saved", func(k *stackPeaks) *int { return &k.saved }, ptrBytes},
		{"created", func(k *stackPeaks) *int { return &k.created }, ptrBytes},
		{"recovered", func(k *stackPeaks) *int { return &k.recovered }, recEntryBytes},
		{"trail", func(k *stackPeaks) *int { return &k.trail }, uint64(unsafe.Sizeof(Undo{}))},
		{"exp", func(k *stackPeaks) *int { return &k.exp }, expIDBytes},
		{"gamma", func(k *stackPeaks) *int { return &k.gamma }, uint64(unsafe.Sizeof(growRec{}))},
		{"seedReadLog", func(k *stackPeaks) *int { return &k.seedReadLog }, intBytes},
		{"frames", func(k *stackPeaks) *int { return &k.frames }, uint64(unsafe.Sizeof(depFrame{}))},
		{"deps", func(k *stackPeaks) *int { return &k.deps }, uint64(unsafe.Sizeof(dep{}))},
		{"looks", func(k *stackPeaks) *int { return &k.looks }, uint64(unsafe.Sizeof(lookRec{}))},
		{"obsGuard", func(k *stackPeaks) *int { return &k.obsGuard }, 4},
		{"ctxs", func(k *stackPeaks) *int { return &k.ctxs }, ptrBytes},
		{"keptSeedResults", func(k *stackPeaks) *int { return &k.keptSeedResults }, uint64(unsafe.Sizeof(keptSeedResult{}))},
		{"path", func(k *stackPeaks) *int { return &k.path }, uint64(unsafe.Sizeof(MissingTokenEvent{}))},
		// The lists that a move of typed generated Go has yet to fill, which the engine has none of.
		{"moves", func(k *stackPeaks) *int { return &k.moves }, 0},
	}
	// And the walks, whose mark is in bytes.
	if n := reflect.TypeFor[stackPeaks]().NumField(); len(elements)+1 != n {
		t.Fatalf("stackPeaks has %d fields, the test lists %d", n, len(elements)+1)
	}
	held := func(set func(k *stackPeaks)) uint64 {
		p := &Parser{Missing: &MissingTokenState{}}
		set(&p.peaks)
		return p.heldBytes()
	}
	none := held(func(*stackPeaks) {})
	for _, e := range elements {
		if got := held(func(k *stackPeaks) { *e.mark(k) = 3 }) - none; got != 3*e.size {
			t.Errorf("3 elements of %s add %d bytes, want %d", e.name, got, 3*e.size)
		}
	}
	if got := held(func(k *stackPeaks) { k.walks = 3 }) - none; got != 3 {
		t.Errorf("3 bytes of walks add %d bytes", got)
	}
}
