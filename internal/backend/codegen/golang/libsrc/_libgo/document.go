package libgo

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Document incrementally parses the configured start rule. It belongs to one
// goroutine; returned nodes may be shared with later parses.
//
// Of its fields and methods, BeginParse, EndParse, ResolveParseOptions, State are for generated parsers; not a stable API.
type Document struct {
	State    *documentState
	defaults parseOptions
	// parsing is set while a parse runs, whose observation callbacks must not
	// parse or edit the Document again (BeginParse).
	parsing bool
}

// DocumentBusy returned by a Parse, ParseValue or Edit of a Document that is
// already parsing. Only a trace callback of that parse can make one; parsers
// generated with observability export it as ErrDocumentBusy.
//
// DocumentBusy is for generated parsers; not a stable API.
var DocumentBusy = fmt.Errorf("document is already parsing")

func (d *Document) BeginParse() error {
	if d.parsing {
		return DocumentBusy
	}
	d.parsing = true
	return nil
}

func (d *Document) EndParse() { d.parsing = false }

// MakeDocument is for generated parsers; not a stable API.
func MakeDocument(root *Rule, text string, opts []sxirruntime.ParseOption) (d *Document, err error) {
	if witnessFeatures {
		useFeature(root.g, featureDocument)
	}
	o, err := ResolveOptions(root.g, opts)
	if err != nil {
		return nil, err
	}
	defer recoverParse(&d, &err)
	o = prepareText(o, text)
	// Construction performs the same input decoding and budget checks as a parse,
	// but its counters do not carry into subsequent invocations.
	p := &Parser{unit: o.unit}
	p.setControl(o.control)
	p.setGrammar(root.g)
	p.Expectations = o.expectations
	o.control.attachMemory(p)
	if o.unit == sxirinput.CodePoints {
		text = normalizeCodePoints(text)
	}
	o.control.Check()
	// The defaults of the parses keep none of the state of this preparation: each parse prepares its
	// own, and the length of the text, which the Document keeps, needs no lazy count.
	o.control, o.prepared, o.lazyCount = nil, false, lazyCount{}
	state := &documentState{root: root, unit: o.unit}
	state.setText(text)
	state.expectations = o.expectations
	// The missing-token limit and the recovery setting are fixed at construction, so are the tables
	// of the passes (documentPasses) and the recovery memo.
	state.recovers, state.strictOnly = recoveryEnabled(root, o), o.noRecovery
	if state.recovers {
		state.recovery = &documentRecovery{}
	}
	return &Document{State: state, defaults: o}, nil
}

// Text returns the current text. In Bytes it holds the exact bytes, including invalid UTF-8; in
// CodePoints each invalid UTF-8 byte has been replaced by U+FFFD (normalizeCodePoints).
func (d *Document) Text() string { return d.State.currentText() }

// Edit replaces [start,end) in the Document's position unit.
func (d *Document) Edit(start, end int, text string) error {
	if d.parsing {
		return DocumentBusy
	}
	_, err := d.State.editReuse(start, end, text)
	return err
}

// Parse parses the current text, applying invocation options after the
// Document's construction defaults. An invocation cannot change its unit.
func (d *Document) Parse(opts ...sxirruntime.ParseOption) (sxirvalue.Node, error) {
	if err := d.BeginParse(); err != nil {
		return sxirvalue.Node{}, err
	}
	defer d.EndParse()
	o, err := d.ResolveParseOptions(opts)
	if err != nil {
		return sxirvalue.Node{}, err
	}
	n, err := d.State.parse(o)
	return sxirvalue.NodeOf(n), err
}

func (d *Document) ResolveParseOptions(opts []sxirruntime.ParseOption) (parseOptions, error) {
	o := d.defaults
	if err := o.applyOptions(opts); err != nil {
		return o, err
	}
	depth, err := resolveDepth(o.limits.Depth, d.State.root.g.maxDepth)
	if err != nil {
		return o, err
	}
	o.maxDepth = depth
	if d.State.root.g.NoBudgetControls && (o.context != nil || o.computeOut != nil || !limitsDisabled(o.limits)) {
		return o, fmt.Errorf("this parser was generated without limit controls (-no-limits; generate it without that option to use WithContext, WithComputeReport and a finite Compute or Memory limit)")
	}
	if err := o.validateDiagnostics(); err != nil {
		return o, err
	}
	if err := o.validateObservation(d.State.root.g); err != nil {
		return o, err
	}
	if o.missingTokens != d.defaults.missingTokens {
		// The Document runs the tables that its limit selected at construction.
		return o, fmt.Errorf("document parse cannot change the missing-token limit")
	}
	if o.noRecovery != d.defaults.noRecovery {
		// And its passes, which the recovery setting selected.
		return o, fmt.Errorf("document parse cannot change recovery")
	}
	if o.computeOut != nil {
		*o.computeOut = 0
	}
	return o, nil
}

