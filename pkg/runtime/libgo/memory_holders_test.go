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
