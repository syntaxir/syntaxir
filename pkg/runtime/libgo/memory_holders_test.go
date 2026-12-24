package libgo

import (
	"bufio"
	"strings"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A Document parse charges the run records it makes while it parses, Node and typed alike: the lists
// of new elements by the capacity each growth takes, and a record by its struct, its entry in the map
// when the key is new, and its list of elements when it does not fit in the old run's list. A record
// that fits there is built in place and charges only its struct. The memory count reads the charge.
func TestRunRecordsCharged(t *testing.T) {
	t.Run("node", func(t *testing.T) {
		p := &Parser{runs: map[runKey]*runRecord{}}
		checkRunCharges(t, p, p.runs, func(r *RunState, after bool, i int) {
			p.runAdd(r, after, i, i+1, i, i+1, i, nil, nil)
		}, func(r *RunState) { p.runRecord(r) })
	})
	t.Run("typed", func(t *testing.T) {
		p := &TParser{Parser: &Parser{}, truns: map[runKey]*trunRecord{}}
		checkRunCharges(t, p.Parser, p.truns, func(r *TRunState, after bool, i int) {
			p.runAdd(r, after, i, i+1, i, i+1, i, nil, i)
		}, func(r *TRunState) { p.runRecord(r) })
	})
}

func checkRunCharges[V any](t *testing.T, p *Parser, runs map[runKey]*runRecordOf[V], add func(*RunStateOf[V], bool, int), record func(*RunStateOf[V])) {
	t.Helper()
	elem := uint64(unsafe.Sizeof(runElemOf[V]{}))
	rec := uint64(unsafe.Sizeof(runRecordOf[V]{}))
	r := &RunStateOf[V]{key: runKey{1, 0}, J: -1}
	var want uint64
	for i := range 5 {
		c := cap(r.mid)
		add(r, false, i)
		if cap(r.mid) != c {
			want += uint64(cap(r.mid)) * elem
		}
		if p.runBytes != want {
			t.Fatalf("after %d elements: %d bytes, want %d", i+1, p.runBytes, want)
		}
	}
	add(r, true, 5)
	want += uint64(cap(r.post)) * elem
	if p.runBytes != want {
		t.Fatalf("an element after the edit: %d bytes, want %d", p.runBytes, want)
	}
	r.post = nil

	record(r)
	first := runs[r.key]
	if len(first.elems) != 5 || cap(first.elems) != 5 {
		t.Fatalf("record of %d elements, capacity %d, want 5 and 5", len(first.elems), cap(first.elems))
	}
	want += rec + runEntryBytes + 5*elem
	if p.runBytes != want {
		t.Fatalf("a new record: %d bytes, want %d", p.runBytes, want)
	}
	if got := runBytes(runs); got != rec+runEntryBytes+5*elem {
		t.Fatalf("runBytes %d does not count the record as the parse charged it", got)
	}

	r2 := &RunStateOf[V]{key: r.key, J: -1, K: 3, old: first.elems}
	r2.mid = append(r2.mid, runElemOf[V]{start: 3}, runElemOf[V]{start: 4})
	record(r2)
	want += rec
	if p.runBytes != want || unsafe.SliceData(runs[r.key].elems) != unsafe.SliceData(first.elems) {
		t.Fatalf("a record in place: %d bytes, want %d, in the old list %v", p.runBytes, want,
			unsafe.SliceData(runs[r.key].elems) == unsafe.SliceData(first.elems))
	}

	r3 := &RunStateOf[V]{key: r.key, J: -1, K: 5, old: runs[r.key].elems, mid: []runElemOf[V]{{start: 5}}}
	record(r3)
	want += rec + 6*elem
	if p.runBytes != want {
		t.Fatalf("a record that outgrows the old list: %d bytes, want %d", p.runBytes, want)
	}
	if p.heldBytes() < p.runBytes {
		t.Fatalf("the memory count reads %d bytes, below the %d of the runs", p.heldBytes(), p.runBytes)
	}
}

// A scan record that holds elements is a holder, as a memo entry is: its store raises the highest
// position of a holder, so that a stream's prune keeps the elements counted while the record remains.
// A record without elements holds nothing that a commit lets go of, and raises nothing.
func TestScanRecordWithElementsIsHolder(t *testing.T) {
	if usedFeatures&featureBudget == 0 {
		t.Skip("a build without budget controls counts no memory")
	}
	for _, typed := range []bool{false, true} {
		p := &Parser{}
		p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		p.scanStore(0, 20, scanRecord{end: 40, count: 3})
		if p.Control.memoHigh != 0 {
			t.Fatalf("a record without elements raised the holders to %d", p.Control.memoHigh)
		}
		rec := scanRecord{end: 40, count: 3}
		if typed {
			rec.tkids = []any{1}
		} else {
			rec.kids = []*valueimpl.Node{nil}
		}
		p.scanStore(0, 30, rec)
		if p.Control.memoHigh != 30 {
			t.Fatalf("typed %v: a record with elements at 30 left the holders at %d", typed, p.Control.memoHigh)
		}
	}
}

// The insertions of a growth's seed are counted while a growth in progress holds them, by their
// number, not by the capacity that the copy of the path got from the allocator: a seed that the growth
// replaces or that ends with it is no longer counted.
func TestSeedInsertionsCountedWhileHeld(t *testing.T) {
	p := &Parser{}
	if p.seedHeldBytes() != 0 {
		t.Fatal("no growth holds insertions")
	}
	p.gamma = append(p.gamma, growRec{}, growRec{})
	p.gamma[0].inl.ins = make(missingSeed, 2, 8)
	p.gamma[1].inl.ins = make(missingSeed, 3)
	if got := p.seedHeldBytes(); got != 5*missingTokenBytes {
		t.Fatalf("two growths hold %d bytes of insertions, want %d", got, 5*missingTokenBytes)
	}
	p.gamma[1].inl = ctxResult{} // the growth adopted a seed without insertions
	clear(p.gamma[0:1])          // and the outer one ended
	if got := p.seedHeldBytes(); got != 0 {
		t.Fatalf("after the seeds were let go, %d bytes are counted", got)
	}
}

// A typed Document parse holds the maps of the copies it made of the values that edits moved until
// it ends, so that a value that two moved values share is copied once; the memory count takes a key
// and a value pointer for each entry.
func TestMoveMapsCounted(t *testing.T) {
	p := &TParser{Parser: &Parser{}}
	before := p.heldBytes()
	m := &p.move
	m.p, m.Shift = p, 1
	e, v := &TErrorValue{}, &TMissingValue{}
	m.errorOf(e)
	m.missingOf(v)
	m.errorOf(e) // made once
	if got, want := p.heldBytes()-before, 2*2*ptrBytes; got != want {
		t.Fatalf("the maps of two moved copies add %d bytes, want %d", got, want)
	}
}

// A stream's prune rebuilds a table of scan records that drops records from those it keeps, and
// drops a table that keeps none, so that no table keeps the buckets of a larger window while the
// count follows the records it holds.
func TestScanTablesRebuiltAtPrune(t *testing.T) {
	p := &Parser{}
	for start := range 100 {
		p.scanStore(0, start, scanRecord{end: start + 1})
		p.scanStore(1, start, scanRecord{end: start + 1})
	}
	p.scanStore(2, 7, scanRecord{end: 8})
	before := p.scanTables[0]
	p.pruneScanRecords(90)
	if t0 := p.scanTables[0]; len(t0) != 10 || t0[95].end != 96 {
		t.Fatalf("the table kept %d records, want the 10 at and after 90", len(t0))
	}
	before[1000] = scanRecord{} // the table before the prune is no longer the parse's
	if _, ok := p.scanTables[0][1000]; ok {
		t.Fatal("the prune kept the table it dropped records from")
	}
	if p.scanTables[2] != nil {
		t.Fatal("the prune kept a table without records")
	}
	if got, want := p.scanBytes(), uint64(cap(p.scanTables))*ptrBytes+20*(intBytes+uint64(unsafe.Sizeof(scanRecord{}))); got != want {
		t.Fatalf("the records count %d bytes after the prune, want %d", got, want)
	}
}

// The sites of the insertions on the path count by the entries the map holds, as the engine and the
// TypeScript library count them: a reset that drops insertions from the path drops their sites from
// the count, while the path itself, a working stack, keeps its capacity.
func TestInstalledSitesCountedByEntries(t *testing.T) {
	if usedFeatures&featureMissing == 0 {
		t.Skip("a build without missing-token insertion keeps no path")
	}
	p := &Parser{missing: &missingState{limit: 100}}
	base := p.heldBytes()
	for i := range 10 {
		p.installMissing(missingToken{site: i, pos: i}, true)
	}
	site := uint64(unsafe.Sizeof(missingSite{}) + 1)
	path := uint64(cap(p.missing.path)) * missingTokenBytes
	if got, want := p.heldBytes()-base, path+10*site; got != want {
		t.Fatalf("10 insertions count %d bytes, want %d", got, want)
	}
	p.ResetMissing(2)
	if got, want := p.heldBytes()-base, path+2*site; got != want {
		t.Fatalf("after the path shrank from 10 to 2 insertions the count is %d bytes, want %d", got, want)
	}
}

// A stream in code points whose input before the streaming repetition is not all ASCII keeps a copy
// of that input and an index of its positions for the whole stream (StreamStart): the count holds
// the copy and the blocks of the index it builds.
func TestStreamPrefixCopyCounted(t *testing.T) {
	head := "é:"
	p := &Parser{unit: sxirinput.CodePoints, Stream: &streamInput{
		reader: bufio.NewReaderSize(strings.NewReader(""), 16), bs: []byte(head + "ab"), demanded: len(head) + 2,
		baseLine: 1, baseCol: 1,
	}}
	p.Pos = len(head)
	before := p.heldBytes()
	p.StreamStart()
	if got := p.heldBytes() - before; got != uint64(len(head)) {
		t.Fatalf("the prefix copy added %d bytes to the count, want %d", got, len(head))
	}
	if pos := p.Stream.prefix.position(len(head)); pos != 2 {
		t.Fatalf("the prefix gives position %d for its end, want 2", pos)
	}
	if b := p.Stream.prefix.bytes(); b == 0 || p.heldBytes()-before != uint64(len(head))+b {
		t.Fatalf("with the index built (%d bytes) the prefix adds %d bytes", b, p.heldBytes()-before)
	}
}
