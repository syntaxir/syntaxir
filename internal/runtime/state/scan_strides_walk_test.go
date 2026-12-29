package state

import (
	"maps"
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
)

// strideWalk walks the scan site 2 from start over characters of width units up to end, where the
// test of the next character fails and examines one unit more, as the lowered loop of a scan site
// does: the first due comes from ScanFirst, the walk calls ScanReach when its position reaches its
// due, and it ends with ScanEnd once it matched the scan hot span of characters. mid runs after the
// loop and before the walk ends. It returns the count of the walk and the number of characters it
// tested.
func strideWalk(p *Parser, start, end, width int, mid func()) (count, tests int) {
	p.Pos = start
	due := p.ScanFirst()
	for p.Pos < end {
		p.Pos += width
		p.Hw = max(p.Hw, p.Pos)
		count++
		tests++
		if p.Pos >= due {
			count, due = p.ScanReach(2, start, count)
		}
	}
	p.Hw = max(p.Hw, p.Pos+1)
	if mid != nil {
		mid()
	}
	if count >= p.scanSpan() {
		p.ScanEnd(2, start, count)
	}
	return count, tests
}

// hotStrideParser returns a parser with the mutant mut whose scan site 2 two walks from 0 to end
// over characters of width units turned hot. No walk has recorded yet.
func hotStrideParser(t *testing.T, mut, end, width int) *Parser {
	t.Helper()
	p := &Parser{Eof: true}
	p.SetTuning(Tuning{SkipMut: mut})
	for range 2 {
		if count, tests := strideWalk(p, 0, end, width, nil); count != end/width || tests != count {
			t.Fatalf("a walk of a site that is not hot matched %d characters with %d tests, want %d", count, tests, end/width)
		}
	}
	if !p.RunHot(2) || len(p.strideTable(2)) != 0 {
		t.Fatalf("after two walks the site is hot %v with %d records, want hot without records", p.RunHot(2), len(p.strideTable(2)))
	}
	return p
}

// strideOffsets returns the offsets of the records of the scan site 2, in order.
func strideOffsets(p *Parser) []int { return slices.Sorted(maps.Keys(p.strideTable(2))) }

// TestStrideRecordsOfAWalk checks the records that a walk of a hot scan site stores and the walks
// that take them: one record at its position after the characters of its scan hot span and one
// for each stride position that it crosses after that, each with the count of characters and the
// examined end of the rest of the walk. A walk from the same start takes the first of them after
// the characters of the hot span, and a walk from another position of the run, which records its
// own first crossing, takes one at the next stride position, with its own count before it.
func TestStrideRecordsOfAWalk(t *testing.T) {
	const end = 100
	p := hotStrideParser(t, 0, end, 1)
	if count, tests := strideWalk(p, 0, end, 1, nil); count != end || tests != end {
		t.Fatalf("the first walk of the hot site matched %d characters with %d tests", count, tests)
	}
	if got, want := strideOffsets(p), []int{16, 32, 48, 64, 80, 96}; !slices.Equal(got, want) {
		t.Fatalf("records at %v, want %v", got, want)
	}
	for off, r := range p.strideTable(2) {
		if r.count != end-off || r.examined != end+1 || r.run.end != end {
			t.Errorf("the record at %d holds count %d, examined end %d and run end %d", off, r.count, r.examined, r.run.end)
		}
	}
	for _, w := range []struct{ start, tests int }{
		{0, 16},          // the start of the first walk: its first crossing
		{5, 27}, {5, 16}, // the second walk from 5 takes the first crossing of the first
		{16, 16}, // a stride position after the hot span
		{17, 31}, {70, 26}, {79, 17}, {80, 16},
		{90, 10}, // shorter than the hot span
	} {
		p.Hw = 0
		count, tests := strideWalk(p, w.start, end, 1, nil)
		if count != end-w.start || tests != w.tests || p.Pos != end || p.Hw != end+1 {
			t.Errorf("the walk from %d matched %d characters with %d tests, ended at %d and examined up to %d, want %d characters, %d tests, the end %d and %d",
				w.start, count, tests, p.Pos, p.Hw, end-w.start, w.tests, end, end+1)
		}
	}
	// Each walk that took a record at a stride position recorded its own first crossing.
	if got, want := strideOffsets(p), []int{16, 21, 32, 33, 48, 64, 80, 86, 95, 96}; !slices.Equal(got, want) {
		t.Errorf("records at %v after the walks that took records, want %v", got, want)
	}
	// A walk that starts before the run of the records and takes one stores its own crossings with
	// the same run.
	p2 := hotStrideParser(t, 0, 200, 1)
	strideWalk(p2, 100, 200, 1, nil)
	if count, tests := strideWalk(p2, 40, 200, 1, nil); count != 160 || tests != 88 {
		t.Errorf("the walk from before the recorded part matched %d characters with %d tests, want 160 and 88", count, tests)
	}
	if got, want := strideOffsets(p2), []int{56, 64, 80, 96, 112, 116, 128, 144, 160, 176, 192}; !slices.Equal(got, want) {
		t.Errorf("records at %v, want %v", got, want)
	}
	for off, r := range p2.strideTable(2) {
		if r.run != p2.strideTable(2)[192].run || r.count != 200-off {
			t.Errorf("the record at %d holds count %d and a run of its own %v", off, r.count, r.run != p2.strideTable(2)[192].run)
		}
	}
}

