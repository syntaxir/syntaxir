//go:build sxir_frame_poison

package libgo

import (
	"fmt"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// framePoison is set in the test build sxir_frame_poison, as in the engine. It proves that the capture
// frames given back to the stack (frameScratch) are dead: the stack keeps its bookkeeping, and so its
// capacity and the memory count, as the default build does, but each frame it hands out is storage of
// its own that no later frame reuses. Giving a frame back marks it dead and fills its slots with
// poisonNode. The readers and writers of frames in the library check them (liveFrame), so a use after
// the frame was given back panics, and a value read through slots kept past it is poisonNode, which no
// parse builds. A mark above the top of the stack panics too (RewindFrames).
//
// The check stops at the library. A generated parser reads a slot directly (x.Vals[i]), so a read of a
// frame given back is caught only when the poisonNode it returns reaches a library check, an action
// that asserts its type, or the output; a parse that drops the value, as a recognizer does, misses it.
// Checking those reads too would make every generated slot read a library call, in every build.
const framePoison = true

// poisonNode fills the slots of the frames given back in the poisoning build.
var poisonNode = new(valueimpl.Node)

// framePoisonState holds, in the poisoning build, the frame handed out for each frame taken, by
// index, and the frames given back.
type framePoisonState struct {
	taken []*CaptureFrame
	dead  map[*CaptureFrame]bool
	// slots is the number of slots of the frames taken and not given back.
	slots int
}

// framePeaks are, in the poisoning build, the most capture frames, frame slots and trail entries that
// a parse of the process has held at once, for the tests that compare the working storage of the
// backends (FramePeaks). A frame of no slots is one frame.
var framePeaks struct{ frames, slots, trail int }

// FramePeaks is for tests; it exists only in the poisoning build (sxir_frame_poison). It returns the
// most capture frames, frame slots and trail entries that the parses of the process have held at once
// since the last call, and starts over.
func FramePeaks() (frames, slots, trail int) {
	frames, slots, trail = framePeaks.frames, framePeaks.slots, framePeaks.trail
	framePeaks.frames, framePeaks.slots, framePeaks.trail = 0, 0, 0
	return frames, slots, trail
}

func (a *frameScratch) poisonAlloc(i, n int) *CaptureFrame {
	f := &CaptureFrame{}
	if n > 0 {
		f.Vals = make([]*valueimpl.Node, n)
	}
	s := &a.poison
	if i < len(s.taken) {
		s.taken[i] = f
	} else {
		s.taken = append(s.taken, f)
	}
	s.slots += n
	framePeaks.frames = max(framePeaks.frames, i+1)
	framePeaks.slots = max(framePeaks.slots, s.slots)
	return f
}

// poisonTrail notes the length n of the trail after an entry was pushed (FramePeaks).
func poisonTrail(n int) { framePeaks.trail = max(framePeaks.trail, n) }

func (a *frameScratch) poisonRewind(from int) {
	s := &a.poison
	if s.dead == nil {
		s.dead = map[*CaptureFrame]bool{}
	}
	for i := from; i < a.top.frames; i++ {
		f := s.taken[i]
		s.dead[f] = true
		s.slots -= len(f.Vals)
		for j := range f.Vals {
			f.Vals[j] = poisonNode
		}
		s.taken[i] = nil
	}
}

func frameMisnested(m, top int) {
	panic(fmt.Sprintf("sxir_frame_poison: frames rewound to %d above the top %d", m, top))
}

// liveFrame panics when the frame f has been given back, or holds a value of one given back.
func (p *Parser) liveFrame(f *CaptureFrame) {
	if f == nil {
		return
	}
	if p.captureScratch.poison.dead[f] {
		panic("sxir_frame_poison: a capture frame is used after it was given back")
	}
	for _, v := range f.Vals {
		if v == poisonNode {
			panic("sxir_frame_poison: a capture frame holds a value of a frame given back")
		}
	}
}
