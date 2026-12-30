package libgo

import (
	"encoding/json"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestNodeFrameScratchBoundaries(t *testing.T) {
	needsFrameScratch(t)
	p := &Parser{}
	if p.NewFrame(0) != EmptyFrame || len(p.captureScratch.frames) != 0 {
		t.Fatal("empty captures allocated scratch")
	}
	var frames []*CaptureFrame
	for _, size := range []int{1, 7, 255, 256, 256, 256, 1, 256, 257, 1025} {
		f := p.NewFrame(size)
		if len(f.Vals) != size || cap(f.Vals) != size {
			t.Fatal("capture extent changed")
		}
		for _, old := range frames {
			if old == f || &old.Vals[0] == &f.Vals[0] {
				t.Fatal("live capture frames or slots reused")
			}
		}
		f.Vals[size-1] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "live", 0)))
		frames = append(frames, f)
	}
	for _, f := range frames {
		if D(f.Vals[len(f.Vals)-1]).Text() != "live" {
			t.Fatal("later allocation changed an earlier capture")
		}
	}
	if len(p.ptrSlab) != 0 || len(p.frameSlab) != 0 {
		t.Fatal("capture scratch consumed result or reference slabs")
	}
	large := &Parser{}
	large.NewFrame(ptrChunk + 1)
	if len(large.captureScratch.slots) != 1 || len(large.captureScratch.slots[0]) != ptrChunk+1 {
		t.Fatal("a scope larger than a slot chunk did not take a chunk of its own")
	}
}

func TestNodeFrameScratchChunkStability(t *testing.T) {
	needsFrameReuse(t)
	p := &Parser{}
	var first *CaptureFrame
	for i := 0; i < nodeChunk*3+1; i++ {
		f := p.NewFrame(7)
		if i == 0 {
			first = f
			f.Vals[0] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "first", 0)))
		}
	}
	if D(first.Vals[0]).Text() != "first" || len(p.captureScratch.frames) != 4 || len(p.captureScratch.slots) < 2 {
		t.Fatal("growing directories invalidated live frames")
	}
	p.captureScratch.reset(fullKeep())
	if got := p.NewFrame(7); got != first || got.Vals[0] != nil {
		t.Fatal("reset did not reuse a cleared frame")
	}
}

func TestNodeFrameScratchReleaseOwnership(t *testing.T) {
	needsFrameScratch(t)
	needsScratchPools(t)
	p := &Parser{}
	f := p.NewFrame(2)
	captured := p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 1, 2, "é", valueimpl.FlagTerminal))
	f.Vals[0] = captured
	result := p.AttachCaptures(nil, []string{"x", "missing"}, f, 0, 2, false)
	before, err := json.Marshal(sxirvalue.NodeOf(result))
	if err != nil {
		t.Fatal(err)
	}
	chunks, slots := p.captureScratch.frames, p.captureScratch.slots
	// Even unused backing must not keep overwritten or abandoned values alive.
	chunks[0][nodeChunk-1].Vals = []*valueimpl.Node{captured}
	slots[0][ptrChunk-1] = captured
	p.Trail = append(p.Trail, undo{f: f, old: captured})
	p.Saved = append(p.Saved, captured)
	p.release()
	for _, chunk := range chunks {
		for _, f := range chunk {
			if f.Vals != nil {
				t.Fatal("released frame retains slots")
			}
		}
	}
	for _, chunk := range slots {
		for _, v := range chunk {
			if v != nil {
				t.Fatal("released slots retain values")
			}
		}
	}
	// Use the arena directly: release returned p to its pool.
	a := p.captureScratch
	a.alloc(2).Vals[0] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "replacement", 0)))
	defer a.reset(fullKeep())
	after, err := json.Marshal(sxirvalue.NodeOf(result))
	if err != nil || string(before) != string(after) || D(captured).Text() != "é" {
		t.Fatal("scratch reuse changed a retained Node")
	}
}

// The scratch keeps the leading chunks that fit the keep budget after its directories, clearing them
// where the parse used them, and drops the others uncleared; directories over the budget drop it all.
func TestNodeFrameScratchKeepBudget(t *testing.T) {
	needsFrameScratch(t)
	frameChunk := new([nodeChunk]CaptureFrame)
	// The chunks are held apart from the directories, whose dropped entries reset clears.
	kept, dropped := make([]*valueimpl.Node, ptrChunk), make([]*valueimpl.Node, ptrChunk)
	a := frameScratch{frames: []*[nodeChunk]CaptureFrame{frameChunk}, slots: [][]*valueimpl.Node{kept, dropped}, top: FrameMark{frames: 1, chunk: 1, slot: 1}, slotWords: 2 * ptrChunk}
	frameChunk[0].Vals = dropped[:1]
	kept[0] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "old", 0)))
	dropped[0] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "dropped", 0)))
	// Room for the directories, the frame chunk and one slot chunk.
	b := keepBudget{left: uint64(cap(a.frames))*ptrBytes + uint64(cap(a.slots))*sliceBytes + nodeChunk*frameBytes + ptrChunk*ptrBytes}
	a.reset(&b)
	if len(a.frames) != 1 || len(a.slots) != 1 || b.left != 0 || a.slotWords != ptrChunk || a.top != (FrameMark{}) {
		t.Fatalf("kept %d frame and %d slot chunks with %d bytes left, not what fits", len(a.frames), len(a.slots), b.left)
	}
	if frameChunk[0].Vals != nil || kept[0] != nil {
		t.Fatal("a kept chunk that the parse used was not cleared")
	}
	if dropped[0] == nil {
		t.Fatal("a dropped chunk was cleared")
	}
	for _, a := range []frameScratch{
		{frames: make([]*[nodeChunk]CaptureFrame, 0, scratchKeepBytes/ptrBytes+1)},
		{slots: make([][]*valueimpl.Node, 0, scratchKeepBytes/sliceBytes+1)},
	} {
		a.reset(fullKeep())
		if a.frames != nil || a.slots != nil {
			t.Fatal("oversized unused directory retained")
		}
	}
}

// needsFrameScratch skips a test of the frame scratch in the reference build, which has none.
func needsFrameScratch(t *testing.T) {
	t.Helper()
	if !nodeFrameScratch {
		t.Skip("the reference build (sxir_reference_node_frames) takes capture frames from a slab of each parse")
	}
}

// needsFrameReuse skips a test of how the stack reuses the storage of the frames given back, which the
// poisoning build (sxir_frame_poison) does not: each frame it hands out is storage of its own.
func needsFrameReuse(t *testing.T) {
	t.Helper()
	needsFrameScratch(t)
	if framePoison {
		t.Skip("the poisoning build (sxir_frame_poison) hands out storage of its own for each frame")
	}
}
