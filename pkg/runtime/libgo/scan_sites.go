package libgo

import (
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Scan sites: the records of the walks of the repetitions of one character without a maximum in
// the rules that call no rule, a mirror of the engine's (internal/runtime/state/scan_sites.go; see
// "Scan Sites" in spec/runtime/parsing.md and the proof in spec/proofs/run-sites.md).
//
// An iteration of such a repetition reads one character and nothing else, so the walk from a
// start ends at a position, matches a number of characters and builds elements that depend on the
// start and the input alone. A site keeps at most one record for each start, made by a walk that
// matched scanHotSpan characters or more: the end, the count and, for a walk that builds a value
// (the site after the value-free one), the elements. A walk that has matched scanHotSpan characters
// at a hot site looks for the record of its start (ScanReach): it moves to the recorded end and
// takes the count, and its next iteration fails there as it did when the walk was recorded, with
// the same expectation; otherwise it goes on and records itself when it ends (ScanEnd, ScanKids). In
// a Document parse a record also holds the end of the input that the rest of its walk examined, which
// a walk that takes the record examines too: decoding the last characters it skips may examine input
// past the character where it fails. A site turns hot, separately inside and outside lookaheads, once a walk
// of scanHotSpan characters or more starts below the furthest end of its walks and walks
// scanHotSpan characters below it (scanWalked), as a run site of the engine does: until then the
// walks of a site that never go back record nothing. The records of a parse last for that parse; a
// stream drops those before what it committed.
//
// Walks of scan sites do not nest (an iteration matches one character and calls nothing), so the
// state of the walk between ScanReach and its end is the parser's (scanWalk).

// scanHotSpan is the number of characters that a walk of a scan site matches before it looks for
// the record of its start, and the length of the walks that turn a site hot (flow.scanHotSpan).
const scanHotSpan = 16

// scanRecord is the record of a walk of a scan site: where it ended, how many characters it
// matched, in a Document parse the end of the input that the walk examined after ScanReach and, for a
// walk that builds a value and reached the minimum of its repetition, its elements (kids for a Node parse, tkids for a typed one).
type scanRecord struct {
	end, count, examined int
	kids                 []*valueimpl.Node
	tkids                []any
}

// scanCold is the state of a site that decides whether it is hot: the furthest end of the walks of
// scanHotSpan characters or more.
type scanCold struct {
	end int
	hot bool
}

// scanWalk is the state of the walk that ScanReach reached: whether its site was hot, whether it
// took a record, and the record; in a Document parse, for a walk that records itself, the examined
// end of the enclosing call before ScanReach (savedExamined).
type scanWalk struct {
	hot, hit      bool
	rec           scanRecord
	savedExamined int
}

// scanHot reports whether the site keeps records for the walk at the position.
func (p *Parser) scanHot(site int) bool {
	if p.Inserting() {
		// The missing-token mode keeps no records of walks, as the reference parser does (skipOn).
		return false
	}
	if p.Document != nil {
		// Every scan site of a Document parse is hot from the start (spec/runtime/parsing.md, Scan
		// Sites).
		return true
	}
	i := 2 * site
	if p.Silent > 0 {
		i++
	}
	return i < len(p.scanCold) && p.scanCold[i].hot
}

// ScanReach is called by a walk of the scan site that began at start when it has matched
// scanHotSpan characters, count of them. At a hot site with a record of start it moves to the
// recorded end and returns the recorded count, charging one step for the lookup and one for the
// record; otherwise it returns count, charging one step for the lookup at a hot site.
func (p *Parser) ScanReach(site, start, count int) int {
	p.use(featureScanSites)
	w := &p.scanWalk
	w.hot, w.hit = p.scanHot(site), false
	if !w.hot {
		return count
	}
	var rec scanRecord
	ok := false
	if site < len(p.scanTables) {
		rec, ok = p.scanTables[site][start]
	}
	if !ok {
		if p.track {
			// The walk records itself: measure what the rest of it examines.
			w.savedExamined, p.docExamined = p.docExamined, p.Pos
		}
		return count
	}
	w.hit, w.rec = true, rec
	p.Pos = rec.end
	p.documentTouch(rec.examined)
	return rec.count
}

// scanExamined returns the end of the input that the rest of a walk that records itself examined
// (ScanReach), restoring that of the enclosing call, or 0 in a parse that does not track it.
func (p *Parser) scanExamined() int {
	if !p.track {
		return 0
	}
	x := p.docExamined
	p.docExamined = max(p.scanWalk.savedExamined, x)
	return x
}

// ScanEnd ends a walk of the scan site that began at start, matched count characters (at least
// scanHotSpan), ended at the position and leaves no elements: it builds no value, or it matched fewer
// characters than the minimum of its repetition. Unless it took the rest from a record, it records
// itself if the site is hot and notes that it walked if not. Only walks from start take the record, and
// they fall short of the minimum too, so none reads the elements that it lacks.
func (p *Parser) ScanEnd(site, start, count int) {
	w := &p.scanWalk
	switch {
	case w.hit:
	case w.hot:
		p.scanStore(site, start, scanRecord{end: p.Pos, count: count, examined: p.scanExamined()})
	default:
		p.scanWalked(site, start)
	}
}

// ScanKids returns the elements of a walk of the scan site that builds a value, which began at
// start, gathered its elements on the stack from base and matched count characters: for a walk of
// scanHotSpan characters or more that took the rest from a record, the elements of the record, which
// it shares (the gathered ones are dropped); otherwise the gathered elements, which a walk of that
// length records at a hot site.
func (p *Parser) ScanKids(site, start, base, count int) []*valueimpl.Node {
	if count < scanHotSpan {
		return p.Kids(base)
	}
	w := &p.scanWalk
	if w.hit {
		p.DropKids(base)
		return w.rec.kids
	}
	kids := p.Kids(base)
	if w.hot {
		for _, k := range kids {
			if k != nil {
				D(k).SetFresh(false)
			}
		}
		p.scanStore(site, start, scanRecord{end: p.Pos, count: count, examined: p.scanExamined(), kids: kids})
	} else {
		p.scanWalked(site, start)
	}
	return kids
}

// ScanKids is Parser.ScanKids for a typed parse.
func (p *TParser) ScanKids(site, start, base, count int) []any {
	if count < scanHotSpan {
		return p.Kids(base)
	}
	w := &p.scanWalk
	if w.hit {
		p.DropKids(base)
		return w.rec.tkids
	}
	kids := p.Kids(base)
	if w.hot {
		for _, k := range kids {
			if t := AsTval(k); t != nil {
				t.TSetFresh(false)
			}
		}
		p.scanStore(site, start, scanRecord{end: p.Pos, count: count, examined: p.scanExamined(), tkids: kids})
	} else {
		p.scanWalked(site, start)
	}
	return kids
}

// scanStore records the walk of the site that began at start, charging one step.
func (p *Parser) scanStore(site, start int, rec scanRecord) {
	if site >= len(p.scanTables) {
		p.scanTables = append(p.scanTables, make([]map[int]scanRecord, site+1-len(p.scanTables))...)
	}
	t := p.scanTables[site]
	if t == nil {
		t = map[int]scanRecord{}
		p.scanTables[site] = t
	}
	t[start] = rec
}

// scanWalked notes a walk of scanHotSpan characters or more of a site that is not hot, which began at
// start and ended at the position: the site turns hot when the walk began below the furthest end of
// the walks before it and walked scanHotSpan characters below that end.
func (p *Parser) scanWalked(site, start int) {
	i := 2 * site
	if p.Silent > 0 {
		i++
	}
	if i >= len(p.scanCold) {
		p.scanCold = append(p.scanCold, make([]scanCold, max(16, 2*(i+1))-len(p.scanCold))...)
	}
	c := &p.scanCold[i]
	if start < c.end && p.position(min(p.Pos, c.end))-p.position(start) >= scanHotSpan {
		c.hot = true
	}
	c.end = max(c.end, p.Pos)
}

// pruneScanRecords drops the records of the starts before pos, where a stream that committed at
// pos never parses again.
func (p *Parser) pruneScanRecords(pos int) {
	for _, t := range p.scanTables {
		for start := range t {
			if start < pos {
				delete(t, start)
			}
		}
	}
}

// scanBytes returns the bytes that the records of scan sites take, for the memory limit.
func (p *Parser) scanBytes() uint64 {
	n := uint64(cap(p.scanTables))*ptrBytes + uint64(cap(p.scanCold))*uint64(unsafe.Sizeof(scanCold{}))
	for _, t := range p.scanTables {
		n += uint64(len(t)) * (intBytes + uint64(unsafe.Sizeof(scanRecord{})))
	}
	return n
}

// runScan is the walk of a scan site that a run of a Document parse makes (see "Scan Sites" in
// spec/runtime/parsing.md): it began at start with the first element that the run evaluated, and has
// matched count characters, the elements that the run evaluated and the segments of elements that it
// reused since, which examined input up to examined and, for a repetition that builds a list, have the
// values kids (tkids for a typed run). looked tells that the walk has looked for the record of its
// start, which it does once it has matched scanHotSpan characters, at a hot site (hot), and hit that it
// found one and took the rest of the walk from it.
type runScan struct {
	site, start, count, examined int
	looked, hot, hit             bool
	kids                         []*valueimpl.Node
	tkids                        []any
}

// add adds n characters that examined input up to examined to the walk w, if it is in progress.
func (w *runScan) add(n, examined int) bool {
	if w == nil || w.hit {
		return false
	}
	w.count += n
	w.examined = max(w.examined, examined)
	return true
}

// resumeScan is ResumeScan for the walk *pw of the run of the scan site site: it begins the walk, or
// looks for the record of its start once the walk has matched scanHotSpan characters, at a hot site. It
// returns the record that it found. A run that builds a list (build) and needs need more elements for
// its minimum takes a record without elements, of a walk below the minimum, only if it stays below the
// minimum with it: otherwise it walks on, and its record replaces that one.
func (p *Parser) resumeScan(pw **runScan, site int, build bool, need int) (scanRecord, bool) {
	p.use(featureScanSites)
	w := *pw
	if w == nil {
		*pw = &runScan{site: site, start: p.Pos, examined: p.Pos}
		return scanRecord{}, false
	}
	if w.looked || w.count < scanHotSpan {
		return scanRecord{}, false
	}
	w.looked = true
	if w.hot = p.scanHot(site); !w.hot || site >= len(p.scanTables) {
		return scanRecord{}, false
	}
	rec, ok := p.scanTables[site][w.start]
	if !ok || build && rec.kids == nil && rec.tkids == nil && rec.count-w.count >= need {
		return scanRecord{}, false
	}
	w.hit, w.examined = true, max(w.examined, rec.examined)
	return rec, true
}

// scanElems calls elem with the start and end of each character from the position to end, the
// characters of a scan record that a run takes, and moves the position to end, the position of the
// record. A record holds no starts: each element is one character, which the run decodes again.
func (p *Parser) scanElems(end int, elem func(x, start, end int)) {
	for x := 0; p.Pos < end; x++ {
		_, size, _, _ := p.decodeChar()
		elem(x, p.Pos, p.Pos+size)
		p.Pos += size
	}
}

// scanFinish ends the walk w of the scan site of a run that began at start and has count iterations, of
// which its repetition needs min, before the test of that minimum: unless it took the rest from a record, a
// walk that looked for one at a hot site records itself, with last, the examined end of the last element the
// run evaluated, the test that ended the walk, as an ordinary walk records it. The record holds the elements
// of a run that builds a list (build) and has its minimum.
//
// A run that falls short leaves no run record, and one that resumed iterations began its walk after them. If
// it has scanHotSpan iterations in all, it makes a record at its own start too, without elements, with the
// count of all its iterations and the end of the input that any of them (all: the old elements that it took
// and the last test), and a record that its walk took, examined: a later walk from there falls short too and
// takes it. It replaces no record with elements. The site number of the walk is that of the repetitions that
// build a value as this one does, so the record is of its kind.
func (p *Parser) scanFinish(w *runScan, start, count, min int, build bool, all, last int) {
	if w == nil {
		return
	}
	if w.looked && w.hot && !w.hit {
		rec := scanRecord{end: p.Pos, count: w.count, examined: max(w.examined, last)}
		if build && count >= min {
			for _, k := range w.kids {
				if k != nil {
					D(k).SetFresh(false)
				}
			}
			for _, k := range w.tkids {
				if t := AsTval(k); t != nil {
					t.TSetFresh(false)
				}
			}
			rec.kids, rec.tkids = w.kids, w.tkids
		}
		p.scanStore(w.site, w.start, rec)
	}
	if count < min && count >= scanHotSpan && w.start > start && p.scanHot(w.site) {
		var old scanRecord
		if w.site < len(p.scanTables) {
			old = p.scanTables[w.site][start]
		}
		if old.kids == nil && old.tkids == nil {
			p.scanStore(w.site, start, scanRecord{end: p.Pos, count: count, examined: max(w.examined, all)})
		}
	}
}
