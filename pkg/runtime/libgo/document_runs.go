package libgo

import (
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Resuming repetitions in a Document, as the engine does (spec/runtime/documents.md, "Reuse Model").
//
// A Document parse records the run of each repetition that may resume (flow.resumeStart): for each
// element, its positions, the input it examined and its expectations, and the list of their values.
// When the repetition runs again, the printed compositions of the runs (call_exec.go, from
// internal/ir/code/exec/compose) decide which recorded elements it reuses, as they decide it for the
// engine, so that both reuse the same elements and count the same units. A Node parse keeps the
// elements of a record in a tree of parts that summarize them (runParts) and takes each span of them
// whole (ResumeTake): the record shares the span under one shift of the edit in offsets, and the list
// of the run shares the span of values under one shift in positions (ResumeList). A typed Document parse
// records the values of the typed library in its elements and hands them out one at a time, moving
// each by copy (typed_document_runs.go).

// runKey is a repetition site and the position of a run of it.
type runKey struct{ site, start int }

// runRecord is a run of a repetition of a Node parse in the parse of the generation gen. list is the
// list of the values of elems when the run built one (RunState.build), and nil otherwise.
type runRecord struct {
	gen   uint32
	elems runParts
	list  runList
}

// runParts is the elements of a recorded run of a Node parse: a persistent tree of parts, each of which
// summarizes its elements (valueimpl.Parts).
type runParts = valueimpl.Parts[runElem, ExpID]

// runElem is an element of a recorded run of a Node parse; its value is in the list of the record.
type runElem struct {
	start, end     int
	from, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
}

// Summarize is the summary of the one element, for the tree of parts (valueimpl.PartElem).
func (e runElem) Summarize() valueimpl.PartSummary[ExpID] {
	s := valueimpl.PartSummary[ExpID]{Count: 1, Start: e.start, LastStart: e.start, From: e.from, Examined: e.examined}
	if len(e.exp) > 0 {
		s.Far, s.Exp = e.far, e.exp
	}
	return s
}

// Shifted returns the element with its positions moved by delta (valueimpl.PartElem).
func (e runElem) Shifted(delta int) runElem {
	e.start += delta
	e.end += delta
	e.from += delta
	e.examined += delta
	e.far += delta
	return e
}

// RunState is a run of a repetition in progress in a Node Document parse. Its exported fields are the
// fields of the Run record of the Exec IR (exec.RunFields), which the printed compositions read and
// write; the rest is the library's own.
//
// RunState is for generated parsers; not a stable API.
type RunState struct {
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
	// Pending stays 0: a Node run takes every span whole (ResumeTake).
	Pending int
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred            int
	ElemStart               int
	LastExamined            int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	key                     runKey
	// taken is the end of the input that the old elements that the run took examined, 0 if it took none.
	taken     int
	mid, post []runElem
	// build tells that the repetition builds a list: the values of the elements that it evaluates are on
	// the stack of kids from base on.
	build bool
	base  int
	// The old run that this one takes over and the list of its values (runRecord), and the leaf of it
	// that holds the element read last, whose elements win are those from the index winBase on.
	old     runParts
	oldList runList
	win     []runElem
	winBase int
	hasOld  bool
	// The summary of the span old[sumAt:sumAt+sumN], when sumN > 0: the reads of a replay share it.
	sumAt, sumN int
	sum         valueimpl.PartSummary[ExpID]
	// list is the list of the run's values once runListOf made it, which the record shares.
	list               runList
	listMade, recorded bool
	rec0, seedReads0   int
	reached0           int // the insertion sites reached at the start (missingState.reached)
	// walk tells that the run is a walk of its run site, the innermost walk between its iterations, from
	// the first ResumeHit on: the spans that it reuses are segments of the walk (runSegment).
	walk bool
	// tail holds the iterations of the rest of a walk of the run site that the run took from a site
	// record (ResumeHit), shared with the record, and tailList their values in a run that builds a
	// list: the run ends with them, after every other element.
	tail     runParts
	tailList runList
	// scan is the walk of the scan site of a run whose repetition is one, from the first element that
	// the run evaluates on (ResumeScan); nil before, and for a run of another repetition.
	scan *runScan
}

// ResumeOn reports whether a repetition resumes its run (flow.resumeOn): in a Document parse, outside
// a lookahead.
//
// ResumeOn is for generated parsers; not a stable API.
func (p *Parser) ResumeOn() bool { return p.runs != nil && p.Silent == 0 }

// ResumeStart starts the run of the repetition site at the position, with at least min and at most
// max elements (max -1 for no bound) (flow.resumeStart). shiftable tells whether the values of its
// elements hold no position values, seeded whether an element may read the current result of a growth
// of left recursion that is open where the element starts, and build whether the repetition builds a
// list.
//
// ResumeStart is for generated parsers; not a stable API.
func (p *Parser) ResumeStart(site, min, max int, shiftable, seeded, build bool) *RunState {
	var r *RunState
	if n := len(p.freeRuns); n > 0 {
		r = p.freeRuns[n-1]
		p.freeRuns = p.freeRuns[:n-1]
	} else {
		r = new(RunState)
	}
	p.runStart(r, site, min, max, shiftable, seeded)
	r.build = build
	return r
}

// ResumeFinish ends the run r of a repetition (flow.resumeFinish): it records the walk of its scan site,
// and the run if it has its minimum. A run that builds no list, or has none to build because it falls
// short, is kept for the next run that starts; one that builds a list is kept once ResumeList made it.
//
// ResumeFinish is for generated parsers; not a stable API.
func (p *Parser) ResumeFinish(r *RunState) {
	met := r.Count >= r.Min
	p.scanFinish(r.scan, r.key.start, r.Count, r.Min, r.build, max(r.taken, r.LastExamined), r.LastExamined)
	r.scan = nil
	p.runFinish(r)
	if !r.build || !met {
		p.freeRun(r)
	}
}

// freeRun keeps the run r for the next run that starts, with the capacity of its lists of new
// elements.
func (p *Parser) freeRun(r *RunState) {
	clear(r.mid)
	clear(r.post)
	*r = RunState{mid: r.mid[:0], post: r.post[:0]}
	p.freeRuns = append(p.freeRuns, r)
}

// ResumeTake takes the next span of old elements that the old run supplies to the run r, when
// ResumeMore(r) holds, and returns how many and whether there were any (flow.resumeTake, the
// composition runTake): the repetition counts them and goes on with the next iteration, whose values
// the list of the run takes from the old run (ResumeList). It returns 0 and false when the repetition
// evaluates its next element instead.
//
// ResumeTake is for generated parsers; not a stable API.
func (p *Parser) ResumeTake(r *RunState) (int, bool) {
	n := p.runTake(r)
	return n, n > 0
}

// runInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) runInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{key: runKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.seedReads,
		reached0: p.missingReached(), mid: r.mid[:0], post: r.post[:0], base: len(p.KidStack)}
}

