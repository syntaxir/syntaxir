package libgo

import (
	"slices"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Resuming repetitions in a Document, as the engine does (spec/runtime/documents.md, "Reuse Model").
//
// A Document parse records the run of each repetition that may resume (flow.resumeStart): for each
// element, its positions, the input it examined and its expectations, and the list of their values.
// When the repetition runs again, the printed compositions of the runs (call_exec.go, from
// internal/ir/code/exec/compose) decide which recorded elements it reuses, as they decide it for the
// engine, so that both reuse the same elements and count the same units. A run puts its elements in the leaves of a
// tree of parts that summarize them (runSpans) as it evaluates them, so that neither its end nor the run that
// takes its record over takes a step for each. That run takes each span of them whole (ResumeTake): its own
// record shares the span under one
// shift of the edit in offsets, and its list shares the span of values under one shift in positions
// (ResumeList). A recorded value is nil or a node of the
// value model, whose kinds are the string, tuple, list and error nodes of the grammar and the struct,
// tuple, list and basic values that an action builds (such as an int or a bool), so every recorded
// value can move.

// runKey is a repetition site and the position of a run of it.
type runKey struct{ site, start int }

// runRecord is a run of a repetition in the parse of the generation gen. It holds its elements in spans, with
// the list of their values when the run built one (RunState.build). A run that reused no element and whose
// elements one leaf of the tree holds has them in elems instead, and their values in vals, the elements of
// the list node, until a run that takes the record over searches it (taken).
type runRecord struct {
	gen   uint32
	elems []runElem
	vals  []*valueimpl.Node // not to be written: the list node holds it too
	spans *runSpans
}

// runSpans is the elements of a recorded run in the form whose spans a run takes whole. list is the list of
// their values when the run built one, and nil otherwise.
type runSpans struct {
	parts runParts
	list  runList
}

// taken returns the elements of the record in the form that a run which took it over searches. A record that
// holds them in elems, a leaf at most, gets that form at the first call and keeps it, so that no other search
// makes it again. It keeps the form before anything can stop the parse, so that a record that outlived an
// interruption would have it too.
func (rec *runRecord) taken() *runSpans {
	if rec.spans == nil {
		rec.spans = &runSpans{parts: valueimpl.NewParts[runElem, ExpID](rec.elems), list: newRunList(rec.vals)}
		rec.elems, rec.vals = nil, nil
	}
	return rec.spans
}

// setValues gives the record of a run that reused no element the values vals of its elements, the elements of
// the list node.
func (rec *runRecord) setValues(vals []*valueimpl.Node) {
	if rec.spans != nil {
		rec.spans.list = newRunList(vals)
	} else {
		rec.vals = vals
	}
}

// len returns the number of elements of the record.
func (rec *runRecord) len() int {
	if rec.spans != nil {
		return rec.spans.parts.Len()
	}
	return len(rec.elems)
}

// listLen returns the number of values of the record, 0 when its run built no list.
func (rec *runRecord) listLen() int {
	if rec.spans != nil {
		return runListLen(rec.spans.list)
	}
	return len(rec.vals)
}

// runParts is the elements of a recorded run: a persistent tree of parts, each of which summarizes its
// elements (valueimpl.Parts).
type runParts = valueimpl.Parts[runElem, ExpID]

// runElem is an element of a recorded run; its value is in the list of the record.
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

// SummarizeAll is the summary of elems, as Summarize gives it for each (valueimpl.PartElem).
func (runElem) SummarizeAll(elems []runElem) valueimpl.PartSummary[ExpID] {
	first, last := &elems[0], &elems[len(elems)-1]
	s := valueimpl.PartSummary[ExpID]{Count: len(elems), Start: first.start, LastStart: last.start, From: first.from, Examined: first.examined}
	for i := range elems {
		e := &elems[i]
		s.From, s.Examined = min(s.From, e.from), max(s.Examined, e.examined)
		if len(e.exp) > 0 && (len(s.Exp) == 0 || e.far >= s.Far) {
			s.AddExp(e.far, e.exp)
		}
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

// RunState is a run of a repetition in progress in a Document parse. Its exported fields are the fields
// of the Run record of the Exec IR (exec.RunFields), which the printed compositions read and write; the
// rest is the library's own.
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
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred            int
	ElemStart               int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	key                     runKey
	mid, post               valueimpl.PartsBuilder[runElem, ExpID]
	// build tells that the repetition builds a list: the values of the elements that it evaluates are on
	// the stack of kids from base on.
	build bool
	base  int
	// old is what the run keeps of the run that it takes over, and nil when it takes none over, as every run
	// of a first parse. spare keeps its storage for the next run.
	old, spare *runOld
	// rec is the record of the run once it has one. list is the list of the run's values once runListOf made
	// it, which the record shares.
	rec              *runRecord
	list             runList
	listMade         bool
	rec0, seedReads0 int
	reached0         int // the insertion sites reached at the start (missingState.reached)
}

// runOld is the part of a run's state that belongs to the old run that it took over (runTakeHere,
// runTakeLast).
type runOld struct {
	// rec is the record of the run that this one takes over.
	rec *runRecord
	// The leaf of its parts that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []runElem
	winBase int
	// The summary of the span parts[sumAt:sumAt+sumN], when sumN > 0: the reads of a replay share it.
	sumAt, sumN int
	sum         valueimpl.PartSummary[ExpID]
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

// ResumeFinish records the run r of a repetition that matched (flow.resumeFinish). A run that builds no
// list is kept for the next run that starts; one that builds a list is kept once ResumeList made it.
//
// ResumeFinish is for generated parsers; not a stable API.
func (p *Parser) ResumeFinish(r *RunState) {
	p.runFinish(r)
	if !r.build {
		p.freeRun(r)
	}
}

// freeRun keeps the run r for the next run that starts, with the capacity of its lists of new
// elements, and lets go of what it refers to. The next run sets every field (runInit).
func (p *Parser) freeRun(r *RunState) {
	clear(r.mid.Last)
	r.mid.Reset()
	if len(r.post.Last) > 0 {
		clear(r.post.Last)
	}
	r.post.Reset()
	if r.old != nil {
		*r.old = runOld{}
		r.old, r.spare = nil, r.old
	}
	r.rec, r.list = nil, nil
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
	if r.old == nil {
		return 0, false // no old run supplies an element
	}
	n := p.runTake(r)
	return n, n > 0
}

// runInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements, which hold none: r is new or was given back by freeRun.
func (p *Parser) runInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{key: runKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.seedReads,
		reached0: p.missingReached(), mid: r.mid, post: r.post, spare: r.spare, base: len(p.KidStack)}
}

// takeOver makes the record rec the old run of r.
func (r *RunState) takeOver(rec *runRecord) {
	if r.old = r.spare; r.old == nil {
		r.old = new(runOld)
	}
	*r.old = runOld{rec: rec}
}

// oldParts returns the elements of the old run of r.
func (r *RunState) oldParts() runParts { return r.old.rec.taken().parts }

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
func (r *RunState) oldLen() int {
	if r.old == nil {
		return 0
	}
	return r.old.rec.len()
}

// oldAt returns the old element i of r, as the parse that recorded it saw it, from the leaf that the
// last read found when it holds it. The pointer is valid until a read in another leaf.
func (r *RunState) oldAt(i int) *runElem {
	o := r.old
	if j := i - o.winBase; j >= 0 && j < len(o.win) {
		return &o.win[j]
	}
	o.win, o.winBase, _ = r.oldParts().Window(i)
	return &o.win[i-o.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunState) oldSeek(from, at int) int {
	if i := r.oldParts().FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.old.rec.len()
}

// oldBar is run.oldBar.
func (r *RunState) oldBar(from, limit int) int { return r.oldParts().FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunState) oldPast(from, limit int) int {
	if i := r.oldParts().FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.old.rec.len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunState) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	o := r.old
	if o.sumN != n || o.sumAt != i {
		o.sumAt, o.sumN, o.sum = i, n, r.oldParts().Range(i, n)
	}
	return &o.sum
}

// runTakeSpan is run.takeSpan: the run takes the old elements old[i:i+n] whole. Neither the old run nor
// its list changes: the record shares the span of parts (runRecord) and the list the span of values
// (runListOf), which K, J and T locate.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, valueShift, gen int) {
	if flatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.poll()
		}
	}
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, _ *valueimpl.Node) {
	to := &r.mid
	if after {
		to = &r.post
	}
	if p.countsMemory() {
		p.runBytes += runElemBytes
	}
	if len(to.Last) == valueimpl.PartsFull {
		to.Cut()
	}
	to.Last = append(to.Last, runElem{start: start, end: end, from: from, examined: examined, far: far, exp: exp})
}

