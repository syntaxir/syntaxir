package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Nodes and child slices created during a parse are allocated in bulk from per-parse chunks.
// This reduces the number of allocations and the number of objects the GC has to track. A chunk
// stays alive as long as any of its nodes is referenced.

const (
	NodeChunk = 256
	PtrChunk  = 1024
)

// splitChunks starts new chunks for the elements of a stream that follow, at an element boundary.
// A chunk stays alive while anything in it is referenced, and keeps alive what its objects point
// to; chunks shared by consecutive elements would therefore chain every element emitted so far to
// the live parser state. Splitting keeps each chain within a group of elements, so memory stays
// bounded. The unused rest of the chunks is lost at each split, so the split waits until the node
// chunk is nearly used up, or until the elements since the last split filled more than one chunk
// (large elements, after which the loss is small in comparison).
func (p *Parser) splitChunks() {
	if len(p.NodeSlab) < NodeChunk/8 || p.NodeChunks >= 2 {
		letGo := p.MemUsed + uint64(max(p.NodeChunks, 0))*NodeChunk*nodeBytes
		if p.Control != nil {
			letGo += p.Control.values
		}
		p.NodeSlab, p.PtrSlab, p.fieldSlab = nil, nil, nil
		// The chunks let go of hold the elements delivered so far: their bytes are returned,
		// except those of the chunks kept (the expectation chunk in use and the frame scratch
		// here, the backend's in SplitChunks).
		p.MemUsed = uint64(cap(p.Arena)) * expIDBytes
		if p.Control != nil {
			// The text snapshot in use stays held; the values before it were delivered.
			p.Control.values = 0
			if StreamTextSnapshots && p.StreamText.Source != "" {
				p.Control.values = uint64(len(p.StreamText.Source)) + uint64(cap(p.StreamText.Offsets))*4
			}
		}
		if p.Backend != nil {
			p.Backend.SplitChunks()
		}
		if !StreamFrameScratch {
			p.FrameSlab = nil
		} else {
			p.MemUsed += uint64(cap(p.FrameSlab)) * frameBytes
		}
		p.NodeChunks = 0
		if p.Control != nil && p.Control.Limits.Memory != 0 {
			// A memo entry or skip record keeps the nodes, text and strings of the elements it was
			// built in until it is pruned, so the bytes stay counted until then (retire).
			p.Control.retire(letGo - min(letGo, p.MemUsed+p.Control.values))
		}
	}
}

// PrivatePrefixAlloc reserves a small number of exact-size prefix objects.
// Larger prefixes fall back to slabs, whose tails are sealed at #stream.
// The existing chunk counter stores this bounded prefix budget until then.
func (p *Parser) PrivatePrefixAlloc() bool {
	if StreamPrefixIsolation && p.NodeChunks < 0 {
		p.NodeChunks++
		return true
	}
	return false
}

// NewNode allocates a node with the representation d from a chunk and returns it.
func (p *Parser) NewNode(d nodes.Data) *value.Node {
	d.Mark = p.Gen
	if len(p.NodeSlab) == 0 {
		if p.PrivatePrefixAlloc() {
			n := new(value.Node)
			*nodes.D(n) = d
			return n
		}
		p.NodeSlab = make([]value.Node, NodeChunk)
		p.NodeChunks++
	}
	n := &p.NodeSlab[0]
	p.NodeSlab = p.NodeSlab[1:]
	*nodes.D(n) = d
	return n
}

// NewNodeElems is NewNode for a tuple or list with the flat elements elems. It gives them to d
// before d is copied into the node, so that building the node copies its data once.
func (p *Parser) NewNodeElems(d nodes.Data, elems []*value.Node) *value.Node {
	d.InitElems(elems)
	return p.NewNode(d)
}

