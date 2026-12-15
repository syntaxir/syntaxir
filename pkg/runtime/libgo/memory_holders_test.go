package libgo

import (
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A Document parse under a memory limit charges the run records it makes: each element where the run
// evaluates it (runAdd), and each record it stores with its entry in the map when the key has none
// (chargeRun). A record that takes elements over replaces the one that held them, so what was charged
// covers it. The memory count reads the charge.
func TestRunRecordsCharged(t *testing.T) {
	if usedFeatures&featureBudget == 0 {
		t.Skip("a build without budget controls counts no memory")
	}
	p := &Parser{runs: map[runKey]*runRecord{}}
	p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
	var want uint64
	charged := func(what string, n uint64) {
		t.Helper()
		want += n
		if p.runBytes != want {
			t.Fatalf("%s: %d bytes, want %d", what, p.runBytes, want)
		}
	}
	key := runKey{1, 0}
	first := &RunState{key: key, J: -1}
	for i := range 5 {
		p.runAdd(first, false, i, i+1, i, i+1, i, nil, nil)
		charged("an element", runElemBytes)
	}
	p.runRecord(first)
	charged("a record at a new key", runRecordBytes+runEntryBytes)
	if got := runBytes(p.runs); got != want {
		t.Fatalf("the record counts %d bytes retained, the parse charged %d", got, want)
	}

	next := &RunState{key: key, J: -1}
	if !p.runTakeHere(next) {
		t.Fatal("the run takes no record over")
	}
	next.K = 3
	for i := 3; i < 5; i++ {
		p.runAdd(next, false, i, i+1, i, i+1, i, nil, nil)
		charged("an element after the reused ones", runElemBytes)
	}
	p.runRecord(next)
	charged("a record that replaces the one it took", runRecordBytes)
	if got := runBytes(p.runs); want < got {
		t.Fatalf("the record counts %d bytes retained, the parse charged %d", got, want)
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

// The insertions of a growth's seed are counted while a growth in progress holds them: a seed that
// the growth replaces or that ends with it is no longer counted.
func TestSeedInsertionsCountedWhileHeld(t *testing.T) {
	p := &Parser{}
	if p.seedHeldBytes() != 0 {
		t.Fatal("no growth holds insertions")
	}
	p.gamma = append(p.gamma, growRec{}, growRec{})
	p.gamma[0].inl.ins = make(missingSeed, 2)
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

// A stream's prunes rebuild a table of scan records whose room has grown far past what it holds
// (roomAtPrune), so that no table keeps the buckets of a larger window for the rest of the stream
// while the count follows the records it holds.
func TestScanTablesRebuiltAtPrune(t *testing.T) {
	p := &Parser{}
	const n = 5 * mapRoomKept
	for start := range n {
		p.scanStore(0, start, scanRecord{end: start + 1})
		p.scanStore(1, start, scanRecord{end: start + 1})
	}
	p.scanStore(2, 7, scanRecord{end: 8})
	p.pruneScanRecords(n - 10) // the prune that drops the large window
	before := p.scanTables[0]
	p.pruneScanRecords(n - 5) // and the next, which finds the room far past what the table holds
	if t0 := p.scanTables[0]; len(t0) != 5 || t0[n-1].end != n {
		t.Fatalf("the table kept %d records, want the 5 at and after %d", len(t0), n-5)
	}
	before[2*n] = scanRecord{} // the table before the prune is no longer the parse's
	if _, ok := p.scanTables[0][2*n]; ok {
		t.Fatal("the prunes kept the table whose room had grown far past its records")
	}
	if len(p.scanTables[2]) != 0 {
		t.Fatal("the prune kept a record before its position")
	}
	if got, want := p.scanBytes(), uint64(len(p.scanTables))*ptrBytes+10*(intBytes+uint64(unsafe.Sizeof(scanRecord{}))); got != want {
		t.Fatalf("the records count %d bytes after the prune, want %d", got, want)
	}
}

// The sites of the insertions on the path count at the most entries that the path has held, as the
// path does: the map that holds them keeps the buckets of its largest size after the path shrinks.
func TestInstalledSitesCountedByPathPeak(t *testing.T) {
	if usedFeatures&featureMissing == 0 {
		t.Skip("a build without missing-token insertion keeps no path")
	}
	p := &Parser{missing: &missingState{limit: 100}}
	base := p.heldBytes()
	for i := range 10 {
		p.installMissing(missingToken{site: i, pos: i}, true)
	}
	peak := p.heldBytes()
	p.ResetMissing(2)
	if got := p.heldBytes(); got != peak {
		t.Fatalf("after the path shrank from 10 to 2 insertions the count is %d, at 10 it was %d", got, peak)
	}
	if want := uint64(10) * (missingTokenBytes + uint64(unsafe.Sizeof(missingSite{})+1)); peak-base != want {
		t.Fatalf("10 insertions count %d bytes, want %d", peak-base, want)
	}
}

// A prune rebuilds a map only where the room it is taken to have is more than mapRoomKept entries and more than
// four times what it held (roomAtPrune).
func TestRoomAtPrune(t *testing.T) {
	for _, c := range []struct {
		room, held, want int
		rebuild          bool
	}{
		{mapRoomKept, 0, mapRoomKept, false},
		{mapRoomKept + 1, 0, mapRoomKept + 1, true},
		{4 * mapRoomKept, mapRoomKept, 4 * mapRoomKept, false},
		{4*mapRoomKept + 1, mapRoomKept, 4*mapRoomKept + 1, true},
		{10, 2 * mapRoomKept, 2 * mapRoomKept, false},
	} {
		if room, rebuild := roomAtPrune(c.room, c.held); room != c.want || rebuild != c.rebuild {
			t.Errorf("roomAtPrune(%d, %d) = %d, %t, want %d, %t", c.room, c.held, room, rebuild, c.want, c.rebuild)
		}
	}
}