// runClean is run.clean: the run recovered no error and reached no insertion site. An element that
// reached one depends on the insertions before it and takes the attempts of the limit, both of which a later
// parse has anew, even where it recovered no error: its insertion backtracked, or the site had
// inserted at the position already. One that reached a site in a lookahead or the skip of an Operators
// Rule depends on them too: it may have grown a leader without insertion, and inside a growth of that
// leader the call reads the growth instead.
func (p *Parser) runClean(r *RunState) bool {
	return len(p.Recovered) == r.rec0 && p.missingReached() == r.reached0
}

// runReadSeed is run.readSeed: a call of the run read the seed of a growth, directly or by reusing a
// result that depends on one.
func (p *Parser) runReadSeed(r *RunState) bool { return p.seedReads != r.seedReads0 }

// reuses reports whether the run r took elements of the old run.
func (r *RunState) reuses() bool { return r.K > 0 || r.T > 0 }

// chargeRun counts, for the memory limit, the record that the run stores at key: the record, and its entry in
// the map when the key has none. Its elements are counted where the run evaluated them (runAdd), and those
// that it takes over from an old record were counted with that record, which the new one replaces: an old
// record is taken at the key at which the run stores its own (runTakeHere), or is removed from the runs of
// the parse before (runTakeLast). So no record stays beside one that took its elements, and what is counted
// at the start and what the parse adds come to at least what the Document retains after it (runBytes). The
// slots of the list of a record are counted where its list node is counted.
func (p *Parser) chargeRun(key runKey) {
	n := runRecordBytes
	if p.runs[key] == nil {
		n += runEntryBytes
	}
	p.runBytes += n
}

