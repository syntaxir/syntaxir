package libgo

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestWorkingStacksCountAtTheirPeak checks that the memory count holds a working stack at the most
// elements that it has held at once, whatever capacity its storage has: two parsers whose stacks
// hold the same elements in turn count the same bytes, though one stack starts with room for many
// more, and the count keeps the peak after the stack shrinks (spec/runtime/parsing.md#memory-limit).
func TestWorkingStacksCountAtTheirPeak(t *testing.T) {
	run := func(room int) (*Parser, uint64) {
		p := &Parser{KidStack: make([]*valueimpl.Node, 0, room), Trail: make([]undo, 0, room), exp: make([]ExpID, 0, room)}
		n := &valueimpl.Node{}
		for range 3 {
			p.KidStack = append(p.KidStack, n)
			p.Trail = append(p.Trail, undo{})
		}
		p.exp = append(p.exp, 1, 2)
		p.DropKids(1)
		p.DropTrail(0)
		p.Unisolate(ExpMark{})
		p.KidStack = append(p.KidStack, n)
		return p, p.stackBytes()
	}
	_, small := run(0)
	_, large := run(1000)
	if small != large {
		t.Fatalf("stack bytes depend on capacity: %d with no room, %d with room for 1000", small, large)
	}
	want := 3*ptrBytes + 3*uint64(unsafe.Sizeof(undo{})) + 2*expIDBytes
	if small != want {
		t.Fatalf("stack bytes = %d, want the peaks %d", small, want)
	}
}

// TestTypedStacksCountAtTheirPeak is TestWorkingStacksCountAtTheirPeak for the stacks of a typed
// parser and the scratch stacks of a generated one.
func TestTypedStacksCountAtTheirPeak(t *testing.T) {
	run := func(room int) (uint64, uint64) {
		p := &TParser{Parser: &Parser{}, KidStack: make([]any, 0, room), Trail: make([]tundo, 0, room)}
		s := Stack[int]{vals: make([]int, 0, room)}
		for i := range 4 {
			p.KidStack = append(p.KidStack, i)
			p.Trail = append(p.Trail, tundo{})
			s.Push(i)
		}
		p.DropKids(0)
		p.DropTrail(2)
		s.Cut(1)
		return p.heldBytes(), s.MemoryBytes()
	}
	small, smallStack := run(0)
	large, largeStack := run(1000)
	if small != large || smallStack != largeStack {
		t.Fatalf("typed bytes depend on capacity: %d and %d with no room, %d and %d with room for 1000", small, smallStack, large, largeStack)
	}
	if want := 4*anyBytes + 4*uint64(unsafe.Sizeof(tundo{})); small != want {
		t.Fatalf("typed stack bytes = %d, want the peaks %d", small, want)
	}
	if want := 4 * uint64(unsafe.Sizeof(0)); smallStack != want {
		t.Fatalf("scratch stack bytes = %d, want the peak %d", smallStack, want)
	}
}

// TestTypedFramesCountAtTheirPeak checks that the memory count holds the capture frames of a typed parse
// at the most of each size that it has held at once: a frame that a rule freed serves the next one of
// its size, and the room of the arena counts nowhere.
func TestTypedFramesCountAtTheirPeak(t *testing.T) {
	p := &TParser{Parser: &Parser{}}
	frame := uint64(unsafe.Sizeof(TCaptureFrame{}))
	for range 3 {
		a, b, c := p.NewFrame(1), p.NewFrame(1), p.NewFrame(2)
		p.FreeFrame(c)
		p.FreeFrame(b)
		p.FreeFrame(a)
	}
	if got, want := p.frameBytes(), 3*frame; got != want {
		t.Fatalf("frames of %d bytes, want those of the three held at once, %d", got, want)
	}
	if got, want := p.heldBytes(), p.vals.bytes()+3*frame; got != want {
		t.Fatalf("the parse holds %d bytes, want the slots and the three frames, %d", got, want)
	}
	for range tchunk {
		p.NewFrame(1) // two of them are the freed ones
	}
	if got, want := p.frameBytes(), (tchunk+1)*frame; got != want {
		t.Fatalf("frames of %d bytes over two chunks, want %d", got, want)
	}
}

// TestWalksCountAtTheirPeak checks that the memory count holds the walks in progress at the most that
// they have held at once: the elements that each gathered at the size of their type, a typed value being
// a value of an interface type, with those of the walks around it, also after the walks end.
func TestWalksCountAtTheirPeak(t *testing.T) {
	p := &TParser{Parser: &Parser{Expectations: true}}
	p.RunBegin(0, true, false)
	p.SkipValue(1)
	p.SkipValue(2)
	p.RunBegin(1, true, false)
	for i := range 3 {
		p.SkipValue(i)
	}
	const most = 5
	if got, want := p.walkBytes(), most*anyBytes; got != want {
		t.Fatalf("the walks hold %d bytes, want the %d elements, %d", got, most, want)
	}
	p.SkipKids()
	if got, want := p.walkBytes(), 2*anyBytes; got != want {
		t.Fatalf("after the inner walk the other holds %d bytes, want %d", got, want)
	}
	p.SkipKids()
	if got, want := p.noteWalks(), most*anyBytes; got != want {
		t.Fatalf("the walks count %d bytes after they ended, want their peak, %d", got, want)
	}
}
