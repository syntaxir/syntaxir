package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The parts of the scan sites that only the engine has: the entry points of its walks, its element
// type (the engine's nodes), its tuning (the hot span, the mutants of Tuning.SkipMut and the
// counters of Tuning.Stats) and the examined range of a parse, which it always tracks. The shared
// mechanism (scan_strides.go) calls the hooks below, which the library's file of the same name
// implements for its own state. The engine reads its input in the position unit, so an offset is
// its position.

// The mutants of the stride records of Tuning.SkipMut, under the names the engine's tests use.
const (
	ScanFreeStride = scanFreeStride
	ScanDropCount  = scanDropCount
	ScanLastCount  = scanLastCount
	ScanStoreBelow = scanStoreBelow
	ScanElemIndex  = scanElemIndex
	// ScanStartRecords is the negative control of stride records: the walks of a scan site keep one
	// record, at their start, so that walks from the positions inside a run walk it again.
	ScanStartRecords = scanStartRecords
	ScanSkipFirst    = scanSkipFirst
)

// ScanStride is the distance of the stride positions, in position units.
const ScanStride = scanStride

// scanElems are the elements of a run: the nodes of the engine's values.
type scanElems = scanSeq[*valueimpl.Node]

// scanExam is the high-water mark of the parse before the walk reached its hot span.
type scanExam struct {
	hw0 int
}

// scanSpan is the hot span of the scan sites of the parse (Tuning.ScanHotSpan).
func (p *Parser) scanSpan() int { return p.tune.ScanHotSpan() }

// scanPosition returns the position of the walk, which is its offset.
func (p *Parser) scanPosition(*scanWalk, int) int { return p.Pos }

// scanExamBegin starts measuring the input that the rest of the walk examines.
func (p *Parser) scanExamBegin(w *scanWalk) {
	w.exam.hw0 = p.Hw
	p.Hw = 0
}

// scanExamCut returns the end of the input that the walk examined since scanExamBegin or the cut
// before, and starts measuring again.
func (p *Parser) scanExamCut(*scanWalk) int {
	x := p.Hw
	p.Hw = 0
	return x
}

// scanExamEnd ends the measure of the walk, which examined input up to examined after
// scanExamBegin: the parse examined that too.
func (p *Parser) scanExamEnd(w *scanWalk, examined int) { p.Hw = max(w.exam.hw0, examined) }

// scanTouch records that the walk examined the input up to examined, the examined end of a record.
func (p *Parser) scanTouch(examined int) { p.touch(examined) }

// scanKeeps reports whether the walk that ended, whose last tests examined the input up to
// examined, may record: not under the mutant that never records, and only if that input is read.
//
// The guard on the input is defensive and not what makes a record exact: Decode fills the input up
// to the character it examines (Fill) or reaches the end of the input (Eof) before it reports the
// range, so the range of a walk never reaches past the input loaded unless the input has ended. The
// guard stores nothing if that were not so, because more input would then change the walk.
func (p *Parser) scanKeeps(examined int) bool {
	return p.tune.SkipMut != SkipNeverRecord && (p.Eof || examined <= p.Loaded())
}

// mutateStride breaks the record r taken at off as the parse's mutant names.
func (p *Parser) mutateStride(r *strideRecord, off int) {
	if p.tune.SkipMut == SkipNoExamined {
		r.examined = off
	}
}

// noteScanHit counts a walk answered from a record.
func (p *Parser) noteScanHit() {
	if st := p.tune.Stats; st != nil {
		st.ScanHits.Add(1)
	}
}

// NoteGuardRun counts the n characters that a guard through trivia read of the run of its class.
func (p *Parser) NoteGuardRun(n int) {
	if st := p.tune.Stats; st != nil {
		st.GuardReads.Add(int64(n))
	}
}

// PruneStrideRecords drops the stride records of the crossings before pos, where a stream that
// committed at pos never parses again.
func (p *Parser) PruneStrideRecords(pos int) { p.pruneStrideRecords(pos) }

// ScanHot reports whether the site keeps records for a walk that begins at the position.
func (p *Parser) ScanHot(site int) bool { return p.skipOn() && p.RunHot(scanHotSite(site)) }

// ScanFirst is flow.scanFirst: the first due of a walk of a scan site that begins at the position,
// which no walk reaches before it has matched the hot span of the parse.
func (p *Parser) ScanFirst() int { return p.Pos + p.tune.ScanHotSpan() }

// ScanReach is flow.scanReach: for a walk of the scan site that began at start, has matched count
// characters and reached its due, it returns the count of the walk, which a stride record that the
// walk takes raises, and the next due (scanReach). The lookup counts nothing, and the characters
// that a record skips are not counted.
func (p *Parser) ScanReach(site, start, count int) (int, int) { return p.scanReach(site, start, count) }

// ScanAhead is flow.scanAhead: scanReach for a guard that reads the run of the class of the scan site
// ahead of the walk, which changes nothing but the position (scanAhead).
func (p *Parser) ScanAhead(site, count int) (int, int) { return p.scanAhead(site, count) }

// ScanEnd is flow.scanEnd: it ends a walk of the scan site that began at start, matched count
// characters, at least the hot span, and makes no list: at a hot site it records the crossings that
// the walk passed without a record, and at a site that is not hot it notes that the walk walked. A
// walk that builds a value ends so when it falls short of its minimum. Its elements are the top of the
// stack, and its records keep them, since a walk from an earlier start can take one of the records and
// reach the minimum.
func (p *Parser) ScanEnd(site, start, count int) {
	switch w := &p.scan; {
	case !w.hot:
		p.walked(scanHotSite(site), start, p.tune.ScanHotSpan())
	case site == scanHotSite(site):
		p.scanStore(site, count)
	default:
		p.ScanKids(site, start, len(p.KidStack)-w.gathered(count), count)
	}
}

// finalNodes makes the elements final: the lists of the walks of a run share them, as those of run
// sites are shared (SkipValue).
func finalNodes(kids []*valueimpl.Node) {
	for _, k := range kids {
		if k != nil {
			nodes.D(k).SetFresh(false)
		}
	}
}

// ScanKids is flow.scanKids: it returns the elements of a walk of the scan site that began at
// start, gathered on the stack from base, which matched count characters. A walk of the hot span
// or more at a hot site ends as ScanEnd ends it; if it took a stride record, its list is the
// elements it gathered up to the crossing and then those of the run, which the list shares with
// the lists of the other walks of the run (scanTake), and otherwise the elements it gathered, which
// the run that it records shares. Taking the gathered elements off counts nothing, as Kids does.
func (p *Parser) ScanKids(site, start, base, count int) []*valueimpl.Node {
	span := p.tune.ScanHotSpan()
	if count < span {
		return p.Kids(base)
	}
	w := &p.scan
	if !w.hot {
		p.walked(scanHotSite(site), start, span)
		return p.Kids(base)
	}
	hit, own, n := w.hit, w.own, w.rec.count
	run := p.scanStore(site, count)
	if hit {
		kids := scanTake(p, &run.elems, p.KidStack[base:base+own], n, finalNodes)
		p.TruncateKids(base)
		return kids
	}
	kids := p.Kids(base)
	if run != nil {
		finalNodes(kids)
		run.elems = scanSeq[*valueimpl.Node]{a: kids, letGo: p.valuesLetGo}
	}
	return kids
}

// ScanList returns the list of a walk of the scan site that began at start and builds a value, of
// the elements of ScanKids.
func (p *Parser) ScanList(site, start, base, count int) *valueimpl.Node {
	kids := p.ScanKids(site, start, base, count)
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	nd.InitElems(kids)
	return p.NewNode(nd)
}
