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
	d.dropHistory()
	d.in.Offs, d.in.Lines = nil, nil
	d.previousRoot = 0
}

// dropHistory drops everything that the Document keeps of its earlier parses for later ones, for
// ResetHistory, for a batch of edits, for the edit that finds the log full and for an interrupted parse.
// It is the one function that drops the strict memo, and it drops the recovery memo with it: a strict pass
// that starts without entries builds its values in chunks, and the entries of a recovery memo that stayed
// would keep the chunks of each such pass (spec/runtime/documents.md#retained-storage). The recovery memo
// may go alone (dropRecovery), since no strict entry refers to a value of a recovery pass.
// The next snapshot shares no record with one from before the drop, which would keep the text of that one.
// previousRoot stays: it decides the units of the next capture, which do not depend on what is shared
// (shareWithPrevious).
func (d *Document) dropHistory() {
	for _, pm := range d.passes() {
		if pm != &d.strict && d.defaults.Tune.DocPassMut == state.DocPassDropKeepsRecovery {
			continue
		}
		pm.drop()
	}
	d.edits = nil
	d.previousSnapshot = weak.Pointer[snapshotGraph]{}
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

// memoBytes returns the bytes of the memo table of pm by its count.
func (pm *pass) memoBytes() uint64 {
	if pm.memo == nil {
		return 0
	}
	return pm.memo.ChargedBytes()
}

// kidBytes returns the bytes of the child stack that pm keeps.
func (pm *pass) kidBytes() uint64 {
	return uint64(cap(pm.kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil)))
}

// retainedBytes returns the bytes a parse under a memory limit starts with: the history and the counts
// of both memo tables. The memory of a Document is the sum of its memos
// (spec/runtime/documents.md#recovery). The child and backend stacks that the Document keeps for the next
// parse are empty working stacks, which hold nothing between parses, so they count nowhere: the pass that
// takes them counts them at the most it holds on them at once (spec/runtime/parsing.md#memory-limit),
// whatever room an earlier parse left them. CacheStats reports their storage.
func (d *Document) retainedBytes() uint64 {
	n := d.historyBytes()
	for _, pm := range d.passes() {
		n += pm.memoBytes()
	}
	return n
}

// retainedBesides returns what a pass on the memo pm counts as retained under a memory limit
// (state.BudgetControl.SetRetained): the history, and the memo table of the other memo, which the
// parser of the pass does not count itself. A pass that reads the strict memo (readsStrict,
// state.Parser.StrictMemo) has its table counted by the parser, as its own memo table and its stacks
// are (state.BudgetControl.MemoryUsed).
func (d *Document) retainedBesides(pm *pass, readsStrict bool, mut int) uint64 {
	n := d.historyBytes()
	if mut == state.DocPassMemoryOwnOnly {
		return n
	}
	for _, other := range d.passes() {
		switch {
		case other == pm:
		case readsStrict && other == &d.strict:
		default:
			n += other.memoBytes()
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
