package libgo

import (
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// Memory is counted in bytes of logical capacity: the element count of a buffer times the size of
// its element type, for the storage the parser takes into use for a parse. It costs nothing until
// a finite Memory limit asks for a check, and is counted in three ways:
//
//   - Chunk refills add to a plain counter, Parser.memUsed, in the branch that takes a chunk, and
//     those of nodes, whose chunks have one size in a parse, count the chunks (Parser.nodeChunks). They
//     are additions to a field, so the inlined allocators stay inlined.
//   - Storage whose growth has a controlled path, the memo slots and first-call sets, the typed
//     memo slots, the strings that actions concatenate and the text copied out of a stream, is
//     charged on that path only: a finite Memory makes the parse controlled.
//   - Storage that already records its use, the memo entry chunks, the capture scratch, the typed
//     arenas and value chunks, the decoded input and the working stacks, is measured when the
//     limit is checked, from its state and lengths. The working stacks count at the most that each
//     has held at once (stackPeaks), and those of a typed parse that hold list elements at the most that
//     they have held together (THolder), never at their capacity. A parse
//     with a finite limit starts the chunks it would take from a pooled parser empty, and its high-water
//     marks at zero, so the count does not depend on what the parser was used for before.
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
	p.memUsed, p.memKept, p.nodeChunks = 0, 0, 0
	p.nodeSlab, p.ptrSlab, p.fieldSlab, p.valueSlab, p.sideSlab, p.frameSlab = nil, nil, nil, nil, nil, nil
	p.KidStack, p.Trail, p.Saved, p.exp, p.arena = nil, nil, nil, nil, nil
	p.captureScratch = frameScratch{}
	p.peaks = stackPeaks{}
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
	p.tpeaks = stackPeaks{}
	p.holder, _ = ext.(THolder)
	p.heldPeak = 0
}

// checkMemory fails the parse when the memory count exceeds the limit. In a strict pass it first
// releases what the parse keeps only for a recovery pass, and counts again after each step
// (spec/runtime/parsing.md#memory-limit): the caches that the pass may drop (BudgetControl.release), and,
// if the count still exceeds the limit, the checkpoint (Parser.dropCheckpoint). So the strict pass
// stops exactly where the parse with recovery off stops.
func (c *BudgetControl) checkMemory() {
	limit := c.limits.Memory
	used, rise := c.memoryRise()
	if used > limit && c.release != nil {
		release := c.release
		c.release = nil
		release()
		used, _ = c.memoryRise()
	}
	if used > limit && c.memP != nil && c.memP.dropCheckpoint(limit, used, rise) {
		used, _ = c.memoryRise()
	}
	if used > limit {
		c.stopMemory(&sxirruntime.LimitError{Kind: sxirruntime.LimitMemory, Limit: limit, Used: used})
	}
}

// memoryRise returns the memory count and its rise since the count before (memSeen), and records it.
func (c *BudgetControl) memoryRise() (used, rise uint64) {
	used = c.memoryUsed()
	rise = used - min(used, c.memSeen)
	c.memSeen = used
	return used, rise
}

// stopMemory ends the parse with the memory stop e.
func (c *BudgetControl) stopMemory(e *sxirruntime.LimitError) {
	c.interrupted = true
	panic(fatal{err: e})
}