// Unit returns the position unit of the document, fixed at construction.
func (d *Document) Unit() sxirinput.PositionUnit { return d.State.unit }

// ResetHistory releases the memos and the repetition runs, the incremental reuse history of a
// generated Document, without changing the text, the construction options or the statistics of the
// last parse. Trees returned earlier are detached from future node movement; this does not undo
// earlier movement.
func (d *Document) ResetHistory() { d.State.resetHistory() }

// resetHistory drops everything that the Document keeps of its earlier parses, for ResetHistory, for the
// edit that finds the log full and for a parse whose memory limit it alone passes: the memos of its typed
// parses, and those of its Node parses with the edit log (dropMemo).
func (d *documentState) resetHistory() {
	d.dropTypedMemo()
	d.dropMemo()
}

// dropRecoveryMemo drops the recovery memos, those of Node parses and of typed parses, with the runs and
// the value stack kept beside them. The strict memos, their runs and the edit log stay, whose edits the
// strict entries still have to be moved by: for a parse whose memory limit needs the room, before it or
// during its strict pass (releaseOverLimit, armRelease). The strict memo of Node parses never goes without
// the recovery memo (dropMemo).
func (d *documentState) dropRecoveryMemo() {
	if d.recovery != nil {
		*d.recovery = documentRecovery{}
	}
}

// retainedBytes returns the bytes that a parse of either form under a memory limit starts its count
// at: everything the Document keeps from earlier parses, each once. If they alone pass the limit,
// the parse releases the recovery memos first (dropRecoveryMemo), and then the whole history if the rest
// still does (resetHistory). The kept stacks of repetition values are empty working stacks, which hold
// nothing between parses, so they count nowhere: the pass that takes one counts it at the most it holds on
// it at once (heldBytes), whatever room an earlier parse left it (spec/runtime/parsing.md#memory-limit).
func (d *documentState) retainedBytes() uint64 {
	return saturatingAdd(saturatingAdd(d.memo.chargedBytes(), d.historyBytes()), d.recoveryBytes())
}

// recoveryBytes returns the part of retainedBytes that the recovery memos take, which dropRecoveryMemo
// releases: those of Node parses and of typed parses, with their runs.
func (d *documentState) recoveryBytes() uint64 {
	r := d.recovery
	if r == nil {
		return 0
	}
	return saturatingAdd(r.memo.chargedBytes(), d.recoveryRecordBytes())
}

// recoveryRecordBytes returns recoveryBytes without the memo table of Node parses, which their recovery
// pass counts itself (heldBytes).
func (d *documentState) recoveryRecordBytes() uint64 {
	r := d.recovery
	if r == nil {
		return 0
	}
	n := runBytes(r.runs)
	if t, ok := r.typedMemo.(interface{ retainedBytes() uint64 }); ok {
		n = saturatingAdd(n, t.retainedBytes())
	}
	return n
}

// retainedBesides returns the bytes that the memory count of a Node parse's pass starts at: what the
// Document retains besides what the pass's parser reads as it counts, its own memo and, in a recovery
// pass, the strict memo (Parser.strictMemo). The strict pass counts the recovery memo here.
func (d *documentState) retainedBesides(recovery bool) uint64 {
	n := d.historyBytes()
	if recovery {
		return saturatingAdd(n, d.recoveryRecordBytes())
	}
	return saturatingAdd(n, d.recoveryBytes())
}

// keptStackBytes returns the bytes of the storage of a kept stack of repetition values, which CacheStats
// reports and the memory count does not hold (retainedBytes).
func keptStackBytes(kids []*valueimpl.Node) uint64 {
	return uint64(cap(kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil)))
}

// historyBytes returns what the Document keeps beside the strict memo table of Node parses, apart from the
// recovery memos (recoveryBytes): the run records, the estimate of the typed memo's slots and entries, and
// the edit log, which all memos share. A Node parse reads the memo tables of its pass whole as it counts
// (attachMemory), so the count of its control starts at the rest (retainedBesides); a typed parse starts at
// all of retainedBytes.
func (d *documentState) historyBytes() uint64 {
	n := saturatingAdd(runBytes(d.runs), uint64(cap(d.edits))*uint64(unsafe.Sizeof(documentEdit{})))
	if t, ok := d.typedMemo.(interface{ retainedBytes() uint64 }); ok {
		n = saturatingAdd(n, t.retainedBytes())
	}
	return n
}

