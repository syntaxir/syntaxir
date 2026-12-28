package libgo

import (
	"math"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Skip runs: the walks of skip-run sites, which record what the rest of a walk from each position did
// (see skip_records.go; "Skip Runs" in spec/runtime/parsing.md and the proofs in
// spec/proofs/skip-runs.md).
//
// A walk of a site repetition visits positions r0 < r1 < ... with one iteration each. The slot of
// a position in the table of the site (and lookahead state) is fresh, visited or recorded. A walk
// starts plain: it marks each position it leaves after a matching iteration as visited and records
// nothing, so a walk that fails at once touches no slot. At its first iteration at a position that is
// not fresh, which an earlier walk of the site visited, it starts recording: from there on, for every
// position it visits, it records what the rest of the walk from there did (where it ended, its
// farthest failure and the expectations there, and the input range it examined). A recording walk
// that reaches a recorded position (once it has matched its minimum) takes the rest from the record:
// it moves to the end, records the expectations again and extends the examined range, as a memo hit
// does. The record of a position combines the iteration there with the record of the next position,
// so a walk fills the records of its recording visits backward when it ends: at a failed or empty
// iteration, whose record ends at its own start, or at a recorded position. A plain walk thus pays
// for nothing but its marks, and a position is walked at most once before it is marked and once more
// before it has a record, besides the last iteration of a plain walk and the minimum number of
// iterations of each walk.
//
// A run site walks as an ordinary repetition until its walks overlap (RunHot, RunWalked); the walks of
// a hot site are the walks above. The records of a parse last for that parse; a stream drops those
// before what it committed. A parse with missing-token insertion records nothing.

// runCold is the state of a run site (and lookahead state) before it keeps records: the furthest
// position that its walks passed, among the walks that RunWalked was told of. A site turns hot when a
// walk begins below that position and walks the hot span or more of the input below it. A walk of a
// site that is not hot costs its length, and the part of it below the furthest position is under the
// hot span or the site turns hot, so the walks of a cold site cost in total at most the input length
// plus the hot span for each walk: linear in the input and the number of walks, however the walks
// alternate. A site that turns hot pays for records instead, and a run site whose walks never go back,
// as in a list parsed once, allocates nothing.
type runCold struct {
	end int
	hot bool
}

// runIndex is the index of the state of the site in the table of the parser's runCold: a lookahead
// state has its own.
func (p *Parser) runIndex(site int) int {
	if p.Silent > 0 {
		return 2*site + 1
	}
	return 2 * site
}

// RunHot reports whether the walks of the run site keep records. A site turns hot only through
// RunWalked, which does nothing when records are off or the parse inserts missing tokens. A walk of a
// site that is not hot is an ordinary repetition, whose end the caller passes to RunWalked.
func (p *Parser) RunHot(site int) bool {
	if p.docWalks() && !p.skipMut(skipDocCold) {
		// Every site of a Document parse keeps records from the start of the parse, so that its first
		// parse costs no more units than a parse of the text alone ("Run Sites" in
		// spec/runtime/parsing.md).
		return p.skipOn()
	}
	i := p.runIndex(site)
	return i < len(p.runCold) && p.runCold[i].hot
}

// RunWalked ends the walk of a run site that was not hot, which began at start and ended at the
// current position. A walk that began below the furthest position that the walks of the site passed
// walks input again, and the site turns hot when it walks the hot span of it below that position.
func (p *Parser) RunWalked(site, start int) { p.walked(site, start, p.runHotSpan()) }

// walked is RunWalked for a site whose walks turn it hot at span characters below the furthest position.
// A shorter walk changes nothing: generated code leaves out only those shorter in bytes.
func (p *Parser) walked(site, start, span int) {
	if !p.skipOn() || p.position(p.Pos)-p.position(start) < span {
		return
	}
	i := p.runIndex(site)
	if i >= len(p.runCold) {
		// One table for all the sites: grown to twice the index, it is made once for most programs.
		grown := make([]runCold, max(16, 2*(i+1)))
		copy(grown, p.runCold)
		p.runCold = grown
	}
	c := &p.runCold[i]
	if start < c.end && p.position(min(p.Pos, c.end))-p.position(start) >= span {
		c.hot = true
		p.noteHot()
	}
	c.end = max(c.end, p.Pos)
}

// skipVisit is a recording visit of the walk in progress.
type skipVisit struct {
	pos, far       int
	exp            []ExpID
	from, examined int
	// key is the key the iteration started with (none for a site not keyed by the variables), and vi the
	// number of elements collected before it. e0 is the number of entries of the record of recovered
	// errors before it, and errs the errors it recovered.
	key    walkKey
	vi, e0 int
	errs   recEntry
}

// docVisit is what a walk of a Document parse keeps of a visit beside the visit (docWalk.vis).
type docVisit struct {
	// end is where the iteration ended, once it did (skipClose).
	end int
	// ei is the number of iterations of the walk before the visit, which docSeqEnd sets when the walk
	// ends: the index of the visit's first iteration in the walk's sequence (docPart.si).
	ei int
	// plain reports a visit of a late walk, whose position the walk marks visited when it leaves it
	// after a match (skipMarkPlain) instead of recording the rest of the walk from it.
	plain bool
	// seg reports a segment of iterations that a Document run reused instead of evaluating them
	// (SkipSegment): the walk goes on after them, and the rest of the walk from its position is
	// recorded nowhere, as the walk did not visit it. The walk's docWalk.segs hold the iterations of
	// its segments in order; end is where the last of them ended.
	seg bool
}

// walkSeg holds the iterations of a segment of a walk (SkipSegment), and their values in a Node walk
// that builds them.
type walkSeg struct {
	span walkParts
	list runList
}

// skipWalk is a walk in progress. Walks nest: the element of a run site can call rules that walk
// sites of their own, so the walks in progress form a stack (Parser.skips), and the innermost one is
// the one in use.
type skipWalk struct {
	// on reports that the walk records (the parser's skipOn), and is not ended.
	on bool
	// key holds the slots of the variables that key the records of the site (runKeySlots), nil for a
	// site whose element reads or binds no variable, directly or in the rules it calls: its records
	// hold for every environment, which a walk keeps. A walk that reuses the record of a keyed site
	// binds the variables of the key's bind to the values the walk of the record left in them.
	key *runKeySlots
	// recording reports that the walk records its visits (it met a position that is not fresh).
	recording bool
	// late reports, under the engine's mutant skipDocLate only, a walk of a Document parse that has
	// met no position that is not fresh yet: it keeps its visits for the iterations of its Document
	// sequence (docSeqEnd), but looks up no record and stores none of them, and marks each position
	// visited as it leaves it after a match, as a walk that does not record yet does.
	late bool
	// table is the index of the slots in the parser's skipTables, and slots the slots, nil until a
	// walk of the site first writes one.
	table int
	slots *skipSlots
	// prev is the position of the last iteration of a plain walk, if prevOK; the walk marks it when
	// the iteration has matched.
	prev   int
	prevOK bool
	visits []skipVisit
	// open reports that the last visit's iteration is running: its expectations are isolated from mk,
	// and the examined range from before it is savedFrom and savedExamined.
	open                     bool
	mk                       ExpMark
	savedFrom, savedExamined int
	hit                      skipRecord
	hitOK                    bool
	// hitBound is the most that the walk counted for the record that it took (takeBound).
	hitBound uint64
	// empty reports that the last iteration matched the empty string, which ended the walk (SkipEmpty).
	empty bool
	// build reports that the walk collects the values of its iterations, whose list the end of the walk
	// makes (the walk's vals).
	build bool
	vals  skipVals
}

// docWalk is the state that a walk of a Document parse (docWalks), whose records share the
// iterations of the walk (docSeq), keeps beside the walk: the parser's docSkips hold one for each
// place of its stack of walks (skips), in Document parses only, so that the walks of other parses
// neither hold nor count any of it.
type docWalk struct {
	// vis holds what the walk keeps of each of its visits beside it, in the order of the visits.
	vis []docVisit
	// own holds the iterations of the walk's own visits while docSeqEnd joins them.
	own []walkElem
	// segs holds the iterations of the segments of the walk, in the order of their visits.
	segs []walkSeg
	// seqList is the list of the values of a walk that ended, in a Node walk that builds them (docList)
	// and kept a sequence (seqOK): the list of its sequence, which SkipList takes.
	seqList runList
	seqOK   bool
}

// docWalk returns the Document state of the walk in use, in a Document parse only.
func (p *Parser) docWalk() *docWalk { return &p.docSkips[p.skipN-1] }

// docVisitOf returns what the walk in use keeps of its visit i beside it: nothing outside a Document
// parse.
func (p *Parser) docVisitOf(i int) docVisit {
	if !p.docWalks() {
		return docVisit{}
	}
	return p.docWalk().vis[i]
}

// walkSeq returns the list of the sequence of the walk in use, which ended, and whether it kept one
// (docWalk.seqList).
func (p *Parser) walkSeq() (runList, bool) {
	if !p.docWalks() {
		return nil, false
	}
	d := p.docWalk()
	return d.seqList, d.seqOK
}

// walkKeyUnits returns the units of a walk's key with the values vals: one for each variable, and one
// for each byte of the UTF-8 encoding of each string value among them
// (spec/runtime/parsing.md#compute-units).
func walkKeyUnits(vals []any) uint64 {
	n := uint64(len(vals))
	for _, v := range vals {
		if s, ok := v.(string); ok {
			n += uint64(len(s))
		}
	}
	return n
}

// takeBound returns the most that a walk that takes the record of a position with the key k counts,
// whatever the record holds: the units of the key (walkKeyUnits), and 1 where the key has none, as at a
// site without a key. The record's own bound (skipRecord.rest) can make it less.
func (p *Parser) takeBound(k walkKey) uint64 {
	if !p.countsTakes() {
		return 1
	}
	return max(1, walkKeyUnits(k.vals))
}

// walk returns the walk in use, the innermost one in progress.
func (p *Parser) walk() *skipWalk { return &p.skips[p.skipN-1] }

// skipBegin starts a walk of the site at the current position. build reports that its iterations have
// values (SkipValue), which the end of the walk gathers in a list, and keyEnv that its records are keyed
// by the variables of the site's run key.
func (p *Parser) skipBegin(site int, build, keyEnv bool) {
	p.use(featureSkipRuns)
	if p.skipN == len(p.skips) {
		p.skips = append(p.skips, skipWalk{})
	}
	p.skipN++
	w := p.walk()
	w.build = build
	w.valBegin()
	if p.docWalks() {
		for len(p.docSkips) < p.skipN {
			p.docSkips = append(p.docSkips, docWalk{})
		}
		d := p.docWalk()
		d.vis, d.segs, d.seqList, d.seqOK = d.vis[:0], d.segs[:0], nil, false
	}
	w.on = p.skipOn()
	if !w.on {
		return
	}
	w.key = nil
	if keyEnv {
		w.key = p.runKeyOf(site)
	}
	i := p.runIndex(site)
	w.table, w.slots = i, nil
	if i < len(p.skipTables) {
		w.slots = p.skipTables[i]
	}
	w.visits, w.recording, w.late, w.prevOK, w.open, w.hitOK, w.empty = w.visits[:0], false, false, false, false, false, false
}

// skipTable returns the slots of the walk, making them.
func (p *Parser) skipTable() *skipSlots {
	w := p.walk()
	if w.slots == nil {
		if w.table >= len(p.skipTables) {
			p.skipTables = append(p.skipTables, make([]*skipSlots, w.table+1-len(p.skipTables))...)
		}
		w.slots = &skipSlots{}
		p.skipTables[w.table] = w.slots
	}
	return w.slots
}

// walkKey returns the key of the walk at the current position: the values of the variables of the key
// and their hash for a site keyed by them, none otherwise. Reading and hashing the values are no event
// (hashWalkKey may charge budget steps); SkipHit counts the key of a walk that takes a record
// (countWalkKey).
func (p *Parser) walkKey() walkKey {
	k := p.walk().key
	if k == nil || p.skipMut(skipIgnoreEnv) {
		return walkKey{}
	}
	p.chargeValueBytes(len(k.vars) * int(anyBytes))
	vals := p.envSlotValues(k.vars)
	h := p.hashWalkKey(vals)
	if p.skipMut(skipKeyEnvObject) {
		// The object is compared by identity (rawValueEqual) and hashed by its address.
		vals = append(vals, p.Env)
		h ^= uint64(uintptr(unsafe.Pointer(p.Env))) * 0x9e3779b97f4a7c15
	}
	return walkKey{vals, h}
}

// skipMarkPrev marks the position of the last iteration of a plain walk, which matched.
func (p *Parser) skipMarkPrev() {
	w := p.walk()
	if w.prevOK {
		p.putSkip(p.skipTable(), w.prev, walkKey{}, skipRecord{state: skipVisited})
		w.prevOK = false
	}
}

// skipMarkPlain marks the position of the last visit of the walk visited if the visit is plain: its
// iteration matched, as another follows it, and a late walk marks the positions it leaves as a walk
// that does not record yet does (skipMarkPrev).
func (p *Parser) skipMarkPlain() {
	w := p.walk()
	if n := len(w.visits); n > 0 && p.docVisitOf(n-1).plain {
		p.putSkip(p.skipTable(), w.visits[n-1].pos, walkKey{}, skipRecord{state: skipVisited})
	}
}

// skipRecording reports whether the walk records from the current position on, which it starts to at
// the first position that is not fresh, or at once in a Document parse.
func (p *Parser) skipRecording() bool {
	w := p.walk()
	p.recordFloor(p.Pos)
	// A walk of a Document parse records from its first iteration (spec/runtime/parsing.md, Run Sites);
	// any other walk from its first position that is not fresh.
	if !w.recording && (p.docWalks() || w.slots.marked(p.Pos)) && !p.skipMut(skipNeverRecord) {
		p.skipMarkPrev()
		w.recording = true
		w.late = p.docWalks() && p.skipMut(skipDocLate)
	}
	if w.late && w.slots.marked(p.Pos) {
		w.late = false
	}
	return w.recording
}

// SkipHit is called before each iteration that may take the rest of the walk from a record: those after
// the minimum, and in a Document parse every one. It ends the iteration before and, in a recording
// walk, reports whether the current position has a record, which it then reuses. The walk then stops,
// with the iterations of the record (SkipTaken) after its own: it fails if they do not reach the
// minimum, as it does where it evaluates them.
func (p *Parser) SkipHit() bool {
	w := p.walk()
	if !w.on || !p.skipRecording() {
		return false
	}
	p.skipClose()
	if w.late {
		return false
	}
	p.skipStep()
	k := p.walkKey()
	p.recordFloor(p.Pos)
	r := p.getSkip(w.slots, p.Pos, k)
	if r.state != skipRecorded || w.build && !r.list && !p.skipMut(skipAnyList) {
		return false
	}
	w.hitBound = p.takeBound(k)
	if p.countsTakes() {
		// A walk that takes a record counts its key, and at least one unit, but no more than the
		// record's bound on what a walk that evaluates the rest instead counts (skipRecord.rest,
		// spec/runtime/parsing.md#compute-units).
		p.countTake(min(w.hitBound, uint64(r.rest)))
	}
	p.skipStep()
	p.mutateSkipRecord(&r, p.Pos)
	p.touchRange(r.examined, r.from)
	p.MergeExpected(r.far, r.exp)
	p.Pos = r.end
	if w.key != nil && !p.skipMut(skipKeepEnv) {
		for i, slot := range w.key.bind {
			p.bindVar(slot, r.bind[i])
		}
	}
	if r.errs != nil {
		p.RecAdd(*r.errs)
	}
	w.hit, w.hitOK = r, true
	p.noteWalkHit(w.build, r.list)
	return true
}

// SkipTaken returns the number of iterations of the record that the walk took at its last SkipHit
// (skipRecord.iters).
func (p *Parser) SkipTaken() int {
	if p.skipMut(skipNoMinimum) {
		return math.MaxInt32
	}
	return int(p.walk().hit.iters)
}

// SkipEmpty tells the walk in use that its last iteration matched the empty string, which ends the
// walk: it is an iteration of the walk, which the records of the walk count (skipRecord.iters) and hold
// as an element, where one that fails and ends a walk at the same position is none. The walks of a site
// with a minimum and those of a Document run tell of it.
func (p *Parser) SkipEmpty() {
	if !p.skipMut(skipNoEmptyLast) {
		p.walk().empty = true
	}
}

// SkipVisit begins an iteration at the current position: in a plain walk it marks the position of the
// iteration before, which matched, visited; in a recording walk it ends the iteration before and
// isolates this one.
func (p *Parser) SkipVisit() {
	w := p.walk()
	if !w.on {
		return
	}
	if !p.skipRecording() {
		p.skipMarkPrev()
		w.prev, w.prevOK = p.Pos, true
		return
	}
	p.skipClose()
	p.skipMarkPlain()
	w.visits = append(w.visits, skipVisit{pos: p.Pos, key: p.walkKey(), vi: w.valCount(), e0: len(p.Recovered)})
	if p.docWalks() {
		d := p.docWalk()
		d.vis = append(d.vis, docVisit{plain: w.late})
	}
	w.open = true
	w.savedFrom, w.savedExamined = p.examinedRange()
	p.isolateRange(p.Pos)
	w.mk = p.Isolate(p.Pos)
}

// SkipSegment adds a segment of iterations of the walk that a Document run reuses instead of
// evaluating them, at the current position, where the first of them starts: span holds them, with
// their starts, ends and examined ranges, and list their values in a Node walk that builds them. The
// last of them ended at end, and together they have the farthest failure far with its expectations
// exp and examined the input range [from, examined). It ends the iteration before, as a visit does.
// A recording walk keeps the segment whole, which costs work logarithmic in the walk, not linear in
// the segment, and records the rest of the walk from each position it visited recording with the
// segment's iterations (see "Run Sites" in spec/runtime/parsing.md); a walk that does not record
// marks the starts of the segment's iterations visited, as a walk that evaluated them would have. The
// walk goes on after the segment.
func (p *Parser) SkipSegment(span walkParts, list runList, end, far int, exp []ExpID, from, examined int) {
	w := p.walk()
	if !w.on {
		return
	}
	recording := p.skipRecording()
	if !recording || w.late {
		p.skipMarkPrev()
		s := p.skipTable()
		for _, el := range span.All() {
			if start := walkElemStart(el); !s.marked(start) {
				p.markSkip(s, start)
			}
		}
	}
	if !recording {
		return
	}
	p.skipClose()
	p.skipMarkPlain()
	w.visits = append(w.visits, skipVisit{pos: p.Pos, vi: w.valCount(), e0: len(p.Recovered),
		far: far, exp: exp, from: from, examined: examined})
	d := p.docWalk()
	d.vis = append(d.vis, docVisit{end: end, seg: true})
	d.segs = append(d.segs, walkSeg{span: span, list: list})
}

// SkipHitRecord returns the record that the walk took at its last SkipHit.
func (p *Parser) SkipHitRecord() *skipRecord { return &p.walk().hit }

// skipClose ends the running iteration, if any: it keeps its expectations and examined range and
// records them as usual.
func (p *Parser) skipClose() {
	w := p.walk()
	if !w.open {
		return
	}
	w.open = false
	far, inner := p.Unisolate(w.mk)
	v := &w.visits[len(w.visits)-1]
	v.far, v.exp = far, p.Keep(inner)
	p.MergeExpected(far, inner)
	v.from, v.examined = p.examinedRange()
	if p.docWalks() {
		p.docWalk().vis[len(w.visits)-1].end = p.Pos
	}
	v.errs = p.RecSince(v.e0)
	p.widenRange(w.savedFrom, w.savedExamined)
	if p.skipMut(skipEarlyStore) {
		r := skipRecord{end: p.Pos, far: v.far, exp: v.exp, from: v.from, examined: v.examined, state: skipRecorded, bind: p.walkBind(), iters: 1}
		if p.docWalks() {
			p.putSkipDoc(p.skipTable(), v.pos, v.key, r, docPart{})
		} else {
			p.putSkip(p.skipTable(), v.pos, v.key, r)
		}
	}
}

// SkipEnd ends the walk and records the rest of it from each position it visited recording.
func (p *Parser) SkipEnd() {
	p.skipEnd()
	p.walk().valEnd()
	p.skipN--
}

// skipEnd ends the walk and records the rest of it from each position it visited recording.
func (p *Parser) skipEnd() {
	w := p.walk()
	if p.docWalks() {
		d := p.docWalk()
		d.seqList, d.seqOK = nil, false
	}
	if !w.on {
		return
	}
	p.skipClose()
	w.on = false
	if p.skipMut(skipEarlyStore) {
		p.skipVisitsDone()
		return
	}
	vs := w.visits
	endBind := p.walkBind()
	var next skipRecord
	if w.hitOK && !p.skipMut(skipKeepEnv) {
		endBind = w.hit.bind
	}
	var seq *docSeq
	if p.docWalks() && (len(vs) > 0 || w.hitOK) {
		seq = p.docSeqEnd(w)
		d := p.docWalk()
		d.seqList, d.seqOK = seq.list, p.docList(w)
	}
	if w.build && (len(vs) > 0 || w.hitOK) && !p.docList(w) {
		w.valPlace(p, w.hitOK)
	}
	// si is the index of the segment of the last visit that is one, among the walk's segments.
	si := -1
	if p.docWalks() {
		si = len(p.docWalk().segs) - 1
	}
	// its returns the number of iterations of the visit i: those of its segment for a segment, which
	// it then passes, and one otherwise. boundOf returns the most that a walk that takes the record of
	// the visit i counts (takeBound): none for a segment, whose record no walk looks up.
	its := func(i int) int {
		if p.docVisitOf(i).seg {
			si--
			return p.docWalk().segs[si+1].span.Len()
		}
		return 1
	}
	boundOf := func(i int, v skipVisit) uint64 {
		if p.docVisitOf(i).seg {
			return math.MaxUint64
		}
		return p.takeBound(v.key)
	}
	// nextBound is the bound of a take of next (boundOf).
	var nextBound uint64
	switch {
	case w.hitOK:
		next, nextBound = w.hit, w.hitBound
	case len(vs) > 0:
		// The last iteration failed or matched nothing: the walk ended at its start. A segment that
		// a Document run reused last ends the walk where its last iteration ended.
		ei := len(vs) - 1
		v := vs[ei]
		vs = vs[:ei]
		dv := p.docVisitOf(ei)
		end := v.pos
		if dv.seg {
			end = dv.end
		}
		next = skipRecord{end: end, far: v.far, exp: v.exp, from: v.from, examined: v.examined, state: skipRecorded, list: w.build, bind: endBind}
		switch {
		case dv.seg:
			n := its(ei)
			next.iters = itersAfter(next, n)
			// An iteration that matched the empty string, the last of the walk, may count nothing.
			if last := p.docWalk().segs[si+1].span.At(n - 1); walkElemStart(last) == walkElemEnd(last) {
				n--
			}
			next.rest = restAfter(next, n, 0)
		case w.empty:
			next.iters = 1
		}
		nextBound = boundOf(ei, v)
		p.skipLink(w, &next, v, nil)
		if !dv.seg && !dv.plain {
			p.skipPut(v.pos, v.key, next, seq, ei)
		}
	}
	for i := len(vs) - 1; i >= 0; i-- {
		v, n := vs[i], its(i)
		r := skipRecord{end: next.end, far: next.far, exp: next.exp, from: min(v.from, next.from), examined: max(v.examined, next.examined), state: skipRecorded, list: w.build, bind: endBind,
			rest: restAfter(next, n, nextBound), iters: itersAfter(next, n)}
		switch {
		case v.far > next.far:
			r.far, r.exp = v.far, v.exp
		case v.far == next.far:
			r.exp = mergeExp(v.exp, next.exp)
		}
		p.skipLink(w, &r, v, next.errs)
		if dv := p.docVisitOf(i); !dv.seg {
			p.noteVisit(w, v.pos, v.key)
			if !dv.plain {
				p.skipPut(v.pos, v.key, r, seq, i)
			}
		}
		next, nextBound = r, boundOf(i, v)
	}
	p.skipVisitsDone()
}

// skipVisitsDone drops the visits of the walk in use, which ended, and in a Document parse what it
// kept beside them.
func (p *Parser) skipVisitsDone() {
	w := p.walk()
	w.visits = w.visits[:0]
	if p.docWalks() {
		d := p.docWalk()
		d.vis, d.segs = d.vis[:0], d.segs[:0]
	}
}

// skipLink sets the elements and errors of the record r of the visit v: the elements of the walk from
// the iteration on, and the errors of the iteration before those of the rest, rest.
func (p *Parser) skipLink(w *skipWalk, r *skipRecord, v skipVisit, rest *recEntry) {
	if !p.docList(w) {
		w.valLink(r, v.vi)
	}
	switch {
	case v.errs.None():
		r.errs = rest
	case rest == nil:
		e := v.errs
		r.errs = &e
		r.errBytes = uint16(recEntryBytes)
		p.skipBytes += recEntryBytes
	default:
		// The list of an iteration's errors and the rest's: a hit records the rest of the walk as one
		// entry, and each list holds an error of its own iteration, so listing k errors still visits
		// at most 2k lists.
		l := &errList{entries: []recEntry{v.errs, *rest}, n: v.errs.len() + rest.len()}
		r.errs = &recEntry{list: l}
		r.errBytes = uint16(maxRecErrBytes)
		p.skipBytes += errListBytes + 3*recEntryBytes
	}
}

// mergeExp returns the expectations a, then those of b not in a.
func mergeExp(a, b []ExpID) []ExpID {
	if len(a) == 0 {
		return b
	}
	out := a
	for _, x := range b {
		found := false
		for _, y := range a {
			if x == y {
				found = true
				break
			}
		}
		if !found {
			if len(out) == len(a) {
				out = append(make([]ExpID, 0, len(a)+len(b)), a...)
			}
			out = append(out, x)
		}
	}
	return out
}

// skipPut stores the record r of the position pos, the i-th visit of the walk, in the slots of the
// walk. seq is the walk's sequence in a Document parse (docSeqEnd), which a walk that stores records
// always has there, and nil in a plain parse; the record's Document part is the iterations of seq from
// the visit on.
func (p *Parser) skipPut(pos int, k walkKey, r skipRecord, seq *docSeq, i int) {
	p.skipStep()
	if seq != nil {
		p.putSkipDoc(p.skipTable(), pos, k, r, docPart{seq: seq, si: p.docWalk().vis[i].ei})
		return
	}
	p.putSkip(p.skipTable(), pos, k, r)
}

// walkBind returns the values of the variables that the element of the walk's site binds, in the
// order of the run key's bind, none for a site not keyed by the variables.
func (p *Parser) walkBind() []any {
	k := p.walk().key
	if k == nil || len(k.bind) == 0 {
		return nil
	}
	p.chargeValueBytes(len(k.bind) * int(anyBytes))
	return p.envSlotValues(k.bind)
}

// pruneSkipRecords drops the records of the positions before pos, where a stream that committed at
// pos never parses again, and recounts what the records that remain hold (recountSkipBytes).
func (p *Parser) pruneSkipRecords(pos int) {
	for _, s := range p.skipTables {
		if s != nil {
			s.drop(pos)
		}
	}
	if p.docParts != nil {
		p.compactDocParts()
	}
	p.recountSkipBytes()
}

// recountSkipBytes replaces skipBytes, under a memory limit, with what the records of the skip tables
// hold: the buffers of elements that they share, each once, and the error entries that each made.
// skipBytes counts each buffer and entry where a walk makes it, and nothing takes them off when the
// records that hold them are dropped or stored over; a stream prunes its records with no walk in
// progress, so the records hold all that skipBytes counts that is still held.
func (p *Parser) recountSkipBytes() {
	if !p.countsMemory() {
		return
	}
	var n uint64
	bufs := make(map[any]struct{})
	count := func(r *skipRecord) {
		n += uint64(r.errBytes) + r.valBytes(bufs)
	}
	for _, s := range p.skipTables {
		if s == nil {
			continue
		}
		for _, r := range s.recs {
			count(&r)
		}
		for _, rs := range s.more {
			for i := range rs {
				count(&rs[i])
			}
		}
	}
	for _, d := range p.docParts {
		n += d.seq.seqBytes(bufs)
	}
	p.skipBytes = n
}

// docSeq is the sequence of the iterations of a Document walk that ended (docWalks): each
// iteration's start and end and the input range that its evaluation examined, with its farthest
// failure and expectations (walkElem), and, in a Node walk that builds values, their list. The records
// of the walk share it: the record of a visit holds the iterations from the visit on (docPart.si),
// which a run that takes the record splits off, so that the rest of the walk is shared, not copied
// (spec/runtime/parsing.md, Run Sites). A walk that took a record has the record's rest after its own
// iterations, joined, not copied.
type docSeq struct {
	parts walkParts
	list  runList
	// bytes is what skipBytes counts for the sequence: the iterations and values of the walk's own
	// visits, not those of the segments and the record that it shares.
	bytes uint64
}

// seqBytes returns the bytes of s unless seen has it, and adds it to seen; none for no sequence.
func (s *docSeq) seqBytes(seen map[any]struct{}) uint64 {
	if s == nil {
		return 0
	}
	if _, met := seen[s]; met {
		return 0
	}
	seen[s] = struct{}{}
	return s.bytes
}

// docRest returns the iterations of the rest of the walk from the position of the record that the walk
// in use took (SkipHitRecord), split off the sequence of the walk that made it, and their values in a
// Node walk that builds them: none outside a Document parse. The split takes work logarithmic in the
// walk.
func (p *Parser) docRest() (walkParts, runList) {
	if !p.docWalks() {
		return walkParts{}, nil
	}
	w := p.walk()
	d := p.docPart(&w.hit)
	r := &w.hit
	if d.seq == nil {
		return walkParts{}, nil
	}
	_, parts := d.seq.parts.Split(d.si)
	if p.skipMut(skipDocWhole) {
		whole := make([]walkElem, 0, parts.Len())
		for _, el := range parts.All() {
			whole = append(whole, newWalkElem(walkElemStart(el), walkElemEnd(el), r.from, r.examined, r.far, r.exp))
		}
		parts = valueimpl.NewParts[walkElem, ExpID](whole)
	}
	var list runList
	if runListLen(d.seq.list) > 0 {
		_, list = splitRunList(p, d.seq.list, d.si)
	}
	return parts, list
}

// docSeqEnd returns the sequence of the iterations of the walk w that ends, whose visits are w.visits:
// the iteration of each visit that matched, each segment whole, and the rest of the record that the
// walk took, if it took one. It sets the number of iterations before each visit (docVisit.ei). A run
// of the walk's own iterations is laid out once, and each segment and the record's rest is joined, so
// the work is linear in the walk's own iterations and logarithmic in the rest.
func (p *Parser) docSeqEnd(w *skipWalk) *docSeq {
	vs := w.visits
	seq := &docSeq{}
	list := p.docList(w)
	d := p.docWalk()
	var vals []*valueimpl.Node
	if list {
		vals = w.docVals()
	}
	// The last visit, unless the walk took a record or the visit is a segment, is the attempt where
	// the walk ended: no iteration of the walk if it failed. One that matched the empty string is the
	// last iteration: a Document run, whose elements the records of its walk give back, tells of it
	// (SkipEmpty), and any other walk that builds values holds its value.
	elems := len(vs)
	if last := elems - 1; !w.hitOK && last >= 0 && !d.vis[last].seg && !w.empty && !(w.build && vs[last].vi < w.valCount()) {
		elems--
	}
	own, lo := d.own[:0], 0
	flush := func(vi int) {
		if len(own) > 0 {
			seq.parts = valueimpl.JoinParts(seq.parts, valueimpl.NewParts[walkElem, ExpID](own))
			seq.bytes += uint64(len(own)) * uint64(unsafe.Sizeof(walkElem{}))
			own = own[:0]
		}
		if list && vi > lo {
			seq.list = joinRunList(p, seq.list, newRunList(vals[lo:vi]))
			seq.bytes += uint64(vi-lo) * ptrBytes
			lo = vi
		}
	}
	n, si := 0, 0
	for i := range vs {
		v := &vs[i]
		d.vis[i].ei = n
		switch {
		case d.vis[i].seg:
			flush(v.vi)
			g := d.segs[si]
			si++
			seq.parts = valueimpl.JoinParts(seq.parts, g.span)
			if list {
				seq.list = joinRunList(p, seq.list, g.list)
			}
			n += g.span.Len()
		case i < elems:
			own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined, v.far, v.exp))
			n++
		}
	}
	flush(len(vals))
	if w.hitOK {
		parts, rest := p.docRest()
		if n > 0 && p.skipMut(skipDocCopy) {
			p.suffixCopied(parts.Len())
		}
		seq.parts = valueimpl.JoinParts(seq.parts, parts)
		if list {
			seq.list = joinRunList(p, seq.list, rest)
		}
	}
	d.own = own[:0]
	p.skipBytes += seq.bytes
	if list && runListLen(seq.list) != seq.parts.Len() {
		panic("internal error: a Document walk has not one value for each iteration")
	}
	return seq
}
