package libgo

import (
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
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
//
// The elements are a persistent tree of parts, each of which summarizes its elements
// (valueimpl.Parts), so that a resumed run shares the parts it keeps and searches the old run
// without reading it.
type runRecordOf[V any] struct {
	gen   uint32
	elems valueimpl.Parts[runElemOf[V], ExpID]
}

// runElemOf is an element of a recorded run.
type runElemOf[V any] struct {
	start, end     int
	from, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
	v              V
}

// Summarize is the summary of the one element, for the tree of parts (valueimpl.PartElem).
func (e runElemOf[V]) Summarize() valueimpl.PartSummary[ExpID] {
	s := valueimpl.PartSummary[ExpID]{Count: 1, Start: e.start, LastStart: e.start, From: e.from, Examined: e.examined}
	if len(e.exp) > 0 {
		s.Far, s.Exp = e.far, e.exp
	}
	return s
}

// Shifted returns the element with its positions moved by delta, and its value as it is
// (valueimpl.PartElem).
func (e runElemOf[V]) Shifted(delta int) runElemOf[V] {
	e.start += delta
	e.end += delta
	e.from += delta
	e.examined += delta
	e.far += delta
	return e
}

// movedOf is the value of the old element at that moving it past an edit changed (RunStateOf.moved).
type movedOf[V any] struct {
	at int
	v  V
}

type (
	runRecord  = runRecordOf[*sxirvalue.Node]
	runElem    = runElemOf[*sxirvalue.Node]
	trunRecord = runRecordOf[any]
)

// RunStateOf is a run of a repetition in progress in a Document parse, whose elements have values of
// type V. Its exported fields are the fields of the Run record of the Exec IR (exec.RunFields), which
// the printed compositions read and write; the rest is the library's own.
//
// RunStateOf is for generated parsers; not a stable API.
type RunStateOf[V any] struct {
	Min, Max                      int
	Shiftable, Done, Moved        bool
	Prefixed                      bool
	Count                         int
	EditStart, EditEnd, EditDelta int
	// The run is old[:K], then the new elements mid, then old[J:J+T] (the elements after the edit,
	// moved), then the new elements post.
	K, J, T int
	// Pending is the number of elements that a replay queued and handOut has not returned.
	Pending int
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred            int
	ElemStart               int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	key                     runKey
	old                     valueimpl.Parts[runElemOf[V], ExpID] // the run that this one takes over
	mid, post               []runElemOf[V]
	// The elements that a replay queued are old[out:out+Pending]. The elements of old[J:J+T] that the edit
	// moved are the elements of the record after mid, which shares them with old under one shift
	// (recordOf); only the values that moving an element changed are kept apart, in moved, in the order of
	// the elements: moving a node value in place returns the same node, except a node that starts where it
	// ends, which it copies, and a typed value is copied by every move.
	out   int
	moved []movedOf[V]
	// nextMoved is the first entry of moved at or after the element out.
	nextMoved int
	// The leaf of old that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []runElemOf[V]
	winBase int
	// The summary of the span old[sumAt:sumAt+sumN], when sumN > 0: the four reads of a replay share it.
	sumAt, sumN      int
	sum              valueimpl.PartSummary[ExpID]
	rec0, seedReads0 int
	reached0         int // the insertion sites reached at the start (missingState.reached)
}

// RunState is a run of the node library; TRunState one of a typed Document parse.
//
// RunState and TRunState are for generated parsers; not a stable API.
type (
	RunState  = RunStateOf[*sxirvalue.Node]
	TRunState = RunStateOf[any]
)

// ResumeOn reports whether a repetition resumes its run (flow.resumeOn): in a Document parse, outside
// a lookahead.
//
// ResumeOn is for generated parsers; not a stable API.
func (p *Parser) ResumeOn() bool { return p.runs != nil && p.Silent == 0 }

// ResumeStart starts the run of the repetition site at the position, with at least min and at most
// max elements (max -1 for no bound) (flow.resumeStart). shiftable tells whether the values of its
// elements hold no position values.
//
// ResumeStart is for generated parsers; not a stable API.
func (p *Parser) ResumeStart(site, min, max int, shiftable bool) *RunState {
	var r *RunState
	if n := len(p.freeRuns); n > 0 {
		r = p.freeRuns[n-1]
		p.freeRuns = p.freeRuns[:n-1]
	} else {
		r = new(RunState)
	}
	p.runStart(r, site, min, max, shiftable)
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
	clear(r.moved)
	r.win, r.sumN, r.old = nil, 0, valueimpl.Parts[runElemOf[*sxirvalue.Node], ExpID]{}
	p.freeRuns = append(p.freeRuns, r)
}

// runInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) runInit(r *RunState, site, min, max int, shiftable bool) {
	runInitOf(p, r, site, min, max, shiftable)
}