// CacheStats returns a point-in-time estimate of the memos and the repetition runs that the Document
// retains, those of its Node parses and those of its typed parses alike: by memo, the strict memo and
// the recovery memo (Strict, Recovery), each with the stack of repetition values kept for its pass, and
// in all, with the edit log, which the memos share. It does not measure the process heap or bytes returned to
// the operating system.
func (d *Document) CacheStats() sxirruntime.CacheStats {
	st := d.State
	var s sxirruntime.CacheStats
	s.Strict = memoCacheStats(&st.memo, st.runs, st.kids, st.typedMemo)
	if r := st.recovery; r != nil {
		s.Recovery = memoCacheStats(&r.memo, r.runs, r.kids, r.typedMemo)
	}
	for _, m := range []sxirruntime.MemoCacheStats{s.Strict, s.Recovery} {
		s.LiveMemoEntries += m.LiveMemoEntries
		s.RetiredMemoEntries += m.RetiredMemoEntries
		s.RepetitionElements += m.RepetitionElements
		s.EstimatedBytes = saturatingAdd(s.EstimatedBytes, m.EstimatedBytes)
	}
	s.EstimatedBytes = saturatingAdd(s.EstimatedBytes, uint64(cap(st.edits))*uint64(unsafe.Sizeof(documentEdit{})))
	return s
}

// memoCacheStats returns the estimate of CacheStats for one memo of a Document: the memo table t of
// its Node parses with their runs and the stack of repetition values kids, and the memo of its typed
// parses, typed, if it has one.
func memoCacheStats(t *memoTable, runs map[runKey]*runRecord, kids []*valueimpl.Node, typed interface{ splice(log []documentEdit) }) sxirruntime.MemoCacheStats {
	var s sxirruntime.MemoCacheStats
	for _, head := range t.slots {
		for e := head; e != nil; e = e.next {
			s.LiveMemoEntries++
		}
	}
	for e := t.free; e != nil; e = e.next {
		s.RetiredMemoEntries++
	}
	s.EstimatedBytes += uint64(cap(t.slots)) * uint64(unsafe.Sizeof((*memoEntry)(nil)))
	s.EstimatedBytes += uint64(cap(t.chunks)) * uint64(unsafe.Sizeof([]memoEntry(nil)))
	for _, chunk := range t.chunks {
		s.EstimatedBytes += uint64(cap(chunk)) * uint64(unsafe.Sizeof(memoEntry{}))
	}
	s.EstimatedBytes += uint64(cap(t.seen)) * uint64(unsafe.Sizeof(uint64(0)))
	s.EstimatedBytes += uint64(cap(t.calls)) * uint64(unsafe.Sizeof(seenCalls{}))
	s.EstimatedBytes += uint64(cap(t.pages)) * uint64(unsafe.Sizeof(seenRulePages{}))
	for _, dir := range t.pages {
		s.EstimatedBytes += uint64(cap(dir.pages)) * uint64(unsafe.Sizeof((*[16]uint64)(nil)))
	}
	s.EstimatedBytes += uint64(cap(t.bitPages.chunks)) * uint64(unsafe.Sizeof((*[64][16]uint64)(nil)))
	s.EstimatedBytes += uint64(len(t.bitPages.chunks)) * uint64(unsafe.Sizeof([64][16]uint64{}))
	for _, run := range runs {
		s.RepetitionElements += len(run.elems)
	}
	s.EstimatedBytes += runBytes(runs) + keptStackBytes(kids)
	if typed, ok := typed.(*typedDocumentState); ok {
		// The memo and the runs of the typed parses (ParseValue) are history of the Document too.
		for _, head := range typed.slots {
			for e := head; e != nil; e = e.next {
				s.LiveMemoEntries++
			}
		}
		for _, run := range typed.runs {
			s.RepetitionElements += len(run.elems)
		}
		s.EstimatedBytes = saturatingAdd(s.EstimatedBytes, typed.retainedBytes())
	}
	return s
}

// Stats returns the evaluation and reuse counts of the last Parse: Reused counts the memo hits and the
// elements of repetitions that the parse resumed. The counts are the totals of the passes of the
// parse, and Strict and Recovery hold those of each; a parse without recovery enabled, or
// strict-only, has its one pass in Strict.
func (d *Document) Stats() sxirruntime.ParseStats {
	ps := d.State.passStats
	pass := func(s documentStats) sxirruntime.PassStats {
		return sxirruntime.PassStats{Evaluated: s.Evaluated, Reused: s.Reused, MemoHits: s.Reused - s.Resumed, ResumedElements: s.Resumed}
	}
	strict, recovery := pass(ps[0]), pass(ps[1])
	return sxirruntime.ParseStats{Evaluated: strict.Evaluated + recovery.Evaluated, Reused: strict.Reused + recovery.Reused,
		MemoHits: strict.MemoHits + recovery.MemoHits, ResumedElements: strict.ResumedElements + recovery.ResumedElements,
		Strict: strict, Recovery: recovery}
}