// The bytes that a record of a run takes: the record, its entry in a map of runs, and an element.
const (
	runRecordBytes = uint64(unsafe.Sizeof(runRecord{}))
	runEntryBytes  = uint64(unsafe.Sizeof(runKey{})) + ptrBytes
	runElemBytes   = uint64(unsafe.Sizeof(runElem{}))
)

// runRecord is run.record: the old elements before K, shared with the old run, then mid, the old
// elements from J to J + T, shared under the shift of the edit, and post; and the list of the run. The
// record of a run that reused none has its evaluated elements alone, and ResumeList gives it their values.
func (p *Parser) runRecord(r *RunState) {
	if p.countsMemory() {
		p.chargeRun(r.key)
	}
	rec := &runRecord{gen: p.gen}
	if r.reuses() {
		rec.spans = p.runSplice(r)
	} else if elems, ok := r.mid.Leaf(); ok {
		rec.elems = slices.Clone(elems)
	} else {
		rec.spans = &runSpans{parts: r.mid.Finish()}
	}
	r.rec = rec
	p.runs[r.key] = rec
}

// runSplice returns the elements and the list of the run r, which reused elements. It shares the spans of the old
// run, and is apart from runRecord so that a short run, which reuses none, does not pay for its frame.
func (p *Parser) runSplice(r *RunState) *runSpans {
	old := r.oldParts()
	s := new(runSpans)
	if mid, ok := r.mid.Leaf(); ok {
		s.parts = old.Before(r.K, mid)
	} else {
		s.parts = valueimpl.JoinParts(old.Before(r.K, nil), r.mid.Finish())
	}
	if r.J >= 0 {
		tail := old.From(r.J).Before(r.T, nil)
		s.parts = valueimpl.JoinParts(valueimpl.JoinParts(s.parts, tail.Shift(r.EditDelta)), r.post.Finish())
	}
	if r.build {
		s.list = p.runListOf(r)
	}
	return s
}

// ResumeList returns the list node of the run r of a repetition that builds a list and matched from the
// position start to end (flow.resumeList), takes the run's evaluated values off the stack of kids, and
// keeps r for the next run that starts. A run that reused old elements has the chunked list of runListOf,
// counted as the flat list of its length; any other has the flat list of its values, which its record shares
// or, when it holds its elements in spans, copies (setValues). flags is FlagOwn for the value of a rule or
// operand line, and 0 otherwise, as for NewBranch.
//
// ResumeList is for generated parsers; not a stable API.
func (p *Parser) ResumeList(r *RunState, start, end int32, flags valueimpl.Flags) *valueimpl.Node {
	var n *valueimpl.Node
	if r.reuses() {
		n = p.listOfRun(r, start, end, flags)
	} else {
		vals := p.Kids(r.base)
		if r.rec != nil {
			r.rec.setValues(vals)
		}
		n = p.NewBranch(ListKind, start, end, vals, flags)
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

// replayRead counts the reuse of a memo entry as a read of a seed if read, which says that its
// evaluation read one (memoHit.readSeed). The growth of that seed ended within the evaluation, so the
// reuse reads the seed of none in progress.
func (p *Parser) replayRead(read bool) {
	if read {
		p.seedRead(len(p.gamma))
	}
}

// runBytes returns the bytes of the run records runs, as a parse under a memory limit counts them: each
// record, its entry in the map, its elements and the slots of its list, whatever of them records share.
func runBytes(runs map[runKey]*runRecord) uint64 {
	var n uint64
	for _, run := range runs {
		n += runRecordBytes + runEntryBytes + uint64(run.len())*runElemBytes
		n += uint64(run.listLen()) * ptrBytes
	}
	return n
}
