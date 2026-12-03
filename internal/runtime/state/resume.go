package state

import (
	"slices"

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
	Old                     RunParts // the run that this one takes over
	Mid, Post               []RunElem
	// The elements of Old[J:J+T] as the run took them, when the edit moved them (runTakeSpan): they are
	// the elements of the record after Mid. Where the edit did not move them (EditDelta is 0), the
	// record shares them with Old.
	tail []RunElem
	// The elements that a replay queued are Old[out:out+Pending], or, when the edit moved them
	// (outMoved), tail[out:out+Pending].
	out      int
	outMoved bool
	// The leaf of Old that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []RunElem
	winBase int
	// The summary of the span Old[sumAt:sumAt+sumN], when sumN > 0: the four reads of a replay share it.
	sumAt, sumN      int
	sum              valueimpl.PartSummary[ExpID]
	rec0, seedReads0 int
	reached0         int // the insertion sites reached at the start (MissingTokenState.Reached)
	gamma0, log0     int // for RunOpenGrowthsOnly: the growths open and the reads logged at the start
}

// RunInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) RunInit(r *RunState, site, min, max int, shiftable bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{Key: RunKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.SeedReads,
		gamma0: len(p.gamma), log0: len(p.seedReadLog), Mid: r.Mid[:0], Post: r.Post[:0], tail: r.tail[:0]}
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
	r.Old = rec.Elems
	return true
}

// runTakeLast is run.takeLast.
func (p *Parser) runTakeLast(r *RunState, at, gen int) bool {
	key := RunKey{r.Key.Site, at}
	rec := p.LastRuns[key]
	if rec == nil || int(rec.gen) != gen {
		return false
	}
	r.Old = rec.Elems
	delete(p.LastRuns, key)
	return true
}

// oldAt returns the old element i of r, as the parse that recorded it saw it. The element lies in the
// leaf of the old run that the last read found, so that the reads of consecutive elements cost an
// index; the pointer is valid until a read of an element in another leaf, and the caller does not
// change it.
func (r *RunState) oldAt(i int) *RunElem {
	if j := i - r.winBase; j >= 0 && j < len(r.win) {
		return &r.win[j]
	}
	r.win, r.winBase, _ = r.Old.Window(i)
	return &r.win[i-r.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunState) oldSeek(from, at int) int {
	if i := r.Old.FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.Old.Len()
}

// oldBar is run.oldBar.
func (r *RunState) oldBar(from, limit int) int { return r.Old.FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunState) oldPast(from, limit int) int {
	if i := r.Old.FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.Old.Len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunState) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	if r.sumN != n || r.sumAt != i {
		r.sumAt, r.sumN, r.sum = i, n, r.Old.Range(i, n)
	}
	return &r.sum
}

// runTakeSpan is run.takeSpan: it queues the old elements Old[i:i+n] of r, moved by shift, their values
// made in the generation gen. Elements that an edit moved are copies, collected in tail; the old run
// is not changed.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, gen int) {
	if r.Pending == 0 {
		r.out, r.outMoved = i, shift != 0
		if shift != 0 {
			r.out = len(r.tail)
		}
	}
	if shift != 0 {
		for x := i; x < i+n; x++ {
			el := *r.oldAt(x)
			el.V = p.moveValue(el.V, shift, uint32(gen))
			r.tail = append(r.tail, el.Shifted(shift))
		}
	}
	r.Pending += n
}

// handOut is run.handOut.
func (r *RunState) handOut() *value.Node {
	var v *value.Node
	if r.outMoved {
		v = r.tail[r.out].V
	} else {
		v = r.oldAt(r.out).V
	}
	r.out++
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
// run, then Mid, the old elements after the edit that the run took, and Post. The old elements
// after the edit that the edit did not move it shares with the old run too.
func (p *Parser) runRecord(r *RunState) {
	prefix, _ := r.Old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, NewRunParts(r.Mid))
	if r.J >= 0 {
		tail := NewRunParts(r.tail)
		if r.EditDelta == 0 {
			_, rest := r.Old.Split(r.J)
			tail, _ = rest.Split(r.T)
		}
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, tail), NewRunParts(r.Post))
	}
	p.Runs[r.Key] = &RunRecord{gen: p.Gen, Elems: elems}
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
func (p *Parser) ResumeRepeat(rs *RunSite) (*value.Node, bool) {
	start := p.Pos
	var r RunState
	p.RunStart(&r, rs.Id, rs.Min, rs.Max, rs.Shiftable)
	base := len(p.KidStack)
	if rs.Build {
		p.KidStack = slices.Grow(p.KidStack, r.Old.Len())
	}
	var shared *Frame
	if rs.Projected {
		shared = p.NewFrame(rs.Frame)
	}
	for p.RunMore(&r) {
		if v, ok := p.RunNext(&r); ok {
			if rs.Build {
				p.KidStack = append(p.KidStack, v)
			}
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
				p.TruncateKids(base)
				return nil, false
			}
			break
		}
		if rs.Build {
			p.KidStack = append(p.KidStack, v)
		}
		if p.Pos == m0.Pos {
			break
		}
	}
	if r.Count < rs.Min {
		p.TruncateKids(base)
		return nil, false
	}
	p.RunFinish(&r)
	if !rs.Build {
		return nil, true
	}
	nd := nodes.Data{Kind: valueimpl.ListKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
	nd.InitElems(p.Kids(base))
	return p.NewNode(nd), true
}

// ReleaseRunLists clears the element lists of a finished run for reuse.
func (p *Parser) ReleaseRunLists(r *RunState) {
	clear(r.Mid)
	clear(r.Post)
	clear(r.tail)
	r.win, r.sumN, r.Old = nil, 0, RunParts{}
}