// takeOver makes the record rec the old run of r.
func (r *RunState) takeOver(rec *runRecord) {
	r.old, r.oldList, r.hasOld = rec.elems, rec.list, true
}

// runTakeHere is run.takeHere.
func (p *Parser) runTakeHere(r *RunState) bool {
	rec := p.runs[r.key]
	if rec == nil {
		return false
	}
	r.takeOver(rec)
	return true
}

// runTakeLast is run.takeLast.
func (p *Parser) runTakeLast(r *RunState, at, gen int) bool {
	key := runKey{r.key.site, at}
	rec := p.lastRuns[key]
	if rec == nil || int(rec.gen) != gen {
		return false
	}
	r.takeOver(rec)
	delete(p.lastRuns, key)
	return true
}

// oldLen is run.oldCount.
func (r *RunState) oldLen() int { return r.old.Len() }

// oldAt returns the old element i of r, as the parse that recorded it saw it, from the leaf that the
// last read found when it holds it. The pointer is valid until a read in another leaf.
func (r *RunState) oldAt(i int) *runElem {
	if j := i - r.winBase; j >= 0 && j < len(r.win) {
		return &r.win[j]
	}
	r.win, r.winBase, _ = r.old.Window(i)
	return &r.win[i-r.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunState) oldSeek(from, at int) int {
	if i := r.old.FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.old.Len()
}

// oldBar is run.oldBar.
func (r *RunState) oldBar(from, limit int) int { return r.old.FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunState) oldPast(from, limit int) int {
	if i := r.old.FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.old.Len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunState) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	if r.sumN != n || r.sumAt != i {
		r.sumAt, r.sumN, r.sum = i, n, r.old.Range(i, n)
	}
	return &r.sum
}

