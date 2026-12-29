package libgo

import (
	"math"
	"unsafe"
)

// Scan sites: the stride records of the walks of the repetitions of one character without a maximum
// in the rules that call no rule (see "Scan Sites" in spec/runtime/parsing.md and the proof in
// spec/proofs/run-sites.md). The engine and the library of generated parsers share this file; each
// has the entry points of its walks and its element types in scan_sites.go.
//
// An iteration of such a repetition reads one character and nothing else, so the walk from a
// position ends at a position, matches a number of characters, builds elements and examines input
// that depend on the position and the input alone, and every walk that starts inside one run of the
// class ends where the run ends. A stride position is a multiple of scanStride position units. The
// crossings of a walk are its position after the characters of its scan hot span and, after that,
// the first character boundary that it reaches at or past each stride position. Two walks through
// one run cross at the same boundaries past the first crossing of the later one, whatever their
// starts, and two walks from one start have all their crossings in common.
//
// A walk is an ordinary repetition for the characters of its scan hot span. At a hot site it then
// looks up the record of each crossing it reaches (scanReach): a record holds the rest of a walk from the
// crossing, so the walk moves to the recorded end, adds the recorded count to its own and examines
// what the rest examined, and its next iteration fails there as it did when the record was made.
// When the walk ends, with or without a record, it records each crossing that it passed without one
// (scanStore). So a walk from a start that an earlier walk of the hot site left tests the characters
// of the scan hot span and no more, a walk from another position of a recorded run less than a
// stride more, and the walks of a site cost the input they cover plus a constant for each walk, in
// every order of their starts.
//
// A site turns hot, separately inside and outside lookaheads, once a walk that reaches the scan hot
// span starts below the furthest end of its walks and walks a hot span of characters below it
// (walked), as a run site does. The walks that build a value and those that do not turn it hot
// together (scanHotSite), and keep records of their own. The records of a parse last for that parse;
// a stream drops those below what it committed, and a parse that inserts missing tokens keeps none.
//
// Walks of scan sites do not nest (an iteration matches one character and calls nothing), so the
// state of the walk in progress is the parser's (scanWalk).

// scanStride is the distance of the stride positions, in position units: the constant S of the
// charge model, the number of the scan hot span. It decides where a walk takes a record and so the
// compute units of a parse; every backend uses the same value.
const scanStride = 16

// scanRun is what the records of the walks of one run of the class of a site share: the offset
// where the run ends and, for walks that build a value, the elements of the positions of the run
// that the walks covered.
type scanRun struct {
	end   int
	elems scanElems
}

// strideRecord is the record of a crossing: the run, the number of characters from the crossing to
// the end of the run, and the end of the input that the rest of a walk from the crossing examines.
// The examined end is the record's and not the run's: the test of a character before the crossing
// may have examined input past the end of the run, as that of an invalid byte can, and a walk that
// takes the record never made that test.
type strideRecord struct {
	run      *scanRun
	count    int
	examined int
}

// scanCross is a crossing that the walk in progress passed without a record: its offset, the
// number of characters the walk had matched there, and the end of the input that the walk examined
// between the crossing before it (or its character at the scan hot span) and this one.
type scanCross struct {
	off, count, examined int
}

// scanWalk is the state of the walk that reached the scan hot span: whether its site was hot,
// its position and count at its last call of scanReach and the stride position it crosses next, the
// crossings it passed without a record, but those that it dropped below the commit point (scanTrim)
// with the end of the input that it examined before them (past), and, once it took a record (hit),
// the record, its own count at the crossing of the record and the end of the input it examined
// between its last crossing without a record and that one.
type scanWalk struct {
	hot, hit    bool
	q, n, next  int
	rec         strideRecord
	own         int
	hitExamined int
	cross       []scanCross
	past        int
	exam        scanExam
}

// gathered returns the number of elements on the stack of the walk, which matched count characters:
// those of the characters that it tested, not those that a record gave it.
func (w *scanWalk) gathered(count int) int {
	if w.hit {
		return w.own
	}
	return count
}

