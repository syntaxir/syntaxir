package libgo

import (
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// Memory is counted in bytes of logical capacity: the element count of a buffer times the size of
// its element type, for the storage the parser takes into use for a parse. It costs nothing until
// a finite Memory limit asks for a check, and is counted in three ways:
//
//   - Chunk refills add to a plain counter, Parser.memUsed, in the branch that takes a chunk. They
//     are additions to a field, so the inlined allocators stay inlined.
//   - Storage whose growth has a controlled path, the memo slots and first-call sets, the typed
//     memo slots, the strings that actions concatenate and the text copied out of a stream, is
//     charged on that path only: a finite Memory makes the parse controlled.
//   - Storage that already records its use, the memo entry chunks, the capture scratch, the typed
//     arenas and value chunks, the decoded input and the working stacks, is measured when the
//     limit is checked, from its state, lengths and capacities. A parse with a finite limit starts
//     the stacks and chunks it would take from a pooled parser empty, so the count does not depend
//     on what the parser was used for before.
//
// The check runs at the observations of the units counter and at the explicit checkpoints, so the count
// can pass the limit by what one poll interval allocates. Storage dropped by backtracking is never
// returned; a stream returns what its commits let go of, except what memo entries and skip
// records may still hold, which it returns or recounts when it prunes the memo: the nodes, text and
// strings of delivered elements, memo keys, error lists and errors.

// Sizes of the elements that the counters charge, of the types that this package defines for
// itself; the others are in budget_sizes.go.
const (
	nodeBytes      = uint64(unsafe.Sizeof(Data{}))
	frameBytes     = uint64(unsafe.Sizeof(CaptureFrame{}))
	memoEntryBytes = uint64(unsafe.Sizeof(memoEntry{}))
	sdepBytes      = uint64(unsafe.Sizeof(sdep{}))
	growKeyBytes   = uint64(unsafe.Sizeof(growKey{}))
	runStepBytes   = uint64(unsafe.Sizeof(runStep{}))
	// The storage of a context table: the table and its map of heads, a head (its key, the
	// pointer in the map and the slice it points at), a set, a result slot with its key in the
	// set's map, a canonical seed with its key, and a jump.
	ctxTableBytes = uint64(unsafe.Sizeof(ctxTable{})) + mapBytes
	ctxHeadBytes  = uint64(unsafe.Sizeof(ctxHeadKey{})) + 2*ptrBytes + uint64(unsafe.Sizeof([]*ctxSet{}))
	ctxSetBytes   = ptrBytes + uint64(unsafe.Sizeof(ctxSet{})) + mapBytes
	ctxSlotBytes  = uint64(unsafe.Sizeof(valsKey{})) + ptrBytes + uint64(unsafe.Sizeof(ctxSlot{}))
	canonBytes    = uint64(unsafe.Sizeof(canonKey{})) + uint64(unsafe.Sizeof(canonRec{}))
	// wideKeyBytes is what a key of a set of more than maxCtxDeps dependencies takes beyond a
	// valsKey, besides the bytes of its values.
	wideKeyBytes = uint64(unsafe.Sizeof(wideKey{})) - uint64(unsafe.Sizeof(valsKey{}))
	jumpBytes    = uint64(unsafe.Sizeof(jumpKey{})) + uint64(unsafe.Sizeof(jumpRec{}))
	// envNodeBytes bounds a node of a variable environment that a rebind copies: the node and its
	// values.
	envNodeBytes = uint64(unsafe.Sizeof(Env{})) + envWidth*anyBytes
)

// memoryCounter is implemented by the allocation chunks of the typed values of a generated parser
// (the generated tslabs), whose storage the memory check reads.
type memoryCounter interface{ MemoryBytes() uint64 }

// attachMemory makes the memory check of c read the counters and buffers of p. With a finite
// limit, p takes no partially used chunk or stack from an earlier parse, so the count does not
// depend on what a pooled parser was used for. The memo table is read whole: a pooled table
// starts at zero (release), and a Document's table carries the bytes it retains from earlier
// parses. It is safe on a nil receiver.
func (c *BudgetControl) attachMemory(p *Parser) {
	if c == nil || c.limits.Memory == 0 {
		return
	}
	c.memP = p
	p.memUsed, p.memKept = 0, 0
	p.nodeSlab, p.ptrSlab, p.fieldSlab, p.valueSlab, p.sideSlab, p.frameSlab = nil, nil, nil, nil, nil, nil
	p.KidStack, p.Trail, p.Saved, p.exp, p.arena = nil, nil, nil, nil, nil
	p.captureScratch = frameScratch{}
}

// attachTypedMemory is attachMemory for a typed parse, whose values come from the arenas of p and
// the chunks of ext.
func (c *BudgetControl) attachTypedMemory(p *TParser, ext any) {
	if c == nil || c.limits.Memory == 0 {
		return
	}
	c.attachMemory(p.Parser)
	c.memT = p
	c.memExt, _ = ext.(memoryCounter)
	p.Trail, p.KidStack, p.Saved, p.stacks = nil, nil, nil, nil
}

// checkMemory fails the parse when the memory count exceeds the limit.
func (c *BudgetControl) checkMemory() {
	if used := c.memoryUsed(); used > c.limits.Memory {
		c.interrupted = true
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitMemory, Limit: c.limits.Memory, Used: used}})
	}
}

