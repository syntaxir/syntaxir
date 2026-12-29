//go:build sxir_frame_poison

package state

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// FramePoison is set in the test build sxir_frame_poison. It proves that the capture frames given back
// to the stack (frame_stack.go) are dead: the stack keeps its bookkeeping, and so its capacity and the
// memory count, as the default build does, but each frame it hands out is storage of its own that no
// later frame reuses. Giving a frame back marks it dead and fills its slots with PoisonNode. Every
// reader and writer of a frame checks it (LiveFrame), so a use after the frame was given back
// panics, and a value read through slots kept past it is PoisonNode, which no parse builds. The
// elements of a held list that was dropped (held_lists.go) are PoisonNode too.
const FramePoison = true

// PoisonNode fills the slots of the frames given back in the poisoning build.
var PoisonNode = new(valueimpl.Node)

// frameState marks a frame that was given back.
type frameState struct{ dead bool }

func (s *frameStack) poisonPush(i, n int) *Frame {
	f := &Frame{}
	if n > 0 {
		f.Vals = make([]*valueimpl.Node, n)
	}
	if i < len(s.poison) {
		s.poison[i] = f
	} else {
		s.poison = append(s.poison, f)
	}
	return f
}

func (s *frameStack) poisonRewind(from int) {
	for i := from; i < s.top.frames; i++ {
		f := s.poison[i]
		f.state.dead = true
		for j := range f.Vals {
			f.Vals[j] = PoisonNode
		}
		s.poison[i] = nil
	}
}

func frameMisnested(m, top int) {
	panic(fmt.Sprintf("sxir_frame_poison: frames rewound to %d above the top %d", m, top))
}

// poisonHeld fills the elements of the held list l, which was dropped and which no later one reuses,
// with PoisonNode.
func poisonHeld(l *heldList) {
	d := nodes.D(&l.node)
	elems := make([]*valueimpl.Node, d.Len())
	for i := range elems {
		elems[i] = PoisonNode
	}
	d.SetElems(elems)
}

// LiveFrame panics when the frame f has been given back, or holds a value of one given back.
func LiveFrame(f *Frame) {
	if f == nil {
		return
	}
	if f.state.dead {
		panic("sxir_frame_poison: a capture frame is used after it was given back")
	}
	for _, v := range f.Vals {
		if v == PoisonNode {
			panic("sxir_frame_poison: a capture frame holds a value of a frame given back")
		}
	}
}