// scanSeq holds the elements a[lo:] of the positions of a run that its walks covered, which end at
// the end of the run: the element of a crossing with count characters to the end is the count-th
// from the end. The lists of the walks share a[lo:], which is never written; a walk that starts
// before the positions covered puts its elements in the room before lo. held tells that the bytes of
// a are in Parser.scanHeld: those of the buffer that a walk took off the stack (Kids) count as values
// first, until a stream lets go of the values that it delivered.
type scanSeq[T any] struct {
	a    []T
	lo   int
	held bool
}

// scanTake returns the list of a walk that took a record with count characters from its crossing
// to the end of the run: the elements own that the walk gathered up to the crossing, then those of
// the record. The list is the end of the sequence, shared without a copy. A walk that began before
// the positions that the sequence covers first puts the elements it gathered for them in front,
// which final makes final; when the room in front runs out, the sequence moves once into a buffer
// twice as long, so the moves of a run copy at most twice its elements. The lists made before keep
// the old buffer, whose elements are the same. The moves count no compute units.
func scanTake[T any](p *Parser, s *scanSeq[T], own []T, count int, final func([]T)) []T {
	need := len(own) + count
	if have := len(s.a) - s.lo; have < need {
		m := need - have
		if s.lo < m {
			a := make([]T, 2*need)
			lo := len(a) - have
			copy(a[lo:], s.a[s.lo:])
			s.a, s.lo, s.held = a, lo, true
			p.scanHeld += uint64(len(a)) * uint64(unsafe.Sizeof(own[0]))
		}
		final(own[:m])
		copy(s.a[s.lo-m:s.lo], own[:m])
		s.lo -= m
	}
	i := len(s.a) - need
	if p.skipMut(scanElemIndex) && need > 0 {
		i++
	}
	return s.a[i:len(s.a):len(s.a)]
}

// bytes returns the bytes of the buffer of the sequence that scanHeld counts. With letGo the values of
// the parse no longer count the buffer, and scanHeld does from now on.
func (s *scanSeq[T]) bytes(letGo bool) uint64 {
	s.held = s.held || letGo
	if !s.held {
		return 0
	}
	var e T
	return uint64(len(s.a)) * uint64(unsafe.Sizeof(e))
}

// scanHotSite returns the site whose hot state the walks of the scan site share. A scan site has an
// even number for the walks that build no value and the next one for those that build one: each kind
// has a table of records, since only the records of the second hold elements, but whether a site is
// hot depends on where its walks went and not on their kind.
func scanHotSite(site int) int { return site &^ 1 }

// strideAfter returns the first stride position after the position q.
func strideAfter(q int) int { return q - q%scanStride + scanStride }

// strideTable returns the records of the site by the offset of their crossing, nil for none.
func (p *Parser) strideTable(site int) map[int]strideRecord {
	if site < len(p.strides) {
		return p.strides[site]
	}
	return nil
}

// scanReach is called by a walk of the scan site that began at start, has matched count characters
// and reached the offset due that the call before it returned (start plus the scan hot span for the
// first). It returns the count of the walk and the next due, an offset that the walk reaches no
// later than its next crossing.
//
//   - Before the scan hot span, which a walk over characters of several offset units reaches after
//     its first due, it does nothing.
//   - At the scan hot span it notes whether the site is hot. The walk of a site that is not hot
//     is not called again; that of a hot site is at its first crossing.
//   - At a crossing of the walk of a hot site it looks up the record of the offset. With a record
//     the walk moves to the recorded end and its count grows by the recorded count; it is not called
//     again. Without one the walk notes the crossing, which it records when it ends.
//
// Between crossings, a due that came before the crossing does nothing either. The lookups, the
// records and the characters that a record skips count no compute units.
func (p *Parser) scanReach(site, start, count int) (int, int) {
	w := &p.scan
	span := p.scanSpan()
	if count < span {
		return count, p.Pos + span - count
	}
	if count == span {
		w.hot, w.hit = p.skipOn() && p.RunHot(scanHotSite(site)), false
		w.cross, w.past = w.cross[:0], 0
		if !w.hot {
			return count, math.MaxInt
		}
		p.scanExamBegin(w)
		if p.skipMut(scanStartRecords) {
			return p.scanCrossing(site, start, 0, count)
		}
		p.scanStart(w, count)
		if p.skipMut(scanSkipFirst) {
			return count, p.scanDue(w)
		}
		return p.scanCrossing(site, p.Pos, count, count)
	}
	if !p.scanCrosses(w, count) {
		return count, p.scanDue(w)
	}
	return p.scanCrossing(site, p.Pos, count, count)
}

