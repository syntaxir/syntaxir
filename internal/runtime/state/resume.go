package state

import (
	"slices"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/program"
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
// began (moved by the edit), it reuses the rest of the old run too, placing each of their values
// under the shift of the edit (shiftValue). The result, the expectations and the examined range are
// those of running every element.
//
// An element's result must depend only on the input it examined, as for a memo result: repetitions
// whose elements have predicates or call rules that read variables are not resumed, nor is a run
// that recovered errors or reached a #missing insertion site (reachedInsertionIn), nor a run of a seeded
// repetition (RunSite.Seeded) that read the seed of a growing left recursion, even of a growth that
// started and ended within the run (readSeedIn).
// Elements are moved past an edit only if their values contain no position values.

// RunSite is a repetition that can be resumed (compiler.repeat, and compiler.projectRepeat for a
// projected one).
type RunSite struct {
	Id              int
	M               Matcher
	Scope           *program.Scope
	OwnScope, Build bool
	Own             bool // the list is the value of its rule or operand line (core.Attrs.Own)
	Min, Max        int
	Shiftable       bool // the elements' values contain no position values
	Seeded          bool // an element may read the seed of a growth that is open where it starts
	// Value makes an element's value from the value of the element expression.
	Value func(p *Parser, v *valueimpl.Node, start int) *valueimpl.Node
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
	Elems []RunElem
}

type RunElem struct {
	Start, end     int
	From, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
	V              *valueimpl.Node
}

// RunState is a run of a repetition in progress in a Document parse (ResumeRepeat, and the REPEAT
// instruction of the VMs). The printed compositions of the runs (run_exec.go, from
// internal/ir/code/exec/compose) read and write its exported fields, which are the fields of the
// Run record of the Exec IR (exec.RunFields); the rest is the engine's own.
type RunState struct {
	Min, Max                      int
	Shiftable, Seeded             bool
	Done, Moved                   bool
	Prefixed                      bool
	Count                         int
	EditStart, EditEnd, EditDelta int
	EditShift                     int
	// The run is Old[:K], then the new elements Mid, then Old[J:J+T] (the elements after the edit,
	// moved), then the new elements Post.
	K, J, T int
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred            int
	ElemStart               int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	Key                     RunKey
	Old                     []RunElem // the run that this one takes over, updated in place
	Mid, Post               []RunElem
	rec0, seedReads0        int
	reached0                int // the insertion sites reached at the start (MissingTokenState.Reached)
	gamma0, log0            int // for RunOpenGrowthsOnly: the growths open and the reads logged at the start
}

// RunInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) RunInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{Key: RunKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.SeedReads,
		gamma0: len(p.gamma), log0: len(p.seedReadLog), Mid: r.Mid[:0], Post: r.Post[:0]}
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

// runTake is run.take: it places the old element i of r, which the edits since the generation gen
// moved by shift, at its position, its value under valueShift, which is shift since the engine's
// offsets are its positions.
func (p *Parser) runTake(r *RunState, i, shift, valueShift, gen int) *valueimpl.Node {
	el := &r.Old[i]
	if valueShift != 0 {
		el.V = p.shiftValue(el.V, valueShift)
	}
	if shift != 0 {
		el.Start += shift
		el.end += shift
		el.From += shift
		el.examined += shift
		el.far += shift
	}
	return el.V
}

// runAdd is run.add. A list of new elements that grows charges its new capacity: the list it
// leaves is not returned.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *valueimpl.Node) {
	el := RunElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp, V: v}
	l := &r.Mid
	if after {
		l = &r.Post
	}
	c := cap(*l)
	*l = append(*l, el)
	if cap(*l) != c {
		p.runBytes += uint64(cap(*l)) * runElemBytes
	}
}

// runClean is run.clean.
func (p *Parser) runClean(r *RunState) bool {
	return len(p.Recovered) == r.rec0 && !p.reachedInsertionIn(r)
}

// RunIgnoresInsertions records a run whose elements reached an insertion site (Tuning.RunMut).
const RunIgnoresInsertions = 2