// memoryUsed returns the memory count of the parse, in bytes.
func (c *BudgetControl) memoryUsed() uint64 {
	used := saturatingAdd(c.counted(), c.shared)
	if p := c.memP; p != nil {
		used = saturatingAdd(used, saturatingAdd(p.takenBytes(), p.memKept))
		used = saturatingAdd(used, p.memo.chargedBytes())
		if p.strictMemo != nil {
			// The recovery pass of a Document, or of a batch parse, reads the strict memo, whose lookups
			// may index it.
			used = saturatingAdd(used, p.strictMemo.chargedBytes())
		}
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

// takenBytes returns the bytes of the chunks that the allocators have taken, since the last split of the
// chunks in a stream.
func (p *Parser) takenBytes() uint64 {
	return p.memUsed + uint64(p.nodeChunks)*(nodeChunk>>p.ownShift)*nodeBytes
}

// chargedBytes returns the memory count of the memo table: the entry chunks in use, whether kept
// from an earlier parse or new, counted from used, which alloc already keeps, the slots it has taken
// (memBytes), the record of first calls, and the hash indexes of long chains (indexBytes).
func (t *memoTable) chargedBytes() uint64 {
	return t.memBytes + t.firstCalls.chargedBytes() + t.indexBytes + uint64(t.used)*256*memoEntryBytes + t.sides.bytes
}

// bytes returns the bytes of the capture-frame stack, a working stack: the most frames and slots that
// the parse has taken from it at once, whatever chunks hold them or were kept for the next frames.
func (a *frameScratch) bytes() uint64 {
	return uint64(a.peakFrames)*frameBytes + uint64(a.peakSlots)*ptrBytes
}

// heldBytes returns the bytes of the storage measured from its state: the chunks of a Document's
// text, a stream's window, its conversion marks and the tables of line starts by their length, the
// position index, the working stacks and the walks in progress at the most that each has held at once
// (stackPeaks), the context tables and skip-run records by the counts they keep, and the open walks of the run
// sites by their number.
func (p *Parser) heldBytes() uint64 {
	n := p.idx.bytes() + uint64(len(p.dec)+len(p.decInv)*4) + uint64(len(p.lines))*intBytes
	if d := p.Document; d != nil {
		// The chunks of a Document's text and their offsets: the index of the text, which, as the input
		// of an ordinary parse, is not counted.
		n += uint64(len(d.chunks))*uint64(unsafe.Sizeof(docChunk{})) + uint64(d.offsLen)*4
	}
	if s := p.Stream; s != nil {
		n += uint64(len(s.bs)) + uint64(len(s.marks))*2*intBytes + uint64(s.reader.Size()) + uint64(len(s.lines))*8
		n += uint64(len(s.nlStarts))*intBytes + uint64(len(s.tail.errors))*ptrBytes + s.tail.bytes
	}
	if p.Env != nil && (p.g == nil || p.Env != p.g.initEnv) {
		// The environment in use, which a stream keeps after it returns the copies made before.
		n += uint64(p.envDepth+1) * envNodeBytes
	}
	n += p.stackBytes()
	for _, t := range p.ctxs {
		n += t.bytes
	}
	// The stack of walks never shrinks: its length is the most walks in progress at once.
	n += uint64(len(p.skipTables))*ptrBytes + uint64(len(p.skips))*uint64(unsafe.Sizeof(skipWalk{}))
	n += p.skipBytes + p.noteWalks() + p.openWalkBytes()
	n += p.scanBytes()
	n += p.checkpointBytes()
	for _, s := range p.skipTables {
		if s != nil {
			n += uint64(unsafe.Sizeof(skipSlots{})) + uint64(len(s.marks))*8 + s.expBytes
			n += uint64(len(s.recs)) * (intBytes + uint64(unsafe.Sizeof(skipRecord{})))
		}
	}
	if p.Inserting() {
		// The insertions on the path, the sites they installed and the insertions that seeds hold.
		m := p.missing
		n += notePeak(&p.peaks.path, m.path)*missingTokenBytes + m.seedBytes
		n += uint64(len(m.installed)) * uint64(unsafe.Sizeof(missingSite{})+1)
	}
	return n
}

// heldBytes returns the bytes of the typed parser's arenas in use, of the tables of the copies that its
// moves made, and of its working stacks, each at the most that it has held at once.
func (p *TParser) heldBytes() uint64 {
	n := p.valueBytes() + p.cframes.bytes() + p.move.tableBytes()
	n += p.memoSlab.bytes() + p.memoSides.bytes + p.memoIndexBytes + p.strictIndexBytes
	t := &p.tpeaks
	if p.holder != nil {
		n += p.noteHeld()
	} else {
		n += notePeak(&t.kids, p.KidStack) * anyBytes
	}
	n += notePeak(&t.saved, p.Saved) * anyBytes
	n += notePeak(&t.created, p.Created) * uint64(unsafe.Sizeof(TVal(nil)))
	n += notePeak(&t.trail, p.Trail) * uint64(unsafe.Sizeof(tundo{}))
	return n
}

// stackBytes returns the bytes of the working stacks of the node parser, each at the most that it has
// held at once (stackPeaks). The dependencies that popFrame returned (popped) are the end of the
// stack of dependencies, which its mark holds.
func (p *Parser) stackBytes() uint64 {
	k := &p.peaks
	n := (notePeak(&k.kids, p.KidStack) + notePeak(&k.saved, p.Saved) + notePeak(&k.created, p.created)) * ptrBytes
	n += notePeak(&k.recovered, p.Recovered) * recEntryBytes
	n += notePeak(&k.trail, p.Trail) * uint64(unsafe.Sizeof(undo{}))
	n += notePeak(&k.exp, p.exp) * expIDBytes
	n += notePeak(&k.gamma, p.gamma) * uint64(unsafe.Sizeof(growRec{}))
	n += notePeak(&k.frames, p.frames) * uint64(unsafe.Sizeof(depFrame{}))
	n += notePeak(&k.deps, p.deps) * uint64(unsafe.Sizeof(dep{}))
	n += notePeak(&k.looks, p.looks) * uint64(unsafe.Sizeof(lookRec{}))
	n += notePeak(&k.obsGuard, p.obsGuard)*4 + notePeak(&k.ctxs, p.ctxs)*ptrBytes
	return n
}

// valueBytes returns the bytes of the arenas of p in use that hold values.
func (p *TParser) valueBytes() uint64 {
	return p.nodes.bytes() + p.vals.bytes() + p.fields.bytes() + p.matches.bytes() + p.matchesV.bytes()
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

// eachMemoHolder calls f with the recovered errors and the key values of each memo entry.
func (p *Parser) eachMemoHolder(f func(errs recEntry, env []any)) {
	for _, head := range p.memo.slots {
		for e := head; e != nil; e = e.next {
			f(e.recs(), e.key())
		}
	}
}