// Nodes allocates a child slice of length n (and capacity n) from a chunk and returns it.
func (p *Parser) Nodes(n int) []*value.Node {
	if n == 0 {
		return []*value.Node{}
	}
	if n > PtrChunk/4 {
		p.MemUsed += uint64(n) * ptrBytes
		return make([]*value.Node, n)
	}
	if len(p.PtrSlab) < n {
		if p.PrivatePrefixAlloc() {
			return make([]*value.Node, n)
		}
		p.PtrSlab = make([]*value.Node, PtrChunk)
		p.MemUsed += PtrChunk * ptrBytes
	}
	s := p.PtrSlab[:n:n]
	p.PtrSlab = p.PtrSlab[n:]
	return s
}

// Kids returns p.KidStack[base:] as a child slice and resets the stack to base. It charges nothing:
// the values that the parse gathers are not an item of the cost, and taking each off is constant work
// for the evaluation that gathered it (spec/runtime/parsing.md#cost).
func (p *Parser) Kids(base int) []*value.Node {
	n := len(p.KidStack) - base
	ks := p.Nodes(n)
	copy(ks, p.KidStack[base:])
	clear(p.KidStack[base:])
	p.KidStack = p.KidStack[:base]
	return ks
}

// ElemsAbove is action.elemsAbove (spec/exec-ir/values.md): it returns the elements that an action expression
// gathered above base as Kids does. Taking them off is no event; the list or the tuple that takes
// them over counts its elements (hull).
func (p *Parser) ElemsAbove(base int) []*value.Node {
	return p.Kids(base)
}

// DropKids discards p.KidStack[base:], as action.dropKids does (spec/exec-ir/values.md). Dropping
// them is no event.
func (p *Parser) DropKids(base int) {
	clear(p.KidStack[base:])
	p.KidStack = p.KidStack[:base]
}

// TruncateKids discards p.KidStack[base:] without a charge, as flow.dropKids does
// (spec/flow-ir/operations.md): a repetition that fails drops the elements it gathered, which charge
// nothing.
func (p *Parser) TruncateKids(base int) {
	clear(p.KidStack[base:])
	p.KidStack = p.KidStack[:base]
}

// fields allocates an empty field list with capacity n from a chunk and returns it. Appending
// beyond n reallocates, so neighbouring lists in the chunk are never overwritten.
func (p *Parser) fields(n int) valueimpl.Fields {
	if n > NodeChunk/4 {
		p.MemUsed += uint64(n) * fieldBytes
		return make(valueimpl.Fields, 0, n)
	}
	if len(p.fieldSlab) < n {
		if p.PrivatePrefixAlloc() {
			return make(valueimpl.Fields, 0, n)
		}
		p.fieldSlab = make([]valueimpl.NodeField, NodeChunk)
		p.MemUsed += NodeChunk * fieldBytes
	}
	fs := p.fieldSlab[:0:n]
	p.fieldSlab = p.fieldSlab[n:]
	return fs
}

// one returns a slice holding only v, for the element list of an action. It is owned by the
// parser and valid until the next call: the list is read only while the action is evaluated
// (evaluations never nest), and $0 copies it.
func (p *Parser) one(v *value.Node) []*value.Node {
	p.item[0] = v
	return p.item[:]
}

// NewFrame allocates a capture frame with n slots from a chunk and returns it; a frame of no slots is
// the shared EmptyFrame.
func (p *Parser) NewFrame(n int) *Frame {
	if n == 0 {
		return EmptyFrame // shared because it is never written to
	}
	return p.slotFrame(n)
}

// OpenFrame returns a capture frame with n slots as NewFrame does, except that a frame of no slots is
// a frame of its own if fresh (program.Scope.Fresh). fresh is false for n > 0, and is read only for
// n == 0.
func (p *Parser) OpenFrame(n int, fresh bool) *Frame {
	if n == 0 {
		if fresh {
			return p.slotFrame(0)
		}
		return EmptyFrame
	}
	return p.slotFrame(n)
}

// ScopeFrame returns a capture frame for an evaluation of the scope s: one with a slot for each of
// its names, or for a scope without slots the shared EmptyFrame, unless its frames are fresh
// (program.Scope.Fresh), which it reads only then.
func (p *Parser) ScopeFrame(s *program.Scope) *Frame {
	n := len(s.Names)
	if n == 0 {
		if s.Fresh {
			return p.slotFrame(0)
		}
		return EmptyFrame
	}
	return p.slotFrame(n)
}