// A slice's first element, length and capacity identify an exact slice view.
// The element pointer keeps the backing array visible to the collector while
// cloning. Empty slices without capacity have no elements or mutable backing
// array to share.
//
// DocumentSliceKey is for generated parsers; not a stable API.
type DocumentSliceKey struct {
	First    any
	Length   int
	Capacity int
}

// newDocumentState parses only the configured start rule. In CodePoints the text is normalized
// (normalizeCodePoints), as MakeDocument normalizes it.
func newDocumentState(root *Rule, text string, unit sxirinput.PositionUnit) *documentState {
	if unit == sxirinput.CodePoints {
		text = normalizeCodePoints(text)
	}
	d := &documentState{root: root, unit: unit}
	d.setText(text)
	return d
}

func (d *documentState) edit(start, end int, replacement string) error {
	_, err := d.editReuse(start, end, replacement)
	return err
}

// documentEdit is an edit as the memo sees it (memo.splice): the input at the offsets [start, end)
// is replaced with input delta bytes longer, and the input after end decodes as before. The memo and
// the runs, which hold offsets, move by delta; values, which hold positions, move by shift, the
// change in the length in the position unit. In Bytes, where offsets are positions, shift is delta.
// The fields are int32, as the input is at most 2^31-1 units long (maxInputUnits): the log is part
// of the Document's history, which its parses count.
type documentEdit struct{ start, end, delta, shift int32 }

// newDocumentEdit returns the edit of the offsets [start, end) by input delta bytes longer and of the
// positions by shift.
func newDocumentEdit(start, end, delta, shift int) documentEdit {
	return documentEdit{int32(start), int32(end), int32(delta), int32(shift)}
}

// editReuse applies an edit to the text and the memo (memo.splice) and returns it as the memo sees
// it. In CodePoints the replacement is normalized (normalizeCodePoints) first.
func (d *documentState) editReuse(start, end int, replacement string) (ed documentEdit, err error) {
	length := d.units()
	if start < 0 || end < start || end > length {
		return documentEdit{}, fmt.Errorf("invalid range [%d,%d) for text of length %d", start, end, length)
	}
	if d.unit == sxirinput.Bytes {
		for _, at := range []int{start, end} {
			around, rel := d.around(at)
			if err := documentByteBoundary(around, rel); err != nil {
				return documentEdit{}, fmt.Errorf("position %d is not at a character boundary", at)
			}
		}
		// The replacement can complete an incomplete UTF-8 sequence before start.
		// Decoding that sequence examined the bytes up to the first that made it
		// invalid, or the end of the text (decodedEnd), so every result that
		// depended on its decoding examined start, and the edit [start, end)
		// drops it as it drops any result that examined the replaced text.
		delta := len(replacement) - (end - start)
		ed = newDocumentEdit(start, end, delta, delta)
		d.editText(start, end, replacement)
	} else {
		// The text is valid UTF-8 and so is the normalized replacement, so no
		// sequence joins across the ends of the edit: the characters around it
		// decode as before.
		replacement = normalizeCodePoints(replacement)
		shift := utf8.RuneCountInString(replacement) - (end - start)
		soff, eoff := d.editText(start, end, replacement)
		ed = newDocumentEdit(soff, eoff, len(replacement)-(eoff-soff), shift)
	}
	if len(d.edits) == maxDocumentEdits {
		// The log is full: the next parse starts without the memos and the runs, as a parse from scratch
		// does.
		d.resetHistory()
	} else {
		d.edits = append(d.edits, ed)
		d.memo.splice(d.edits)
		if d.typedMemo != nil {
			d.typedMemo.splice(d.edits)
		}
		if r := d.recovery; r != nil {
			r.memo.splice(d.edits)
			if r.typedMemo != nil {
				r.typedMemo.splice(d.edits)
			}
		}
	}
	return ed, nil
}

// dropMemo drops the memos of Node parses, the strict memo and the recovery memo, with the runs that they
// recorded and the value stacks kept beside them, and the edit log with them unless a typed memo still
// refers to it: when a stop in either pass, or after them, ends a Node parse, and for resetHistory. It is
// the one function that empties the strict memo, so that memo never goes without the recovery memo, whose
// entries and values it would otherwise leave behind for edits that no log holds.
func (d *documentState) dropMemo() {
	d.memo, d.runs, d.kids = memoTable{}, nil, nil
	d.dropRecoveryNodeMemo()
	d.dropUnusedEdits()
	d.releaseText()
}