func runInitOf[V any](p *Parser, r *RunStateOf[V], site, min, max int, shiftable bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunStateOf[V]{key: runKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.seedReads,
		reached0: p.missingReached(), mid: r.mid[:0], post: r.post[:0], moved: r.moved[:0]}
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

// oldAt returns the old element i of r, as the parse that recorded it saw it. The element lies in the
// leaf of the old run that the last read found, so that the reads of consecutive elements cost an
// index; the pointer is valid until a read of an element in another leaf, and the caller does not
// change it.
func (r *RunStateOf[V]) oldAt(i int) *runElemOf[V] {
	if j := i - r.winBase; j >= 0 && j < len(r.win) {
		return &r.win[j]
	}
	r.win, r.winBase, _ = r.old.Window(i)
	return &r.win[i-r.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunStateOf[V]) oldSeek(from, at int) int {
	if i := r.old.FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.old.Len()
}

// oldBar is run.oldBar.
func (r *RunStateOf[V]) oldBar(from, limit int) int { return r.old.FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunStateOf[V]) oldPast(from, limit int) int {
	if i := r.old.FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.old.Len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunStateOf[V]) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	if r.sumN != n || r.sumAt != i {
		r.sumAt, r.sumN, r.sum = i, n, r.old.Range(i, n)
	}
	return &r.sum
}

// takeSpanOf is run.takeSpan: it queues the old elements old[i:i+n] of r, moved by shift, their values
// moved by move, which returns the moved value and whether it differs from the value it moved. The old run
// is not changed and the span is not copied: the record shares it under one shift (recordOf), and a value
// that moving changed is kept in moved.
func takeSpanOf[V any](r *RunStateOf[V], i, n, shift int, move func(V) (V, bool)) {
	if r.Pending == 0 {
		r.out = i
	}
	if shift != 0 {
		for x := i; x < i+n; x++ {
			if nv, changed := move(r.oldAt(x).v); changed {
				r.moved = append(r.moved, movedOf[V]{x, nv})
			}
		}
	}
	r.Pending += n
}

// handOut is run.handOut.
func (r *RunStateOf[V]) handOut() V {
	v := r.oldAt(r.out).v
	for r.nextMoved < len(r.moved) && r.moved[r.nextMoved].at < r.out {
		r.nextMoved++
	}
	if j := r.nextMoved; j < len(r.moved) && r.moved[j].at == r.out {
		v = r.moved[j].v
	}
	r.out++
	r.Pending--
	return v
}

// replayPolls observes the context for the elements of a replayed span after the first, which the printed
// replay observed for itself: a span is one step. The reference build takes a step for each reused element.
func (p *Parser) replayPolls(n int) {
	if flatDocumentRuns {
		for i := 1; i < n; i++ {
			p.poll()
		}
	}
}

// runTakeSpan is run.takeSpan: it moves the old elements old[i:i+n] of r, their values made in the
// generation gen, by shift, as documentMove moves the value of a memo entry.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, gen int) {
	p.replayPolls(n)
	takeSpanOf(r, i, n, shift, func(v *sxirvalue.Node) (*sxirvalue.Node, bool) {
		nv := p.moveValue(v, shift, uint32(gen))
		return nv, nv != v
	})
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *sxirvalue.Node) {
	r.add(after, start, end, from, examined, far, exp, v)
}