// TestStrideCrossingsOfWideCharacters checks that the crossings of a walk over characters of
// several units are its position after the characters of its hot span and the first character
// boundaries at or past the stride positions after it, whatever the start of the walk, and that the mutant whose strides run from the walk's own crossings
// (ScanFreeStride) records elsewhere.
func TestStrideCrossingsOfWideCharacters(t *testing.T) {
	const end, width = 300, 3
	var want []int
	for s := 2 * ScanStride; s < end; s += ScanStride {
		// The first walk reaches its hot span at 48, its first crossing.
		if c := (s + width - 1) / width * width; c >= 48 && c < end {
			want = append(want, c)
		}
	}
	want = slices.Compact(want)
	for _, mut := range []int{0, ScanFreeStride} {
		p := hotStrideParser(t, mut, end, width)
		strideWalk(p, 0, end, width, nil)
		if got := strideOffsets(p); slices.Equal(got, want) != (mut == 0) {
			t.Errorf("mutant %d: records at %v, want %v only without the mutant", mut, got, want)
		}
		if mut != 0 {
			continue
		}
		// A walk from inside the run takes the record of the first stride position after its hot span.
		if count, tests := strideWalk(p, 60, end, width, nil); count != 80 || tests != 18 {
			t.Errorf("the walk from 60 matched %d characters with %d tests, want 80 and 18", count, tests)
		}
	}
}

// TestStrideRecordMutants checks that the walks of TestStrideRecordsOfAWalk tell the mutants of
// the counts: a walk that takes the recorded count without its own (ScanDropCount), and records
// that all hold the count of the last crossing (ScanLastCount).
func TestStrideRecordMutants(t *testing.T) {
	const end = 100
	for _, mut := range []int{0, ScanDropCount, ScanLastCount} {
		p := hotStrideParser(t, mut, end, 1)
		strideWalk(p, 0, end, 1, nil)
		count, _ := strideWalk(p, 5, end, 1, nil)
		if (count == end-5) != (mut == 0) {
			t.Errorf("mutant %d: the walk from 5 matched %d characters, want %d only without the mutant", mut, count, end-5)
		}
	}
}

// TestStrideRecordsAboveTheCommitPoint checks that a walk that ends after the commit point of a
// reader parse rose past some of its crossings stores no record for them, where no walk looks one
// up, and that the mutant that stores them (ScanStoreBelow) does.
func TestStrideRecordsAboveTheCommitPoint(t *testing.T) {
	const end = 100
	for _, mut := range []int{0, ScanStoreBelow} {
		p := hotStrideParser(t, mut, end, 1)
		strideWalk(p, 0, end, 1, func() { p.CommitPoint = 50 })
		want := []int{64, 80, 96}
		if mut != 0 {
			want = []int{16, 32, 48, 64, 80, 96}
		}
		if got := strideOffsets(p); !slices.Equal(got, want) {
			t.Errorf("mutant %d: records at %v, want %v", mut, got, want)
		}
	}
}

// TestStartRecordsControl checks the negative control of stride records (ScanStartRecords): a walk
// keeps one record, at its start, which a walk from that start takes at its scan hot span of
// characters and a walk from another position of the run does not.
func TestStartRecordsControl(t *testing.T) {
	const end = 100
	p := hotStrideParser(t, ScanStartRecords, end, 1)
	strideWalk(p, 0, end, 1, nil)
	if got, want := strideOffsets(p), []int{0}; !slices.Equal(got, want) {
		t.Fatalf("records at %v, want %v", got, want)
	}
	if count, tests := strideWalk(p, 0, end, 1, nil); count != end || tests != 16 {
		t.Errorf("the walk from the start of the record matched %d characters with %d tests, want %d and 16", count, tests, end)
	}
	if count, tests := strideWalk(p, 5, end, 1, nil); count != end-5 || tests != end-5 {
		t.Errorf("the walk from 5 matched %d characters with %d tests, want %d and as many tests", count, tests, end-5)
	}
}

