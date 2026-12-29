package state

import (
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
// recorded, in a tree of parts that summarize their elements (RunParts), and the list of their values.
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
	// Walk is the run site of the repetition (compiler.Repeat.Run), 0 for none, and KeyEnv tells that its
	// records are keyed by the variables of its run key. A Document run of a run site is also a walk of
	// the site (ResumeRepeat).
	Walk   int
	KeyEnv bool
	// Scan is the scan site of the repetition (ir.Repeat.ScanSite, the site's second number for a
	// repetition that builds a list), 0 for none: the elements that a run evaluates are a walk of it
	// (ResumeScan).
	Scan int
}

type RunKey struct{ Site, start int }

// RunRecord is a run of a repetition in the parse of the generation gen.
type RunRecord struct {
	gen   uint32
	Elems RunParts
	// List is the list of the values of Elems, in order, when the run built one (RunState.Build); a
	// run that builds no list has none. A resumed run takes the spans of the old run's values from it
	// whole, and its own list shares them (runListOf).
	List runList
}

// Bytes returns the bytes of the record r as a Document counts what it retains: the record, its
// elements and the slots of its list, whatever of them it shares with other records.
func (r *RunRecord) Bytes() uint64 {
	return uint64(unsafe.Sizeof(RunRecord{})) + uint64(r.Elems.Len())*uint64(unsafe.Sizeof(RunElem{})) + uint64(runListLen(r.List))*ptrBytes
}

// RunParts is the elements of a recorded run: a persistent tree of parts, each of which summarizes
// its elements (valueimpl.Parts), so that a resumed run shares the parts it keeps and searches the
// old run without reading it.
type RunParts = valueimpl.Parts[RunElem, ExpID]

// NewRunParts returns the elements elems as a tree of parts.
func NewRunParts(elems []RunElem) RunParts { return valueimpl.NewParts[RunElem, ExpID](elems) }

// RunElem is an element of a recorded run. Its value is in the list of the record (RunRecord.List).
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
	// Pending is the number of elements that run.handOut would hand out; the engine takes every span
	// whole (RunTake), so it stays 0.
	Pending int
	// The search for the old element to resync at resumes at Seek; the run resyncs at none before
	// Barred (runResync).
	Seek, Barred int
	ElemStart    int
	LastExamined int
	// taken is the end of the input that the old elements that the run took examined, 0 if it took none.
	taken                   int
	OuterExamined, OuterLow int
	Mark                    ExpMark
	Key                     RunKey
	Mid, Post               []RunElem
	// old is what the run keeps of the run that it takes over; it is nil until the run takes one over,
	// so that a run with no old run, such as every run of a first parse, is no larger than it needs to be.
	old *runOld
	// base is the height of the stack of kids when the run started: the values of the elements that it
	// evaluated, if it builds a list, are above it.
	base int
	// list is the list of the run's values once runListOf made it, which the record shares.
	list               runList
	listMade, recorded bool
	rec0, seedReads0   int
	reached0           int // the insertion sites reached at the start (MissingTokenState.Reached)
	// Walk tells that the run is a walk of its run site, the innermost walk between its iterations:
	// the spans that it reuses are segments of the walk (runSegment), and the iterations that it
	// evaluates are visits.
	Walk bool
	// tail holds the iterations of the rest of a walk of the run site that the run took from a site
	// record (ResumeHit), shared with the record, and tailList their values in a run that builds a
	// list: the run ends with them, after every other element.
	tail         RunParts
	tailList     runList
	gamma0, log0 int // for RunOpenGrowthsOnly: the growths open and the reads logged at the start
	// scan is the walk of the scan site of a run whose repetition is one, from the first element that
	// the run evaluates on (ResumeScan); nil before, and for a run of another repetition.
	scan *runScan
}

// runScan is the walk of a scan site that a run of a Document parse makes (see "Scan Sites" in
// spec/runtime/parsing.md): it began at start with the first element that the run evaluated, and has
// matched count characters, the elements that the run evaluated and the segments of elements that it
// reused since, which examined input up to examined and, for a repetition that builds a list, have the
// values kids. looked tells that the walk has looked for the record of its start, which it does once it
// has matched ScanHotSpan characters, at a hot site (hot), and hit that it found one and took the rest of
// the walk from it.
type runScan struct {
	site, start, count, examined int
	looked, hot, hit             bool
	kids                         []*valueimpl.Node
}