// add is run.add.
func (r *RunStateOf[V]) add(after bool, start, end, from, examined, far int, exp []ExpID, v V) {
	el := runElemOf[V]{start: start, end: end, from: from, examined: examined, far: far, exp: exp, v: v}
	if after {
		r.post = append(r.post, el)
	} else {
		r.mid = append(r.mid, el)
	}
}

// runClean is run.clean: the run recovered no error, read no seed of a growth, directly or by
// reusing a result that depends on one, and reached no insertion site. An element that reached one
// depends on the insertions before it and takes the attempts of the limit, both of which a later
// parse has anew, even where it recovered no error: its insertion backtracked, or the site had
// inserted at the position already.
func (p *Parser) runClean(r *RunState) bool { return runCleanOf(p, r) }

func runCleanOf[V any](p *Parser, r *RunStateOf[V]) bool {
	return len(p.Recovered) == r.rec0 && p.seedReads == r.seedReads0 && p.missingReached() == r.reached0
}

// runRecord is run.record.
func (p *Parser) runRecord(r *RunState) { p.runs[r.key] = recordOf(r, p.gen) }

// recordOf returns the record of the run r of a parse after gen edits.
// The record is the old elements before K, which it shares with the old run, then mid, the old
// elements after the edit that the run took, and post. The old elements after the edit that the run took it
// shares with the old run too, as one span under the shift of the edit (valueimpl.Parts.Shift), whatever
// the edit's change in length: it copies none, except the elements whose value moving changed
// (RunStateOf.moved).
func recordOf[V any](r *RunStateOf[V], gen uint32) *runRecordOf[V] {
	prefix, _ := r.old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, valueimpl.NewParts[runElemOf[V], ExpID](r.mid))
	if r.J >= 0 {
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, movedTailOf(r)), valueimpl.NewParts[runElemOf[V], ExpID](r.post))
	}
	return &runRecordOf[V]{gen: gen, elems: elems}
}

// movedDense is how many changed values among the elements of a span make a copy of the span cheaper than a
// splice for each: more than one in movedDense. A run of typed values changes every one it moves.
const movedDense = 8

// movedTailOf returns the old elements old[J:J+T] that r took, as the record keeps them: a span of the old
// run under the shift of the edit, with the elements whose value moving changed replaced by the same
// element with the changed value.
func movedTailOf[V any](r *RunStateOf[V]) valueimpl.Parts[runElemOf[V], ExpID] {
	_, rest := r.old.Split(r.J)
	tail, _ := rest.Split(r.T)
	if r.EditDelta != 0 {
		tail = tail.Shift(r.EditDelta)
	}
	if len(r.moved) == 0 {
		return tail
	}
	if len(r.moved)*movedDense > r.T {
		elems := make([]runElemOf[V], 0, r.T)
		for _, el := range tail.All() {
			elems = append(elems, el)
		}
		for _, m := range r.moved {
			elems[m.at-r.J].v = m.v
		}
		return valueimpl.NewParts[runElemOf[V], ExpID](elems)
	}
	// A splice for each, which replaces one element by one: tail[:i], the element, tail[i+1:].
	for _, m := range r.moved {
		i := m.at - r.J
		head, rest := tail.Split(i)
		el, rest := rest.Split(1)
		e := el.At(0)
		e.v = m.v
		tail = valueimpl.JoinParts(valueimpl.JoinParts(head, valueimpl.NewParts[runElemOf[V], ExpID]([]runElemOf[V]{e})), rest)
	}
	return tail
}

// seedRead counts a read of the seed of a growth, or a reuse of a result that depends on seeds, of
// the growths from gamma[i] on: a run in which one happens is not recorded (runClean). The engine
// also logs i for a test; the library needs only the count.
func (p *Parser) seedRead(int) { p.seedReads++ }

// runBytes returns the bytes of the run records runs, as a parse under a memory limit counts them.
func runBytes[V any](runs map[runKey]*runRecordOf[V]) uint64 {
	var n uint64
	for _, run := range runs {
		n += uint64(unsafe.Sizeof(runRecordOf[V]{})) + uint64(run.elems.Len())*uint64(unsafe.Sizeof(runElemOf[V]{}))
	}
	return n
}
