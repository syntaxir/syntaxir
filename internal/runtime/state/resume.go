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
	list *valueimpl.Chunked[value.Node]
	// The new elements of the run are in the parser's stack of run elements (Parser.runElems): Mid is
	// runElems[base:base+nMid] and Post runElems[base+nMid:top]. nMid is set by the first Post element, which
	// ends Mid.
	base, nMid, top int
	post            bool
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
	// The elements of Parts[J:J+T] as the run took them, when the edit moved them (runTakeSpan): they are
	// the elements of the record after Mid. Where the edit did not move them (EditDelta is 0), the
	// record shares them with Parts.
	tail []RunElem
	// The elements that a replay queued are Parts[out:out+Pending], or, when the edit moved them
	// (outMoved), tail[out:out+Pending].
	out      int
	outMoved bool
	// The leaf of Parts that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []RunElem
	winBase int
	// The summary of the span Parts[sumAt:sumAt+sumN], when sumN > 0: the four reads of a replay share it.
	sumAt, sumN int
	sum         valueimpl.PartSummary[ExpID]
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
		gamma0: len(p.gamma), log0: len(p.seedReadLog), base: len(p.runElems), top: len(p.runElems), old: r.old}
	if r.old != nil {
		*r.old = runOld{tail: r.old.tail[:0]}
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
// made in the generation gen. Elements that an edit moved are copies, collected in tail; the old run
// is not changed.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, gen int) {
	if FlatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.Poll()
		}
	}
	o := r.old
	if r.Pending == 0 {
		o.out, o.outMoved = i, shift != 0
		if shift != 0 {
			o.out = len(o.tail)
		}
	}
	if shift != 0 {
		for x := i; x < i+n; x++ {
			el := *r.oldAt(x)
			el.V = p.moveValue(el.V, shift, uint32(gen))
			o.tail = append(o.tail, el.Shifted(shift))
		}
	}
	r.Pending += n
}

// handOut is run.handOut.
func (r *RunState) handOut() *value.Node {
	var v *value.Node
	o := r.old
	if o.outMoved {
		v = o.tail[o.out].V
	} else {
		v = r.oldAt(o.out).V
	}
	o.out++
	r.Pending--
	return v
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *value.Node) {
	el := RunElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp, V: v}
	if after && !r.post {
		r.post, r.nMid = true, r.top-r.base
	}
	// The stack above the run's own top holds nothing live: a run that began and ended above it has
	// been recorded, or abandoned without a finish.
	p.runElems = append(p.runElems[:r.top], el)
	r.top++
}

// runMid returns the new elements of r before the elements after the edit (valid until the run adds one).
func (p *Parser) runMid(r *RunState) []RunElem {
	if !r.post {
		return p.runElems[r.base:r.top]
	}
	return p.runElems[r.base : r.base+r.nMid]
}

// runPost returns the new elements of r after the elements after the edit.
func (p *Parser) runPost(r *RunState) []RunElem {
	if !r.post {
		return nil
	}
	return p.runElems[r.base+r.nMid : r.top]
}

// ElemMark is the top of the stack of run elements when r started: dropping from it drops the new elements
// of r and of the runs that started after it.
func (r *RunState) ElemMark() RunMark { return RunMark(r.base) }

// RunMark is the top of the stack of run elements, which RunRelease returns to.
type RunMark int

// RunMark returns the top of the stack of run elements: every run that starts after it is finished with by
// RunRelease(m), whether it ended or was abandoned.
func (p *Parser) RunMark() RunMark { return RunMark(len(p.runElems)) }

// RunRelease drops the new elements of the runs that started since the mark, and the values they hold.
func (p *Parser) RunRelease(m RunMark) {
	if int(m) < len(p.runElems) {
		clear(p.runElems[m:])
		p.runElems = p.runElems[:m]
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
// run, then Mid, the old elements after the edit that the run took, and Post. The old elements
// after the edit that the edit did not move it shares with the old run too.
func (p *Parser) runRecord(r *RunState) {
	old := r.oldParts()
	prefix, _ := old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, NewRunParts(p.runMid(r)))
	if r.J >= 0 {
		tail := NewRunParts(r.old.tail)
		if r.EditDelta == 0 {
			_, rest := old.Split(r.J)
			tail, _ = rest.Split(r.T)
		}
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, tail), NewRunParts(p.runPost(r)))
	}
	p.Runs[r.Key] = &RunRecord{gen: p.Gen, Elems: elems, List: r.list}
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
	mark := p.RunMark()
	defer p.RunRelease(mark)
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
