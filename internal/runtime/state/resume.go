package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Resuming repetitions in a Document.
//
// A Document reparse evaluates again the rules whose results span the edit, and a long repetition
// in one of them (the lines of a file, the statements of a block) ran again element by element:
// every element but the edited one was a memo hit, but a hit per element is still work in
// proportion to the length of the repetition. During Document parses, such a repetition records
// its run: for each element, its positions, the input range it examined, its value and the
// expectations it recorded. When the repetition runs again after one edit, at the same position
// or the one the edit moved it to, it reuses the elements that examined only input before the edit
// as they are, and parses from there; once an element ends where an old element after the edit
// began (moved by the edit), it reuses the rest of the old run too, moving the nodes of their
// values (moveValue). The result,
// the expectations and the examined range are those of running every element.
//
// An element's result must depend only on the input it examined, as for a memo result: repetitions
// whose elements have predicates or call rules that read variables are not resumed, nor is a run
// that recovered errors, reached a #missing insertion site (reachedInsertionIn) or read the seed of
// a growing left recursion, even of a growth that started and ended within the run (readSeedIn).
// Elements are moved past an edit only if their values contain no position values.

// RunSite is a repetition that can be resumed (compiler.repeat, and compiler.projectRepeat for a
// projected one).
type RunSite struct {
	Id              int
	M               Matcher
	Scope           *program.Scope
	OwnScope, Build bool
	Min, Max        int
	Shiftable       bool // the elements' values contain no position values
	// Value makes an element's value from the value of the element expression.
	Value func(p *Parser, v *value.Node, start int) *value.Node
	// Projected marks a projected repetition: its elements, in their own scope of Frame slots,
	// share one frame, cleared for each element, and an element's value is that of the capture in
	// the slot Field; Value and Scope are not used.
	Projected bool
	Frame     int
	Field     int
}

type RunKey struct{ Site, start int }

// RunRecord is a run of a repetition in the parse of the generation gen.
type RunRecord struct {
	gen   uint32
	Elems RunParts
	// List is the list of the values of Elems, in order, when the engine's ResumeRepeat recorded the run
	// of a repetition that builds a list (RunSite.Build); a run that another loop recorded has none. A
	// resumed run takes the spans of the old run's values from it whole, and its own list shares them.
	List *valueimpl.Chunked[value.Node]
}

// RunParts is the elements of a recorded run: a persistent tree of parts, each of which summarizes
// its elements (valueimpl.Parts), so that a resumed run shares the parts it keeps and searches the
// old run without reading it.
type RunParts = valueimpl.Parts[RunElem, ExpID]

// NewRunParts returns the elements elems as a tree of parts.
func NewRunParts(elems []RunElem) RunParts { return valueimpl.NewParts[RunElem, ExpID](elems) }

type RunElem struct {
	Start, end     int
	From, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
	V              *value.Node
}

// Summarize is the summary of the one element, for the tree of parts (valueimpl.PartElem).
func (e RunElem) Summarize() valueimpl.PartSummary[ExpID] {
	s := valueimpl.PartSummary[ExpID]{Count: 1, Start: e.Start, LastStart: e.Start, From: e.From, Examined: e.examined}
	if len(e.exp) > 0 {
		s.Far, s.Exp = e.far, e.exp
	}
	return s
}

// Shifted returns the element with its positions moved by delta, and its value as it is
// (valueimpl.PartElem).
func (e RunElem) Shifted(delta int) RunElem {
	e.Start += delta
	e.end += delta
	e.From += delta
	e.examined += delta
	e.far += delta
	return e
}

// RunState is a run of a repetition in progress in a Document parse (ResumeRepeat, and the REPEAT
// instruction of the VMs). The printed compositions of the runs (run_exec.go, from
// internal/ir/code/exec/compose) read and write its exported fields, which are the fields of the
// Run record of the Exec IR (exec.RunFields); the rest is the engine's own.
type RunState struct {
	Min, Max                      int
	Shiftable, Done, Moved        bool
	Prefixed                      bool
	Count                         int
	EditStart, EditEnd, EditDelta int
	// The run is Old[:K], then the new elements Mid, then Old[J:J+T] (the elements after the edit,
	// moved), then the new elements Post.
	K, J, T int
	// Pending is the number of elements that a replay queued and handOut has not returned.
	Pending int
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred            int
	ElemStart               int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	Key                     RunKey
	// list is the list of this run's values, which ResumeRepeat sets before it finishes the run.
	list      *valueimpl.Chunked[value.Node]
	Mid, Post []RunElem
	// old is what the run keeps of the run that it takes over; it is nil until the run takes one over, so
	// that a run with no old run, such as every run of a first parse, is no larger than it needs to be.
	old              *runOld
	rec0, seedReads0 int
	reached0         int // the insertion sites reached at the start (MissingTokenState.Reached)
	gamma0, log0     int // for RunOpenGrowthsOnly: the growths open and the reads logged at the start
}

