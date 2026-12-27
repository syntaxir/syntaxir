package document

import (
	"unsafe"
	"weak"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// ResetHistory releases incremental reuse history without changing the text,
// construction options or last parse statistics. Previously returned trees are
// detached from future node movement; this does not undo earlier movement.
func (d *Document) ResetHistory() {
	d.resetPasses()
	d.edits = nil
	d.in.Offs, d.in.Lines = nil, nil
	d.previousSnapshot, d.previousRoot = weak.Pointer[snapshotGraph]{}, 0
}

// historyBytes returns the bytes of the repetition records of both memos and of the edits the
// Document retains, as a parse under a memory limit counts them. The memo tables, the child stacks
// and the backends' stacks are counted apart (retainedBesides, state.BudgetControl.MemoryUsed).
func (d *Document) historyBytes() uint64 {
	var n uint64
	for _, pm := range d.passes() {
		n += pm.runBytes()
	}
	return n + uint64(cap(d.edits))*uint64(unsafe.Sizeof(state.DocEdit{}))
}

// runBytes returns the bytes of the repetition records of pm.
func (pm *pass) runBytes() uint64 {
	var n uint64
	for _, run := range pm.runs {
		n += uint64(unsafe.Sizeof(state.RunRecord{})) + uint64(cap(run.Elems))*uint64(unsafe.Sizeof(state.RunElem{}))
	}
	return n
}

// heldBytes returns the bytes of the memo table of pm by its count and of its kept stacks.
func (pm *pass) heldBytes() uint64 {
	n := pm.stackBytes()
	if pm.memo != nil {
		n += pm.memo.ChargedBytes()
	}
	return n
}

// kidBytes returns the bytes of the child stack that pm keeps.
func (pm *pass) kidBytes() uint64 {
	return uint64(cap(pm.kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil)))
}

// stackBytes returns the bytes of the child stack and the backend stacks that pm keeps.
func (pm *pass) stackBytes() uint64 {
	n := pm.kidBytes()
	if pm.machine != nil {
		n += pm.machine.StackBytes()
	}
	return n
}

// retainedBytes returns the bytes a parse under a memory limit starts with: the history, the counts
// of both memo tables, and the kept child and backend stacks. The memory of a Document is the sum of
// its memos (spec/runtime/documents.md#recovery).
func (d *Document) retainedBytes() uint64 {
	n := d.historyBytes()
	for _, pm := range d.passes() {
		n += pm.heldBytes()
	}
	return n
}

// retainedBesides returns what a pass on the memo pm counts as retained under a memory limit
// (state.BudgetControl.SetRetained): the history, and the memo table and the stacks of the
// other memo, which the parser of the pass does not count itself. A pass that reads the strict memo
// (readsStrict, state.Parser.StrictMemo) has its table counted by the parser, and counts here only
// the stacks kept beside it. Its own memo table, child stack and backend's stacks the parser counts
// (state.BudgetControl.MemoryUsed).
func (d *Document) retainedBesides(pm *pass, readsStrict bool, mut int) uint64 {
	n := d.historyBytes()
	if mut == state.DocPassMemoryOwnOnly {
		return n
	}
	for _, other := range d.passes() {
		switch {
		case other == pm:
		case readsStrict && other == &d.strict:
			if mut != state.DocPassStrictUncounted {
				n += other.stackBytes()
			}
		default:
			n += other.heldBytes()
		}
	}
	return n
}

// CacheStats returns a point-in-time estimate of cache-owned retained buffers, the totals over the
// memos and each memo apart. It does not measure process heap usage or bytes returned to the OS.
func (d *Document) CacheStats() runtime.CacheStats {
	var s runtime.CacheStats
	for _, pm := range d.passes() {
		m := pm.cacheStats()
		if pm == &d.strict {
			s.Strict = m
		} else {
			s.Recovery = m
		}
		s.LiveMemoEntries += m.LiveMemoEntries
		s.RetiredMemoEntries += m.RetiredMemoEntries
		s.RepetitionElements += m.RepetitionElements
		s.EstimatedBytes += m.EstimatedBytes
	}
	s.EstimatedBytes += uint64(cap(d.edits)) * uint64(unsafe.Sizeof(state.DocEdit{}))
	return s
}

// cacheStats returns the estimate of CacheStats for the memo pm and what it retains beside it.
func (pm *pass) cacheStats() runtime.MemoCacheStats {
	var s runtime.MemoCacheStats
	if t := pm.memo; t != nil {
		for _, head := range t.Slots {
			for e := head; e != nil; e = e.Next {
				s.LiveMemoEntries++
			}
		}
		for e := t.Free; e != nil; e = e.Next {
			s.RetiredMemoEntries++
		}
		s.EstimatedBytes += uint64(cap(t.Slots)) * uint64(unsafe.Sizeof((*state.MemoEntry)(nil)))
		s.EstimatedBytes += uint64(cap(t.Chunks)) * uint64(unsafe.Sizeof([]state.MemoEntry(nil)))
		for _, chunk := range t.Chunks {
			s.EstimatedBytes += uint64(cap(chunk)) * uint64(unsafe.Sizeof(state.MemoEntry{}))
		}
		s.EstimatedBytes += t.FirstCallStorage()
	}
	for _, run := range pm.runs {
		s.RepetitionElements += len(run.Elems)
		s.EstimatedBytes += uint64(unsafe.Sizeof(state.RunRecord{}))
		s.EstimatedBytes += uint64(cap(run.Elems)) * uint64(unsafe.Sizeof(state.RunElem{}))
	}
	if pm.machine != nil {
		s.EstimatedBytes += pm.machine.RetainedBytes()
	}
	s.EstimatedBytes += pm.kidBytes()
	return s
}