// reachedInsertionIn reports whether an element of the run r reached an insertion site or replayed
// an insertion. Such an element depends on the insertions before it and takes the attempts of the
// limit, both of which a later parse has anew, even where it recovered no error: its insertion
// backtracked, or the site had inserted at the position already. An element that reached a site in a
// lookahead or the skip of an Operators Rule depends on them too: it may have grown a leader without
// insertion, and inside a growth of that leader the call reads the growth instead.
func (p *Parser) reachedInsertionIn(r *RunState) bool {
	return p.Missing != nil && p.Missing.Reached != r.reached0 && p.tune.RunMut != RunIgnoresInsertions
}

// runRecord is run.record. It charges the record, its entry in the map when the key is new, and
// its elements when they do not fit in the old run's list, which it then updates in place.
func (p *Parser) runRecord(r *RunState) {
	elems, fresh := RecordElems(r.Old, r.Mid, r.Post, r.K, r.J, r.T)
	n := len(p.Runs)
	p.Runs[r.Key] = &RunRecord{gen: p.Gen, Elems: elems}
	p.runBytes += runRecordBytes
	if len(p.Runs) != n {
		p.runBytes += runEntryBytes
	}
	if fresh {
		p.runBytes += uint64(cap(elems)) * runElemBytes
	}
}

// RecordElems returns the elements of a run that takes over old: old[:k] and mid, and, when j is not
// negative, old[j:j+t] and post after them. It builds them in old's list when they fit there, and
// otherwise in a new list, which it reports as fresh. The new list holds at least a quarter more than
// old's, so that a run that gains an element at each parse of a Document is not copied whole at each
// one.
func RecordElems[E any](old, mid, post []E, k, j, t int) (elems []E, fresh bool) {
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

// The bytes a run record takes: the record, its entry in a map of runs, and an element.
const (
	runRecordBytes = uint64(unsafe.Sizeof(RunRecord{}))
	runEntryBytes  = uint64(unsafe.Sizeof(RunKey{})) + ptrBytes
	runElemBytes   = uint64(unsafe.Sizeof(RunElem{}))
)

// RunsBytes returns the bytes of the run records runs, as a parse under a memory limit counts them:
// each record, its entry in the map and its list of elements by capacity.
func RunsBytes(runs map[RunKey]*RunRecord) uint64 {
	var n uint64
	for _, run := range runs {
		n += runRecordBytes + runEntryBytes + uint64(cap(run.Elems))*runElemBytes
	}
	return n
}

// RunOpenGrowthsOnly records a run that read only seeds of growths that started and ended within it.
const RunOpenGrowthsOnly = 1

// RunForgetsEntryReads records a run that reused a memo entry whose evaluation read a seed as if the
// reuse read none (Tuning.RunMut).
const RunForgetsEntryReads = 4

// readSeedIn is run.readSeed: it reports whether a call of the run r read the seed of a growth,
// directly or by reusing a result that depends on one, including a growth that started and ended within
// the run. In a seeded repetition, an iteration that grew a leader where it started and read its seed
// would, resumed at the position of an open growth of that leader, stand for an evaluation that reads
// that growth.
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
func (p *Parser) ResumeRepeat(rs *RunSite) (*valueimpl.Node, bool) {
	start := p.Pos
	var r RunState
	p.RunStart(&r, rs.Id, rs.Min, rs.Max, rs.Shiftable, rs.Seeded)
	base := len(p.KidStack)
	if rs.Build {
		p.KidStack = slices.Grow(p.KidStack, len(r.Old))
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
			LiveFrame(shared)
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
				v = p.AttachCaptures(v, rs.Scope, f, m0.Pos, p.Pos, false)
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
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagIf(rs.Own, valueimpl.FlagFresh))
	nd.InitElems(p.Kids(base))
	return p.NewNode(nd), true
}

// ReleaseRunLists clears the element lists of a finished run for reuse.
func (p *Parser) ReleaseRunLists(r *RunState) {
	clear(r.Mid)
	clear(r.Post)
}
