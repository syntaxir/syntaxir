package libgo

import (
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The parts of the skip runs that only the library has: its element types (a Node parse collects
// nodes, a typed one any values), the examined range of a Document parse, and the entry points of
// generated parsers. The shared skip-run mechanisms (skip_walks.go, skip_records.go) call
// the hooks below, which the engine's file of the same name implements for its own state.

// RunHotSpan is the length of input that a walk of a run site may walk again, below the furthest point
// that the walks before it reached, before the site turns hot: the engine's, a constant of the charge
// model ("Run Sites" in spec/runtime/parsing.md). A walk shorter than that neither turns a site hot nor
// can walk that far again, so generated code passes only the longer ones to RunWalked. Tests that run the
// hot path on short inputs build their parsers against a copy of the library with a lower value.
const RunHotSpan = 64

// recVals are the elements of a record: nodes in a Node parse, tvals in a typed one.
type recVals struct {
	nodes recNodes
	tvals recTvals
}

// recTvals are the typed values of a record: the suffix of the chunked list of its walk from the element at.
// Like recNodes, the walk and its records share the list, so a record takes no copy.
type recTvals struct {
	list *valueimpl.Chunked[any]
	at   int
}

// typedShift is the Shifter of a typed list. A list of typed values is never shifted during the parse:
// the distances of its slots stay 0, because a typed value that a Document moves is a moved copy (tmove)
// that the record holds, not a shifted slot. So typedShift is reached only by a bug in the chunk
// algorithms, and it panics then; it never checks user input.
func typedShift(x *any, d int32) *any {
	panic("typed list: a value moved by a non-zero distance during the parse")
}

// typedPtrs returns pointers to copies of vals, held in one slice, which a chunked list of typed values holds, so
// that the list does not share the walk's slice that the end of the walk clears.
func typedPtrs(vals []any) []*any {
	held := append([]any(nil), vals...)
	out := make([]*any, len(held))
	for i := range held {
		out[i] = &held[i]
	}
	return out
}

// recNodes are the nodes of a record: the suffix of the chunked list of its walk from the element at.
// Its walk and every record of the walk share that list, so a record takes no copy.
type recNodes struct {
	list *valueimpl.Chunked[valueimpl.Node]
	at   int
}

// valBytes returns the bytes of the nodes of the elements of r that seen does not have, and adds them
// to seen (recountSkipBytes): the entries of the chunk nodes that hold the suffix of the record.
func (r *skipRecord) valBytes(seen map[any]struct{}) uint64 {
	return uint64(r.vals.nodes.list.Unseen(seen))*ptrBytes + uint64(r.vals.tvals.list.Unseen(seen))*ptrBytes
}

// walkVals are the elements that a walk collected (vals). placed reports that the walk placed its list, so that the
// records of the walk share it.
type walkVals[T any] struct {
	vals   []T
	placed bool
}

// endVals returns the list of the values of a walk that ended without placing its list: a copy of vals in storage
// that alloc makes; it then drops vals.
func endVals[T any](wv *walkVals[T], alloc func(int) []T) []T {
	kids := alloc(len(wv.vals))
	copy(kids, wv.vals)
	clear(wv.vals)
	wv.vals = wv.vals[:0]
	return kids
}

// skipVals are the elements of a walk: nodes in a Node parse, tvals in a typed one (typed). The nodes
// are the walk's own, vals, and once placed the chunked list of them and the suffix of the record it took.
type skipVals struct {
	nodes walkVals[*valueimpl.Node]
	list  *valueimpl.Chunked[valueimpl.Node]
	tvals walkVals[any]
	tlist *valueimpl.Chunked[any]
	typed bool
}

// valBegin resets the elements of the walk that begins.
func (w *skipWalk) valBegin() {
	w.vals.typed = false
	w.vals.nodes.placed, w.vals.tvals.placed = false, false
	w.vals.nodes.vals, w.vals.tvals.vals = w.vals.nodes.vals[:0], w.vals.tvals.vals[:0]
	w.vals.list, w.vals.tlist = nil, nil
}

// valCount returns the number of elements the walk collected.
func (w *skipWalk) valCount() int {
	if w.vals.typed {
		return len(w.vals.tvals.vals)
	}
	return len(w.vals.nodes.vals)
}

// valPlace places the elements of the walk for its list: its own nodes as a chunked list, joined with
// the suffix of the record it took (hit). The length of the list is checked before any of it is built,
// and the nodes the list creates are counted in skipBytes.
func (w *skipWalk) valPlace(p *Parser, hit bool) {
	if w.vals.typed {
		rn, taken := w.hit.vals.tvals, 0
		if hit {
			taken = rn.list.Len() - rn.at
		}
		p.checkListLen(len(w.vals.tvals.vals) + taken)
		own, made := valueimpl.NewChunkedCounted(typedPtrs(w.vals.tvals.vals))
		p.skipBytes += uint64(made.Entries) * ptrBytes
		list := own
		if taken > 0 {
			tail, cut := rn.list.SuffixCounted(rn.at, typedShift)
			p.skipBytes += uint64(cut.Entries) * ptrBytes
			j, joined := valueimpl.JoinCounted(own, tail, typedShift)
			p.skipBytes += uint64(joined.Entries) * ptrBytes
			list = j
		}
		w.vals.tlist = list
		w.vals.tvals.placed = true
		if placedHook != nil {
			placedHook()
		}
		return
	}
	rn, taken := w.hit.vals.nodes, 0
	if hit {
		taken = rn.list.Len() - rn.at
	}
	p.checkListLen(len(w.vals.nodes.vals) + taken)
	own, made := valueimpl.NewChunkedCounted(w.vals.nodes.vals)
	p.skipBytes += uint64(made.Entries) * ptrBytes
	list := own
	if taken > 0 {
		tail, cut := rn.list.SuffixCounted(rn.at, p.shift)
		p.skipBytes += uint64(cut.Entries) * ptrBytes
		list = p.joinNodes(own, tail)
	}
	w.vals.list = list
	w.vals.nodes.placed = true
}

// maxListLen is the most elements of a list that a parse builds: the maximum list length, valueimpl.MaxLen
// (spec/runtime/parsing.md#limits). It is a variable only so that a test can reach the LimitLength error with short
// lists; nothing else changes it.
var maxListLen uint64 = valueimpl.MaxLen

// checkListLen fails the parse with LimitLength if a list of n elements is longer than the maximum
// list length, as a fatal error: no list is built beyond it.
func (p *Parser) checkListLen(n int) {
	if uint64(n) > maxListLen {
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitLength, Limit: maxListLen, Requested: uint64(n)}})
	}
}

