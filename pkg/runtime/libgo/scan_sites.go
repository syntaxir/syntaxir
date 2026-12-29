package libgo

import (
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The parts of the scan sites that only the library has: the entry points of generated parsers, its
// element types (a Node parse gathers nodes, a typed one any values), its positions, which differ
// from the offsets of an input in code points, and the examined range, which only a Document parse
// tracks. The shared mechanism (scan_strides.go) calls the hooks below, which the engine's file of
// the same name implements for its own state.

// ScanHotSpan is the number of characters that a walk of a scan site matches before it looks up
// stride records, and the length of the walks that turn a site hot (flow.ScanHotSpan).
const ScanHotSpan = 16

// scanElems are the elements of a run: nodes in a Node parse, tvals in a typed one.
type scanElems struct {
	nodes scanSeq[*valueimpl.Node]
	tvals scanSeq[any]
}

// bytes returns the bytes of the buffers of the elements that are no values of the parse (scanSeq.bytes).
func (e *scanElems) bytes(letGo int) uint64 { return e.nodes.bytes(letGo) + e.tvals.bytes(letGo) }

// scanExam is the examined end of the enclosing call before the walk reached ScanHotSpan
// characters, in a Document parse.
type scanExam struct {
	saved int
}

// scanSpan is the hot span of the scan sites of the parse: ScanHotSpan.
func (p *Parser) scanSpan() int { return ScanHotSpan }

// scanPosition returns the position of the offset of the walk w, which has matched count
// characters: the offset in the Bytes unit, and in code points the position at the last call plus
// the characters matched since, one unit each.
func (p *Parser) scanPosition(w *scanWalk, count int) int {
	if p.WideMask != 0 {
		return p.Pos
	}
	return w.q + count - w.n
}

// scanExamBegin starts measuring, in a Document parse, the input that the rest of the walk examines.
func (p *Parser) scanExamBegin(w *scanWalk) {
	if p.track {
		w.exam.saved, p.docExamined = p.docExamined, p.Pos
	}
}

// scanExamCut returns the end of the input that the walk examined since scanExamBegin or the cut
// before, and starts measuring again; 0 in a parse that does not track it.
func (p *Parser) scanExamCut(*scanWalk) int {
	if !p.track {
		return 0
	}
	x := p.docExamined
	p.docExamined = p.Pos
	return x
}

// scanExamEnd ends the measure of the walk, which examined input up to examined after
// scanExamBegin: the enclosing call examined that too.
func (p *Parser) scanExamEnd(w *scanWalk, examined int) {
	if p.track {
		p.docExamined = max(w.exam.saved, examined)
	}
}

// scanTouch records that the walk examined the input up to examined, the examined end of a record.
func (p *Parser) scanTouch(examined int) { p.documentTouch(examined) }

// scanKeeps reports whether the walk that ended may record: the library reads its input before it
// examines it, so what a walk examined is what it holds.
func (p *Parser) scanKeeps(int) bool { return true }

// mutateStride breaks the record r taken at off as the parse's mutant names: none for the library.
func (p *Parser) mutateStride(*strideRecord, int) {}

// noteScanHit counts a walk answered from a record. The library counts nothing.
func (p *Parser) noteScanHit() {}

// ScanReach is called by a walk of the scan site that began at start when it has matched count
// characters and its offset has reached its due, the result of the call before or, for the first,
// the start plus ScanHotSpan. It returns the count of the walk, which a stride record that the
// walk takes raises, and the next due (scanReach).
func (p *Parser) ScanReach(site, start, count int) (int, int) {
	p.use(featureScanSites)
	return p.scanReach(site, start, count)
}

// ScanAhead is called by a guard that reads the run of the class of the scan site ahead of the walk,
// as a walk calls ScanReach: it moves the position to the end of a stride record that the walk would
// take, returns the characters of the run read or skipped and the next due, and changes nothing else
// (scanAhead).
func (p *Parser) ScanAhead(site, count int) (int, int) {
	p.use(featureScanSites)
	return p.scanAhead(site, count)
}

// ScanEnd ends a walk of the scan site that began at start, matched count characters
// (at least ScanHotSpan), ended at the position and makes no list: at a hot site it records the
// crossings that it passed without a record, and at a site that is not hot it notes that it walked. A
// walk that builds a value ends so when it falls short of its minimum. Its elements are the top of the
// stack, and its records keep them, since a walk from an earlier start can take one of the records and
// reach the minimum.
func (p *Parser) ScanEnd(site, start, count int) {
	switch w := &p.scan; {
	case !w.hot:
		p.walked(scanHotSite(site), start, ScanHotSpan)
	case site == scanHotSite(site):
		p.scanStore(site, count)
	default:
		p.ScanKids(site, start, len(p.KidStack)-w.gathered(count), count)
	}
}

// ScanEnd is Parser.ScanEnd for a typed parse, whose elements are on its own stack.
func (p *TParser) ScanEnd(site, start, count int) {
	if w := &p.scan; w.hot && site != scanHotSite(site) {
		p.ScanKids(site, start, len(p.KidStack)-w.gathered(count), count)
		return
	}
	p.Parser.ScanEnd(site, start, count)
}

// finalNodes makes the elements final: the lists of the walks of a run share them.
func finalNodes(kids []*valueimpl.Node) {
	for _, k := range kids {
		if k != nil {
			D(k).SetFresh(false)
		}
	}
}

// finalVals is finalNodes for the elements of a typed parse.
func finalVals(kids []any) {
	for _, k := range kids {
		if t := AsTval(k); t != nil {
			t.TSetFresh(false)
		}
	}
}

// ScanKids returns the elements of a walk of the scan site that builds a value, which began at
// start, gathered its elements on the stack from base and matched count characters. A walk of
// ScanHotSpan characters or more at a hot site ends as ScanEnd ends it; if it took a stride record,
// its list is the elements it gathered up to the crossing and then those of the run, which the
// list shares with the lists of the other walks of the run (scanTake), and otherwise the elements
// it gathered, which the run that it records shares.
func (p *Parser) ScanKids(site, start, base, count int) []*valueimpl.Node {
	if count < ScanHotSpan {
		return p.Kids(base)
	}
	w := &p.scan
	if !w.hot {
		p.walked(scanHotSite(site), start, ScanHotSpan)
		return p.Kids(base)
	}
	hit, own, n := w.hit, w.own, w.rec.count
	run := p.scanStore(site, count)
	if hit {
		kids := scanTake(p, &run.elems.nodes, p.KidStack[base:base+own], n, finalNodes)
		p.DropKids(base)
		return kids
	}
	kids := p.Kids(base)
	if run != nil {
		finalNodes(kids)
		run.elems.nodes = scanSeq[*valueimpl.Node]{a: kids, letGo: p.valuesLetGo}
	}
	return kids
}

// ScanKids is Parser.ScanKids for a typed parse.
func (p *TParser) ScanKids(site, start, base, count int) []any {
	if count < ScanHotSpan {
		return p.Kids(base)
	}
	w := &p.scan
	if !w.hot {
		p.walked(scanHotSite(site), start, ScanHotSpan)
		return p.Kids(base)
	}
	hit, own, n := w.hit, w.own, w.rec.count
	run := p.scanStore(site, count)
	if hit {
		kids := scanTake(p.Parser, &run.elems.tvals, p.KidStack[base:base+own], n, finalVals)
		p.DropKids(base)
		return kids
	}
	kids := p.Kids(base)
	if run != nil {
		finalVals(kids)
		run.elems.tvals = scanSeq[any]{a: kids, letGo: p.valuesLetGo}
	}
	return kids
}
