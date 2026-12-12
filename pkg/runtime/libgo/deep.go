package libgo

import "unsafe"

// Deep nesting (design record 094). Calls of the rules of a cycle and levels of an Operators Rule
// nest on the goroutine stack while the nesting (Parser.Depth) is at most a threshold, and past it
// run in their resumable form: a frame on a stack that the parser owns, stepped by a driver loop, so
// that the goroutine stack of a parse is bounded by a constant of the grammar whatever the input.
//
// A resumable function is printed from the same Exec IR as its plain form (print.ResumableFunc). Its
// frame holds the point where it suspended and the locals live across that point; a suspension
// pushes the frame of the callee and returns to the driver, which steps the top frame until it ends
// and then resumes the frame below it with the callee's results, which the callee left in the
// parser. A driver runs from the frame it is started with until that frame ends, so its caller sees
// an ordinary call.
//
// Frames come from chunked stacks, one for each frame type, whose chunks never move, so that a frame
// keeps its address while it is live; a frame given back is cleared, so that the stack keeps no value
// of an earlier frame alive.

// deepFrom is the nesting past which calls run in their resumable form.
const deepFrom = 128

// Frame is a frame of the resumable form of a function, for the parser type P.
type Frame[P any] interface {
	// Step runs the function from its entry or from the point where it suspended, and reports
	// whether it returned rather than suspended.
	Step(p P) bool
	// Release gives the frame back to its stack.
	Release(p P)
}

// cleaner is a frame whose function protects its body: Cleanup runs the cleanup when the frame's
// body started and did not end, as a deferred call of the plain form would on a panic.
type cleaner[P any] interface {
	Cleanup(p P)
}

// deepDriver is the stack of frames of the resumable forms of a parse.
type deepDriver[P any] struct {
	frames []Frame[P]
}

// push pushes the frame f, which its function's resumable form has taken from its stack.
func (d *deepDriver[P]) push(f Frame[P]) { d.frames = append(d.frames, f) }

// drive runs the frame f and the frames it pushes until f ends. If a panic leaves frames above the
// height of the stack where it started, it runs their pending cleanups from the top down, gives them
// back and lets the panic go on: it does not recover, so the panic keeps its value for the drivers
// below and for the parse entry. It never touches the frames below where it started.
func (d *deepDriver[P]) drive(p P, f Frame[P]) {
	base := len(d.frames)
	d.push(f)
	done := false
	defer func() {
		if !done {
			d.unwind(p, base)
		}
	}()
	for len(d.frames) > base {
		top := d.frames[len(d.frames)-1]
		if top.Step(p) {
			d.frames[len(d.frames)-1] = nil
			d.frames = d.frames[:len(d.frames)-1]
			top.Release(p)
		}
	}
	done = true
}

// unwind runs the pending cleanups of the frames above base from the top down and gives them back.
func (d *deepDriver[P]) unwind(p P, base int) {
	for i := len(d.frames) - 1; i >= base; i-- {
		f := d.frames[i]
		if c, ok := f.(cleaner[P]); ok {
			c.Cleanup(p)
		}
		d.frames[i] = nil
		d.frames = d.frames[:i]
		f.Release(p)
	}
}

// bytes is the capacity of the driver's stack in bytes.
func (d *deepDriver[P]) bytes() uint64 {
	return uint64(cap(d.frames)) * uint64(unsafe.Sizeof(Frame[P](nil)))
}

// deepChunk is the number of frames in a chunk of a frame stack.
const deepChunk = 32

// frameStack is the stack of the frames of one type. Frames are taken and given back in stack order.
type frameStack[T any] struct {
	chunks [][]T
	n      int // frames taken
	// reached is the number of chunks that the current parse has taken a frame from (Memory).
	reached int
}

// take returns a cleared frame from the top of the stack.
func (s *frameStack[T]) take() *T {
	c, i := s.n/deepChunk, s.n%deepChunk
	if c == len(s.chunks) {
		s.chunks = append(s.chunks, make([]T, deepChunk))
	}
	s.n++
	if c >= s.reached {
		s.reached = c + 1
	}
	return &s.chunks[c][i]
}

// give gives back the frame at the top of the stack and clears it.
func (s *frameStack[T]) give() {
	s.n--
	var zero T
	s.chunks[s.n/deepChunk][s.n%deepChunk] = zero
}

// bytes is the capacity, in bytes, of the chunks that the current parse has reached.
func (s *frameStack[T]) bytes() uint64 {
	return uint64(s.reached) * deepChunk * uint64(unsafe.Sizeof(*new(T)))
}

// begin starts a parse on the stack: it holds no frame, and counts no chunk yet. A parse that ended
// by a panic gave its frames back while it unwound.
func (s *frameStack[T]) begin() { s.n, s.reached = 0, 0 }
