package libgo

import (
	"reflect"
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

// heldStacks is the storage of a generated parser with two scratch stacks.
type heldStacks struct {
	ints    Stack[int]
	strings Stack[string]
}

func (h *heldStacks) HeldBytes() uint64 {
	return h.ints.MemoryBytes() + h.strings.MemoryBytes()
}

// limitedParser returns a typed parser with the storage h, in a parse with a finite Memory limit.
func limitedParser(h *heldStacks) *TParser {
	p := &TParser{Parser: &Parser{}, Ext: h}
	c := &BudgetControl{}
	c.limits.Memory = 1
	c.attachTypedMemory(p, h)
	return p
}

// TestTypedStacksCountAtTheirPeak is TestWorkingStacksCountAtTheirPeak for the stacks of a typed
// parser and the scratch stacks of a generated one.
func TestTypedStacksCountAtTheirPeak(t *testing.T) {
	run := func(room int) (uint64, uint64) {
		h := &heldStacks{}
		p := limitedParser(h)
		p.KidStack, p.Trail = make([]any, 0, room), make([]tundo, 0, room)
		h.ints.vals = make([]int, 0, room)
		s := &h.ints
		for i := range 4 {
			p.KidStack = append(p.KidStack, i)
			p.Trail = append(p.Trail, tundo{})
			s.Push(i)
		}
		p.DropKids(0)
		p.DropTrail(2)
		typed := p.heldBytes()
		if got := s.MemoryBytes(); got != 4*uint64(unsafe.Sizeof(0)) {
			t.Fatalf("the scratch stack holds %d bytes before the cut", got)
		}
		s.CutHeld(p, 1)
		if got := s.MemoryBytes(); got != uint64(unsafe.Sizeof(0)) {
			t.Fatalf("the scratch stack holds %d bytes after the cut", got)
		}
		bare := &TParser{Parser: &Parser{}, KidStack: make([]any, 0, room), Trail: make([]tundo, 0, room)}
		for i := range 4 {
			bare.KidStack = append(bare.KidStack, i)
			bare.Trail = append(bare.Trail, tundo{})
		}
		bare.DropKids(0)
		bare.DropTrail(2)
		if got := p.heldBytes(); got != typed {
			t.Fatalf("after the cut the parse counts %d bytes, before it %d", got, typed)
		}
		return bare.heldBytes(), typed - bare.heldBytes()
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

// TestHeldStacksCountTogether checks that the memory count holds the kid stack and the scratch stacks as one
// stack: at the most bytes that all of them have held at one moment, and not at the sum of the most that each has
// held, which no moment held.
func TestHeldStacksCountTogether(t *testing.T) {
	const intBytes, stringBytes = uint64(unsafe.Sizeof(0)), uint64(unsafe.Sizeof(""))
	h := &heldStacks{}
	p := limitedParser(h)
	kids := func(n int) {
		for i := range n {
			p.KidStack = append(p.KidStack, i)
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want uint64
	}{
		{"five kids", func() { kids(5); p.DropKids(0) }, 5 * anyBytes},
		{"seven ints, fewer bytes", func() {
			for i := range 7 {
				h.ints.Push(i)
			}
			h.ints.CutHeld(p, 0)
		}, 5 * anyBytes},
		{"four strings above two kids", func() {
			kids(2)
			for range 4 {
				h.strings.Push("")
			}
			h.strings.CutHeld(p, 0)
		}, 2*anyBytes + 4*stringBytes},
		{"a list made of five kids above the two and an int", func() {
			h.ints.Push(1)
			kids(5)
			p.Kids(2)
		}, 7*anyBytes + intBytes},
		{"a push that no cut follows", func() {
			for i := range 100 {
				h.ints.Push(i)
			}
		}, 2*anyBytes + 101*intBytes},
	} {
		step.do()
		// The list that Kids makes counts by itself, in the chunks of p.vals.
		if got := p.heldBytes() - p.vals.bytes(); got != step.want {
			t.Fatalf("%s: the parse counts %d bytes for the stacks, want %d", step.name, got, step.want)
		}
	}
	h.ints.Cut(0)
	p.DropKids(0)
	if q := limitedParser(h); q.heldBytes() != 0 {
		t.Fatalf("a new parse starts at %d bytes", q.heldBytes())
	}
}

// TestTypedFramesCountAtTheirPeak checks that the memory count holds the capture frames of a typed parse as
// a working stack: the frames and slots in use at the most they have been at once, so that a frame that
// FreeFrame gave back and the next one takes counts once, one that is not the one taken last until its call
// ends, and nothing for the room of the chunks.
func TestTypedFramesCountAtTheirPeak(t *testing.T) {
	p := &TParser{Parser: &Parser{}}
	frame := uint64(unsafe.Sizeof(TCaptureFrame{}))
	call := func() {
		m := p.FrameTop()
		f := p.NewFrame(2)
		for range 3 { // the elements of a repetition: one storage, counted once
			p.FreeFrame(p.NewFrame(1))
		}
		p.NewFrame(9) // a line of an Operators Rule, which nothing ends before the call
		p.NewFrame(1)
		p.FreeFrame(f) // not the frame taken last: it waits for the call to end
		if got := p.cframes.n; got != 3 {
			t.Fatalf("%d frames in use, want 3", got)
		}
		p.RewindFrames(m)
	}
	want := 3*frame + (2+9+1)*anyBytes
	for i := range 3 {
		call()
		if got := p.cframes.bytes(); got != want {
			t.Fatalf("after %d calls the frames hold %d bytes, want those of one call, %d", i+1, got, want)
		}
		if p.cframes.n != 0 || p.cframes.used != 0 {
			t.Fatalf("after %d calls %d frames of %d bytes are still taken", i+1, p.cframes.n, p.cframes.used)
		}
	}
	if got := p.heldBytes(); got != want {
		t.Fatalf("the parse holds %d bytes, want the frames and their slots, %d", got, want)
	}
}

// TestTypedFrameStorageIsReused checks that a frame given back serves the next one, over chunk boundaries of
// frames and of slots, with no captures, and that a parser kept for the next parse starts from nothing.
func TestTypedFrameStorageIsReused(t *testing.T) {
	if framePoison {
		t.Skip("the poisoning build reuses no frame")
	}
	p := &TParser{Parser: &Parser{}}
	open := func() (fs []*TCaptureFrame) {
		for _, n := range []int{1, tslotChunk, 0, 3, tslotChunk + 1, 2} {
			for range tframeChunk {
				fs = append(fs, p.slotFrame(n))
				if n > 0 {
					fs[len(fs)-1].Vals[0] = n
				}
			}
		}
		return fs
	}
	m := p.FrameTop()
	first := open()
	p.RewindFrames(m)
	chunks := len(p.cframes.slots)
	again := open()
	for i, f := range again {
		if f != first[i] || len(f.Vals) != len(first[i].Vals) {
			t.Fatalf("frame %d is not the storage of the first call", i)
		}
	}
	if len(p.cframes.slots) != chunks {
		t.Fatalf("%d chunks of slots, want %d", len(p.cframes.slots), chunks)
	}
	for i := len(again) - 1; i >= 0; i-- {
		p.FreeFrame(again[i])
	}
	if p.cframes.n != 0 || p.cframes.chunk != 0 || p.cframes.slot != 0 {
		t.Fatalf("freed from the last, %d frames at chunk %d, slot %d", p.cframes.n, p.cframes.chunk, p.cframes.slot)
	}
	for _, c := range p.cframes.slots {
		for i, v := range c {
			if v != nil {
				t.Fatalf("slot %d of a chunk keeps %v", i, v)
			}
		}
	}
	open()
	b := newKeepBudget()
	p.cframes.reset(&b)
	if p.cframes.n != 0 || p.cframes.bytes() != 0 {
		t.Fatalf("after reset %d frames, %d bytes", p.cframes.n, p.cframes.bytes())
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

// TestEveryPeakReachesTheByteCount checks that the high-water mark of each working stack of stackPeaks adds
// the size of one element to the memory count for each element it holds, in a node parser and in a typed one.
func TestEveryPeakReachesTheByteCount(t *testing.T) {
	// The size of an element in the count of a node parser and in the count that a typed parser adds, 0 for a
	// stack that the parser does not have.
	elements := []struct {
		name        string
		mark        func(k *stackPeaks) *int
		node, typed uint64
	}{
		{"kids", func(k *stackPeaks) *int { return &k.kids }, ptrBytes, anyBytes},
		{"saved", func(k *stackPeaks) *int { return &k.saved }, ptrBytes, anyBytes},
		{"created", func(k *stackPeaks) *int { return &k.created }, ptrBytes, uint64(unsafe.Sizeof(TVal(nil)))},
		{"recovered", func(k *stackPeaks) *int { return &k.recovered }, recEntryBytes, 0},
		{"trail", func(k *stackPeaks) *int { return &k.trail }, uint64(unsafe.Sizeof(undo{})), uint64(unsafe.Sizeof(tundo{}))},
		{"exp", func(k *stackPeaks) *int { return &k.exp }, expIDBytes, 0},
		{"gamma", func(k *stackPeaks) *int { return &k.gamma }, uint64(unsafe.Sizeof(growRec{})), 0},
		{"seedReadLog", func(k *stackPeaks) *int { return &k.seedReadLog }, 0, 0},
		{"frames", func(k *stackPeaks) *int { return &k.frames }, uint64(unsafe.Sizeof(depFrame{})), 0},
		{"deps", func(k *stackPeaks) *int { return &k.deps }, uint64(unsafe.Sizeof(dep{})), 0},
		{"looks", func(k *stackPeaks) *int { return &k.looks }, uint64(unsafe.Sizeof(lookRec{})), 0},
		{"obsGuard", func(k *stackPeaks) *int { return &k.obsGuard }, 4, 0},
		{"ctxs", func(k *stackPeaks) *int { return &k.ctxs }, ptrBytes, 0},
		{"keptSeedResults", func(k *stackPeaks) *int { return &k.keptSeedResults }, 0, 0},
		// Each insertion on the path also has an entry in the map of the installed sites, a site and a bool.
		{"path", func(k *stackPeaks) *int { return &k.path }, missingTokenBytes + uint64(unsafe.Sizeof(missingSite{})) + 1, 0},
	}
	// And the walks, whose mark is in bytes.
	if n := reflect.TypeFor[stackPeaks]().NumField(); len(elements)+1 != n {
		t.Fatalf("stackPeaks has %d fields, the test lists %d", n, len(elements)+1)
	}
	node := func(set func(k *stackPeaks)) uint64 {
		p := &Parser{missing: &missingState{}}
		set(&p.peaks)
		return p.heldBytes()
	}
	typed := func(set func(k *stackPeaks)) uint64 {
		p := &TParser{Parser: &Parser{}}
		set(&p.tpeaks)
		return p.heldBytes()
	}
	noNode, noTyped := node(func(*stackPeaks) {}), typed(func(*stackPeaks) {})
	for _, e := range elements {
		set := func(k *stackPeaks) { *e.mark(k) = 3 }
		if got := node(set) - noNode; got != 3*e.node {
			t.Errorf("3 elements of %s add %d bytes to a node parser, want %d", e.name, got, 3*e.node)
		}
		if got := typed(set) - noTyped; got != 3*e.typed {
			t.Errorf("3 elements of %s add %d bytes to a typed parser, want %d", e.name, got, 3*e.typed)
		}
	}
	if got := node(func(k *stackPeaks) { k.walks = 3 }) - noNode; got != 3 {
		t.Errorf("3 bytes of walks add %d bytes", got)
	}
}
