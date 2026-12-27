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
// its run: for each element, its positions, the input range it examined and the expectations it
// recorded, and the list of their values. The run puts its elements in the leaves of a tree of
// parts that summarize them (RunParts) as it evaluates them, so that neither its end nor the run that takes its
// record over takes a step for each.
// When the repetition runs again after one edit, at the same position or the one the edit moved it
// to, it reuses the elements that examined only input before the edit as they are, and parses from
// there; once an element ends where an old element after the edit began (moved by the edit), it
// reuses the rest of the old run too. It takes each span of old elements whole: their summary stands
// for them, the record shares the span of parts under one shift of the edit's change in offsets, and
// the list shares the span of values under one shift of its change in positions (record 082). The
// result, the expectations and the examined range are those of running every element.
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
	// Value makes an element's value from the value of the element expression, or is nil if they are the same.
	Value func(p *Parser, v *valueimpl.Node, start int) *valueimpl.Node
	// Projected marks a projected repetition: its elements, in their own scope of Frame slots,
	// share one frame, cleared for each element, and an element's value is that of the capture in
	// the slot Field; Value and Scope are not used.
	Projected bool
	Frame     int
	Field     int
}

type RunKey struct{ Site, start int }

// RunRecord is a run of a repetition in the parse of the generation gen. It holds its elements in Spans, with
// the list of their values when the run built one (RunState.Build). A run that reused no element and whose
// elements one leaf of the tree holds has them in Elems instead, and their values in Vals, the elements of
// the list node, until a run that takes the record over searches it (taken).
type RunRecord struct {
	gen   uint32
	Elems []RunElem
	Vals  []*valueimpl.Node // not to be written: the list node holds it too
	Spans *RunSpans
}

// RunSpans is the elements of a recorded run in the form whose spans a run takes whole.
type RunSpans struct {
	Parts RunParts
	// List is the list of the values of Parts, in order, when the run built one; a run that builds no list
	// has none. A resumed run takes the spans of the old run's values from it whole, and its own list shares
	// them (runListOf).
	List runList
}

// taken returns the elements of the record in the form that a run which took it over searches. A record that
// holds them in Elems, a leaf at most, gets that form at the first call and keeps it, so that no other search
// makes it again. It keeps the form before anything can stop the parse, so that a record that outlived an
// interruption would have it too.
func (r *RunRecord) taken() *RunSpans {
	if r.Spans == nil {
		r.Spans = &RunSpans{Parts: NewRunParts(r.Elems), List: newRunList(r.Vals)}
		r.Elems, r.Vals = nil, nil
	}
	return r.Spans
}

// setValues gives the record of a run that reused no element the values vals of its elements, the elements of
// the list node.
func (r *RunRecord) setValues(vals []*valueimpl.Node) {
	if r.Spans != nil {
		r.Spans.List = newRunList(vals)
	} else {
		r.Vals = vals
	}
}

// Len returns the number of elements of the record.
func (r *RunRecord) Len() int {
	if r.Spans != nil {
		return r.Spans.Parts.Len()
	}
	return len(r.Elems)
}

// listLen returns the number of values of the record, 0 when its run built no list.
func (r *RunRecord) listLen() int {
	if r.Spans != nil {
		return runListLen(r.Spans.List)
	}
	return len(r.Vals)
}

// Bytes returns the bytes of the record r as a Document counts what it retains: the record, its entry in
// the map of runs, its elements and the slots of its list, whatever of them it shares with other records.
func (r *RunRecord) Bytes() uint64 {
	return runRecordBytes + runEntryBytes + uint64(r.Len())*runElemBytes + r.ListBytes()
}

// ListBytes returns the bytes of the slots of the list of the record r, a part of Bytes.
func (r *RunRecord) ListBytes() uint64 { return uint64(r.listLen()) * ptrBytes }

// RunParts is the elements of a recorded run: a persistent tree of parts, each of which summarizes
// its elements (valueimpl.Parts), so that a resumed run shares the parts it keeps and searches the
// old run without reading it.
type RunParts = valueimpl.Parts[RunElem, ExpID]

// NewRunParts returns the elements elems as a tree of parts.
func NewRunParts(elems []RunElem) RunParts { return valueimpl.NewParts[RunElem, ExpID](elems) }

// RunBuilder gathers the elements that a run evaluates and puts them in the leaves of a tree of parts.
type RunBuilder = valueimpl.PartsBuilder[RunElem, ExpID]

// RunElem is an element of a recorded run. Its value is among the values of the record.
type RunElem struct {
	Start, end     int
	From, examined int // the input range [from, examined) the element examined
	far            int // the position of the expectations exp
	exp            []ExpID
}

// Summarize is the summary of the one element, for the tree of parts (valueimpl.PartElem).
func (e RunElem) Summarize() valueimpl.PartSummary[ExpID] {
	s := valueimpl.PartSummary[ExpID]{Count: 1, Start: e.Start, LastStart: e.Start, From: e.From, Examined: e.examined}
	if len(e.exp) > 0 {
		s.Far, s.Exp = e.far, e.exp
	}
	return s
}