// joinNodes joins the chunked lists a and b, and counts the nodes that the join creates in skipBytes.
func (p *Parser) joinNodes(a, b *valueimpl.Chunked[valueimpl.Node]) *valueimpl.Chunked[valueimpl.Node] {
	j, made := valueimpl.JoinCounted(a, b, p.shift)
	p.skipBytes += uint64(made.Entries) * ptrBytes
	return j
}

// valLink sets the elements of the record r of the visit at vi elements: the placed list from there on.
func (w *skipWalk) valLink(r *skipRecord, vi int) {
	if w.vals.nodes.placed && vi < w.vals.list.Len() {
		r.vals.nodes = recNodes{list: w.vals.list, at: vi} // (an empty suffix keeps nothing alive)
	}
	if w.vals.tvals.placed && vi < w.vals.tlist.Len() {
		r.vals.tvals = recTvals{list: w.vals.tlist, at: vi}
	}
}

// valCap returns the capacity of the elements of the walk, which the memory limit counts.
func (w *skipWalk) valCap() int { return cap(w.vals.nodes.vals) + cap(w.vals.tvals.vals) }

// valEnd drops the elements of the walk that ended.
func (w *skipWalk) valEnd() {
	clear(w.vals.nodes.vals)
	clear(w.vals.tvals.vals)
	w.vals.nodes.vals, w.vals.nodes.placed = w.vals.nodes.vals[:0], false
	w.vals.list, w.vals.tlist = nil, nil
	w.vals.tvals.vals, w.vals.tvals.placed = w.vals.tvals.vals[:0], false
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

// countsWalkKeys reports whether the parse counts the keys of its walks: under logical units.
func (p *Parser) countsWalkKeys() bool { return p.units.on }

// countWalkKey counts the n units of a walk's key (walkKeyUnits) and checks the counter.
func (p *Parser) countWalkKey(n uint64) { p.unitsSized(int(n)) }

// skipStep is a step of the bookkeeping of a walk, which is no logical event: it counts nothing.
func (p *Parser) skipStep() {}

// SkipBegin starts a walk of the skip-run site at the current position.
func (p *Parser) SkipBegin(site int) { p.skipBegin(site, false, false) }

// RunBegin starts a walk of the hot run site at the current position. build reports that its
// iterations have values (SkipValue), which SkipList gathers in a list, and keyEnv that its records
// are keyed by the values of the variables of the site's run key (Grammar.SetRunKey).
func (p *Parser) RunBegin(site int, build, keyEnv bool) { p.skipBegin(site, build, keyEnv) }

// RunBegin is the Parser's RunBegin in a typed parse, whose values SkipValue and SkipList take.
func (p *TParser) RunBegin(site int, build, keyEnv bool) {
	p.skipBegin(site, build, keyEnv)
	p.walk().vals.typed = true
}

// SkipValue adds the value of the iteration that matched. Nodes in records are shared by the lists
// that reuse them, so a node that the rule that made it may still change is final from here.
func (p *Parser) SkipValue(v *valueimpl.Node) {
	w := p.walk()
	if v != nil {
		D(v).SetFresh(false)
	}
	w.vals.nodes.vals = append(w.vals.nodes.vals, v)
}

// SkipValue is the Parser's SkipValue for a typed value.
func (p *TParser) SkipValue(v any) {
	w := p.walk()
	if n := AsTval(v); n != nil {
		n.TSetFresh(false)
	}
	w.vals.tvals.vals = append(w.vals.tvals.vals, v)
}

// SkipList is flow.skipList: it ends a walk begun with SkipBeginList as SkipEnd does, and returns the
// list node of the values of its iterations. The list shares the chunked list that the walk placed, so
// it is constant work once the walk has placed it; a hot walk uses it.
func (p *Parser) SkipList(start int) *valueimpl.Node {
	p.skipEnd()
	w := p.walk()
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	if w.vals.nodes.placed {
		nd.SetChunked(w.vals.list)
	} else {
		nd.InitElems(endVals(&w.vals.nodes, p.Nodes))
	}
	w.valEnd()
	p.skipN--
	return p.NewNode(nd)
}

// SkipList is flow.skipList in a typed parse: it ends a walk begun with SkipBeginList as SkipEnd does, and
// returns the list node from start to the current position. A walk that placed its list returns a lazy
// node: the node shares the chunked list of the walk and materializes its children on their first read
// (TSeq.TKids), so a walk whose enclosing branch fails never materializes them. Materializing charges
// nothing and adds no memory count; the chunk nodes were counted when the walk created them. A walk that
// placed nothing returns the node of its own values.
func (p *TParser) SkipList(start int) *TSeq {
	p.skipEnd()
	w := p.walk()
	var n *TSeq
	if w.vals.tvals.placed {
		n = p.NewNode(valueimpl.TypeList, start, p.Pos, nil)
		n.setLazy(&lazyKids{list: w.vals.tlist})
	} else {
		n = p.NewNode(valueimpl.TypeList, start, p.Pos, endVals(&w.vals.tvals, p.NewVals))
	}
	w.valEnd()
	p.skipN--
	return n
}