// runTakeSpan is run.takeSpan: the run takes the old elements old[i:i+n] whole. Neither the old run nor
// its list changes: the record shares the span of parts (runRecord) and the list the span of values
// (runListOf), which K, J and T locate.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, valueShift, gen int) {
	if r.walk {
		p.runSegment(r, i, n, shift, valueShift)
	}
	examined := r.spanSummary(i, n).Examined + shift
	r.taken = max(r.taken, examined)
	if r.scan.add(n, examined) && r.build {
		// The span is a segment of the walk of the scan site.
		r.scan.kids = append(r.scan.kids, p.runListValues(r.oldList, i, n, valueShift)...)
	}
	if flatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.poll()
		}
	}
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *valueimpl.Node) {
	if r.walk && end == start {
		p.SkipEmpty()
	}
	if r.scan.add(1, examined) && r.build {
		r.scan.kids = append(r.scan.kids, v)
	}
	r.addElem(after, runElem{start: start, end: end, from: from, examined: examined, far: far, exp: exp})
}

// addElem adds the new element el to the run r, after the old elements after the edit if after.
func (r *RunState) addElem(after bool, el runElem) {
	if after {
		r.post = append(r.post, el)
	} else {
		r.mid = append(r.mid, el)
	}
}

// runClean is run.clean: the run recovered no error and reached no insertion site. An element that
// reached one depends on the insertions before it and takes the attempts of the limit, both of which a later
// parse has anew, even where it recovered no error: its insertion backtracked, or the site had
// inserted at the position already.
func (p *Parser) runClean(r *RunState) bool {
	return len(p.Recovered) == r.rec0 && p.missingReached() == r.reached0
}

// runReadSeed is run.readSeed: a call of the run read the seed of a growth, directly or by reusing a
// result that depends on one.
func (p *Parser) runReadSeed(r *RunState) bool { return p.seedReads != r.seedReads0 }

// runRecord is run.record: the old elements before K, shared with the old run, then mid, the old
// elements from J to J + T, shared under the shift of the edit, and post; and the list of the run.
func (p *Parser) runRecord(r *RunState) {
	prefix, _ := r.old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, valueimpl.NewParts[runElem, ExpID](r.mid))
	if r.J >= 0 {
		_, rest := r.old.Split(r.J)
		tail, _ := rest.Split(r.T)
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, tail.Shift(r.EditDelta)), valueimpl.NewParts[runElem, ExpID](r.post))
	}
	elems = valueimpl.JoinParts(elems, r.tail)
	rec := &runRecord{gen: p.gen, elems: elems}
	if r.build {
		rec.list = p.runListOf(r)
	}
	r.recorded = true
	p.runs[r.key] = rec
}

// ResumeList returns the list node of the run r of a repetition that builds a list and matched from the
// position start to end (flow.resumeList), takes the run's evaluated values off the stack of kids, and
// keeps r for the next run that starts. A run that its record keeps, or that reused old elements, has
// the chunked list of runListOf, counted as the flat list of its length; any other has the flat list of
// its values.
//
// ResumeList is for generated parsers; not a stable API.
func (p *Parser) ResumeList(r *RunState, start, end int32) *valueimpl.Node {
	var n *valueimpl.Node
	if r.recorded || r.K > 0 || r.T > 0 || r.tail.Len() > 0 {
		n = p.listOfRun(r, start, end)
	} else {
		n = p.NewBranch(ListKind, start, end, p.Kids(r.base))
	}
	p.freeRun(r)
	return n
}

// seedRead counts a read of the seed of a growth, or a reuse of a result that depends on seeds, of
// the growths from gamma[i] on: a run of a seeded repetition in which one happens is not recorded
// (runReadSeed). The engine also logs i for a test; the library needs only the count.
func (p *Parser) seedRead(int) {
	p.seedReads++
	p.readSeed = true
}

