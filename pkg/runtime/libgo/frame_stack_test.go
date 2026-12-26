package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFrameStackRewind checks that the frames taken after a mark are given back cleared, that the
// next frames take the same storage, and that the memory count holds the stack at the most frames
// and slots it has held at once, not by its chunks.
func TestFrameStackRewind(t *testing.T) {
	needsFrameReuse(t)
	p := &Parser{}
	outer := p.NewFrame(2)
	outer.Vals[1] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "outer", 0)))
	m := p.FrameTop()
	var taken []*CaptureFrame
	for i := 0; i < nodeChunk+3; i++ {
		f := p.NewFrame(5)
		f.Vals[4] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "inner", 0)))
		taken = append(taken, f)
	}
	held := p.captureScratch.bytes()
	if want := uint64(1+nodeChunk+3)*frameBytes + uint64(2+5*(nodeChunk+3))*ptrBytes; held != want {
		t.Fatalf("memory count %d, want the frames and slots taken %d", held, want)
	}
	p.RewindFrames(m)
	if p.FrameTop() != m || D(outer.Vals[1]).Text() != "outer" {
		t.Fatal("rewind changed a frame taken before the mark")
	}
	for _, f := range taken {
		if f.Vals != nil {
			t.Fatal("a frame given back keeps its slots")
		}
	}
	for c, chunk := range p.captureScratch.slots {
		for i, v := range chunk {
			if v != nil && (c != 0 || i != 1) {
				t.Fatal("a slot given back keeps its value")
			}
		}
	}
	if got := p.captureScratch.bytes(); got != held || got == 0 {
		t.Fatalf("memory count %d after the rewind, want the peak %d", got, held)
	}
	again := p.NewFrame(5)
	if again != taken[0] || &again.Vals[0] != &p.captureScratch.slots[0][2] {
		t.Fatal("the next frame did not take the storage given back")
	}
	for _, v := range again.Vals {
		if v != nil {
			t.Fatal("a frame taken again starts with captures")
		}
	}
	// A mark at or above the top gives nothing back.
	top := p.FrameTop()
	p.RewindFrames(top)
	p.RewindFrames(FrameMark{frames: top.frames + 1})
	if p.FrameTop() != top {
		t.Fatal("a mark at or above the top moved it")
	}
}

// TestFrameStackLargeFrames checks that a frame of more slots than a chunk takes a chunk of its own,
// which the frames taken after the stack was rewound below it reuse, and which the count holds once.
func TestFrameStackLargeFrames(t *testing.T) {
	needsFrameReuse(t)
	p := &Parser{}
	small := p.NewFrame(1)
	m := p.FrameTop()
	large := p.NewFrame(ptrChunk + 1)
	if len(large.Vals) != ptrChunk+1 || cap(large.Vals) != ptrChunk+1 || &large.Vals[0] == &small.Vals[0] {
		t.Fatal("a large frame shares its slots or has another extent")
	}
	if len(p.captureScratch.slots) != 2 || p.captureScratch.slotWords != 2*ptrChunk+1 {
		t.Fatalf("slot chunks %d of %d slots, want a chunk of its own", len(p.captureScratch.slots), p.captureScratch.slotWords)
	}
	large.Vals[ptrChunk] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "large", 0)))
	held := p.captureScratch.bytes()
	for i := 0; i < 10; i++ {
		p.RewindFrames(m)
		f := p.NewFrame(ptrChunk + 1)
		if &f.Vals[0] != &large.Vals[0] || f.Vals[ptrChunk] != nil {
			t.Fatal("a large frame taken again did not reuse its chunk cleared")
		}
	}
	if p.captureScratch.bytes() != held {
		t.Fatal("reusing a large frame changed the memory count")
	}
	// A larger frame replaces the chunk above the top, which holds no live frame.
	p.RewindFrames(m)
	larger := p.NewFrame(2 * ptrChunk)
	if len(p.captureScratch.slots) != 2 || p.captureScratch.slotWords != 3*ptrChunk || len(larger.Vals) != 2*ptrChunk {
		t.Fatal("a larger frame did not replace the chunk above the top")
	}
}

// TestInvokeGivesFramesBack checks that every call gives back the frames it took when it ends,
// whether it matched or not, after its value has copied the captures it keeps.
func TestInvokeGivesFramesBack(t *testing.T) {
	needsFrameScratch(t)
	const depth = 3 * nodeChunk
	p := &Parser{}
	var nested *Rule
	maxTaken, failInnermost := 0, false
	nested = &Rule{Name: "Nested", Scope: []string{"x"}, Body: func(p *Parser, min int) (*valueimpl.Node, bool) {
		maxTaken = max(maxTaken, p.FramesTaken())
		inner := p.NewFrame(3)
		inner.Vals[2] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "inner", 0)))
		if p.Pos < depth {
			p.Pos++
			v, ok := p.invoke(nested, min)
			if !ok {
				return nil, false
			}
			p.SetCapture(0, v)
		}
		return nil, !failInnermost
	}}
	for _, run := range []struct {
		depth int
		ok    bool
	}{{depth, true}, {depth - 1, false}} {
		// The innermost call fails when the run is not to match, and its failure fails every call.
		p.Pos, maxTaken, failInnermost = depth-run.depth, 0, !run.ok
		_, ok := p.invoke(nested, 0)
		if ok != run.ok {
			t.Fatalf("depth %d: matched %v, want %v", run.depth, ok, run.ok)
		}
		if p.FramesTaken() != 0 {
			t.Fatalf("depth %d: %d frames still taken after the outermost call", run.depth, p.FramesTaken())
		}
		// The run has depth+1 nested calls. When the innermost body begins, every call holds its own
		// frame and each enclosing body its inner frame.
		if want := 2*run.depth + 1; maxTaken != want {
			t.Fatalf("depth %d: at most %d frames taken, want %d", run.depth, maxTaken, want)
		}
	}
	chunks := len(p.captureScratch.frames)
	failInnermost = false
	for i := 0; i < 4*nodeChunk; i++ {
		p.Pos = depth - 1
		p.invoke(nested, 0)
		p.InvokePlain(&Rule{Name: "Plain", Body: func(p *Parser, _ int) (*valueimpl.Node, bool) {
			p.NewFrame(1)
			return nil, true
		}}, 0)
	}
	if len(p.captureScratch.frames) != chunks || p.FramesTaken() != 0 {
		t.Fatal("calls in sequence took new frame chunks")
	}
}

// FramesTaken returns the number of capture frames taken and not given back.
func (p *Parser) FramesTaken() int { return p.captureScratch.top.frames }
