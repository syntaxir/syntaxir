package libgo

import (
	"slices"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Resuming repetitions in a Document, as the engine does (spec/runtime/documents.md, "Reuse Model").
//
// A Document parse records the run of each repetition that may resume (flow.resumeStart): for each
// element, its positions, the input it examined, its expectations and its value. When the repetition
// runs again, the printed compositions of the runs (call_exec.go, from internal/ir/code/exec/compose)
// decide which recorded elements it reuses, as they decide it for the engine, so that both reuse the
// same elements and count the same units. A recorded value of a Node parse is nil or a node of the
// value model, whose kinds are the string, tuple, list and error nodes of the grammar and the struct,
// tuple, list and basic values that an action builds (such as an int or a bool), so every recorded
// value can move. A typed Document parse records the values of the typed library, which move by copy
// (typed_document_runs.go).

// runKey is a repetition site and the position of a run of it.
type runKey struct{ site, start int }

// runRecordOf is a run of a repetition in the parse of the generation gen, whose elements have values
// of type V: nodes in the node library (runRecord), values of the typed library in a typed Document
// parse (trunRecord).
type runRecordOf[V any] struct {
	gen   uint32
	elems []runElemOf[V]
}

// runElemOf is an element of a recorded run.
type runElemOf[V any] struct {
	start, end     int
	from, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
	v              V
}

type (
	runRecord  = runRecordOf[*valueimpl.Node]
	runElem    = runElemOf[*valueimpl.Node]
	trunRecord = runRecordOf[any]
)

// RunStateOf is a run of a repetition in progress in a Document parse, whose elements have values of
// type V. Its exported fields are the fields of the Run record of the Exec IR (exec.RunFields), which
// the printed compositions read and write; the rest is the library's own.
//
// RunStateOf is for generated parsers; not a stable API.
type RunStateOf[V any] struct {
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
	old                     []runElemOf[V] // the run that this one takes over, updated in place
	mid, post               []runElemOf[V]
	rec0, seedReads0        int
	reached0                int // the insertion sites reached at the start (missingState.reached)
}

// RunState is a run of the node library; TRunState one of a typed Document parse.
//
// RunState and TRunState are for generated parsers; not a stable API.
type (
	RunState  = RunStateOf[*valueimpl.Node]
	TRunState = RunStateOf[any]
)

// ResumeOn reports whether a repetition resumes its run (flow.resumeOn): in a Document parse, outside
// a lookahead.
//
// ResumeOn is for generated parsers; not a stable API.
func (p *Parser) ResumeOn() bool { return p.runs != nil && p.Silent == 0 }

// ResumeStart starts the run of the repetition site at the position, with at least min and at most
// max elements (max -1 for no bound) (flow.resumeStart). shiftable tells whether the values of its
// elements hold no position values, and seeded whether an element may read the current result of a
// growth of left recursion that is open where the element starts.
//
// ResumeStart is for generated parsers; not a stable API.
func (p *Parser) ResumeStart(site, min, max int, shiftable, seeded bool) *RunState {
	var r *RunState
	if n := len(p.freeRuns); n > 0 {
		r = p.freeRuns[n-1]
		p.freeRuns = p.freeRuns[:n-1]
	} else {
		r = new(RunState)
	}
	p.runStart(r, site, min, max, shiftable, seeded)
	return r
}

// ResumeFinish records the run r of a repetition that matched (flow.resumeFinish), and keeps r for the
// next run that starts.
//
// ResumeFinish is for generated parsers; not a stable API.
func (p *Parser) ResumeFinish(r *RunState) {
	p.runFinish(r)
	clear(r.mid)
	clear(r.post)
	r.old = nil
	p.freeRuns = append(p.freeRuns, r)
}

// runInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) runInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	runInitOf(p, r, site, min, max, shiftable, seeded)
}

func runInitOf[V any](p *Parser, r *RunStateOf[V], site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunStateOf[V]{key: runKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.seedReads,
		reached0: p.missingReached(), mid: r.mid[:0], post: r.post[:0]}
}

// runTakeHere is run.takeHere.
func (p *Parser) runTakeHere(r *RunState) bool { return takeHere(p.runs, r) }

// takeHere is run.takeHere on the records runs of this parse.
func takeHere[V any](runs map[runKey]*runRecordOf[V], r *RunStateOf[V]) bool {
	rec := runs[r.key]
	if rec == nil {
		return false
	}
	r.old = rec.elems
	return true
}

// runTakeLast is run.takeLast.
func (p *Parser) runTakeLast(r *RunState, at, gen int) bool { return takeLast(p.lastRuns, r, at, gen) }

// takeLast is run.takeLast on the records last of the parse before.
func takeLast[V any](last map[runKey]*runRecordOf[V], r *RunStateOf[V], at, gen int) bool {
	key := runKey{r.key.site, at}
	rec := last[key]
	if rec == nil || int(rec.gen) != gen {
		return false
	}
	r.old = rec.elems
	delete(last, key)
	return true
}