// dropTypedMemo drops the memos of typed parses, the strict memo and the recovery memo, and the edit
// log with them unless a memo of Node parses still holds entries that refer to it or runs whose
// generations count its edits.
func (d *documentState) dropTypedMemo() {
	d.typedMemo = nil
	if r := d.recovery; r != nil {
		r.typedMemo = nil
	}
	d.dropUnusedEdits()
	d.releaseText()
}

// dropUnusedEdits drops the edit log when no memo refers to it: no typed memo, and no memo of Node
// parses with entries or runs.
func (d *documentState) dropUnusedEdits() {
	if d.typedMemo != nil || len(d.memo.slots) != 0 || d.runs != nil {
		return
	}
	if r := d.recovery; r != nil && (r.typedMemo != nil || len(r.memo.slots) != 0 || r.runs != nil) {
		return
	}
	d.edits = nil
}

// dropRecoveryNodeMemo drops the recovery memo of Node parses alone, with its runs and its value stack, as
// the missing-token limit that stops a recovery pass does: the strict pass before it completed, so the
// strict memo, its runs and the edit log, whose edits its entries still have to be moved by, stay.
func (d *documentState) dropRecoveryNodeMemo() {
	if r := d.recovery; r != nil {
		r.memo, r.runs, r.runGen, r.kids = memoTable{}, nil, 0, nil
	}
}

// maxDocumentEdits bounds the edit log of a Document (documentState.edits): the edit that finds it
// full drops the memo and empties the log instead of adding to it.
var maxDocumentEdits = 1 << 16

// splice applies the last edit of log to the memo (memo.splice): the entries at the positions it
// replaced, from its start to its end, both included, are applied the edits they do not account for
// at once (advanceEntry) and stay, move by its delta or go; the slots of the positions after it follow
// them through the gap (moveGap), and every other entry is applied the edit when a lookup finds it.
// The hash indexes of the chains are dropped, since slots move.
func (t *memoTable) splice(log []documentEdit) {
	ed := log[len(log)-1]
	t.dropIndexes()
	type kept struct {
		e   *memoEntry
		pos int
	}
	var stay []kept
	for pos := int(ed.start); pos <= int(ed.end); pos++ {
		i := t.slot(pos)
		if i >= len(t.slots) {
			break
		}
		for e := t.slots[i]; e != nil; {
			next := e.next
			// The entry accounts for the edits before this one first, at its slot; this one then keeps
			// it at its position or moves it by the delta. The record of the edits comes from the table.
			if advanceEntry(e.withExt(&t.sides), log[:len(log)-1]) {
				to := pos
				if int(e.examined) > int(ed.start) {
					to += int(ed.delta)
				}
				if advanceEntry(e, log) {
					stay = append(stay, kept{e, to})
					e = next
					continue
				}
			}
			t.retire(e)
			e = next
		}
		t.slots[i] = nil
	}
	var added int
	t.slots, added = moveGap(&t.memoGap, t.slots, int(ed.start), int(ed.end), int(ed.delta))
	t.memBytes += uint64(added) * ptrBytes
	for _, k := range stay {
		i := t.slot(k.pos)
		k.e.next = t.slots[i]
		t.slots[i] = k.e
	}
}

// retire returns e to the free list of the table, dropping what it refers to.
func (t *memoTable) retire(e *memoEntry) {
	e.node = nil
	e.clear()
	e.next, t.free = t.free, e
}

// documentMove brings the positions of the value of the memo entry e, which edits have shifted
// (advanceEntry), up to date, as the engine does (internal/runtime/state/document_ops.go): it places
// the value under the entry's shift (record 082), and the entry keeps the shifted value, so that a
// later hit in the same parse returns the same one. No node of the value changes, so the trees of
// earlier parses keep their positions, and none is visited. The values of
// Parse are nodes and basic values, whose positions every backend brings up to date
// (spec/runtime/documents.md#reuse-model). Placing the shift is one step of the Document's work,
// which a parse from scratch does not do (placeStep); an entry without a value has nothing to place.
// It reports false, and places nothing, only for an entry that the top call does not reuse
// (evaluatesTop).
func (p *Parser) documentMove(e *memoEntry) bool {
	if p.evaluatesTop(e.rule, e.ok, e.end) {
		return false
	}
	if x := e.x; x != nil && x.shift != 0 {
		if e.node != nil {
			e.node = p.placeStep(e.node, x.shift)
		}
		x.shift = 0
	}
	return true
}