// memoryUsed returns the memory count of the parse, in bytes.
func (c *BudgetControl) memoryUsed() uint64 {
	used := c.counted()
	if p := c.memP; p != nil {
		used = saturatingAdd(used, saturatingAdd(p.memUsed, p.memKept))
		used = saturatingAdd(used, p.memo.chargedBytes())
		used = saturatingAdd(used, p.captureScratch.bytes())
		used = saturatingAdd(used, p.heldBytes())
	}
	if t := c.memT; t != nil {
		used = saturatingAdd(used, t.heldBytes())
	}
	if c.memExt != nil {
		used = saturatingAdd(used, c.memExt.MemoryBytes())
	}
	return used
}

// chargedBytes returns the memory count of the memo table: the entry chunks in use, whether kept
// from an earlier parse or new, counted from used, which alloc already keeps, the slots it has taken
// (memBytes), the record of first calls, and the hash indexes of long chains (indexBytes).
func (t *memoTable) chargedBytes() uint64 {
	return t.memBytes + t.firstCalls.chargedBytes() + t.indexBytes + uint64(t.used)*256*memoEntryBytes + t.sides.bytes
}

// bytes returns the bytes of the capture-frame stack, counted by its capacity: its frame and slot
// chunks, whether in use or kept for the next frames.
func (a *frameScratch) bytes() uint64 {
	return uint64(len(a.frames))*nodeChunk*frameBytes + uint64(a.slotWords)*ptrBytes
}

// heldBytes returns the bytes of the storage measured from its state: the chunks of a Document's
// text, a stream's window up to the furthest offset demanded (streamInput.window) and its read
// buffer at its size, its conversion marks, the copy of its input before the streaming repetition
// with its index, the tables of line starts by their length, the position index, the working stacks
// by their capacity, the context tables and skip-run records by the counts they keep, and, in a Document parse, the run records it made and, in the
// reference control of relative positions, the map of the copies of reused values.
func (p *Parser) heldBytes() uint64 {
	n := p.idx.bytes() + uint64(len(p.dec)+len(p.decInv)*4) + uint64(cap(p.lines))*intBytes
	if d := p.Document; d != nil {
		// The chunks of a Document's text and their offsets: the index of the text, which, as the input
		// of an ordinary parse, is not counted.
		n += uint64(len(d.chunks))*uint64(unsafe.Sizeof(docChunk{})) + uint64(d.offsLen)*4
	}
	if s := p.Stream; s != nil {
		n += uint64(s.window()-s.base) + uint64(len(s.marks))*2*intBytes + uint64(s.reader.Size()) + uint64(cap(s.lines))*8
		n += uint64(cap(s.nlStarts))*intBytes + uint64(cap(s.tail.errors))*ptrBytes
		// The copy of the input before the streaming repetition and its index, kept for the whole stream.
		n += uint64(len(s.prefix.src)) + s.prefix.bytes()
	}
	if p.Env != nil && (p.g == nil || p.Env != p.g.initEnv) {
		// The environment in use, which a stream keeps after it returns the copies made before.
		n += uint64(p.envDepth+1) * envNodeBytes
	}
	n += uint64(cap(p.KidStack)+cap(p.Saved)+cap(p.created))*ptrBytes + uint64(cap(p.Recovered))*recEntryBytes
	n += uint64(cap(p.Trail)) * uint64(unsafe.Sizeof(undo{}))
	n += uint64(cap(p.exp)) * expIDBytes
	n += uint64(cap(p.gamma)) * uint64(unsafe.Sizeof(growRec{}))
	n += uint64(cap(p.frames)) * uint64(unsafe.Sizeof(depFrame{}))
	n += uint64(cap(p.deps)+cap(p.popped)) * uint64(unsafe.Sizeof(dep{}))
	n += uint64(cap(p.looks)) * uint64(unsafe.Sizeof(lookRec{}))
	n += uint64(cap(p.obsGuard))*4 + uint64(cap(p.ctxs))*ptrBytes
	for _, t := range p.ctxs {
		n += t.bytes
	}
	n += uint64(cap(p.skipTables))*ptrBytes + uint64(cap(p.skips))*uint64(unsafe.Sizeof(skipWalk{}))
	n += p.skipBytes
	for _, w := range p.skips {
		n += uint64(cap(w.visits))*uint64(unsafe.Sizeof(skipVisit{})) + uint64(w.valCap())*ptrBytes
	}
	n += p.scanBytes()
	for _, s := range p.skipTables {
		if s != nil {
			n += uint64(unsafe.Sizeof(skipSlots{})) + uint64(cap(s.marks))*8 + s.expBytes
			n += uint64(len(s.recs)) * (intBytes + uint64(unsafe.Sizeof(skipRecord{})))
		}
	}
	if p.Inserting() {
		// The insertions on the path, the sites they installed and the insertions that seeds hold.
		m := p.missing
		n += uint64(cap(m.path))*missingTokenBytes + p.seedHeldBytes()
		// The sites count by the keys and values the map holds, as every backend counts a map
		// (spec/runtime/parsing.md, Memory Limit): the buckets that a Go map keeps after deletions
		// are allocator overhead, which no count holds.
		n += uint64(len(m.installed)) * uint64(unsafe.Sizeof(missingSite{})+1)
	}
	return n + p.runBytes + p.copies.bytes()
}

