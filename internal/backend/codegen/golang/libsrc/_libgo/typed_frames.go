package libgo

import "unsafe"

// tframeChunk is the number of frames, and of slots, in a chunk of tframeStack.
const (
	tframeChunk = 64
	tslotChunk  = 256
)

// tframeStack is the capture-frame stack of a typed parse, which the parser keeps for its next parse. As on
// the other backends it is a working stack: a frame is taken when a rule's body, a repetition element with
// captures of its own or an operator part begins, and the call that took it gives it back when it ends
// (invoke, invokePlainBody and the printed invocations, through FrameTop and RewindFrames), whether it
// matched or not. FreeFrame gives the frame taken last back at once, so that the next one reuses its storage;
// a frame that is not the one taken last stays until the call that took it ends.
//
// A frame given back is taken again, so nothing may refer to it then. Every frame that a call took is dead
// once the call has built its value: the value copies the captures it keeps (Finish, AttachCaptures, the
// rule's action), the call cuts the trail back to where it began, so no undo entry names such a frame, and
// nothing else that outlives the call holds a frame. p.Frame is the caller's again. The parts of an Operators
// Rule are given back with the call of the rule; the carry of an activation never outlives it, since the
// activation gives the carry of its caller back when it ends. A typed parser has no #stream repetition.
//
// The memory count holds the frames and slots in use, at the most they have been at once, so a frame whose
// storage the next one takes counts once.
type tframeStack struct {
	frames []*[tframeChunk]tframeEntry
	// slots holds chunks of tslotChunk slots, or of the slots of one frame that needs more.
	slots [][]any
	// n is the number of the frames in use, and chunk and slot are where the next slot is free.
	n, chunk, slot int
	// used is the bytes of the frames in use, and peak the most it has been before a RewindFrames or a
	// free lowered it.
	used, peak uint64
	// poison holds, in the poisoning build (framePoison), the frame handed out for each frame in use.
	poison []*TCaptureFrame
}

// tframeEntry is a frame of the stack with what taking it changed: used and the free slot before it.
type tframeEntry struct {
	f           TCaptureFrame
	before      uint64
	chunk, slot int
}

// TFrameMark is for generated parsers; not a stable API. It is the top of the capture-frame stack of a typed
// parse at a point of the parse.
type TFrameMark uint64

// FrameTop is for generated parsers; not a stable API. It returns the top of the capture-frame stack, for
// RewindFrames.
func (p *TParser) FrameTop() TFrameMark { return TFrameMark(p.cframes.used) }

// RewindFrames is for generated parsers; not a stable API. It gives back the capture frames taken since
// FrameTop returned m, which must be dead.
func (p *TParser) RewindFrames(m TFrameMark) {
	if p.cframes.used != uint64(m) {
		p.cframes.rewind(uint64(m))
	}
}

func (a *tframeStack) rewind(m uint64) {
	a.peak = max(a.peak, a.used)
	for a.n > 0 && a.entry(a.n-1).before >= m {
		a.pop()
	}
	a.used = m
}

func (a *tframeStack) entry(i int) *tframeEntry { return &a.frames[i/tframeChunk][i%tframeChunk] }

// pop gives back the storage of the frame taken last, clearing it and its slots.
func (a *tframeStack) pop() {
	a.n--
	e := a.entry(a.n)
	if framePoison {
		a.poisonPop()
	}
	clear(e.f.Vals)
	e.f.Vals = nil
	a.chunk, a.slot = e.chunk, e.slot
}

// open takes a frame of n slots.
func (a *tframeStack) open(n int) *TCaptureFrame {
	ci := a.n / tframeChunk
	if ci == len(a.frames) {
		a.frames = append(a.frames, new([tframeChunk]tframeEntry))
	}
	e := &a.frames[ci][a.n%tframeChunk]
	a.n++
	e.before, e.chunk, e.slot = a.used, a.chunk, a.slot
	a.used += uint64(unsafe.Sizeof(TCaptureFrame{})) + uint64(n)*anyBytes
	if n != 0 {
		if a.chunk < len(a.slots) && a.slot+n <= len(a.slots[a.chunk]) {
			e.f.Vals = a.slots[a.chunk][a.slot : a.slot+n : a.slot+n]
			a.slot += n
		} else {
			e.f.Vals = a.nextChunk(n)
		}
	}
	if framePoison {
		return a.poisonOpen(n)
	}
	return &e.f
}

// nextChunk takes n slots from the start of the next chunk, which it adds, or replaces when it has fewer
// than n slots (the chunks above the free slot hold no frame in use).
func (a *tframeStack) nextChunk(n int) []any {
	if a.chunk < len(a.slots) && a.slot > 0 {
		a.chunk++
	}
	switch c, size := a.chunk, max(tslotChunk, n); {
	case c == len(a.slots):
		a.slots = append(a.slots, make([]any, size))
	case len(a.slots[c]) < n:
		a.slots[c] = make([]any, size)
	}
	a.slot = n
	return a.slots[a.chunk][:n:n]
}

// free gives f back at once if it is the frame taken last: used returns to what it was before f was taken,
// which no mark that is still in use exceeds, as a call frees only the frames that it took.
func (a *tframeStack) free(f *TCaptureFrame) {
	if a.n == 0 {
		return
	}
	e := a.entry(a.n - 1)
	top := &e.f
	if framePoison {
		top = a.poison[a.n-1]
	}
	if f == top {
		a.peak = max(a.peak, a.used)
		a.used = e.before
		a.pop()
	}
}

// bytes returns the bytes of the stack at the most that the parse has held at once.
func (a *tframeStack) bytes() uint64 { return max(a.peak, a.used) }

// reset empties the stack for the next parse. It keeps the leading chunks of frames and of slots that fit
// the budget b after their directories, decided before any clearing (keepBudget); the other chunks are
// dropped uncleared. A parse that ended in a panic gave no frames back, so reset pops them.
func (a *tframeStack) reset(b *keepBudget) {
	for a.n > 0 {
		a.pop()
	}
	if !b.keep(uint64(cap(a.frames))*ptrBytes + uint64(cap(a.slots))*sliceBytes) {
		*a = tframeStack{}
		return
	}
	kf := b.chunks(len(a.frames), tframeChunk*uint64(unsafe.Sizeof(tframeEntry{})))
	ks := 0
	for ks < len(a.slots) && b.keep(uint64(len(a.slots[ks]))*anyBytes) {
		ks++
	}
	clear(a.frames[kf:cap(a.frames)])
	clear(a.slots[ks:cap(a.slots)])
	*a = tframeStack{frames: a.frames[:kf], slots: a.slots[:ks], poison: a.poison[:0]}
}
