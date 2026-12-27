package state

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// memoryParser returns a parser under a memory limit that admits everything.
func memoryParser(t *testing.T) *Parser {
	t.Helper()
	if !BudgetControlsEnabled {
		t.Skip("a build without budget controls counts no memory")
	}
	p := &Parser{Memo: NewMemoTable()}
	p.Control = NewBudgetControl(nil, runtime.Limits{Memory: 1 << 40})
	return p
}

// A scan record that holds elements is a holder, as a memo entry is: its store raises the highest
// position of a holder, so that a stream's prune keeps the elements counted while the record remains.
// A record without elements holds nothing that a commit lets go of, and raises nothing.
func TestScanRecordWithElementsIsHolder(t *testing.T) {
	p := memoryParser(t)
	p.Eof = true
	p.Pos = 40
	p.ScanStore(0, 20, 40, 3, nil)
	if p.Control.memoHigh != 0 {
		t.Fatalf("a record without elements raised the holders to %d", p.Control.memoHigh)
	}
	kid := p.NewNode(nodes.Data{})
	p.ScanStore(0, 30, 40, 3, []*valueimpl.Node{kid})
	if p.Control.memoHigh != 30 {
		t.Fatalf("a record with elements at 30 left the holders at %d", p.Control.memoHigh)
	}
}

// The insertions of a growth's seed are part of its memo entry: an entry that is stored again takes
// none of its earlier result's, and the memory count charges them as the entry's holdings, which the
// recount at a stream's prune counts again for the entries that remain and drops for the others.
func TestSeedInsertionsHeldByEntry(t *testing.T) {
	p := memoryParser(t)
	p.StartMissing(10)
	p.Missing.Path = append(p.Missing.Path, MissingTokenEvent{id: 1}, MissingTokenEvent{id: 2})
	e := p.Memo.Alloc()
	e.reset(MemoEntry{Ok: true, Growing: true})
	held := p.Control.memoHeld
	p.RecordMissingSeed(e, 0)
	events := p.MissingSeedEvents(e)
	if len(events) != 2 || events[1].id != 2 {
		t.Fatalf("the seed keeps %v", events)
	}
	size := uint64(unsafe.Sizeof(MissingTokenEvent{}))
	if p.Control.memoHeld-held != 2*size {
		t.Fatalf("the seed charged %d bytes, want %d", p.Control.memoHeld-held, 2*size)
	}

	// The entry stored again for another result keeps no insertion of the earlier one.
	e.reset(MemoEntry{Ok: true, Growing: true})
	if got := p.MissingSeedEvents(e); got != nil {
		t.Fatalf("an entry stored again replays %v", got)
	}
	p.RecordMissingSeed(e, 1)
	if got := p.MissingSeedEvents(e); len(got) != 1 || got[0].id != 2 {
		t.Fatalf("the seed after the reset keeps %v", got)
	}
	p.RecordMissingSeed(e, 2)
	if got := p.MissingSeedEvents(e); got != nil {
		t.Fatalf("a seed without insertions keeps %v", got)
	}

	// The recount counts the seeds of the entries in the table and nothing of the others.
	p.RecordMissingSeed(e, 0)
	p.Memo.Put(MemoKey{Rule: 1, Pos: 0}, e)
	other := p.Memo.Alloc()
	other.reset(MemoEntry{Ok: true, Growing: true})
	p.RecordMissingSeed(other, 0) // held by no entry of the table
	p.recountMemoHeld()
	if p.Control.memoHeld != 2*size {
		t.Fatalf("the recount counts %d bytes, want the %d of the seed the table holds", p.Control.memoHeld, 2*size)
	}
}