// heldBytes returns the bytes of the typed parser's arenas in use, of its stacks and of the maps of
// the copies that a typed Document parse made of the values that edits moved.
func (p *TParser) heldBytes() uint64 {
	n := p.nodes.bytes() + p.vals.bytes() + p.frames.bytes() + p.fields.bytes() + p.memoSlab.bytes() + p.memoSides.bytes + p.memoIndexBytes
	n += p.matches.bytes() + p.matchesV.bytes()
	n += uint64(cap(p.KidStack)+cap(p.Saved)) * anyBytes
	n += uint64(cap(p.Created)) * uint64(unsafe.Sizeof(TVal(nil)))
	n += uint64(cap(p.Trail)) * uint64(unsafe.Sizeof(tundo{}))
	n += p.move.bytes() // the copies that edits moved in a typed Document parse
	return n
}

// bytes returns the bytes of the chunks of a in use and of its large allocations.
func (a *arena[T, S]) bytes() uint64 {
	n := a.large + a.before
	if a.off > 0 {
		n += len(a.chunks[a.ci])
	}
	return uint64(n) * uint64(unsafe.Sizeof(*new(T)))
}

// retainedBytes estimates the bytes a typed Document keeps for later parses: its memo slots, the
// entries in them and the run records.
func (d *typedDocumentState) retainedBytes() uint64 {
	n := uint64(len(d.slots)) * ptrBytes
	for _, e := range d.slots {
		for ; e != nil; e = e.next {
			n += uint64(unsafe.Sizeof(tmemoEntry{})) + e.sideBytes()
		}
	}
	return saturatingAdd(n, runBytes(d.runs))
}

// MemoryBytes returns the bytes of the values s has allocated.
//
// MemoryBytes is for generated parsers; not a stable API.
func (s *Chunk[T]) MemoryBytes() uint64 {
	return uint64(s.allocated) * uint64(unsafe.Sizeof(*new(T)))
}

// memoryLimit returns the memory limit of the parse, 0 for none.
func (c *BudgetControl) memoryLimit() uint64 { return c.limits.Memory }

// diagnosticLimited reports that the parse keeps its recovered errors under a diagnostic limit
// (the tail of a stream), so that the memo holds the errors themselves.
func (p *Parser) diagnosticLimited() bool { return p.Stream != nil && p.Stream.tail.limit > 0 }

// eachMissingError calls f with the error of each insertion that the missing-token mode keeps: those on
// the path and those of the seeds of the growths in progress (seedHeldBytes). Memo entries hold no
// seeds here (eachMemoHolder).
func (p *Parser) eachMissingError(f func(*sxirvalue.SyntaxError)) {
	if p.missing == nil {
		return
	}
	for _, t := range p.missing.path {
		f(t.err)
	}
	for i := range p.gamma {
		for _, t := range p.gamma[i].inl.ins {
			f(t.err)
		}
	}
}

// tailErrors returns the errors that the diagnostic tail of a stream keeps.
func (p *Parser) tailErrors() []*sxirvalue.SyntaxError {
	if p.Stream == nil {
		return nil
	}
	return p.Stream.tail.errors
}

// eachMemoHolder calls f with the recovered errors and the key values of each memo entry, and no
// insertions of a seed: the library's seeds are held by the growths in progress (heldBytes), never by a
// memo entry.
func (p *Parser) eachMemoHolder(f func(errs recEntry, env []any, seed uint64)) {
	for _, head := range p.memo.slots {
		for e := head; e != nil; e = e.next {
			f(e.recs(), e.key(), 0)
		}
	}
}
