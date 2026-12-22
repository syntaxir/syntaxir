package state

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// Capture frames live on a stack of the parse. A frame is taken when a rule's body, a repetition
// element with captures of its own or an operator part begins, and every frame that a call took is
// dead once the call has built its value: the value copies the captures it keeps (Finish,
// AttachCaptures, the rule's action), the call cuts the trail back to where it began, so no undo
// entry names such a frame, and nothing else that outlives the call holds a frame. The call
// therefore gives back, when it ends, the frames taken since it began (InvokeBegin and InvokeEnd,
// and the plain calls), whether it matched or not, and the next call takes the same storage. A
// failed operator part is given back with the call of its Operators Rule; the carry of an
// activation never outlives it, since the activation gives the carry of its caller back when it
// ends. A #stream repetition gives back, at each commit, the frames of the elements it has
// delivered (StreamFrameScratch).
//
// Frames and their slots are in chunks that never move, so a frame's address and its slots stay
// valid until it is given back. The slots above the top of the stack are nil: giving frames back
// clears their slots, so a new frame starts with no captures and the stack keeps no value of an
// earlier frame alive. The memory count holds the stack by its capacity, as the other working
// stacks (heldBytes).

// FrameMark is the top of the capture-frame stack at a point of the parse: the number of frames
// taken, and the chunk and offset of the next free slot.
type FrameMark struct {
	frames, chunk, slot int
}

const (
	frameChunk = 128 // frames in a chunk
	slotChunk  = 512 // slots in a chunk, unless a frame needs more
)

// frameStack is the capture-frame stack of a parse.
type frameStack struct {
	frames [][]Frame
	slots  [][]*valueimpl.Node
	top    FrameMark
	// bytes is the capacity of the chunks, in bytes.
	bytes uint64
	// poison holds the frames taken, by index, in the build that poisons the frames given back
	// (FramePoison).
	poison []*Frame
}

// FrameTop returns the top of the capture-frame stack, for RewindFrames.
func (p *Parser) FrameTop() FrameMark { return p.frameStack.top }

// MarkStreamFrames records the top of the capture-frame stack when the #stream repetition of the
// start rule begins: each commit gives back the frames taken since (StreamFrameScratch), those of the
// elements it delivered, and keeps those of the start rule's call and of what encloses the repetition.
func (p *Parser) MarkStreamFrames() { p.streamFrames = p.FrameTop() }

// StartStream begins the #stream repetition of the start rule: it marks the capture frames
// (MarkStreamFrames) and, with StreamPrefixIsolation, the chunks (StartStreamChunks), and keeps the
// values built before the repetition counted for the whole stream, as the start rule's call holds
// them, but for the text snapshot in use, which a commit replaces. Its variable environment is the
// one that the bindings of the elements are counted beyond (carryBindings).
func (p *Parser) StartStream() {
	p.MarkStreamFrames()
	if StreamPrefixIsolation {
		p.StartStreamChunks()
	}
	p.streamEnv, p.carriedEnv = p.Env, p.Env
	if p.countsMemory() {
		held := uint64(0)
		if StreamTextSnapshots && p.StreamText.Source != "" {
			held = uint64(len(p.StreamText.Source)) + uint64(cap(p.StreamText.Offsets))*4
		}
		p.Control.keepPrefix(held)
	}
}

// carryBindings recounts, at a split of the chunks (splitChunks) that lets the values built since the last one go, what
// the start rule's variable environment holds beyond the one at the start of the repetition
// (memoryCounts.carried), and returns the part of it bound since then, which is not let go.
func (p *Parser) carryBindings() uint64 {
	fresh := envBeyond(p.Env, p.streamEnv, p.carriedEnv, p.envLevels, true)
	p.Control.carried = envBeyond(p.Env, p.streamEnv, nil, p.envLevels, false)
	p.carriedEnv = p.Env
	return fresh
}

// FramesTaken returns the number of capture frames taken and not given back.
func (p *Parser) FramesTaken() int { return p.frameStack.top.frames }

// RewindFrames gives back the capture frames taken since m, which must be dead.
func (p *Parser) RewindFrames(m FrameMark) {
	if m.frames < p.frameStack.top.frames {
		p.frameStack.rewind(m)
	} else if FramePoison && m.frames > p.frameStack.top.frames {
		frameMisnested(m.frames, p.frameStack.top.frames)
	}
}

// push takes a frame of n slots.
func (s *frameStack) push(n int) *Frame {
	i := s.top.frames
	c := i / frameChunk
	if c == len(s.frames) {
		s.frames = append(s.frames, make([]Frame, frameChunk))
		s.bytes += frameChunk * frameBytes
	}
	f := &s.frames[c][i%frameChunk]
	s.top.frames++
	if n == 0 {
		f.Vals = nil
	} else if t := s.top; t.chunk < len(s.slots) && t.slot+n <= len(s.slots[t.chunk]) {
		f.Vals = s.slots[t.chunk][t.slot : t.slot+n : t.slot+n]
		s.top.slot += n
	} else {
		f.Vals = s.nextChunk(n)
	}
	if FramePoison {
		return s.poisonPush(i, n)
	}
	return f
}

// nextChunk takes n slots from the start of the next chunk, which it adds, or replaces when it has
// fewer than n slots (the chunks above the top hold no live frame).
func (s *frameStack) nextChunk(n int) []*valueimpl.Node {
	if s.top.chunk < len(s.slots) && s.top.slot > 0 {
		s.top.chunk++
	}
	c := s.top.chunk
	size := max(slotChunk, n)
	switch {
	case c == len(s.slots):
		s.slots = append(s.slots, make([]*valueimpl.Node, size))
		s.bytes += uint64(size) * ptrBytes
	case len(s.slots[c]) < n:
		s.bytes -= uint64(len(s.slots[c])) * ptrBytes
		s.slots[c] = make([]*valueimpl.Node, size)
		s.bytes += uint64(size) * ptrBytes
	}
	s.top.slot = n
	return s.slots[c][:n:n]
}

// rewind gives back the frames taken since m, clearing their slots.
func (s *frameStack) rewind(m FrameMark) {
	t := s.top
	for c := m.chunk; c <= t.chunk && c < len(s.slots); c++ {
		lo, hi := 0, len(s.slots[c])
		if c == m.chunk {
			lo = m.slot
		}
		if c == t.chunk {
			hi = t.slot
		}
		clear(s.slots[c][lo:hi])
	}
	if FramePoison {
		s.poisonRewind(m.frames)
	}
	s.top = m
}

// reset gives back every frame, as at the start of a parse.
func (s *frameStack) reset() { s.rewind(FrameMark{}) }