// placeStep places x under the distance d at one step of the Document's work, as the engine does
// (internal/runtime/state/document_ops.go, shiftStep): the step counts no unit, and the polls for
// the context and the memory limit count it.
func (p *Parser) placeStep(x *valueimpl.Node, d int32) *valueimpl.Node {
	p.poll()
	return p.placeAt(x, d)
}

// normalizeCodePoints returns s with each byte that is not part of a valid UTF-8 encoding replaced by
// U+FFFD, the text of s in CodePoints, where each such byte decodes as one replacement character. It
// returns s itself when s is valid UTF-8.
func normalizeCodePoints(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 2*len(s)/3)
	for _, r := range s {
		b.WriteRune(r)
	}
	return b.String()
}

func documentByteBoundary(text string, pos int) error {
	if pos < len(text) && !utf8.RuneStart(text[pos]) {
		for start := pos - 1; start >= max(0, pos-utf8.UTFMax+1); start-- {
			if utf8.RuneStart(text[start]) {
				_, size := utf8.DecodeRuneInString(text[start:])
				if start+size > pos {
					return fmt.Errorf("position %d is not at a character boundary", pos)
				}
				break
			}
		}
	}
	return nil
}

// parse retains completed memo entries after ordinary syntax failures. A
// panic or budget interruption discards all entries because they may depend on
// unfinished left-recursion growth or partially evaluated actions.
func (d *documentState) parse(o parseOptions) (*valueimpl.Node, error) {
	return DocumentParseConverted(d, o, func(n *valueimpl.Node, _ *BudgetControl, _ error) *valueimpl.Node { return n })
}

// DocumentParseConverted keeps Node parsing and final typed conversion inside
// the same limit-controlled invocation and memo cleanup boundary.
//
// With recovery enabled the parse runs the strict pass on the strict memo and, only when that pass
// fails with a syntax error, the recovery pass on the recovery memo, under the same control, whose
// units continue from the strict pass; the recovery pass reads the strict memo for the
// pass-independent rules (memoLookup) and stores nothing in it (spec/runtime/documents.md#recovery).
//
// DocumentParseConverted is for generated parsers; not a stable API.
func DocumentParseConverted[T any](d *documentState, o parseOptions, convert func(*valueimpl.Node, *BudgetControl, error) T) (res T, err error) {
	defer recoverParse(&res, &err)
	if o.unit != d.unit {
		return res, fmt.Errorf("document parse cannot change unit")
	}
	if o.expectations != d.expectations {
		return res, fmt.Errorf("document parse cannot change expectations")
	}
	if d.root == nil {
		return res, fmt.Errorf("document start rule is missing")
	}
	o = prepareUnits(o, uint64(d.units()))
	d.releaseOverLimit(o)
	d.armRelease(o)
	// last is the parser of the pass that decides the parse, whose counter reports the units of both.
	var last *Parser
	defer func() {
		if last != nil {
			last.reportUnits()
		}
	}()
	first := d.firstPass()
	p, n, err := d.runNodePass(o, first, nil, nil, checkpoints{}, &last)
	// A pass that stops keeps or drops the memos itself (runNodePass). From here to the end of the parse,
	// between its passes, in the copy of its diagnostics or in the conversion, a stop keeps none.
	completed := false
	defer func() {
		if !completed {
			d.dropMemo()
		}
	}()
	if strictErr := d.fallsBack(first, p, err); strictErr != nil {
		// The strict pass failed with a syntax error: it is complete, and the recovery pass runs from
		// fresh state on the recovery memo. The memory that the strict pass held, apart from what the
		// Document retains, is no longer reachable.
		units := p.endPassUnits()
		p.releaseObservation()
		o.control.endStrictPass(p)
		resume := p.takeCheckpoints()
		o.control.releasePass()
		p, n, err = d.runNodePass(o, passRecovery, strictErr, units, resume, &last)
		var keep bool
		if err, keep = passOutcome(strictErr, err); !keep {
			n = nil
		}
	}
	defer p.releaseObservation()
	err = publishDocumentError(p, err)
	if p.units.on {
		// The copy is work of the Document that counts no unit: the context and the memory count are
		// observed after it, before the conversion, as the engine checks after its copy.
		p.unitsObserve()
	}
	c, done := conversionControl(o.unitsCtx, o.control)
	defer done()
	res = convert(n, c, err)
	c.Check()
	completed = true
	return res, err
}

