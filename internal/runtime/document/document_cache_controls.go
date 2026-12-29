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
// ResetHistory, for a batch of edits, for an edit that finds the log full or keeps little of the text
// (state.HistoryDrops) and for an interrupted parse.
// The next snapshot shares no record with one from before the drop, which would keep the text of that one.
// previousRoot stays: it decides the units of the next capture, which do not depend on what is shared
// (shareWithPrevious).
func (d *Document) dropHistory() {
	d.memo = state.NewMemoTable()
	d.edits, d.runs, d.kids, d.machine = nil, nil, nil, nil
	d.runGen, d.resumed = 0, 0
	d.longest = d.in.Loaded()
	d.previousSnapshot = weak.Pointer[snapshotGraph]{}
}

// historyBytes returns the bytes of the repetition records and edits the Document retains, as a
// parse under a memory limit counts them. The memo table, the child stack and the backend's stacks
// are counted by the parse itself (state.BudgetControl.MemoryUsed).
func (d *Document) historyBytes() uint64 {
	var n uint64
	for _, run := range d.runs {
		n += uint64(unsafe.Sizeof(state.RunRecord{})) + uint64(cap(run.Elems))*uint64(unsafe.Sizeof(state.RunElem{}))
	}
	return n + uint64(cap(d.edits))*uint64(unsafe.Sizeof(state.DocEdit{}))
}

// retainedBytes returns the bytes a parse under a memory limit starts with: the history and the memo
// table's count. The child and backend stacks that the Document keeps for the next parse are empty
// working stacks, which hold nothing between parses, so they count nowhere: the parse that takes them
// counts them at the most it holds on them at once (spec/runtime/parsing.md#memory-limit), whatever room
// an earlier parse left them. CacheStats reports their storage.
func (d *Document) retainedBytes() uint64 {
	n := d.historyBytes()
	if d.memo != nil {
		n += d.memo.ChargedBytes()
	}
	return n
}

// CacheStats returns a point-in-time estimate of cache-owned retained buffers.
// It does not measure process heap usage or bytes returned to the OS.
func (d *Document) CacheStats() runtime.CacheStats {
	var s runtime.CacheStats
	t := d.memo
	if t != nil {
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
	for _, run := range d.runs {
		s.RepetitionElements += len(run.Elems)
		s.EstimatedBytes += uint64(unsafe.Sizeof(state.RunRecord{}))
		s.EstimatedBytes += uint64(cap(run.Elems)) * uint64(unsafe.Sizeof(state.RunElem{}))
	}
	s.EstimatedBytes += uint64(cap(d.edits)) * uint64(unsafe.Sizeof(state.DocEdit{}))
	s.EstimatedBytes += uint64(cap(d.kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil)))
	if d.machine != nil {
		s.EstimatedBytes += d.machine.RetainedBytes()
	}
	return s
}