// scanStart sets the position of the walk w, which has matched count characters, the scan hot span,
// and the stride position that it crosses next.
func (p *Parser) scanStart(w *scanWalk, count int) {
	w.q, w.n = p.position(p.Pos), count
	w.next = strideAfter(w.q)
}

// scanCrosses moves the position of the walk w, which has matched count characters, to that of the
// parse, and reports whether the walk is at a crossing there, a boundary at or past the stride
// position that it crosses next, which it then moves on.
func (p *Parser) scanCrosses(w *scanWalk, count int) bool {
	q := p.scanPosition(w, count)
	w.q, w.n = q, count
	if q < w.next {
		return false
	}
	if p.skipMut(scanFreeStride) {
		w.next = q + scanStride
	} else {
		w.next = strideAfter(q)
	}
	return true
}

// scanDue returns the due of the walk w at the position of the parse: an offset that the walk reaches
// no later than the stride position that it crosses next.
func (p *Parser) scanDue(w *scanWalk) int { return p.Pos + w.next - w.q }

// scanAhead is scanReach for a guard that reads the run of the class of the scan site ahead of the
// walk, to find where the run ends (flow.triviaSkips). It is called where scanReach would be, and
// where the walk would take a record it moves the position to the recorded end. It is no walk: it
// notes no crossing, stores nothing and leaves the state of the site and the examined input as they
// are, so it changes no unit and no record. The guard reads the characters that the walk from the
// same start after it tests, and that walk stores the records that the guard did not find.
func (p *Parser) scanAhead(site, count int) (int, int) {
	w := &p.scan
	switch span := p.scanSpan(); {
	case count < span:
		return count, p.Pos + span - count
	case count == span:
		if !p.skipOn() || !p.RunHot(scanHotSite(site)) {
			return count, math.MaxInt
		}
		p.scanStart(w, count)
	case !p.scanCrosses(w, count):
		return count, p.scanDue(w)
	}
	p.recordFloor(p.Pos)
	if rec, ok := p.strideTable(site)[p.Pos]; ok {
		p.Pos = rec.run.end
		return count + rec.count, math.MaxInt
	}
	return count, p.scanDue(w)
}

// scanTrim drops the crossings of the walk in progress below the commit point, where no walk looks a
// record up, so that a walk that commits as it goes holds the crossings since its last commit point
// and not those of the whole run. The walk examined the input before them all the same (past). A
// walk commits at its own position, so no more than the crossing there is kept and moved down.
func (p *Parser) scanTrim(w *scanWalk) {
	if p.skipMut(scanStoreBelow) {
		return
	}
	n := 0
	for n < len(w.cross) && p.dropsRecord(w.cross[n].off) {
		w.past = max(w.past, w.cross[n].examined)
		n++
	}
	if n > 0 {
		w.cross = w.cross[:copy(w.cross, w.cross[n:])]
	}
}