// releaseOverLimit releases what the Document retains when it alone passes the memory limit of a
// parse with the options o: the recovery memos first, as recovery stays on and the recovery pass reads
// the strict memo for the pass-independent rules, and then, if it still passes the limit, the whole
// history, so that the parse starts as after ResetHistory rather than fail.
func (d *documentState) releaseOverLimit(o parseOptions) {
	if o.control == nil || o.control.limits.Memory == 0 {
		return
	}
	if d.recovery != nil && d.retainedBytes() > o.control.limits.Memory {
		d.dropRecoveryMemo()
	}
	if d.retainedBytes() > o.control.limits.Memory {
		d.resetHistory()
	}
}

// armRelease makes the memory check of a parse with the options o release the recovery memos before it
// stops the parse (BudgetControl.release), when the Document has recovery enabled: they come from
// earlier parses, and neither the strict pass nor the publication of a parse that it decides reads
// them, so the parse stops on a valid text only where that of a Document with recovery off does.
// Recovery stays on. They go as a whole, with their runs and the value stack, since entries share the
// storage of their values. The release lowers the count by the bytes that the parse added for them at its
// start (retainedBesides), and leaves the rest as the pass counted it then. The recovery pass, which reads
// them, releases nothing (endStrictPass).
func (d *documentState) armRelease(o parseOptions) {
	c := o.control
	if c == nil || c.limits.Memory == 0 || !d.recovers {
		return
	}
	added := d.recoveryBytes()
	c.release = func() {
		c.retained -= min(c.retained, added)
		d.dropRecoveryMemo()
	}
}

// endStrictPass ends the strict pass on p of a Document parse under c that failed with a syntax error,
// before its recovery pass: the parse stops if the pass released its checkpoint (Parser.stopReleased),
// the recovery pass releases nothing, and the storage of the strict memo's values stays counted
// (holdPassStorage). It is safe on a nil c.
func (c *BudgetControl) endStrictPass(p *Parser) {
	if c == nil {
		return
	}
	p.stopReleased()
	c.release = nil
	c.holdPassStorage(p)
}

// firstPass returns the kind of the first pass of a parse of the Document: the strict pass of a
// Document with recovery enabled or strict-only (WithoutRecovery), and otherwise its one pass, which
// runs as a parse from scratch would.
func (d *documentState) firstPass() passKind {
	if d.recovers || d.strictOnly {
		return passStrict
	}
	return passOnly
}

// fallsBack returns the syntax error of the pass of the kind k that ended on p with err when the
// recovery pass follows it: the Document has recovery enabled, and its strict pass failed with a syntax
// error. It returns nil otherwise.
func (d *documentState) fallsBack(k passKind, p *Parser, err error) *sxirvalue.SyntaxError {
	if k != passStrict || !d.recovers {
		return nil
	}
	e, _ := err.(*sxirvalue.SyntaxError)
	return e
}

