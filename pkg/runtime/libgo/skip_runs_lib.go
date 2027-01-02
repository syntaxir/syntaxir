package libgo

import (
	"unicode/utf8"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The parts of the skip runs that only the library has: its element types (a Node parse collects
// nodes, a typed one any values), the examined range of a Document parse, and the entry points of
// generated parsers. The shared skip-run mechanisms (skip_walks.go, skip_records.go, skip_vals.go) call
// the hooks below, which the engine's file of the same name implements for its own state.

// RunHotSpan is the length of input that a walk of a run site may walk again, below the furthest point
// that the walks before it reached, before the site turns hot: the engine's, a constant of the charge
// model ("Run Sites" in spec/runtime/parsing.md), in the position unit. A walk shorter than that changes
// nothing at the site. Generated code leaves out the call of RunWalked for a walk of fewer bytes, which has
// no more characters, and RunWalked leaves out the other short walks. Tests that run the hot path on short
// inputs build their parsers against a copy of the library with a lower value.
const RunHotSpan = 64

// recVals are the elements of a record: nodes in a Node parse, tvals in a typed one.
type recVals struct {
	nodes valSuffix[*valueimpl.Node]
	tvals valSuffix[any]
}

// holdVals adds r to the records that share the buffers of its elements, and dropVals removes it. They return
// the bytes of the buffers that r is the first and the last one to hold (holdings).
func (r *skipRecord) holdVals() uint64 { return r.vals.nodes.hold() + r.vals.tvals.hold() }
func (r *skipRecord) dropVals() uint64 { return r.vals.nodes.drop() + r.vals.tvals.drop() }

// skipVals are the elements of a walk: nodes in a Node parse, tvals in a typed one (typed).
type skipVals struct {
	nodes walkVals[*valueimpl.Node]
	tvals walkVals[any]
	typed bool
}

// valBegin resets the elements of the walk that begins.
func (w *skipWalk) valBegin() {
	w.vals.typed = false
	w.vals.nodes.placed, w.vals.tvals.placed = false, false
	w.vals.nodes.vals, w.vals.tvals.vals = w.vals.nodes.vals[:0], w.vals.tvals.vals[:0]
}

// valCount returns the number of elements the walk collected.
func (w *skipWalk) valCount() int {
	if w.vals.typed {
		return len(w.vals.tvals.vals)
	}
	return len(w.vals.nodes.vals)
}

// valPlace places the elements of the walk, then those of the record it took (hit), for its list.
func (w *skipWalk) valPlace(p *Parser, hit bool) {
	if w.vals.typed {
		w.vals.tvals.buf, w.vals.tvals.lo = placeVals(p, w.vals.tvals.vals, w.hit.vals.tvals, hit)
		w.vals.tvals.placed = true
		return
	}
	w.vals.nodes.buf, w.vals.nodes.lo = placeVals(p, w.vals.nodes.vals, w.hit.vals.nodes, hit)
	w.vals.nodes.placed = true
}

// valLink sets the elements of the record r of the visit at vi elements: the placed list from there on.
func (w *skipWalk) valLink(r *skipRecord, vi int) {
	if i := w.vals.nodes.lo + vi; w.vals.nodes.placed && i < len(w.vals.nodes.buf.a) {
		r.vals.nodes = valSuffix[*valueimpl.Node]{w.vals.nodes.buf, i} // (an empty suffix keeps nothing alive)
	}
	if i := w.vals.tvals.lo + vi; w.vals.tvals.placed && i < len(w.vals.tvals.buf.a) {
		r.vals.tvals = valSuffix[any]{w.vals.tvals.buf, i}
	}
}

// valHeld returns the bytes of the elements that the walk gathered, each at the size of its type, which
// the memory limit counts (walkBytes).
func (w *skipWalk) valHeld() uint64 {
	return uint64(len(w.vals.nodes.vals))*ptrBytes + uint64(len(w.vals.tvals.vals))*anyBytes
}

// valEnd drops the elements of the walk that ended.
func (w *skipWalk) valEnd() {
	clear(w.vals.nodes.vals)
	clear(w.vals.tvals.vals)
	w.vals.nodes.vals, w.vals.nodes.buf = w.vals.nodes.vals[:0], nil
	w.vals.tvals.vals, w.vals.tvals.buf = w.vals.tvals.vals[:0], nil
}

// skipOn reports whether the parse records skip runs: the library does outside the missing-token
// mode, whose walks depend on the insertions before them, as the reference parser does.
func (p *Parser) skipOn() bool { return !p.Inserting() }

// skipMut reports whether the parse breaks the part of the records that k names: the library breaks none.
func (p *Parser) skipMut(int) bool { return false }

// mutateSkipRecord breaks the record r reused at pos as the parse's mutant names: none for the library.
func (p *Parser) mutateSkipRecord(*skipRecord, int) {}

// dropsRecord reports whether the parse drops the slot mark or record of pos instead of storing it,
// one below the commit point of a reader parse: the library has no commit points yet.
func (p *Parser) dropsRecord(int) bool { return false }

// recordFloor checks a lookup of a record or a slot mark at pos against the commit point of a reader
// parse: the library has no commit points yet.
func (p *Parser) recordFloor(int) {}

// noteStored records that a skip record starts at pos, for the memory limit of a budget.
func (p *Parser) noteStored(pos int) {
	if p.countsMemory() {
		p.Control.noteStored(pos)
	}
}

// runCold is the state of a run site (and lookahead state) before it keeps records: the furthest
// position that its walks passed, among the walks that RunWalked was told of. A site turns hot when a
// walk begins below that position and walks the hot span or more of the input below it. A walk of a
// site that is not hot costs its length, and the part of it below the furthest position is under the
// hot span or the site turns hot, so the walks of a cold site cost in total at most the input length
// plus the hot span for each walk: linear in the input and the number of walks, however the walks
// alternate. A site that turns hot pays for records instead, and a run site whose walks never go back,
// as in a list parsed once, keeps no records.
//
// A walk shorter than the hot span does not count, but the length of a walk in characters costs a read of its
// bytes, and it matters only once a later walk goes back below its end. So the site keeps the walks whose
// bytes leave their length open (openWalk) until then. Their ends ascend, so among them only the last long
// one matters, and there are at most as many as walks of the site and as bytes of the input.
type runCold struct {
	// end is the furthest end of the walks known to be long, and top that of all, with the open ones.
	end, top int
	// open[:n] are the walks that passed end whose length is not known, by their ends and by their starts.
	// The length of open is the number of them at which one is settled (growOpenWalks). It starts at 0 in
	// each parse, whatever storage an earlier parse left behind it, so n is the same in every parse of an
	// input.
	open []openWalk
	n    int
	hot  bool
}

// openWalk is a walk of a run site of at least the hot span in bytes, but of fewer than utf8.UTFMax times
// that, so that it can have fewer characters: its start, and its length in bytes in the low openWalkBits.
type openWalk uint64

const openWalkBits = 16

func (w openWalk) start() int { return int(w >> openWalkBits) }
func (w openWalk) end() int   { return int(w>>openWalkBits) + int(w&(1<<openWalkBits-1)) }

// RunWalked ends the walk of a run site that was not hot, which began at start and ended at the current
// position. A walk that began below the furthest position that the walks of the site passed walks input
// again, and the site turns hot when it walks the hot span of it below that position. A walk of fewer
// characters than the hot span changes nothing, and the caller does not pass one of fewer bytes.
func (p *Parser) RunWalked(site, start int) {
	if !p.skipOn() {
		return
	}
	i, end, span := p.runIndex(site), p.Pos, p.runHotSpan()
	if i < len(p.runCold) {
		if c := &p.runCold[i]; min(end, c.top)-start < span && p.passWalk(c, start, end, span) {
			return
		}
	}
	p.walkedAgain(i, start, end, span)
}

// passWalk makes end, which is past top, the furthest end of the walks of c, for the walk from start. It
// reports whether it did: it does nothing when the walk is open and there is no room for it.
func (p *Parser) passWalk(c *runCold, start, end, span int) bool {
	if end-start >= span*utf8.UTFMax || end <= p.posFast {
		c.end, c.top, c.n = end, end, 0
		return true
	}
	if uint(c.n) >= uint(len(c.open)) {
		return false
	}
	c.open[c.n] = openWalk(start)<<openWalkBits | openWalk(end-start)
	c.n++
	c.top = end
	return true
}

// walkedAgain is the rest of RunWalked for the state at the index i: for a walk that may walk the hot span
// again, and where the state or the room for an open walk is still to be made.
func (p *Parser) walkedAgain(i, start, end, span int) {
	if i >= len(p.runCold) {
		// One table for all the sites: grown to twice the index, it is made once for most programs.
		grown := make([]runCold, max(16, 2*(i+1)))
		copy(grown, p.runCold)
		p.runCold = grown
	}
	c := &p.runCold[i]
	if min(end, c.top)-start >= span {
		// The furthest end has to be known.
		p.settleWalks(c, span)
		if p.walkReaches(start, min(end, c.end), span) {
			c.hot = true
			p.noteHot()
		}
	}
	if end > c.end && !p.passWalk(c, start, end, span) {
		p.growOpenWalks(c, span)
		p.passWalk(c, start, end, span)
	}
}

// settleWalks finds the furthest end of the long walks among the open ones, and leaves none open. It reads
// each open walk at most once, and none before the last long one.
func (p *Parser) settleWalks(c *runCold, span int) {
	for k := c.n - 1; k >= 0; k-- {
		if w := c.open[k]; p.walkReaches(w.start(), w.end(), span) {
			c.end = w.end()
			break
		}
	}
	c.top, c.n = c.end, 0
}

// growOpenWalks makes room for an open walk of c, which has none. If the last open walk is long, it leaves
// the others without effect, so a site with many long walks keeps few of them. Otherwise that walk goes and
// the room doubles, so the walks read here are few.
func (p *Parser) growOpenWalks(c *runCold, span int) {
	if c.n > 0 {
		c.n--
		if w := c.open[c.n]; p.walkReaches(w.start(), w.end(), span) {
			c.end, c.n = w.end(), 0
			return
		}
	}
	size := max(64, 2*len(c.open))
	if size > cap(c.open) {
		c.open = append(make([]openWalk, 0, size), c.open[:c.n]...)
	}
	c.open = c.open[:size]
}

// settleWalksBefore settles the open walks that began before the offset floor, whose input a stream is
// about to discard: no later walk starts before floor, so the walks that ended by then have no effect.
func (p *Parser) settleWalksBefore(floor int) {
	span := p.runHotSpan()
	for i := range p.runCold {
		c := &p.runCold[i]
		k := 0
		for k < c.n && c.open[k].start() < floor {
			k++
		}
		for j := k - 1; j >= 0 && c.open[j].end() > floor; j-- {
			if w := c.open[j]; p.walkReaches(w.start(), w.end(), span) {
				c.end = w.end()
				break
			}
		}
		c.n = copy(c.open, c.open[k:c.n])
		if c.n == 0 {
			c.top = c.end
		}
	}
}

// openWalkBytes returns the bytes of the open walks, for the memory limit.
func (p *Parser) openWalkBytes() uint64 {
	n := 0
	for i := range p.runCold {
		n += p.runCold[i].n
	}
	return uint64(n) * uint64(unsafe.Sizeof(openWalk(0)))
}

// keepRunCold returns the states of the run sites that the next parse starts with: the table t and the
// storage of its open walks, as far as they fit the budget b.
func keepRunCold(b *keepBudget, t []runCold) []runCold {
	if !b.keep(uint64(len(t)) * uint64(unsafe.Sizeof(runCold{}))) {
		return nil
	}
	for i := range t {
		t[i] = runCold{open: keepFlat(b, t[i].open, uint64(unsafe.Sizeof(openWalk(0))))}
	}
	return t
}

// walkReaches reports whether the input from start to end has at least span units of the position unit, as
// the positions of start and end would tell. It converts neither: a parse that builds no tree may need no
// position, and a conversion would build the index of the positions for it. It reads the bytes only where
// their number leaves the answer open, and those are fewer than utf8.UTFMax for each unit of the span.
func (p *Parser) walkReaches(start, end, span int) bool {
	n := end - start
	if n < span || n >= span*utf8.UTFMax || end <= p.posFast {
		return n >= span
	}
	var walk string
	if s := p.Stream; s != nil {
		b := s.bs[start-s.base : end-s.base]
		walk = unsafe.String(unsafe.SliceData(b), len(b)) // read here only, before the window moves
	} else {
		walk = p.Src[start:end]
	}
	// Each byte that is no continuation byte starts a character, in invalid UTF-8 too, where a
	// continuation byte can be a character of its own: most long walks need no exact count.
	return leadBytes(walk) >= span || utf8.RuneCountInString(walk) >= span
}

// runHotSpan is the hot span of the run sites of the parse: RunHotSpan.
func (p *Parser) runHotSpan() int { return RunHotSpan }

// noteHot records that a run site turned hot. The library counts nothing.
func (p *Parser) noteHot() {}

// examinedRange returns the input range [from, examined) that the active rule call examined in a
// Document parse (docLow, docExamined). Each is tracked only where the parse tracks it.
func (p *Parser) examinedRange() (from, examined int) { return p.docLow, p.docExamined }

// isolateRange starts the examined range of an iteration at pos, which the Document parse tracks.
func (p *Parser) isolateRange(pos int) {
	if p.Document != nil {
		p.docLow = pos
	}
	if p.track {
		p.docExamined = pos
	}
}

// widenRange extends the examined range back to from and forward to examined.
func (p *Parser) widenRange(from, examined int) {
	p.docLow, p.docExamined = min(from, p.docLow), max(examined, p.docExamined)
}

// bindVar sets the variable slot to val (a walk that reuses a record binds the variables it left).
func (p *Parser) bindVar(slot int, val any) { p.bind(slot, val) }

// envSlotValues returns the current values of the variables in slots.
func (p *Parser) envSlotValues(slots []int) []any { return p.envValues(slots) }

// hashWalkKey hashes the values of the variables of a walk's key.
func (p *Parser) hashWalkKey(vals []any) uint64 { return p.hashMemoKey(0, 0, vals) }

// runKeyOf returns the key of the run site, which is keyed by the variables.
func (p *Parser) runKeyOf(site int) *runKeySlots { return p.g.runKey(site) }

// suffixCopied counts the units of a copy of n elements of a record's suffix, under logical units.
func (p *Parser) suffixCopied(n int) {
	if p.units.on {
		p.unitsSized(n) // a suffix copy (design record 076)
	}
}

// countsWalks reports whether the parse counts the events of its walks, their keys and the records that
// they take: under logical units.
func (p *Parser) countsWalks() bool { return p.units.on }

// countWalk counts the n units of an event of a walk, its key (walkKeyUnits) or the record that it
// takes, and checks the counter.
func (p *Parser) countWalk(n uint64) { p.unitsSized(int(n)) }

// skipStep is a step of the bookkeeping of a walk, which is no logical event: it counts nothing.
func (p *Parser) skipStep() {}

// SkipBegin starts a walk of the skip-run site at the current position.
func (p *Parser) SkipBegin(site int) { p.skipBegin(site, false, false) }

// RunBegin starts a walk of the hot run site at the current position. build reports that its
// iterations have values (SkipValue), which SkipKids gathers in a list, and keyEnv that its records
// are keyed by the values of the variables of the site's run key (Grammar.SetRunKey).
func (p *Parser) RunBegin(site int, build, keyEnv bool) { p.skipBegin(site, build, keyEnv) }

// RunBegin is the Parser's RunBegin in a typed parse, whose values SkipValue and SkipKids take.
func (p *TParser) RunBegin(site int, build, keyEnv bool) {
	p.skipBegin(site, build, keyEnv)
	p.walk().vals.typed = true
}

// SkipValue adds the value of the iteration that matched. Nodes in records are shared by the lists
// that reuse them; they are final when made, as no element of a repetition is marked (Shaper.Own).
func (p *Parser) SkipValue(v *valueimpl.Node) {
	w := p.walk()
	w.vals.nodes.vals = append(w.vals.nodes.vals, v)
}

// SkipValue is the Parser's SkipValue for a typed value.
func (p *TParser) SkipValue(v any) {
	w := p.walk()
	w.vals.tvals.vals = append(w.vals.tvals.vals, v)
}

// SkipKids is flow.skipKids: it ends a walk begun with build as SkipEnd does, and returns the values of
// its iterations, then those of the record it took, as a child list. The list may share its elements
// with the lists of other walks. Like Kids it charges nothing: the values that the parse gathers,
// takes off, places in records and drops are not an item of the cost (spec/runtime/parsing.md#cost);
// each is moved a constant number of times for the iteration that gathered it or the record that holds it.
func (p *Parser) SkipKids() []*valueimpl.Node {
	p.skipEnd()
	w := p.walk()
	kids := endVals(p, &w.vals.nodes, p.Nodes)
	w.valEnd()
	p.skipN--
	return kids
}

// SkipKids is the Parser's SkipKids in a typed parse.
func (p *TParser) SkipKids() []any {
	p.skipEnd()
	w := p.walk()
	kids := endVals(p.Parser, &w.vals.tvals, p.NewVals)
	w.valEnd()
	p.skipN--
	return kids
}