// SummarizeAll is the summary of elems, as Summarize gives it for each (valueimpl.PartElem).
func (RunElem) SummarizeAll(elems []RunElem) valueimpl.PartSummary[ExpID] {
	first, last := &elems[0], &elems[len(elems)-1]
	s := valueimpl.PartSummary[ExpID]{Count: len(elems), Start: first.Start, LastStart: last.Start, From: first.From, Examined: first.examined}
	for i := range elems {
		e := &elems[i]
		s.From, s.Examined = min(s.From, e.From), max(s.Examined, e.examined)
		if len(e.exp) > 0 && (len(s.Exp) == 0 || e.far >= s.Far) {
			s.AddExp(e.far, e.exp)
		}
	}
	return s
}

// Shifted returns the element with its positions moved by delta (valueimpl.PartElem).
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
	Min, Max          int
	Shiftable, Seeded bool
	Done, Moved       bool
	Prefixed          bool
	// Build tells that the repetition builds a list: the values of the elements that it evaluates are
	// on the stack of kids from base on, and the run records the list of its values. The caller sets it
	// after RunStart.
	Build                         bool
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
	Mid, Post               RunBuilder
	// old is what the run keeps of the run that it takes over, and nil when it takes none over, as every run
	// of a first parse. spare keeps its storage for the next run.
	old, spare *runOld
	// base is the height of the stack of kids when the run started: the values of the elements that it
	// evaluated, if it builds a list, are above it.
	base int
	// rec is the record of the run once it has one. list is the list of the run's values once runListOf made
	// it, which the record shares.
	rec              *RunRecord
	list             runList
	listMade         bool
	rec0, seedReads0 int
	reached0         int // the insertion sites reached at the start (MissingTokenState.Reached)
	gamma0, log0     int // for RunOpenGrowthsOnly: the growths open and the reads logged at the start
}

// runOld is the part of a run's state that belongs to the old run that it took over (runTakeHere,
// runTakeLast).
type runOld struct {
	// rec is the record of the run that this one takes over.
	rec *RunRecord
	// The leaf of its parts that holds the element read last, so that the reads of consecutive elements are
	// reads of a slice: win holds the elements from the index winBase on, which the run does not change.
	win     []RunElem
	winBase int
	// The summary of the span parts[sumAt:sumAt+sumN], when sumN > 0: the four reads of a replay share it.
	sumAt, sumN int
	sum         valueimpl.PartSummary[ExpID]
}

// OldLen is the number of elements of the old run that r took over, 0 if it has none (run.oldCount).
func (r *RunState) OldLen() int {
	if r.old == nil {
		return 0
	}
	return r.old.rec.Len()
}

// takeOver makes the record rec the old run of r.
func (r *RunState) takeOver(rec *RunRecord) {
	if r.old = r.spare; r.old == nil {
		r.old = new(runOld)
	}
	*r.old = runOld{rec: rec}
}

// oldParts returns the elements of the old run of r.
func (r *RunState) oldParts() RunParts { return r.old.rec.taken().Parts }

// RunInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) RunInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	if r.old != nil {
		*r.old = runOld{}
		r.spare = r.old
	}
	const maxInt = int(^uint(0) >> 1)
	clear(r.Mid.Last)
	r.Mid.Reset()
	if len(r.Post.Last) > 0 {
		clear(r.Post.Last)
	}
	r.Post.Reset()
	*r = RunState{Key: RunKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.SeedReads,
		gamma0: len(p.gamma), log0: len(p.seedReadLog), Mid: r.Mid, Post: r.Post, spare: r.spare,
		base: len(p.KidStack)}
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
	o.win, o.winBase, _ = r.oldParts().Window(i)
	return &o.win[i-o.winBase]
}

// oldSeek is run.oldSeek.
func (r *RunState) oldSeek(from, at int) int {
	if i := r.oldParts().FirstStartAtLeast(from, at); i >= 0 {
		return i
	}
	return r.old.rec.Len()
}

// oldBar is run.oldBar.
func (r *RunState) oldBar(from, limit int) int { return r.oldParts().FirstFromBelow(from, limit) }

// oldPast is run.oldPast.
func (r *RunState) oldPast(from, limit int) int {
	if i := r.oldParts().FirstExaminedPast(from, limit); i >= 0 {
		return i
	}
	return r.old.rec.Len()
}

// spanSummary returns the summary of the n old elements of r from i.
func (r *RunState) spanSummary(i, n int) *valueimpl.PartSummary[ExpID] {
	o := r.old
	if o.sumN != n || o.sumAt != i {
		o.sumAt, o.sumN, o.sum = i, n, r.oldParts().Range(i, n)
	}
	return &o.sum
}