// runOld is the part of a run's state that belongs to the old run that it took over (runTakeHere,
// runTakeLast).
type runOld struct {
	// Parts is the run that this one takes over, and List the list of its values, or nil when it has none
	// (RunRecord.List).
	Parts RunParts
	List  *valueimpl.Chunked[value.Node]
	// The elements that a replay queued are Parts[out:out+Pending]. The elements of Parts[J:J+T] that the
	// edit moved are the elements of the record after Mid, which shares them with Parts under one shift
	// (runRecord); only the values that moving an element changed are kept apart, in moved, in the order of
	// the elements: moving a value in place returns the same node, except a node that starts where it ends,
	// which it copies (moveValue).
	out   int
	moved []movedValue
	// nextMoved is the first entry of moved at or after the element out.
	nextMoved int
	// The leaf of Parts that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []RunElem
	winBase int
	// The summary of the span Parts[sumAt:sumAt+sumN], when sumN > 0: the four reads of a replay share it.
	sumAt, sumN int
	sum         valueimpl.PartSummary[ExpID]
}

// movedValue is the value of the old element at that moving it past an edit changed (runOld.moved).
type movedValue struct {
	at int
	v  *value.Node
}

// OldLen is the number of elements of the old run that r took over, 0 if it has none (run.oldCount).
func (r *RunState) OldLen() int {
	if r.old == nil {
		return 0
	}
	return r.old.Parts.Len()
}

// oldParts returns the old run that r took over, empty if it has none.
func (r *RunState) oldParts() RunParts {
	if r.old == nil {
		return RunParts{}
	}
	return r.old.Parts
}

// takeOver makes the record rec the old run of r.
func (r *RunState) takeOver(rec *RunRecord) {
	if r.old == nil {
		r.old = new(runOld)
	}
	r.old.Parts, r.old.List = rec.Elems, rec.List
}

// RunInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) RunInit(r *RunState, site, min, max int, shiftable bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{Key: RunKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.SeedReads,
		gamma0: len(p.gamma), log0: len(p.seedReadLog), Mid: r.Mid[:0], Post: r.Post[:0], old: r.old}
	if r.old != nil {
		*r.old = runOld{moved: r.old.moved[:0]}
	}
	if p.Missing != nil {
		r.reached0 = p.Missing.Reached
	}
}

// runTakeHere is run.takeHere.
func (p *Parser) runTakeHere(r *RunState) bool {
	rec := p.Runs[r.Key]
	if rec == nil {
		return false
	}
	r.takeOver(rec)
	return true
}

// runTakeLast is run.takeLast.
func (p *Parser) runTakeLast(r *RunState, at, gen int) bool {
	key := RunKey{r.Key.Site, at}
	rec := p.LastRuns[key]
	if rec == nil || int(rec.gen) != gen {
		return false
	}
	r.takeOver(rec)
	delete(p.LastRuns, key)
	return true
}

// oldAt returns the old element i of r, as the parse that recorded it saw it. The element lies in the
// leaf of the old run that the last read found, so that the reads of consecutive elements cost an
// index; the pointer is valid until a read of an element in another leaf, and the caller does not
// change it.
func (r *RunState) oldAt(i int) *RunElem {
	o := r.old
	if j := i - o.winBase; j >= 0 && j < len(o.win) {
		return &o.win[j]
	}
	o.win, o.winBase, _ = o.Parts.Window(i)
	return &o.win[i-o.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunState) oldSeek(from, at int) int {
	if i := r.old.Parts.FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.old.Parts.Len()
}

// oldBar is run.oldBar.
func (r *RunState) oldBar(from, limit int) int { return r.old.Parts.FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunState) oldPast(from, limit int) int {
	if i := r.old.Parts.FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.old.Parts.Len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunState) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	o := r.old
	if o.sumN != n || o.sumAt != i {
		o.sumAt, o.sumN, o.sum = i, n, o.Parts.Range(i, n)
	}
	return &o.sum
}

