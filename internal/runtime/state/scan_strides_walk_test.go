package state

import (
	"maps"
	"slices"
	"testing"
)

// strideWalk walks the scan site 1 from start over characters of width units up to end, where the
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
			count, due = p.ScanReach(1, start, count)
		}
	}
	p.Hw = max(p.Hw, p.Pos+1)
	if mid != nil {
		mid()
	}
	if count >= p.scanSpan() {
		p.ScanEnd(1, start, count)
	}
	return count, tests
}

// hotStrideParser returns a parser with the mutant mut whose scan site 1 two walks from 0 to end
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
	if !p.RunHot(1) || len(p.strideTable(1)) != 0 {
		t.Fatalf("after two walks the site is hot %v with %d records, want hot without records", p.RunHot(1), len(p.strideTable(1)))
	}
	return p
}

// strideOffsets returns the offsets of the records of the scan site 1, in order.
func strideOffsets(p *Parser) []int { return slices.Sorted(maps.Keys(p.strideTable(1))) }

// TestStrideRecordsOfAWalk checks the records that a walk of a hot scan site stores and the walks
// that take them: one record for each stride position that the walk crosses after its scan hot
// span of characters, each with the count of characters and the examined end of the rest of the
// walk, which a walk from any position of the run takes at its first crossing after its own hot
// span, with its own count before it.
func TestStrideRecordsOfAWalk(t *testing.T) {
	const end = 100
	p := hotStrideParser(t, 0, end, 1)
	if count, tests := strideWalk(p, 0, end, 1, nil); count != end || tests != end {
		t.Fatalf("the first walk of the hot site matched %d characters with %d tests", count, tests)
	}
	if got, want := strideOffsets(p), []int{32, 48, 64, 80, 96}; !slices.Equal(got, want) {
		t.Fatalf("records at %v, want %v", got, want)
	}
	for off, r := range p.strideTable(1) {
		if r.count != end-off || r.examined != end+1 || r.run.end != end {
			t.Errorf("the record at %d holds count %d, examined end %d and run end %d", off, r.count, r.examined, r.run.end)
		}
	}
	for _, w := range []struct{ start, tests int }{
		{0, 32}, {5, 27}, {16, 32}, {17, 31}, {70, 26}, {79, 17},
		{80, 20}, // the run ends before a crossing after the hot span
		{90, 10}, // shorter than the hot span
	} {
		p.Hw = 0
		count, tests := strideWalk(p, w.start, end, 1, nil)
		if count != end-w.start || tests != w.tests || p.Pos != end || p.Hw != end+1 {
			t.Errorf("the walk from %d matched %d characters with %d tests, ended at %d and examined up to %d, want %d characters, %d tests, the end %d and %d",
				w.start, count, tests, p.Pos, p.Hw, end-w.start, w.tests, end, end+1)
		}
	}
	if got, want := strideOffsets(p), []int{32, 48, 64, 80, 96}; !slices.Equal(got, want) {
		t.Errorf("records at %v after the walks that took records, want %v", got, want)
	}
	// A walk that starts before the run of the records and takes one stores its own crossings with
	// the same run.
	p2 := hotStrideParser(t, 0, 200, 1)
	strideWalk(p2, 100, 200, 1, nil)
	if count, tests := strideWalk(p2, 40, 200, 1, nil); count != 160 || tests != 88 {
		t.Errorf("the walk from before the recorded part matched %d characters with %d tests, want 160 and 88", count, tests)
	}
	if got, want := strideOffsets(p2), []int{64, 80, 96, 112, 128, 144, 160, 176, 192}; !slices.Equal(got, want) {
		t.Errorf("records at %v, want %v", got, want)
	}
	for off, r := range p2.strideTable(1) {
		if r.run != p2.strideTable(1)[192].run || r.count != 200-off {
			t.Errorf("the record at %d holds count %d and a run of its own %v", off, r.count, r.run != p2.strideTable(1)[192].run)
		}
	}
}

// TestStrideCrossingsOfWideCharacters checks that the crossings of a walk over characters of
// several units are the first character boundaries at or past the stride positions, whatever the
// start of the walk, and that the mutant whose strides run from the walk's own crossings
// (ScanFreeStride) records elsewhere.
func TestStrideCrossingsOfWideCharacters(t *testing.T) {
	const end, width = 300, 3
	var want []int
	for s := 2 * ScanStride; s < end; s += ScanStride {
		// The first walk reaches its hot span at 48, so its first crossing is past 48.
		if c := (s + width - 1) / width * width; c > 48 && c < end {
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
		// A walk from inside the run takes the record of its first crossing after its hot span.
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
			want = []int{32, 48, 64, 80, 96}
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