// runNodePass runs the pass of the kind k of a Node parse of the Document with the options o, and
// returns its parser, its value if it matched the whole input and its error. The recovery pass
// follows a strict pass that failed with strictErr, whose counter ended as prev and which recorded the
// checkpoint that resume holds, if any (takeCheckpoints): it resumes from it, continues the
// counter, reads the strict memo and returns strictErr when the missing-token limit stops it, which
// drops the recovery memo alone. last is set to the parser once its counter runs. A pass that any
// other stop ends drops the memos of both passes, as the stop ends the parse, with one exception: until the
// check at the start of the first pass has passed, the parse has changed nothing that the Document keeps.
// A stop there leaves the statistics of the last parse and, unless the memory limit is the cause, its memos.
// A memory stop there drops the whole history, which fits the limit alone but not with the text: every later
// parse would stop here otherwise (spec/runtime/parsing.md#memory-limit).
func (d *documentState) runNodePass(o parseOptions, k passKind, strictErr *sxirvalue.SyntaxError, prev *passUnits, resume checkpoints, last **Parser) (p *Parser, n *valueimpl.Node, err error) {
	root := d.root.forPass(o, k)
	p = &Parser{unit: d.unit, MaxDepth: o.maxDepth}
	p.setControl(o.control)
	p.setGrammar(root.g)
	p.Expectations = o.expectations
	pass := 0
	if k == passRecovery {
		pass = 1
	}
	d.stats = documentStats{}
	p.Observation = newObservation(&o.observe, p, &d.stats.Resumed)
	p.useDocumentInput(d)
	p.Document = d
	memo, runs, runGen, kids := &d.memo, &d.runs, &d.runGen, &d.kids
	if k == passRecovery {
		r := d.recovery
		memo, runs, runGen, kids = &r.memo, &r.runs, &r.runGen, &r.kids
		p.strictMemo = &d.memo
		p.StrictError = strictErr
		p.ckpt = resume
	}
	p.memo = *memo
	p.edits, p.gen = d.edits, uint32(len(d.edits))
	if k != passRecovery {
		d.reach = d.assignments
	}
	p.reach = d.reach
	// The runs of the last parse: the records of the same text, which this parse takes over, or those
	// of the text before the edits since, which it may resume once.
	p.runs, p.lastRuns = *runs, *runs
	if p.runs != nil && *runGen == p.gen {
		p.lastRuns = nil
	} else {
		p.runs = map[runKey]*runRecord{}
	}
	if len(memo.slots) != 0 || len(*runs) != 0 {
		// Only a pass whose own memo and runs hold no results of an earlier parse builds its values in
		// chunks, whatever it reads from the strict memo (spec/runtime/documents.md#retained-storage).
		p.startOwnValues()
	}
	p.setTracking()
	p.setDeferMemo()
	// Each parse has the whole limit, as a parse from scratch of the text has. The memo keeps no result
	// of a rule that can insert and the runs keep no element that reached an insertion site
	// (runClean), so a later parse reuses no insertion and no attempt of this one.
	p.startPass(o, k)
	o.control.attachMemory(p)
	// The pass takes the stack kept for it, after attachMemory, which gives a pooled parser no stack:
	// this one is the Document's, and the pass counts it as it holds it (heldBytes). A pass that stops
	// on a panic does not give it back.
	p.KidStack, *kids = *kids, nil
	if o.control != nil && o.control.limits.Memory != 0 {
		o.control.retained = d.retainedBesides(k == passRecovery)
	}
	starting := k != passRecovery // the first pass is being set up, up to the check at its start
	defer func() {
		x := recover()
		if starting {
			*kids = p.KidStack
			if f, ok := x.(fatal); ok {
				if stop, ok := f.err.(*sxirruntime.LimitError); ok && stop.Kind == sxirruntime.LimitMemory {
					d.resetHistory()
				}
			}
			p.releaseObservation()
			panic(x)
		}
		d.passStats[pass] = d.stats
		if x != nil {
			if f, ok := x.(fatal); ok && k == passRecovery {
				if _, limit := f.err.(*missingLimitStop); limit {
					// The strict pass before it completed: only the recovery memo goes, and the parse
					// returns the strict error (passOutcome).
					d.dropRecoveryNodeMemo()
					n, err = nil, strictErr
					return
				}
			}
			// The parse stopped inside growths and runs: none of its state is kept.
			d.dropMemo()
			p.releaseObservation()
			panic(x)
		}
		p.memo.dropIndexes()
		*memo, *runs, *runGen = p.memo, p.runs, p.gen
		// Every pop clears what it takes off, so only what the parse left on the stack holds values.
		clear(p.KidStack)
		*kids = p.KidStack[:0]
	}()
	if prev != nil {
		p.continueUnits(prev)
	} else {
		p.startUnits(o)
	}
	*last = p
	p.Control.Check() // after the counter starts, which a stop here reports (reportUnits)
	if starting {
		// Execution starts: from here the statistics are the counts of this parse's passes.
		starting, d.passStats = false, [2]documentStats{}
	}
	p.keepCheckpoints(root, k == passStrict && d.recovers)
	v, ok := p.callTop(root)
	p.Control.Check()
	p.endUnits(!ok || p.Pos != p.n)
	if p.units.memo != nil {
		p.reportMemo(p.memoLines())
	}
	if ok && p.Pos == p.n {
		n = v
		if len(p.Recovered) > 0 {
			err = sxirvalue.SyntaxErrors(p.recoveredErrors())
		}
	} else {
		err = p.passError(ok)
	}
	return p, n, err
}

// publishDocumentError separates caller-owned diagnostics from private memo
// entries. Strings are immutable, but the error objects and slice containers
// must not be shared with a later invocation.
func publishDocumentError(p *Parser, err error) error {
	switch e := err.(type) {
	case sxirvalue.SyntaxErrors:
		if e == nil {
			return e
		}
		out := make(sxirvalue.SyntaxErrors, len(e))
		for i, item := range e {
			out[i] = cloneDocumentError(p, item)
		}
		return out
	}
	// Ordinary failures are freshly assembled by MakeError, not memoized.
	return err
}

func cloneDocumentError(p *Parser, e *sxirvalue.SyntaxError) *sxirvalue.SyntaxError {
	if e == nil {
		return nil
	}
	out := new(sxirvalue.SyntaxError)
	*out = *e
	if e.Expected != nil {
		out.Expected = make([]string, len(e.Expected))
		copySpend(p, out.Expected, e.Expected)
	}
	if e.Messages != nil {
		out.Messages = make([]string, len(e.Messages))
		copySpend(p, out.Messages, e.Messages)
	}
	return out
}