// runTakeSpan is run.takeSpan: it queues the old elements Old[i:i+n] of r, moved by shift, their values
// made in the generation gen. The old run is not changed, and the span is not copied: the record that the
// run makes shares it under one shift (runRecord), and the list of the run joins the span of the old list
// (takeQueued). A value that moving it changed is kept in moved.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, gen int) {
	if FlatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.Poll()
		}
	}
	o := r.old
	if r.Pending == 0 {
		o.out = i
	}
	if shift != 0 {
		for x := i; x < i+n; x++ {
			v := r.oldAt(x).V
			if nv := p.moveValue(v, shift, uint32(gen)); nv != v {
				o.moved = append(o.moved, movedValue{x, nv})
			}
		}
	}
	r.Pending += n
}

// movedFrom returns the index in moved of the first changed value at an element from index at on.
func (o *runOld) movedFrom(at int) int {
	for o.nextMoved < len(o.moved) && o.moved[o.nextMoved].at < at {
		o.nextMoved++
	}
	return o.nextMoved
}

// handOut is run.handOut.
func (r *RunState) handOut() *value.Node {
	o := r.old
	v := r.oldAt(o.out).V
	if j := o.movedFrom(o.out); j < len(o.moved) && o.moved[j].at == o.out {
		v = o.moved[j].v
	}
	o.out++
	r.Pending--
	return v
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *value.Node) {
	el := RunElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp, V: v}
	if after {
		r.Post = append(r.Post, el)
	} else {
		r.Mid = append(r.Mid, el)
	}
}

// runClean is run.clean.
func (p *Parser) runClean(r *RunState) bool {
	return len(p.Recovered) == r.rec0 && !p.readSeedIn(r) && !p.reachedInsertionIn(r)
}

// RunIgnoresInsertions records a run whose elements reached an insertion site (Tuning.RunMut).
const RunIgnoresInsertions = 2

// reachedInsertionIn reports whether an element of the run r reached an insertion site or replayed
// an insertion. Such an element depends on the insertions before it and takes the attempts of the
// limit, both of which a later parse has anew, even where it recovered no error: its insertion
// backtracked, or the site had inserted at the position already.
func (p *Parser) reachedInsertionIn(r *RunState) bool {
	return p.Missing != nil && p.Missing.Reached != r.reached0 && p.tune.RunMut != RunIgnoresInsertions
}

// runRecord is run.record: the record is the old elements before K, which it shares with the old
// run, then Mid, the old elements after the edit that the run took, and Post. The old elements after
// the edit that the run took it shares with the old run too, as one span under the shift of the edit
// (valueimpl.Parts.Shift), whatever the edit's change in length: it copies none, except the elements whose
// value moving changed (runOld.moved).
func (p *Parser) runRecord(r *RunState) {
	old := r.oldParts()
	prefix, _ := old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, NewRunParts(r.Mid))
	if r.J >= 0 {
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, r.movedTail()), NewRunParts(r.Post))
	}
	p.Runs[r.Key] = &RunRecord{gen: p.Gen, Elems: elems, List: r.list}
}

// movedDense is how many changed values among the elements of a span make a copy of the span cheaper than
// a splice for each: more than one in movedDense. A run of typed values changes every one it moves.
const movedDense = 8

// movedTail returns the old elements Parts[J:J+T] that r took, as the record keeps them: a span of the old
// run under the shift of the edit, with the elements whose value moving changed replaced by the same element
// with the changed value.
func (r *RunState) movedTail() RunParts {
	o := r.old
	_, rest := o.Parts.Split(r.J)
	tail, _ := rest.Split(r.T)
	if r.EditDelta != 0 {
		tail = tail.Shift(r.EditDelta)
	}
	changed := o.moved
	if len(changed) == 0 {
		return tail
	}
	if len(changed)*movedDense > r.T {
		elems := make([]RunElem, 0, r.T)
		for _, el := range tail.All() {
			elems = append(elems, el)
		}
		for _, m := range changed {
			elems[m.at-r.J].V = m.v
		}
		return NewRunParts(elems)
	}
	// A splice for each, which replaces one element by one: tail[:i], the element, tail[i+1:].
	for k := range changed {
		i := changed[k].at - r.J
		head, rest := tail.Split(i)
		el, rest := rest.Split(1)
		e := el.At(0)
		e.V = changed[k].v
		tail = valueimpl.JoinParts(valueimpl.JoinParts(head, NewRunParts([]RunElem{e})), rest)
	}
	return tail
}