// runOld is the part of a run's state that belongs to the old run that it took over (runTakeHere,
// runTakeLast).
type runOld struct {
	// Parts is the run that this one takes over, and List the list of its values, or nil when it has none
	// (RunRecord.List).
	Parts RunParts
	List  runList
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

// takeOver makes the record rec the old run of r.
func (r *RunState) takeOver(rec *RunRecord) {
	if r.old == nil {
		r.old = new(runOld)
	}
	*r.old = runOld{Parts: rec.Elems, List: rec.List}
}

// RunInit is run.init: it starts the run r of the site at the position, keeping the capacity of its
// lists of new elements.
func (p *Parser) RunInit(r *RunState, site, min, max int, shiftable, seeded bool) {
	const maxInt = int(^uint(0) >> 1)
	*r = RunState{Key: RunKey{site, p.Pos}, Min: min, Max: max, Shiftable: shiftable, Seeded: seeded, J: -1,
		EditStart: maxInt, EditEnd: maxInt, rec0: len(p.Recovered), seedReads0: p.SeedReads,
		gamma0: len(p.gamma), log0: len(p.seedReadLog), Mid: r.Mid[:0], Post: r.Post[:0], old: r.old,
		base: len(p.KidStack)}
	if r.old != nil {
		*r.old = runOld{}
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

// runTakeSpan is run.takeSpan: the run takes the old elements Old[i:i+n] whole. Neither the old run
// nor its list changes: the record that the run makes shares the span of parts under one shift
// (runRecord), and its list the span of values (runListOf), which K, J and T locate. Only the walk of a
// scan site that builds values gathers those of the span one at a time (runScan.kids).
func (p *Parser) runTakeSpan(r *RunState, i, n, shift, valueShift, gen int) {
	if r.Walk {
		p.runSegment(r, i, n, shift, valueShift)
	}
	examined := r.spanSummary(i, n).Examined + shift
	r.taken = max(r.taken, examined)
	if w := r.scan; w != nil && !w.hit {
		// The span is a segment of the walk of the scan site.
		w.count += n
		w.examined = max(w.examined, examined)
		if r.Build {
			w.kids = append(w.kids, p.runListValues(r.old.List, i, n, valueShift)...)
		}
	}
	if FlatDocumentRuns {
		// The reference build takes a step for each reused element; the printed replay observed one.
		for x := 1; x < n; x++ {
			p.Poll()
		}
	}
}

// runAdd is run.add.
func (p *Parser) runAdd(r *RunState, after bool, start, end, from, examined, far int, exp []ExpID, v *valueimpl.Node) {
	if r.Walk && end == start {
		p.SkipEmpty()
	}
	if w := r.scan; w != nil && !w.hit {
		w.count++
		w.examined = max(w.examined, examined)
		if r.Build {
			w.kids = append(w.kids, v)
		}
	}
	p.runAddElem(r, after, RunElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp})
}

// runAddElem adds the new element el to the run r, after the old elements after the edit if after.
func (p *Parser) runAddElem(r *RunState, after bool, el RunElem) {
	if after {
		r.Post = append(r.Post, el)
	} else {
		r.Mid = append(r.Mid, el)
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
// backtracked, or the site had inserted at the position already.
func (p *Parser) reachedInsertionIn(r *RunState) bool {
	return p.Missing != nil && p.Missing.Reached != r.reached0 && p.tune.RunMut != RunIgnoresInsertions
}

// runRecord is run.record: the record is the old elements before K, which it shares with the old
// run, then Mid, the old elements after the edit that the run took, and Post. The old elements after
// the edit that the run took it shares with the old run too, as one span under the shift of the edit
// (valueimpl.Parts.Shift), whatever the edit's change in length; and its list, if the run builds one,
// is the list of the run (runListOf), which shares the spans of the old list.
func (p *Parser) runRecord(r *RunState) {
	var old RunParts
	if r.old != nil {
		old = r.old.Parts
	}
	prefix, _ := old.Split(r.K)
	elems := valueimpl.JoinParts(prefix, NewRunParts(r.Mid))
	if r.J >= 0 {
		_, rest := old.Split(r.J)
		tail, _ := rest.Split(r.T)
		elems = valueimpl.JoinParts(valueimpl.JoinParts(elems, tail.Shift(r.EditDelta)), NewRunParts(r.Post))
	}
	elems = valueimpl.JoinParts(elems, r.tail)
	rec := &RunRecord{gen: p.Gen, Elems: elems}
	if r.Build {
		rec.List = p.runListOf(r)
	}
	r.recorded = true
	p.Runs[r.Key] = rec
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
//
// A run of a run site is a walk of the site too, as every site of a Document parse keeps records: the
// spans that it reuses are segments of the walk, each element that it evaluates is a visit, and a
// record that the walk reaches gives the rest of the run, after a span of the old run that applies.
func (p *Parser) ResumeRepeat(rs *RunSite) (*valueimpl.Node, bool) {
	start := p.Pos
	var r RunState
	p.RunStart(&r, rs.Id, rs.Min, rs.Max, rs.Shiftable, rs.Seeded)
	r.Build = rs.Build
	hot := false
	var shared *Frame
	if rs.Projected {
		shared = p.NewFrame(rs.Frame)
	}
	for p.RunMore(&r) {
		if p.RunTake(&r) > 0 {
			continue
		}
		if rs.Walk != 0 && !hot {
			// The walk of the site begins at the first element that the run evaluates.
			if hot = p.RunHot(rs.Walk); hot {
				if rs.Build {
					p.SkipBeginList(rs.Walk, rs.KeyEnv)
				} else {
					p.SkipBegin(rs.Walk, rs.KeyEnv)
				}
			}
		}
		if hot {
			if p.ResumeHit(&r) {
				break
			}
			p.SkipVisit()
		}
		if rs.Scan != 0 {
			// The count of the run is r.Count, which takes the elements of a record (ResumeScan).
			p.ResumeScan(&r, rs.Scan)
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
				v = p.AttachCaptures(v, rs.Scope, f, m0.Pos, p.Pos)
			}
		}
		p.RunEnd(&r, ok, v)
		cut := p.Cut
		p.Cut, p.Frame = prevCut, prevFrame
		if !ok {
			p.Reset(m0)
			if cut {
				p.TruncateKids(r.base)
				if hot {
					p.SkipEnd()
				}
				return nil, false
			}
			break
		}
		if rs.Build {
			p.KidStack = append(p.KidStack, v)
			if hot {
				p.SkipValue(v)
			}
		}
		if p.Pos == m0.Pos {
			break
		}
	}
	if hot {
		p.SkipEnd()
	}
	p.ScanFinish(&r)
	if r.Count < rs.Min {
		p.TruncateKids(r.base)
		return nil, false
	}
	p.RunFinish(&r)
	if !rs.Build {
		return nil, true
	}
	return p.RunList(&r, start), true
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
	_, rest := r.old.Parts.Split(i)
	span, _ := rest.Split(n)
	var list runList
	if r.Build {
		_, lrest := splitRunList(p, r.old.List, i)
		list, _ = splitRunList(p, lrest, n)
		list = p.shiftedList(list, valueShift)
	}
	s := r.spanSummary(i, n)
	p.SkipSegment(span.Shift(shift), list, r.oldAt(i+n-1).end+shift, s.Far+shift, s.Exp, s.From+shift, s.Examined+shift)
}

// runTakeRecord takes the record that the walk of the run r took (SkipHit) as the rest of the run: the
// iterations of the rest of the walk that the record holds are its last elements, with their starts,
// ends and values and the input that each examined, and the run ends. It shares them with the record,
// which splits them off the walk that made it: the work is logarithmic in that walk, whatever the number
// of iterations it takes. The run stays recordable exactly when its own evaluations are: the walk of a
// resumed run site is free of the environment (elaboration checks it), so the record has no key; the
// site's expression calls no rule of a left-recursion cycle, so no iteration read a seed; and the errors
// that an iteration recovered come back with the take (SkipHit), so a run that takes them records
// nothing (runClean).
func (p *Parser) runTakeRecord(r *RunState) {
	r.tail, r.tailList = p.docRest()
	if r.Build && runListLen(r.tailList) != r.tail.Len() {
		panic("internal error: state: a site record has not one value for each iteration")
	}
	if !r.Build {
		r.tailList = nil
	}
	// The iterations of the record decide whether the run has its minimum.
	r.Count += p.SkipTaken()
	r.Done = true
	if st := p.tune.Stats; st != nil {
		st.RunTakes.Add(int64(r.tail.Len()))
	}
}

// ResumeHit is flow.resumeHit: in the walk of the run r, a walk of its run site that is the innermost
// walk in progress, it reports whether the walk takes the rest from a record of the position (SkipHit),
// with the minimum of the run or before it, and the run then takes the iterations of the record as its rest
// (runTakeRecord). From the first call on, the spans that the run reuses are segments of the walk.
func (p *Parser) ResumeHit(r *RunState) bool {
	r.Walk = true
	if !p.SkipHit() {
		return false
	}
	p.runTakeRecord(r)
	return true
}

// ResumeScan is flow.resumeScan, called before each element that the run r of a repetition that is the
// scan site evaluates: the walk of the site begins at the first, and once it has matched ScanHotSpan
// characters, at a hot site, it looks for the record of its start. A record that it finds moves the run
// to its end: the run takes the characters that the walk had not matched as elements, with the values of
// the record, and evaluates the next element, whose test fails there as it did when the walk was
// recorded. A run that builds a list takes a record without elements only where it stays below its
// minimum, and takes no element then. It returns the number of characters that the run took. The lookup
// and the elements that the run takes count nothing.
func (p *Parser) ResumeScan(r *RunState, site int) int {
	w := r.scan
	if w == nil {
		r.scan = &runScan{site: site, start: p.Pos, examined: p.Pos}
		return 0
	}
	if w.looked || w.count < p.tune.ScanHotSpan() {
		return 0
	}
	w.looked = true
	if w.hot = p.ScanHot(site); !w.hot {
		return 0
	}
	rec, ok := p.ScanLookup(site, w.start)
	if !ok {
		return 0
	}
	n := max(rec.Count()-w.count, 0)
	examined := max(w.examined, rec.examined)
	var kids []*valueimpl.Node
	if r.Build {
		if kids = rec.Kids(); kids == nil {
			// A walk below the minimum recorded no elements. The run needs them if it has the minimum with
			// the elements before the walk: it then walks on, and its record replaces this one.
			if r.Count+n >= r.Min {
				return 0
			}
			w.hit, w.examined = true, examined
			p.ScanJump(rec)
			p.countScanTake(n)
			r.Count += n
			return n
		}
	}
	w.hit, w.examined = true, examined
	pos := p.Pos
	p.ScanJump(rec)
	for x := w.count; x < rec.Count(); x++ {
		// A record holds no starts: each element is one character, which the run decodes again.
		_, size, _, _ := p.Decode(pos)
		p.runAddElem(r, r.J >= 0, RunElem{Start: pos, end: pos + size, From: pos, examined: rec.examined})
		if r.Build {
			p.KidStack = append(p.KidStack, kids[x])
		}
		pos += size
		r.Count++
	}
	p.countScanTake(n)
	return n
}

// countScanTake counts, for tests, the n characters that a run took from the record of a scan walk.
func (p *Parser) countScanTake(n int) {
	if st := p.tune.Stats; st != nil {
		st.ScanTakes.Add(int64(n))
	}
}

// ScanFinish ends the walk of the scan site of the run r, before the test of the minimum of the
// repetition: unless it took the rest from a record, a walk that looked for one at a hot site records
// itself, with the input that the last element the run evaluated examined, the test that ended the walk,
// as an ordinary walk records it (ScanStore of the high-water mark). Where the repetition falls short of
// its minimum, the record holds no elements.
//
// A repetition that falls short leaves no run record, and one that resumed iterations began its walk after
// them. If it has ScanHotSpan iterations in all, it makes a record at its own start too, without elements,
// with the count of all its iterations and the end of the input that any of them, a record that its walk
// took and the last test examined: a later walk from there falls short too and takes it. It replaces no
// record with elements. The site number of the walk is that of the repetitions that build a value as this
// one does, so the record is of its kind.
func (p *Parser) ScanFinish(r *RunState) {
	w := r.scan
	if w == nil {
		return
	}
	r.scan = nil
	if w.looked && w.hot && !w.hit {
		var kids []*valueimpl.Node
		if r.Build && r.Count >= r.Min {
			kids = w.kids
		}
		p.ScanStore(w.site, w.start, max(w.examined, r.LastExamined), w.count, kids)
	}
	if r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() && w.start > r.Key.start && p.ScanHot(w.site) {
		if p.scanSlots(w.site).get(r.Key.start, nil).Kids() == nil {
			p.ScanStore(w.site, r.Key.start, max(w.examined, r.LastExamined, r.taken), r.Count, nil)
		}
	}
}