// TestFirstCrossingAtTheHotSpan checks that the position of a walk after the characters of its scan
// hot span is a crossing: a second walk from the same start takes its record there and tests no
// character more, and without that crossing (ScanSkipFirst) it walks on to the next stride
// position.
func TestFirstCrossingAtTheHotSpan(t *testing.T) {
	const end = 100
	for mut, want := range map[int]int{0: 16, ScanSkipFirst: 27} {
		p := hotStrideParser(t, mut, end, 1)
		strideWalk(p, 5, end, 1, nil)
		if count, tests := strideWalk(p, 5, end, 1, nil); count != end-5 || tests != want {
			t.Errorf("mutant %d: the second walk from 5 matched %d characters with %d tests, want %d and %d", mut, count, tests, end-5, want)
		}
	}
}

// TestScanHotStateIsShared checks that the walks of a scan site that build a value and those that do
// not turn the site hot together and keep records of their own: two walks without a value turn it
// hot for a walk with one, whose site is the number after theirs, and the records of a hot walk
// without a value are not those that a walk with one takes.
func TestScanHotStateIsShared(t *testing.T) {
	const end = 100
	p := hotStrideParser(t, 0, end, 1)
	if !p.ScanHot(2) || !p.ScanHot(3) {
		t.Errorf("after two walks without a value the site is hot %v for walks without a value and %v for those with one", p.ScanHot(2), p.ScanHot(3))
	}
	if p.ScanHot(4) {
		t.Errorf("the next scan site is hot")
	}
	strideWalk(p, 0, end, 1, nil)
	if len(p.strideTable(2)) == 0 || len(p.strideTable(3)) != 0 {
		t.Errorf("a walk without a value left %d records for its kind and %d for the other, want some and none", len(p.strideTable(2)), len(p.strideTable(3)))
	}
}

// TestStrideWalkDropsCrossingsBelowTheCommitPoint checks that a walk of a hot scan site that commits
// as it goes, as a scan of a reader parse does each ScanCommitSpan characters, holds the crossings
// since its last commit point only, whatever the length of the run, stores the records at and above
// its last commit point, and hands the examined range of the whole walk to its caller, the part before
// the commit point included. The mutant that stores below the commit point (ScanStoreBelow) holds
// every crossing.
func TestStrideWalkDropsCrossingsBelowTheCommitPoint(t *testing.T) {
	const commit, end = 1024, 100 * 1024
	for _, mut := range []int{0, ScanStoreBelow} {
		p := hotStrideParser(t, mut, end, 1)
		p.Pos, p.Hw = 0, 0
		count, due, held := 0, p.ScanFirst(), 0
		for p.Pos < end {
			p.Pos++
			p.Hw = max(p.Hw, p.Pos)
			if p.Pos == commit/2 {
				// A character near the start examines further than the run goes.
				p.Hw = end + 7
			}
			if count++; p.Pos >= due {
				count, due = p.ScanReach(2, 0, count)
			}
			held = max(held, len(p.scan.cross))
			if count%commit == 0 {
				p.CommitPoint = p.Pos
			}
		}
		p.CommitPoint = end - 40
		p.ScanEnd(2, 0, count)
		if bound := commit/ScanStride + 1; (held <= bound) != (mut == 0) {
			t.Errorf("mutant %d: the walk held %d crossings, want at most %d only without the mutant", mut, held, bound)
		}
		if p.Hw != end+7 {
			t.Errorf("mutant %d: the walk examined up to %d, want %d", mut, p.Hw, end+7)
		}
		if mut == 0 {
			if got, want := strideOffsets(p), []int{end - 32, end - 16, end}; !slices.Equal(got, want) {
				t.Errorf("records at %v, want %v", got, want)
			}
		}
	}
}