// slotFrame allocates a capture frame with n slots from a chunk.
func (p *Parser) slotFrame(n int) *Frame {
	var f *Frame
	if StreamFrameScratch {
		// Keep the used prefix so commits can clear and rewind it without
		// an extra buffer pointer in every parser.
		if len(p.FrameSlab) == cap(p.FrameSlab) {
			if p.PrivatePrefixAlloc() {
				return &Frame{Vals: make([]*value.Node, n)}
			}
			p.FrameSlab = make([]Frame, 0, NodeChunk)
			p.MemUsed += NodeChunk * frameBytes
		}
		p.FrameSlab = p.FrameSlab[:len(p.FrameSlab)+1]
		f = &p.FrameSlab[len(p.FrameSlab)-1]
	} else {
		if len(p.FrameSlab) == 0 {
			if p.PrivatePrefixAlloc() {
				return &Frame{Vals: make([]*value.Node, n)}
			}
			p.FrameSlab = make([]Frame, NodeChunk)
			p.MemUsed += NodeChunk * frameBytes
		}
		f = &p.FrameSlab[0]
		p.FrameSlab = p.FrameSlab[1:]
	}
	f.Vals = p.Nodes(n)
	return f
}

// ResetStreamFrames reuses capture-frame storage after an emitted element.
// The top-level frame stays live across the commit; nested calls and element
// scopes have finished. Results copy captures and never retain frame structs.
// Child-pointer storage remains immutable and follows the usual chunk split.
func (p *Parser) ResetStreamFrames() {
	keep := 0
	for i := range p.FrameSlab {
		if &p.FrameSlab[i] == p.Frame {
			keep = i + 1
			break
		}
	}
	clear(p.FrameSlab[keep:])
	p.FrameSlab = p.FrameSlab[:keep]
}

// UseCtx places the evaluation context for actions and predicates in a single area owned by
// the parser and returns it. Evaluations never nest, and no reference to the context survives
// an evaluation (function values cannot be stored in struct fields or variables), so the area
// can be reused.
func (p *Parser) UseCtx(c EvalCtx) *EvalCtx {
	p.ectx = c
	return &p.ectx
}

// Arena allocates values of type T in chunks and frees them in LIFO order (reset). Pointers to
// allocated values stay valid until they are freed, since chunks never move.
type Arena[T any] struct {
	Chunks []*[64]T
	N      int
}

func (a *Arena[T]) Alloc() *T {
	c := a.N / 64
	if c == len(a.Chunks) {
		a.Chunks = append(a.Chunks, new([64]T))
	}
	v := &a.Chunks[c][a.N%64]
	a.N++
	return v
}

// reset frees the values allocated after the first n, clearing them so that they keep nothing
// reachable.
func (a *Arena[T]) reset(n int) {
	for i := n; i < a.N; i++ {
		var zero T
		a.Chunks[i/64][i%64] = zero
	}
	a.N = n
}

// StartStreamChunks separates live prefix values from element storage.
// Only the top-level frame remains active at a stream repetition boundary.
func (p *Parser) StartStreamChunks() {
	// The chunks of the prefix stay live for the whole stream: keep them charged once NodeChunks
	// and MemUsed no longer count them. The backend charges again the chunks it keeps
	// (SplitChunks), which then move from the prefix's count to MemUsed.
	p.MemKept += uint64(max(p.NodeChunks, 0))*NodeChunk*nodeBytes + p.MemUsed
	p.MemUsed = 0
	p.NodeSlab, p.PtrSlab, p.fieldSlab = nil, nil, nil
	if p.Backend != nil {
		p.Backend.SplitChunks()
		p.MemKept -= min(p.MemKept, p.MemUsed)
	}
	p.NodeChunks = 0
	if StreamFrameScratch {
		p.ResetStreamFrames()
	}
	p.FrameSlab = nil
}