// replayRead counts the reuse of the memo entry of m as a read of a seed if its evaluation read one.
// The growth of that seed ended within the evaluation, so the reuse reads the seed of none in progress.
func (p *Parser) replayRead(m *memoSide) {
	if m.readSeed() {
		p.seedRead(len(p.gamma))
	}
}

// runBytes returns the bytes of the run records of a Node parse, as a parse under a memory limit counts
// them: the record, its elements and the slots of its list.
func runBytes(runs map[runKey]*runRecord) uint64 {
	var n uint64
	for _, run := range runs {
		n += uint64(unsafe.Sizeof(runRecord{})) + uint64(run.elems.Len())*uint64(unsafe.Sizeof(runElem{}))
		n += uint64(runListLen(run.list)) * ptrBytes
	}
	return n
}

// ResumeHit reports, in the walk of the run r, a walk of its run site that is the innermost walk in
// progress, whether the walk takes the rest from a record of the position (flow.resumeHit, SkipHit),
// with the minimum of the run or before it; the run then takes the iterations of the rest of the walk
// that the record holds as its last elements, with their starts, ends and values and the input that
// each examined, and ends. It shares them with the record, which splits them off the walk that made
// it: the work is logarithmic in that walk, whatever the number of iterations it takes. From the first
// call on, the spans that the run reuses are segments of the walk.
//
// ResumeHit is for generated parsers; not a stable API.
func (p *Parser) ResumeHit(r *RunState) bool {
	r.walk = true
	if !p.SkipHit() {
		return false
	}
	r.tail, r.tailList = p.docRest()
	if r.build && runListLen(r.tailList) != r.tail.Len() {
		panic("internal error: libgo: a site record has not one value for each iteration")
	}
	if !r.build {
		r.tailList = nil
	}
	// The iterations of the record decide whether the run has its minimum.
	r.Count += p.SkipTaken()
	r.Done = true
	return true
}

// runSegment makes the n old elements of the run r from i, which it takes moved by shift offsets and
// their values by valueShift positions, a segment of the walk of its run site (SkipSegment): the walk
// keeps the span of the old run and of its list whole, with the end, farthest failure and examined
// range of the span, with which it records the rest of the walk from the positions it visited before
// (see "Run Sites" in spec/runtime/parsing.md). The walk goes on after them.
func (p *Parser) runSegment(r *RunState, i, n, shift, valueShift int) {
	if !p.walk().on {
		return
	}
	_, rest := r.old.Split(i)
	span, _ := rest.Split(n)
	var list runList
	if r.build {
		_, lrest := splitRunList(p, r.oldList, i)
		list, _ = splitRunList(p, lrest, n)
		list = p.shiftedList(list, valueShift)
	}
	s := r.spanSummary(i, n)
	p.SkipSegment(span.Shift(shift), list, r.oldAt(i+n-1).end+shift, s.Far+shift, s.Exp, s.From+shift, s.Examined+shift)
}

// ResumeScan is flow.resumeScan, called before each element that the run r of a repetition that is the
// scan site evaluates: the walk of the site begins at the first, and once it has matched scanHotSpan
// characters, at a hot site, it looks for the record of its start. A record that it finds moves the run to
// its end: the run takes the characters that the walk had not matched as elements, with the values of
// the record, and evaluates the next element, whose test fails there as it did when the walk was
// recorded. It returns the number of elements that the run took. The lookup and the elements that the
// run takes count nothing.
//
// ResumeScan is for generated parsers; not a stable API.
func (p *Parser) ResumeScan(r *RunState, site int) int {
	rec, ok := p.resumeScan(&r.scan, site, r.build, r.Min-r.Count)
	if !ok {
		return 0
	}
	p.documentTouch(rec.examined)
	n := rec.count - r.scan.count
	if r.build && rec.kids == nil { // the run stays below its minimum
		p.Pos = rec.end
		r.Count += n
		return n
	}
	p.scanElems(rec.end, func(x, start, end int) {
		r.addElem(r.J >= 0, runElem{start: start, end: end, from: start, examined: rec.examined})
		if r.build {
			p.KidStack = append(p.KidStack, rec.kids[r.scan.count+x])
		}
	})
	r.Count += n
	return n
}