// scanCrossing looks up the record of the crossing at off of the walk in progress, which had
// matched at characters there and has matched count now (scanReach).
func (p *Parser) scanCrossing(site, off, at, count int) (int, int) {
	w := &p.scan
	p.recordFloor(off)
	if rec, ok := p.strideTable(site)[off]; ok {
		p.mutateStride(&rec, off)
		w.hit, w.rec, w.own = true, rec, at
		w.hitExamined = p.scanExamCut(w)
		if !p.skipMut(skipKeepPos) {
			p.Pos = rec.run.end
		}
		p.scanTouch(rec.examined)
		p.noteScanHit()
		if p.skipMut(scanDropCount) {
			return rec.count, math.MaxInt
		}
		return at + rec.count, math.MaxInt
	}
	p.scanTrim(w)
	w.cross = append(w.cross, scanCross{off: off, count: at, examined: p.scanExamCut(w)})
	if p.skipMut(scanStartRecords) {
		return count, math.MaxInt
	}
	return count, p.scanDue(w)
}

// scanStore ends the walk in progress of the hot site, which matched count characters and ended at
// the position: it records the crossings that the walk passed without a record, each with its own
// count to the end and the end of the input that the walk examined from it on, and returns their
// run: that of the record the walk took, or a new one, or nil for a walk that neither took a record
// nor makes one. A parse from a reader stores no record below its commit point, where no walk looks
// one up.
func (p *Parser) scanStore(site, count int) *scanRun {
	w := &p.scan
	examined := p.scanExamCut(w)
	run := w.rec.run
	if w.hit {
		examined = max(examined, w.hitExamined)
	} else {
		run = nil
	}
	w.rec.run = nil
	keeps := p.scanKeeps(examined)
	for i := len(w.cross) - 1; i >= 0; i-- {
		c := w.cross[i]
		if keeps && (!p.dropsRecord(c.off) || p.skipMut(scanStoreBelow)) {
			if run == nil {
				run = &scanRun{end: p.Pos}
				p.scanHeld += uint64(unsafe.Sizeof(scanRun{}))
			}
			if site >= len(p.strides) {
				p.strides = append(p.strides, make([]map[int]strideRecord, site+1-len(p.strides))...)
			}
			t := p.strides[site]
			if t == nil {
				t = map[int]strideRecord{}
				p.strides[site] = t
			}
			n := count - c.count
			if p.skipMut(scanLastCount) {
				n = count - w.cross[len(w.cross)-1].count
			}
			p.noteStored(c.off)
			t[c.off] = strideRecord{run: run, count: n, examined: examined}
		}
		examined = max(examined, c.examined)
	}
	p.scanExamEnd(w, max(examined, w.past))
	return run
}

// pruneStrideRecords drops the records of the crossings before pos, where a stream that committed
// at pos never parses again, and recounts what the records that remain hold. letGo tells that the
// parse lets go of the values it built before, as a stream does and a parse from a reader does not.
func (p *Parser) pruneStrideRecords(pos int, letGo bool) {
	for _, t := range p.strides {
		for off := range t {
			if off < pos {
				delete(t, off)
			}
		}
	}
	if !p.countsMemory() {
		return
	}
	var n uint64
	seen := map[*scanRun]struct{}{}
	for _, t := range p.strides {
		for _, r := range t {
			if _, met := seen[r.run]; !met {
				seen[r.run] = struct{}{}
				n += uint64(unsafe.Sizeof(scanRun{})) + r.run.elems.bytes(letGo)
			}
		}
	}
	p.scanHeld = n
}

// scanBytes returns the bytes that the records of scan sites and the walk in progress take, for
// the memory limit: the tables, the runs and the buffers of their elements (scanHeld, which counts
// each where a walk makes it and which a stream recounts when it prunes).
func (p *Parser) scanBytes() uint64 {
	n := uint64(cap(p.strides))*ptrBytes + uint64(cap(p.scan.cross))*uint64(unsafe.Sizeof(scanCross{})) + p.scanHeld
	for _, t := range p.strides {
		n += uint64(len(t)) * (intBytes + uint64(unsafe.Sizeof(strideRecord{})))
	}
	return n
}