// runTake is run.take: it places the old element i of r, which the edits since the generation gen
// moved by shift offsets, at its position, and its value under valueShift positions, as
// documentMove places the value of a memo entry.
func (p *Parser) runTake(r *RunState, i, shift, valueShift, gen int) *valueimpl.Node {
	el := &r.old[i]
	if valueShift != 0 && el.v != nil {
		el.v = p.placeStep(el.v, int32(valueShift))
	}
	if shift != 0 {
		el.shift(shift)
	}
	return el.v
}

// shift moves the positions of the element by shift.
func (el *runElemOf[V]) shift(shift int) {
	el.start += shift
	el.end += shift
	el.from += shift
	el.examined += shift
	el.far += shift
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *valueimpl.Node) {
	r.add(p, after, start, end, from, examined, far, exp, v)
}

// add is run.add. A list of new elements that grows charges its new capacity to p: the list it
// leaves is not returned, and a run kept for the next one keeps its lists.
func (r *RunStateOf[V]) add(p *Parser, after bool, start, end, from, examined, far int, exp []ExpID, v V) {
	el := runElemOf[V]{start: start, end: end, from: from, examined: examined, far: far, exp: exp, v: v}
	l := &r.mid
	if after {
		l = &r.post
	}
	c := cap(*l)
	*l = append(*l, el)
	if cap(*l) != c {
		p.runBytes += uint64(cap(*l)) * uint64(unsafe.Sizeof(el))
	}
}

// runClean is run.clean: the run recovered no error and reached no insertion site. An element that
// reached one depends on the insertions before it and takes the attempts of the limit, both of which a later
// parse has anew, even where it recovered no error: its insertion backtracked, or the site had
// inserted at the position already. One that reached a site in a lookahead or the skip of an Operators
// Rule depends on them too: it may have grown a leader without insertion, and inside a growth of that
// leader the call reads the growth instead.
func (p *Parser) runClean(r *RunState) bool { return runCleanOf(p, r) }

func runCleanOf[V any](p *Parser, r *RunStateOf[V]) bool {
	return len(p.Recovered) == r.rec0 && p.missingReached() == r.reached0
}

// runReadSeed is run.readSeed: a call of the run read the seed of a growth, directly or by reusing a
// result that depends on one.
func (p *Parser) runReadSeed(r *RunState) bool { return runReadSeedOf(p, r) }

func runReadSeedOf[V any](p *Parser, r *RunStateOf[V]) bool { return p.seedReads != r.seedReads0 }

// runRecord is run.record.
func (p *Parser) runRecord(r *RunState) { recordRun(p, p.runs, r) }

// recordRun records the run r of the parse p in runs (run.record). It charges the record, its entry
// in the map when the key is new, and its elements when they do not fit in the old run's list, which
// it then updates in place.
func recordRun[V any](p *Parser, runs map[runKey]*runRecordOf[V], r *RunStateOf[V]) {
	elems, fresh := recordElems(r.old, r.mid, r.post, r.K, r.J, r.T)
	n := len(runs)
	runs[r.key] = &runRecordOf[V]{gen: p.gen, elems: elems}
	p.runBytes += uint64(unsafe.Sizeof(runRecordOf[V]{}))
	if len(runs) != n {
		p.runBytes += runEntryBytes
	}
	if fresh {
		p.runBytes += uint64(cap(elems)) * uint64(unsafe.Sizeof(runElemOf[V]{}))
	}
}

// recordElems returns the elements of a run that takes over old: old[:k] and mid, and, when j is not
// negative, old[j:j+t] and post after them. It builds them in old's list when they fit there, and
// otherwise in a new list, which it reports as fresh. The new list holds at least a quarter more than
// old's, so that a run that gains an element at each parse of a Document is not copied whole at each
// one.
func recordElems[E any](old, mid, post []E, k, j, t int) (elems []E, fresh bool) {
	n := k + len(mid)
	if j >= 0 {
		n += t + len(post)
	}
	if n > cap(old) {
		elems = append(make([]E, 0, max(n, cap(old)+cap(old)/4)), old[:k]...)
		elems = append(elems, mid...)
		if j >= 0 {
			elems = append(append(elems, old[j:j+t]...), post...)
		}
		return elems, true
	}
	if j < 0 {
		return append(old[:k], mid...), false
	}
	return append(slices.Replace(old[:j+t], k, j, mid...), post...), false
}

// runEntryBytes is the bytes of the entry of a record in a map of runs: its key and pointer.
const runEntryBytes = uint64(unsafe.Sizeof(runKey{})) + ptrBytes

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

// runBytes returns the bytes of the run records runs, as a parse under a memory limit counts them:
// each record, its entry in the map and its list of elements by capacity.
func runBytes[V any](runs map[runKey]*runRecordOf[V]) uint64 {
	var n uint64
	for _, run := range runs {
		n += uint64(unsafe.Sizeof(runRecordOf[V]{})) + runEntryBytes + uint64(cap(run.elems))*uint64(unsafe.Sizeof(runElemOf[V]{}))
	}
	return n
}