// RunOpenGrowthsOnly records a run that read only seeds of growths that started and ended within it.
const RunOpenGrowthsOnly = 1

// readSeedIn reports whether a call of the run r read the seed of a growth, directly or by reusing
// a result that depends on one, including a growth that started and ended within the run: an
// iteration that grew a leader where it started and read its seed would, resumed at the position of
// an open growth of that leader, stand for an evaluation that reads that growth.
func (p *Parser) readSeedIn(r *RunState) bool {
	if p.tune.RunMut == RunOpenGrowthsOnly {
		for _, i := range p.seedReadLog[r.log0:] {
			if i < r.gamma0 {
				return true
			}
		}
		return false
	}
	return p.SeedReads != r.seedReads0
}

// ResumeRepeat runs the repetition rs (see compiler.repeat) in a Document parse, resuming its run
// from the previous parse when it can (the compositions of run_exec.go). An iteration is no event
// (spec/runtime/parsing.md#compute-units): what an evaluated element matches and builds counts, and
// the elements that the run reuses count nothing.
//
// The list of a repetition that builds one is a chunked list: the values that the run evaluates are
// appended to a builder and the spans of the old run that it reuses are joined to it whole, so a
// reused span costs the steps of its replay and a join, not one for each value. The record of the run
// keeps the list for the next parse. The memory count is that of the flat list (chargeNodes). The
// reference build (sxir_reference_flat_document_runs) gathers the values of every element on the stack
// of kids and builds the flat list at the end (run_list_reference.go).
func (p *Parser) ResumeRepeat(rs *RunSite) (*value.Node, bool) {
	start := p.Pos
	var r RunState
	p.RunStart(&r, rs.Id, rs.Min, rs.Max, rs.Shiftable)
	var list runList
	list.begin(p)
	var shared *Frame
	if rs.Projected {
		shared = p.NewFrame(rs.Frame)
	}
	for p.RunMore(&r) {
		if p.runQueue(&r) {
			list.takeQueued(p, &r, rs.Build)
			continue
		}
		m0 := p.Mark()
		prevCut, prevFrame := p.Cut, p.Frame
		p.Cut = false
		var f *Frame
		switch {
		case rs.Projected:
			clear(shared.Vals)
			p.Frame = shared
		case rs.OwnScope:
			f = p.ScopeFrame(rs.Scope)
			p.Frame = f
		}
		p.RunBegin(&r)
		v, ok := rs.M(p)
		switch {
		case ok && rs.Projected:
			v = shared.Vals[rs.Field]
		case ok && rs.Build:
			v = rs.Value(p, v, m0.Pos)
			if rs.OwnScope {
				v = p.AttachCaptures(v, rs.Scope, f, m0.Pos, p.Pos)
			}
		}
		p.RunEnd(&r, ok, v)
		cut := p.Cut
		p.Cut, p.Frame = prevCut, prevFrame
		if !ok {
			p.Reset(m0)
			if cut {
				list.drop(p)
				return nil, false
			}
			break
		}
		if rs.Build {
			list.add(p, v)
		}
		if p.Pos == m0.Pos {
			break
		}
	}
	if r.Count < rs.Min {
		list.drop(p)
		return nil, false
	}
	if rs.Build {
		list.close(p, &r)
	}
	p.RunFinish(&r)
	if !rs.Build {
		return nil, true
	}
	nd := nodes.Data{Kind: valueimpl.ListKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
	list.give(p, &nd, &r)
	return p.NewNode(nd), true
}

// runQueue is RunNext without the hand-out: it reports whether the old run supplies the next
// elements, which it leaves queued (r.Pending) for takeQueued, and reports false when the repetition
// evaluates its next element instead. It follows runNext of internal/ir/code/exec/compose step by
// step, without the elements queued before, since takeQueued takes all it queues;
// TestRunQueueIsRunNextWithoutTheHandOut holds the two together.
func (p *Parser) runQueue(r *RunState) bool {
	if !r.Prefixed {
		if p.RunPrefix(r) {
			return true
		}
		r.Prefixed = true
	}
	if r.J < 0 && !p.RunResync(r) {
		return false
	}
	return p.RunTail(r)
}

// ReleaseRunLists clears the element lists of a finished run for reuse.
func (p *Parser) ReleaseRunLists(r *RunState) {
	clear(r.Mid)
	clear(r.Post)
	if o := r.old; o != nil {
		clear(o.moved)
		*o = runOld{moved: o.moved[:0]}
	}
	r.list = nil
}