// runTakeSpan is run.takeSpan: the run takes the old elements Old[i:i+n] whole. Neither the old run
// nor its list changes, and nothing is copied: the record that the run makes shares the span of parts
// under one shift (runRecord), and its list the span of values (runListOf), which K, J and T locate.
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, valueShift, gen int) {
	if FlatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.Poll()
		}
	}
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *valueimpl.Node) {
	to := &r.Mid
	if after {
		to = &r.Post
	}
	if p.countsMemory() {
		p.runBytes += runElemBytes
	}
	if len(to.Last) == valueimpl.PartsFull {
		to.Cut()
	}
	to.Last = append(to.Last, RunElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp})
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

// MayTake reports whether an old run may supply the run r with elements (RunTake).
func (r *RunState) MayTake() bool { return r.old != nil }

// reuses reports whether the run r took elements of the old run.
func (r *RunState) reuses() bool { return r.K > 0 || r.T > 0 }

// chargeRun counts, for the memory limit, the record that the run stores at key: the record, and its entry in
// the map when the key has none. Its elements are counted where the run evaluated them (runAdd), and those
// that it takes over from an old record were counted with that record, which the new one replaces: an old
// record is taken at the key at which the run stores its own (runTakeHere), or is removed from the runs of
// the parse before (runTakeLast). So no record stays beside one that took its elements, and what is counted
// at the start and what the parse adds come to at least what the Document retains after it (RunRecord.Bytes). The
// slots of the list of a record are counted where its list node is counted.
func (p *Parser) chargeRun(key RunKey) {
	n := runRecordBytes
	if p.Runs[key] == nil {
		n += runEntryBytes
	}
	p.runBytes += n
}

// RunsCharged returns what a parse under a memory limit has counted for its run records (runAdd, chargeRun).
func (p *Parser) RunsCharged() uint64 { return p.runBytes }

// The bytes that a record of a run takes: the record, its entry in a map of runs, and an element.
const (
	runRecordBytes = uint64(unsafe.Sizeof(RunRecord{}))
	runEntryBytes  = uint64(unsafe.Sizeof(RunKey{})) + ptrBytes
	runElemBytes   = uint64(unsafe.Sizeof(RunElem{}))
)

// runRecord is run.record: the record is the old elements before K, which it shares with the old
// run, then Mid, the old elements after the edit that the run took, and Post. The old elements after
// the edit that the run took it shares with the old run too, as one span under the shift of the edit
// (valueimpl.Parts.Shift), whatever the edit's change in length; and its list, if the run builds one,
// is the list of the run (runListOf), which shares the spans of the old list. The record of a run that
// reused none has its evaluated elements alone, and RunList gives it their values.
func (p *Parser) runRecord(r *RunState) {
	if p.countsMemory() {
		p.chargeRun(r.Key)
	}
	rec := &RunRecord{gen: p.Gen}
	if r.reuses() {
		rec.Spans = p.runSplice(r)
	} else if elems, ok := r.Mid.Leaf(); ok {
		rec.Elems = slices.Clone(elems)
	} else {
		rec.Spans = &RunSpans{Parts: r.Mid.Finish()}
	}
	r.rec = rec
	p.Runs[r.Key] = rec
}

// runSplice returns the elements and the list of the run r, which reused elements. It shares the spans of the old
// run, and is apart from runRecord so that a short run, which reuses none, does not pay for its frame.
func (p *Parser) runSplice(r *RunState) *RunSpans {
	old := r.oldParts()
	s := new(RunSpans)
	if mid, ok := r.Mid.Leaf(); ok {
		s.Parts = old.Before(r.K, mid)
	} else {
		s.Parts = valueimpl.JoinParts(old.Before(r.K, nil), r.Mid.Finish())
	}
	if r.J >= 0 {
		tail := old.From(r.J).Before(r.T, nil)
		s.Parts = valueimpl.JoinParts(valueimpl.JoinParts(s.Parts, tail.Shift(r.EditDelta)), r.Post.Finish())
	}
	if r.Build {
		s.List = p.runListOf(r)
	}
	return s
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
//
// The values of the elements that the run evaluates are gathered on the stack of kids, as any
// repetition gathers them; the spans of the old run that it reuses are taken whole (RunTake), and
// the list of the run joins them to the evaluated values at the end (RunList).
func (p *Parser) ResumeRepeat(rs *RunSite) (*valueimpl.Node, bool) {
	start := p.Pos
	var r RunState
	p.RunStart(&r, rs.Id, rs.Min, rs.Max, rs.Shiftable, rs.Seeded)
	r.Build = rs.Build
	var shared *Frame
	if rs.Projected {
		shared = p.NewFrame(rs.Frame)
	}
	for p.RunMore(&r) {
		if r.MayTake() && p.RunTake(&r) > 0 {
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
			if rs.Value != nil {
				v = rs.Value(p, v, m0.Pos)
			}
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
				p.TruncateKids(r.base)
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
		p.TruncateKids(r.base)
		return nil, false
	}
	p.RunFinish(&r)
	if !rs.Build {
		return nil, true
	}
	return p.RunList(&r, start, rs.Own), true
}