// TestScanAheadReadsAsTheWalk checks the guard's reading of a run (scanAhead) against the walk of the
// site: from every start it tests as many characters as the walk after it, comes to the same count
// and the same end, over a site that is not hot, one that has no record and one that has records, and
// it leaves the hot state, the records, the examined range and the walk's own results as they
// are without it.
func TestScanAheadReadsAsTheWalk(t *testing.T) {
	const end = 120
	ahead := func(p *Parser, start, width int) (count, tests int) {
		p.Pos = start
		due := p.ScanFirst()
		for p.Pos < end {
			p.Pos += width
			count++
			tests++
			if p.Pos >= due {
				count, due = p.ScanAhead(2, count)
			}
		}
		return count, tests
	}
	for _, width := range []int{1, 3} {
		p, plain := &Parser{Eof: true}, &Parser{Eof: true}
		for _, start := range []int{0, 0, 0, 0, 60, 60, 3, 3, 48, 51, 102, 117, 120, 6, 0} {
			hot, records, hw := p.ScanHot(2), len(p.strideTable(2)), p.Hw
			count, tests := ahead(p, start, width)
			if p.Pos != end || p.ScanHot(2) != hot || len(p.strideTable(2)) != records || p.Hw != hw {
				t.Fatalf("width %d: reading ahead from %d ended at %d and changed the site, its records or the examined range", width, start, p.Pos)
			}
			walked, walkTests := strideWalk(p, start, end, width, nil)
			if count != walked || tests != walkTests {
				t.Errorf("width %d: reading ahead from %d read %d characters of %d, the walk tested %d of %d", width, start, tests, count, walkTests, walked)
			}
			if n, k := strideWalk(plain, start, end, width, nil); n != walked || k != walkTests || !slices.Equal(strideOffsets(p), strideOffsets(plain)) {
				t.Errorf("width %d: the walk from %d differs from the walk without reading ahead", width, start)
			}
		}
		if len(p.strideTable(2)) == 0 {
			t.Errorf("width %d: no walk made a record", width)
		}
	}
}

// TestReaderPruneCountsRunsOnce checks that a parse from a reader that prunes its records counts the
// elements of the runs that remain once: they are values, which such a parse keeps counting, so the
// memory that a prune leaves is at most the memory before it. A walk that moves the elements into a
// buffer of the run adds that buffer, which the prune keeps.
func TestReaderPruneCountsRunsOnce(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	p := runMemoryParser(t)
	held := func() uint64 { return p.MemUsed + p.scanBytes() }
	valueWalk(t, p, 2000)
	if got := p.MemUsed; got < 2000*ptrBytes {
		t.Fatalf("the values of a list of 2000 elements count %d bytes", got)
	}
	before := held()
	p.pruneBelow(2020)
	if after := held(); after > before || len(p.strideTable(3)) == 0 {
		t.Errorf("a prune that keeps %d records raises the memory from %d to %d", len(p.strideTable(3)), before, after)
	}
	valueWalk(t, p, 1000)
	before = held()
	p.pruneBelow(2040)
	if after := held(); after > before || p.scanHeld < 3000*ptrBytes {
		t.Errorf("a prune after a move changes the memory from %d to %d, of which the runs hold %d", before, after, p.scanHeld)
	}
}

// TestStreamPruneCountsRunsOnce checks that a prune of a stream counts the elements of a live run as
// memory of the runs only once the stream has let go of the values that it delivered, which it does
// when its chunks are nearly used up and not at every commit.
func TestStreamPruneCountsRunsOnce(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	p := runMemoryParser(t)
	valueWalk(t, p, 2000)
	before := p.MemUsed + p.scanBytes()
	p.PruneStrideRecords(2020)
	if after := p.MemUsed + p.scanBytes(); after > before {
		t.Errorf("a prune before the values are let go of raises the memory from %d to %d", before, after)
	}
	p.NodeChunks = 2
	p.splitChunks()
	if p.MemUsed >= 2000*ptrBytes {
		t.Fatalf("the values count %d bytes after the stream let go of them", p.MemUsed)
	}
	p.PruneStrideRecords(2040)
	if p.scanHeld < 2000*ptrBytes {
		t.Errorf("the runs hold %d bytes once the values are let go of, less than their 2000 elements", p.scanHeld)
	}
}

// runMemoryEnd is the end of the run that valueWalk walks.
const runMemoryEnd = 4000

// runMemoryParser returns a parser with a memory limit whose scan sites 2 and 3 are hot.
func runMemoryParser(t *testing.T) *Parser {
	t.Helper()
	p := hotStrideParser(t, 0, runMemoryEnd, 1)
	p.Control = NewBudgetControl(nil, runtime.Limits{Memory: 1 << 30})
	p.Memo = NewMemoTable()
	return p
}

// valueWalk walks the scan site from start to runMemoryEnd, building a list.
func valueWalk(t *testing.T, p *Parser, start int) {
	t.Helper()
	p.Pos = start
	base, count, due := len(p.KidStack), 0, p.ScanFirst()
	for p.Pos < runMemoryEnd {
		p.Pos++
		p.Hw = max(p.Hw, p.Pos)
		p.KidStack = append(p.KidStack, nil)
		if count++; p.Pos >= due {
			count, due = p.ScanReach(3, start, count)
		}
	}
	if kids := p.ScanKids(3, start, base, count); len(kids) != runMemoryEnd-start {
		t.Fatalf("the walk from %d has %d elements", start, len(kids))
	}
}
