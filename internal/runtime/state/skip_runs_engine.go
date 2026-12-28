package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The parts of the skip runs that only the engine has: its element types (the engine's nodes), its
// budget and its tuning (the mutants of Tuning.SkipMut, the gate of the skip runs, and the hot span),
// the examined range of a parse, which it always tracks, and the entry points of its walks. The shared
// skip-run mechanisms (skip_walks.go, skip_records.go, skip_vals.go) call the hooks below, which the
// library's file of the same name implements for its own state.

// The mutants of Tuning.SkipMut, under the names the engine's tests and tuning use. They are the shared
// mechanisms' constants (skip_records.go), which the library never sets.
const (
	SkipKeepPos      = skipKeepPos
	SkipNoExpected   = skipNoExpected
	SkipNoExamined   = skipNoExamined
	SkipNoFrom       = skipNoFrom
	SkipNeverRecord  = skipNeverRecord
	SkipKeyEnvObject = skipKeyEnvObject
	SkipDocLate      = skipDocLate
	SkipDocCold      = skipDocCold
	SkipDocCopy      = skipDocCopy
	SkipDocWhole     = skipDocWhole
	SkipNoMinimum    = skipNoMinimum
	SkipNoEmptyLast  = skipNoEmptyLast
)

// PruneSkipRecords drops the records of the positions before pos, where a stream that committed at pos
// never parses again.
func (p *Parser) PruneSkipRecords(pos int) { p.pruneSkipRecords(pos) }

// walkElem is an iteration of a Document walk, as the runs of the engine keep it (docSeq).
type walkElem = RunElem

// walkParts are the iterations of a Document walk.
type walkParts = RunParts

// newWalkElem returns the iteration from start to end whose evaluation examined [from, examined), with
// the farthest failure far and its expectations exp.
func newWalkElem(start, end, from, examined, far int, exp []ExpID) walkElem {
	return walkElem{Start: start, end: end, From: from, examined: examined, far: far, exp: exp}
}

// walkElemStart returns the start of the iteration e.
func walkElemStart(e walkElem) int { return e.Start }

// walkElemEnd returns the end of the iteration e.
func walkElemEnd(e walkElem) int { return e.end }

// recVals are the elements of a record: the nodes of the engine's values.
type recVals = valSuffix[*valueimpl.Node]

// valBytes returns the bytes of the buffer of the elements of r unless seen has it, and adds it to
// seen (recountSkipBytes).
func (r *skipRecord) valBytes(seen map[any]struct{}) uint64 { return r.vals.bufBytes(seen) }

// skipVals are the elements of a walk: the nodes of the engine's values.
type skipVals = walkVals[*valueimpl.Node]

// valBegin resets the elements of the walk that begins.
func (w *skipWalk) valBegin() {
	w.vals.vals = w.vals.vals[:0]
	w.vals.placed = false
}

// valCount returns the number of elements the walk collected.
func (w *skipWalk) valCount() int { return len(w.vals.vals) }

// valPlace places the elements of the walk, then those of the record it took (hit), for its list.
func (w *skipWalk) valPlace(p *Parser, hit bool) {
	w.vals.buf, w.vals.lo = placeVals(p, w.vals.vals, w.hit.vals, hit)
	w.vals.placed = true
}

// valLink sets the elements of the record r of the visit at vi elements: the placed list from there on.
func (w *skipWalk) valLink(r *skipRecord, vi int) {
	if i := w.vals.lo + vi; w.vals.placed && i < len(w.vals.buf.a) {
		r.vals = valSuffix[*valueimpl.Node]{w.vals.buf, i} // (an empty suffix keeps nothing alive)
	}
}

// docList reports that the walk keeps the list of its values in its Document sequence (docSeq): a walk
// of a Document parse that builds values.
func (p *Parser) docList(w *skipWalk) bool { return p.docWalks() && w.build }

// docVals returns the values of the walk's own iterations, for its Document sequence.
func (w *skipWalk) docVals() []*valueimpl.Node { return w.vals.vals }

// valCap returns the capacity of the elements of the walk, which the memory limit counts.
func (w *skipWalk) valCap() int { return cap(w.vals.vals) }

// valEnd drops the elements of the walk that ended.
func (w *skipWalk) valEnd() {
	clear(w.vals.vals)
	w.vals.vals, w.vals.buf = w.vals.vals[:0], nil
}

// skipOn reports whether the parse records skip runs: it does not under Tuning.SkipOff, nor when it
// inserts missing tokens.
func (p *Parser) skipOn() bool { return !p.tune.SkipOff && p.Missing == nil }

// skipMut reports whether the parse breaks the part of the records that k names (Tuning.SkipMut).
func (p *Parser) skipMut(k int) bool { return p.tune.SkipMut == k }

// mutateSkipRecord breaks the record r reused at pos as the parse's mutant names: the record keeps
// nothing of the part that the mutant leaves out.
func (p *Parser) mutateSkipRecord(r *skipRecord, pos int) {
	switch p.tune.SkipMut {
	case SkipKeepPos:
		r.end = pos
	case SkipNoExpected:
		r.exp = nil
	case SkipNoExamined:
		r.examined = pos
	case SkipNoFrom:
		r.from = pos
	}
}

// dropsRecord reports whether the parse drops the slot mark or record of pos instead of storing it:
// a reader parse drops those below its commit point (readerCommits). p may be nil.
func (p *Parser) dropsRecord(pos int) bool { return p != nil && pos < p.CommitPoint }

// noteStored records that a skip record starts at pos, for the memory limit of a budget. p may be nil.
func (p *Parser) noteStored(pos int) {
	if BudgetControlsEnabled && p != nil && p.Control != nil {
		p.Control.noteStored(pos)
	}
}

// position is the position of the offset off, for the shared walks: the engine reads code points, so
// an offset is its position.
func (p *Parser) position(off int) int { return off }

// runHotSpan is the hot span of the run sites of the parse (Tuning.RunHotSpan).
func (p *Parser) runHotSpan() int { return p.tune.RunHotSpan() }

// docWalks reports whether the walks of the parse are those of a Document parse, which keep the starts
// of their iterations and whose sites are hot from the start.
func (p *Parser) docWalks() bool { return p.Runs != nil }

// noteWalkHit counts a walk that took the rest from a record (SkipHit), and whether it was a walk
// without values that took the record of a walk with values: build tells that the walk builds values,
// and list that the record holds them.
func (p *Parser) noteWalkHit(build, list bool) {
	if st := p.tune.Stats; st != nil {
		st.WalkHits.Add(1)
		if !build && list {
			st.ValueFreeHits.Add(1)
		}
	}
}

// noteVisit counts, for a parse with Tuning.Visits, that the walk w evaluated an iteration at pos with the
// key k, after which it went on: every iteration but the one that ended the walk.
func (p *Parser) noteVisit(w *skipWalk, pos int, k walkKey) {
	if m := p.tune.Visits; m != nil {
		m[SkipVisitKey{Table: w.table, Pos: pos, Key: k.h, Build: w.build}]++
	}
}

// noteHot counts a run site that turned hot.
func (p *Parser) noteHot() {
	if st := p.tune.Stats; st != nil {
		st.RunHotTurns.Add(1)
	}
}

// examinedRange returns the input range [from, examined) that the current evaluation examined (lw, Hw).
func (p *Parser) examinedRange() (from, examined int) { return p.lw, p.Hw }

// isolateRange starts the examined range of an iteration at pos.
func (p *Parser) isolateRange(pos int) { p.lw, p.Hw = pos, pos }

// widenRange extends the examined range back to from and forward to examined.
func (p *Parser) widenRange(from, examined int) {
	p.Hw, p.lw = max(examined, p.Hw), min(from, p.lw)
}

// bindVar sets the variable slot to val.
func (p *Parser) bindVar(slot int, val any) { p.Bind(slot, val) }

// envSlotValues returns the current values of the variables in slots.
func (p *Parser) envSlotValues(slots []int) []any { return p.EnvValues(slots) }

// hashWalkKey hashes the values of the variables of a walk's key, as a memo key of a rule that is not
// silent.
func (p *Parser) hashWalkKey(vals []any) uint64 { return p.hashMemoKey(0, 0, false, vals) }

// runKeyOf returns the key of the run site, which is keyed by the variables.
func (p *Parser) runKeyOf(site int) *runKeySlots { return p.Prog.runKeySlots(site) }

// suffixCopied counts the units of a copy of n elements of a record's suffix under limit controls:
// a suffix copy is an event of one unit for each element, counted before the copy
// (spec/runtime/parsing.md#run-sites). copySpend counts nothing in the engine.
func (p *Parser) suffixCopied(n int) {
	if p.controlled() {
		p.Control.Charge(uint64(n))
	}
}

// countsWalkKeys reports whether the parse counts the keys of its walks: under limit controls.
func (p *Parser) countsWalkKeys() bool { return p.controlled() }

// countWalkKey counts the n units of a walk's key (walkKeyUnits).
func (p *Parser) countWalkKey(n uint64) { p.Control.Charge(n) }

// skipStep is a step of the bookkeeping of a walk, which is no event: it counts nothing.
func (p *Parser) skipStep() {}

// SkipBegin starts a walk of the site at the current position. keyEnv reports that the records of the
// site are keyed by the variables (skipWalk.key).
func (p *Parser) SkipBegin(site int, keyEnv bool) { p.skipBegin(site, false, keyEnv) }

// SkipBeginList starts a walk of the site, whose iterations have values (SkipValue) that SkipEndList
// gathers in a list.
func (p *Parser) SkipBeginList(site int, keyEnv bool) { p.skipBegin(site, true, keyEnv) }

// SkipValue adds the value of the iteration that matched. Nodes in records are shared by the lists
// that reuse them, so a node that the rule that made it may still change is final from here.
func (p *Parser) SkipValue(v *valueimpl.Node) {
	w := p.walk()
	if v != nil {
		nodes.D(v).SetFresh(false)
	}
	w.vals.vals = append(w.vals.vals, v)
}

// SkipEndList ends a walk begun with SkipBeginList as SkipEnd does, and returns the list node of the
// values of its iterations, then those of the record it took, for the range from start to the current
// position (flow.skipList), or nil if build is false, dropping the gathered values uncharged. In a
// Document parse the list is that of the walk's sequence (docSeq), which shares the elements that the
// walk took from a record and the spans that its run reused, so the work is linear in the walk's own
// iterations and logarithmic in the rest; it is counted where the sequence is made. Elsewhere it is the
// list of SkipKids. It charges nothing, as SkipKids.
func (p *Parser) SkipEndList(start int, build bool) *valueimpl.Node {
	if !build {
		p.SkipEnd()
		return nil
	}
	p.skipEnd()
	w := p.walk()
	var n *valueimpl.Node
	if l, ok := p.walkSeq(); ok {
		n = p.runListNode(l, start)
	} else {
		nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
		nd.InitElems(endVals(p, &w.vals, p.Nodes))
		n = p.NewNode(nd)
	}
	w.valEnd()
	p.skipN--
	return n
}

// SkipEndDrop is flow.skipEnd: it ends the walk as SkipEnd does and drops the values that a walk begun
// with SkipBeginList gathered, uncharged.
func (p *Parser) SkipEndDrop() { p.SkipEndList(0, false) }

// SkipKids is flow.skipKids: it ends a walk begun with SkipBeginList as SkipEnd does, and returns the
// values of its iterations, then those of the record it took, as a child list. The list may share its
// elements with the lists of other walks. Like Parser.Kids it charges nothing: the values that the parse
// gathers, takes off, copies into records and drops are not an item of the cost
// (spec/runtime/parsing.md#cost); each is moved a constant number of times for the iteration that
// gathered it or the record that holds it. A Document parse ends its walks with SkipEndList, which
// shares the list of the walk's sequence; here it is copied out of it.
func (p *Parser) SkipKids() []*valueimpl.Node {
	p.skipEnd()
	w := p.walk()
	var kids []*valueimpl.Node
	if l, ok := p.walkSeq(); ok {
		kids = runListAppend(p, p.Nodes(runListLen(l))[:0], l)
	} else {
		kids = endVals(p, &w.vals, p.Nodes)
	}
	w.valEnd()
	p.skipN--
	return kids
}

// get and put are getSkip and putSkip for the slots of a site whose walks are not keyed by the
// variables, such as a scan site; env is always nil.
func (s *skipSlots) get(pos int, env *Env) skipRecord {
	if env != nil {
		panic("skipSlots.get: a keyed walk goes through Parser.getSkip")
	}
	return (*Parser)(nil).getSkip(s, pos, walkKey{})
}

func (s *skipSlots) put(pos int, env *Env, r skipRecord) {
	if env != nil {
		panic("skipSlots.put: a keyed walk goes through Parser.putSkip")
	}
	(*Parser)(nil).putSkip(s, pos, walkKey{}, r)
}
