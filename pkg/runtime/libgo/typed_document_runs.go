package libgo

import (
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The repetition runs of a typed Document parse, which resumes them as a Node parse does
// (document_runs.go): the printed compositions of the runs decide which recorded elements a
// repetition reuses, so that a typed Document reuses the elements that the engine reuses. The values
// of the elements are values of the typed library, which move by copy (TMove), so a typed run keeps
// its elements and their values in flat arrays, takes a span by queuing it, and hands out its values
// one at a time (ResumeNext), moving each element in place as it hands it out.

// trunRecord is a run of a repetition of a typed Document parse in the parse of the generation gen.
type trunRecord struct {
	gen   uint32
	elems []trunElem
}

// trunElem is an element of a recorded run of a typed Document parse.
type trunElem struct {
	start, end     int
	from, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
	v              any
}

// shift moves the positions of the element by shift.
func (el *trunElem) shift(shift int) {
	el.start += shift
	el.end += shift
	el.from += shift
	el.examined += shift
	el.far += shift
}

// TRunState is a run of a repetition in progress in a typed Document parse. Its exported fields are
// the fields of the Run record of the Exec IR (exec.RunFields), as those of RunState.
//
// TRunState is for generated parsers; not a stable API.
type TRunState struct {
	Min, Max                      int
	Shiftable, Seeded             bool
	Done, Moved                   bool
	Prefixed                      bool
	Count                         int
	EditStart, EditEnd, EditDelta int
	EditShift                     int
	// The run is old[:K], then the new elements mid, then old[J:J+T] (the elements after the edit,
	// moved), then the new elements post.
	K, J, T int
	// Pending is the number of elements from out on that runTakeSpan queued and runHandOut has not
	// handed out; they move by shift offsets and their values by valueShift positions as they are.
	Pending                 int
	Seek, Barred            int
	ElemStart               int
	LastExamined            int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	key                     runKey
	// taken is the end of the input that the old elements that the run took examined, 0 if it took none.
	taken                  int
	old                    []trunElem // the run that this one takes over, updated in place
	mid, post              []trunElem
	out, shift, valueShift int
	rec0, seedReads0       int
	reached0               int // the insertion sites reached at the start (missingState.reached)
	// build tells that the repetition builds a list. walk tells that the run is a walk of its run site,
	// the innermost walk between its iterations, from the first ResumeHit on: the spans that it takes are
	// segments of the walk (runSegment), and segVals that the walk keeps the values that runHandOut hands
	// out of the span queued last.
	build, walk, segVals bool
	// scan is the walk of the scan site of a run whose repetition is one (Parser.ResumeScan), and
	// scanVals tells that the walk keeps the values that runHandOut hands out of the span queued last.
	scan     *runScan
	scanVals bool
}

// ResumeOn reports whether a repetition resumes its run (flow.resumeOn): in a typed Document parse,
// outside a lookahead.
//
// ResumeOn is for generated parsers; not a stable API.
func (p *TParser) ResumeOn() bool { return p.truns != nil && p.Silent == 0 }

// ResumeStart starts the run of the repetition site at the position (flow.resumeStart), as
// Parser.ResumeStart does. A typed run hands out its values (ResumeNext); build tells whether the
// repetition builds a list, whose values a site record that the run takes holds (ResumeHit).
//
// ResumeStart is for generated parsers; not a stable API.
func (p *TParser) ResumeStart(site, min, max int, shiftable, seeded, build bool) *TRunState {
	var r *TRunState
	if n := len(p.tfreeRuns); n > 0 {
		r = p.tfreeRuns[n-1]
		p.tfreeRuns = p.tfreeRuns[:n-1]
	} else {
		r = new(TRunState)
	}
	p.runStart(r, site, min, max, shiftable, seeded)
	r.build = build
	return r
}

// ResumeFinish ends the run r of a repetition (flow.resumeFinish): it records the walk of its scan site,
// and the run if it has its minimum, and keeps r for the next run that starts.
//
// ResumeFinish is for generated parsers; not a stable API.
func (p *TParser) ResumeFinish(r *TRunState) {
	p.scanFinish(r.scan, r.key.start, r.Count, r.Min, r.build, max(r.taken, r.LastExamined), r.LastExamined)
	r.scan = nil
	p.runFinish(r)
	clear(r.mid)
	clear(r.post)
	r.old = nil
	p.tfreeRuns = append(p.tfreeRuns, r)
}

// runInit is run.init.
func (p *TParser) runInit(r *TRunState, site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = TRunState{key: runKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.seedReads,
		reached0: p.missingReached(), mid: r.mid[:0], post: r.post[:0]}
}

// runTakeHere is run.takeHere.
func (p *TParser) runTakeHere(r *TRunState) bool {
	rec := p.truns[r.key]
	if rec == nil {
		return false
	}
	r.old = rec.elems
	return true
}

// runTakeLast is run.takeLast.
func (p *TParser) runTakeLast(r *TRunState, at, gen int) bool {
	key := runKey{r.key.site, at}
	rec := p.tlastRuns[key]
	if rec == nil || int(rec.gen) != gen {
		return false
	}
	r.old = rec.elems
	delete(p.tlastRuns, key)
	return true
}

// oldLen is run.oldCount.
func (r *TRunState) oldLen() int { return len(r.old) }

// oldAt returns the old element i of r.
func (r *TRunState) oldAt(i int) *trunElem { return &r.old[i] }

// oldSeek is run.oldSeek, a scan from from.
func (r *TRunState) oldSeek(from, at int) int {
	for from < len(r.old) && r.old[from].start < at {
		from++
	}
	return from
}

// oldBar is run.oldBar, a scan from from.
func (r *TRunState) oldBar(from, limit int) int {
	for i := from; i < len(r.old); i++ {
		if r.old[i].from < limit {
			return i
		}
	}
	return -1
}

// oldPast is run.oldPast, a scan from from.
func (r *TRunState) oldPast(from, limit int) int {
	for from < len(r.old) && r.old[from].examined <= limit {
		from++
	}
	return from
}

// tspanSummary is the summary of a span of old elements of a typed run (spanSummary).
type tspanSummary struct {
	From, Examined, Far int
	Exp                 []ExpID
}

// spanSummary returns the summary of the n old elements of r from i, read element by element: the
// greatest examined end, the least start, and the expectations at the farthest position, merged in the
// order of the elements.
func (r *TRunState) spanSummary(i, n int) tspanSummary {
	s := tspanSummary{From: r.old[i].from, Examined: r.old[i].examined}
	for _, el := range r.old[i : i+n] {
		s.From, s.Examined = min(s.From, el.from), max(s.Examined, el.examined)
		switch {
		case len(el.exp) == 0:
		case len(s.Exp) == 0 || el.far > s.Far:
			s.Far, s.Exp = el.far, el.exp
		case el.far == s.Far:
			for _, x := range el.exp {
				if !containsExpID(s.Exp, x) {
					s.Exp = append(s.Exp[:len(s.Exp):len(s.Exp)], x)
				}
			}
		}
	}
	return s
}

func containsExpID(s []ExpID, x ExpID) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

// runTakeSpan is run.takeSpan: it queues the n old elements of r from i, which move by shift offsets
// and their values by valueShift positions as runHandOut hands them out. A run takes a span only when it
// has handed out every element it queued before.
func (p *TParser) runTakeSpan(r *TRunState, i, n, shift, valueShift, _ int) {
	if flatDocumentRuns {
		for x := 1; x < n; x++ {
			p.poll()
		}
	}
	r.out, r.shift, r.valueShift = i, shift, valueShift
	r.Pending += n
	r.segVals = false
	if r.walk {
		p.runSegment(r, i, n, shift)
	}
	examined := r.spanSummary(i, n).Examined + shift
	r.taken = max(r.taken, examined)
	r.scanVals = r.scan.add(n, examined) && r.build
}

// runSegment makes the n old elements of the run r from i, which it takes moved by shift offsets, a
// segment of the walk of its run site, as Parser.runSegment does; the walk keeps the values that
// runHandOut hands out, if it records.
func (p *TParser) runSegment(r *TRunState, i, n, shift int) {
	if !p.walk().on {
		return
	}
	// The typed runs keep their elements in flat arrays, so the segment is laid out element by element.
	elems := make([]runElem, n)
	for x, el := range r.old[i : i+n] {
		elems[x] = runElem{start: el.start, end: el.end, from: el.from, examined: el.examined, far: el.far, exp: el.exp}
	}
	s := r.spanSummary(i, n)
	p.SkipSegment(valueimpl.NewParts[runElem, ExpID](elems).Shift(shift), nil, r.old[i+n-1].end+shift, s.Far+shift, s.Exp, s.From+shift, s.Examined+shift)
	w := p.walk()
	r.segVals = w.on && w.recording && r.build
}

// runHandOut is run.handOut: it moves the next queued element of r in place, its value by copy
// (TMove), and returns its value.
func (p *TParser) runHandOut(r *TRunState) any {
	el := &r.old[r.out]
	if r.valueShift != 0 {
		el.v = p.tmove(el.v, r.valueShift)
	}
	if r.shift != 0 {
		el.shift(r.shift)
	}
	r.out++
	r.Pending--
	if r.segVals {
		p.SkipValue(el.v)
	}
	if r.scanVals {
		r.scan.tkids = append(r.scan.tkids, el.v)
	}
	return el.v
}

// runAdd is run.add.
func (p *TParser) runAdd(r *TRunState, after bool, start, end, from, examined, far int, exp []ExpID, v any) {
	if r.walk && end == start {
		p.SkipEmpty()
	}
	if r.scan.add(1, examined) && r.build {
		r.scan.tkids = append(r.scan.tkids, v)
	}
	r.addElem(after, trunElem{start: start, end: end, from: from, examined: examined, far: far, exp: exp, v: v})
}

// addElem adds the new element el to the run r, after the old elements after the edit if after.
func (r *TRunState) addElem(after bool, el trunElem) {
	if after {
		r.post = append(r.post, el)
	} else {
		r.mid = append(r.mid, el)
	}
}

// runClean is run.clean.
func (p *TParser) runClean(r *TRunState) bool {
	return len(p.Recovered) == r.rec0 && p.missingReached() == r.reached0
}

// runReadSeed is run.readSeed.
func (p *TParser) runReadSeed(r *TRunState) bool { return p.seedReads != r.seedReads0 }

// runRecord is run.record.
func (p *TParser) runRecord(r *TRunState) {
	var elems []trunElem
	if r.J < 0 {
		elems = append(r.old[:r.K], r.mid...)
	} else {
		elems = append(append(append(append(make([]trunElem, 0, r.K+len(r.mid)+r.T+len(r.post)), r.old[:r.K]...), r.mid...), r.old[r.J:r.J+r.T]...), r.post...)
	}
	p.truns[r.key] = &trunRecord{gen: p.gen, elems: elems}
}

// trunBytes returns the bytes of the run records of a typed Document parse.
func trunBytes(runs map[runKey]*trunRecord) uint64 {
	var n uint64
	for _, run := range runs {
		n += uint64(unsafe.Sizeof(trunRecord{})) + uint64(cap(run.elems))*uint64(unsafe.Sizeof(trunElem{}))
	}
	return n
}

// ResumeHit is Parser.ResumeHit for a typed run: the values of the iterations that the run takes from the
// record are pushed and kept in its elements.
//
// ResumeHit is for generated parsers; not a stable API.
func (p *TParser) ResumeHit(r *TRunState) bool {
	r.walk = true
	if !p.SkipHit() {
		return false
	}
	rec := p.SkipHitRecord()
	tail, _ := p.docRest()
	var vals []any
	if r.build {
		vals = rec.vals.tvals.slice()
		if len(vals) != tail.Len() {
			panic("internal error: libgo: a site record has not one value for each iteration")
		}
	}
	for x, el := range tail.All() {
		var v any
		if r.build {
			v = vals[x]
			p.KidStack = append(p.KidStack, v)
		}
		r.addElem(r.J >= 0, trunElem{start: el.start, end: el.end, from: el.from, examined: el.examined, far: el.far, exp: el.exp, v: v})
	}
	r.Count += p.SkipTaken()
	r.Done = true
	return true
}

// ResumeScan is Parser.ResumeScan for a typed run.
//
// ResumeScan is for generated parsers; not a stable API.
func (p *TParser) ResumeScan(r *TRunState, site int) int {
	rec, ok := p.resumeScan(&r.scan, site, r.build, r.Min-r.Count)
	if !ok {
		return 0
	}
	p.documentTouch(rec.examined)
	n := rec.count - r.scan.count
	if r.build && rec.tkids == nil { // the run stays below its minimum
		p.Pos = rec.end
		r.Count += n
		return n
	}
	p.scanElems(rec.end, func(x, start, end int) {
		var v any
		if r.build {
			v = rec.tkids[r.scan.count+x]
			p.KidStack = append(p.KidStack, v)
		}
		r.addElem(r.J >= 0, trunElem{start: start, end: end, from: start, examined: rec.examined, v: v})
	})
	r.Count += n
	return n
}
