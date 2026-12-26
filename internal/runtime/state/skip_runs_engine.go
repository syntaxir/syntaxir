package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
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
	SkipEarlyStore   = skipEarlyStore
	SkipIgnoreEnv    = skipIgnoreEnv
	SkipKeepEnv      = skipKeepEnv
	SkipAnyList      = skipAnyList
	SkipKeyEnvObject = skipKeyEnvObject
	SkipScanKeys     = skipScanKeys
	// SkipCopySuffix restores the suffix copy of the walks before the chunked lists: a hit copies the
	// suffix of the record flat and charges a unit for each element copied. It is outside the shared
	// constants, which the library never sets.
	SkipCopySuffix = skipCopySuffix
)

// skipCopySuffix is the mutant of SkipCopySuffix; no shared mechanism has its value.
const skipCopySuffix = 1 << 20

// PruneSkipRecords drops the records of the positions before pos, where a stream that committed at pos
// never parses again.
func (p *Parser) PruneSkipRecords(pos int) { p.pruneSkipRecords(pos) }

// recVals are the elements of a record: a list of the nodes of its walk, from the element at.
type recVals struct {
	list *valueimpl.Chunked[valueimpl.Node]
	at   int
}

// valBytes returns the bytes of the chunk nodes of the elements of r that seen does not have, and adds
// them to seen (recountSkipBytes).
func (r *skipRecord) valBytes(seen map[any]struct{}) uint64 {
	return uint64(r.vals.list.Unseen(seen)) * ptrBytes
}

// skipVals are the elements of a walk: the nodes of the engine's values, which the walk keeps as its own
// (vals) until it places them as a chunked list (list), joined with the suffix of the record it took.
type skipVals struct {
	vals   []*valueimpl.Node
	placed bool
	list   *valueimpl.Chunked[valueimpl.Node]
}

// valBegin resets the elements of the walk that begins.
func (w *skipWalk) valBegin() {
	w.vals.vals = w.vals.vals[:0]
	w.vals.placed = false
	w.vals.list = nil
}

// valCount returns the number of elements the walk collected.
func (w *skipWalk) valCount() int { return len(w.vals.vals) }

// valPlace places the elements of the walk for its list: its own nodes as a chunked list, joined with
// the suffix of the record it took (hit). The nodes the list creates are counted in skipBytes.
func (w *skipWalk) valPlace(p *Parser, hit bool) {
	if rn := w.hit.vals; p.skipMut(skipCopySuffix) && hit && rn.at < rn.list.Len() {
		w.vals.list = p.copySuffix(w.vals.vals, rn.list.AppendTo(nil, p.shift)[rn.at:])
		w.vals.placed = true
		return
	}
	own, made := valueimpl.NewChunkedCounted(w.vals.vals)
	p.skipBytes += uint64(made.Entries) * ptrBytes
	list := own
	if rn := w.hit.vals; hit && rn.at < rn.list.Len() {
		_, tail, cut := rn.list.SplitCounted(rn.at, p.shift)
		p.skipBytes += uint64(cut.Entries) * ptrBytes
		p.checkListLen(own.Len() + tail.Len())
		list = p.joinNodes(own, tail)
	}
	p.checkListLen(list.Len())
	w.vals.list = list
	w.vals.placed = true
}

// checkListLen fails the parse with LimitLength if a list of n elements is longer than the maximum
// list length, as a fatal error: no list is built beyond it.
func (p *Parser) checkListLen(n int) {
	if uint64(n) > valueimpl.MaxLen {
		panic(Fatal{Err: &runtime.LimitError{Kind: runtime.LimitLength, Limit: valueimpl.MaxLen, Requested: uint64(n)}})
	}
}

// joinNodes joins the chunked lists a and b, and counts the nodes that the join creates in skipBytes.
func (p *Parser) joinNodes(a, b *valueimpl.Chunked[valueimpl.Node]) *valueimpl.Chunked[valueimpl.Node] {
	j, made := valueimpl.JoinCounted(a, b, p.shift)
	p.skipBytes += uint64(made.Entries) * ptrBytes
	return j
}

// copySuffix is the mutant of SkipCopySuffix: the elements of the walk and the suffix of the record it
// took are copied flat into a new list, and each element of the suffix copied is charged a unit.
func (p *Parser) copySuffix(vals, tail []*valueimpl.Node) *valueimpl.Chunked[valueimpl.Node] {
	elems := append(append([]*valueimpl.Node(nil), vals...), tail...)
	p.suffixCopied(len(tail))
	list, made := valueimpl.NewChunkedCounted(elems)
	p.skipBytes += uint64(made.Entries) * ptrBytes
	p.checkListLen(list.Len())
	return list
}

// valLink sets the elements of the record r of the visit at vi elements: the placed list from there on.
func (w *skipWalk) valLink(r *skipRecord, vi int) {
	if w.vals.placed && vi < w.vals.list.Len() {
		r.vals = recVals{list: w.vals.list, at: vi} // (an empty suffix keeps nothing alive)
	}
}

// valCap returns the capacity of the elements of the walk, which the memory limit counts.
func (w *skipWalk) valCap() int { return cap(w.vals.vals) }

// valEnd drops the elements of the walk that ended.
func (w *skipWalk) valEnd() {
	clear(w.vals.vals)
	w.vals.vals, w.vals.placed, w.vals.list = w.vals.vals[:0], false, nil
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
// values of its iterations for the range from start to the current position (SkipList), or nil if
// build is false, dropping the gathered values uncharged.
func (p *Parser) SkipEndList(start int, build bool) *valueimpl.Node {
	if build {
		return p.SkipList(start)
	}
	p.SkipEnd()
	return nil
}

// SkipEndDrop is flow.skipEnd: it ends the walk as SkipEnd does and drops the values that a walk begun
// with SkipBeginList gathered, uncharged.
func (p *Parser) SkipEndDrop() { p.SkipEndList(0, false) }

// SkipList is flow.skipList: it ends a walk begun with SkipBeginList as SkipEnd does, and returns the
// list node of the values of its iterations. The list shares the chunked list that the walk placed, so it
// is constant work once the walk has placed it; the list is flattened only where a flat one is needed.
func (p *Parser) SkipList(start int) *valueimpl.Node {
	p.skipEnd()
	w := p.walk()
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	if w.vals.placed {
		nd.SetChunked(w.vals.list)
	} else {
		// The walk placed nothing, so its elements are its own values: they are the list.
		// Reachability is unshown: no grammar tried reaches this branch with values (the walk
		// must turn hot and then end with no visit and no hit). The copy is correct and cheap, and
		// TestSkipListContentsUnplaced stays as the check if the branch is reached.
		nd.InitElems(append([]*valueimpl.Node(nil), w.vals.vals...))
	}
	w.valEnd()
	p.skipN--
	return p.NewNode(nd)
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
