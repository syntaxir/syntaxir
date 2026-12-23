package state

import (
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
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

// A record whose key shares the hash of another's but not its values goes in the list of the hash
// (skipSlots.more), which the count holds as it holds the records themselves: the list and each
// record in it, with what each holds; a record stored over one in the list replaces what it holds,
// and a drop past the position forgets it all.
func TestSkipCollisionRecordsCounted(t *testing.T) {
	p := &Parser{}
	s := &skipSlots{}
	first := walkKey{vals: []any{"a"}, h: 7}
	second := walkKey{vals: []any{"b"}, h: 7}
	p.putSkip(s, 5, first, skipRecord{state: skipRecorded, exp: []ExpID{1}})
	held := s.expBytes
	r := skipRecord{state: skipRecorded, exp: []ExpID{2, 3}}
	p.putSkip(s, 5, second, r)
	r.key = second.vals
	list := uint64(unsafe.Sizeof(skipKey{}) + unsafe.Sizeof([]skipRecord(nil)))
	want := list + r.countedBytes() + uint64(unsafe.Sizeof(skipRecord{}))
	if len(s.more[skipKey{5, 7}]) != 1 || s.expBytes-held != want {
		t.Fatalf("the colliding record added %d bytes (%d in the list), want %d", s.expBytes-held, len(s.more[skipKey{5, 7}]), want)
	}
	p.putSkip(s, 5, second, skipRecord{state: skipRecorded, exp: []ExpID{4}})
	if got := s.expBytes - held; got != want-expIDBytes {
		t.Fatalf("the record stored over the colliding one leaves %d bytes, want %d", got, want-expIDBytes)
	}
	s.drop(6)
	if len(s.recs) != 0 || len(s.more) != 0 || s.expBytes != 0 {
		t.Fatalf("after the drop the slots hold %d records, %d lists and count %d bytes", len(s.recs), len(s.more), s.expBytes)
	}
}

// A reader parse with commit points holds its anchors, the units each anchor keeps of the input the
// watermark dropped, the first evaluations at the anchors' positions, and the farthest positions that
// open expectation records set aside: the count holds all of them by their capacity.
func TestReaderCommitsCounted(t *testing.T) {
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		p := NewControlledStreamParser(&SharedProgram{}, strings.NewReader("abc"), unit, nil)
		before := p.heldBytes()
		p.Anchors = make([]Anchor, 2, 4)
		p.Anchors[0].bs = make([]byte, 2, 5)
		p.Anchors[1].rs = make([]rune, 3, 3)
		p.Anchors[1].first = make([]uint64, 1, 2)
		p.farMarks = make([]farRecord, 1, 3)
		want := 4*uint64(unsafe.Sizeof(Anchor{})) + 3*uint64(unsafe.Sizeof(farRecord{})) + 5 + 3*4 + 2*8
		if got := p.heldBytes() - before; got != want {
			t.Fatalf("%v: the commit points added %d bytes, want %d", unit, got, want)
		}
	}
}
