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
	// With a missing-token limit, every parse of the Document runs the insertion table: the limit
	// is fixed at construction.
	root = root.forMissing(o)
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
		// The Document runs the table that its limit selected at construction.
		return o, fmt.Errorf("document parse cannot change the missing-token limit")
	}
	if o.computeOut != nil {
		*o.computeOut = 0
	}
	return o, nil
}

// Unit returns the position unit of the document, fixed at construction.
func (d *Document) Unit() sxirinput.PositionUnit { return d.State.unit }

// ResetHistory releases the memo and the repetition runs, the incremental reuse history of a
// generated Document, without changing the text, the construction options or the statistics of the
// last parse. Trees returned earlier are detached from future node movement; this does not undo
// earlier movement.
func (d *Document) ResetHistory() { d.State.resetHistory() }

// resetHistory is ResetHistory.
func (d *documentState) resetHistory() {
	d.memo, d.typedMemo, d.runs, d.edits, d.kids = memoTable{}, nil, nil, nil, nil
}

// retainedBytes returns the bytes that a parse of either form under a memory limit starts its count
// at: everything the Document keeps from earlier parses, each once. If they alone pass the limit,
// the parse resets the whole history first (resetHistory).
func (d *documentState) retainedBytes() uint64 {
	return saturatingAdd(d.memo.chargedBytes(), saturatingAdd(d.historyBytes(), d.kidsBytes()))
}

// kidsBytes returns the bytes of the kept stack of repetition values. A Node parse holds the stack
// and counts it itself (heldBytes), so its control starts at historyBytes without it.
func (d *documentState) kidsBytes() uint64 {
	return uint64(cap(d.kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil)))
}

// historyBytes returns what the Document keeps beside the memo table of Node parses: the run
// records, the estimate of the typed memo's slots and entries, and the edit log, which both memos
// share. A Node parse reads its memo table whole as it counts (attachMemory), so the count of its
// control starts at these bytes; a typed parse starts at all of retainedBytes.
func (d *documentState) historyBytes() uint64 {
	n := saturatingAdd(runBytes(d.runs), d.edits.bytes())
	if t, ok := d.typedMemo.(interface{ retainedBytes() uint64 }); ok {
		n = saturatingAdd(n, t.retainedBytes())
	}
	return n
}

// CacheStats returns a point-in-time estimate of the memo and the repetition runs that the Document
// retains, those of its Node parses and those of its typed parses alike. It does not measure the
// process heap or bytes returned to the operating system.
func (d *Document) CacheStats() sxirruntime.CacheStats {
	var s sxirruntime.CacheStats
	t := &d.State.memo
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
	s.EstimatedBytes += t.indexBytes
	for _, run := range d.State.runs {
		s.RepetitionElements += len(run.elems)
	}
	s.EstimatedBytes += runBytes(d.State.runs)
	s.EstimatedBytes += d.State.kidsBytes()
	if typed, ok := d.State.typedMemo.(*typedDocumentState); ok {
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
// elements of repetitions that the parse resumed.
func (d *Document) Stats() sxirruntime.ParseStats {
	s := d.State.stats
	return sxirruntime.ParseStats{Evaluated: s.Evaluated, Reused: s.Reused, MemoHits: s.Reused - s.Resumed, ResumedElements: s.Resumed}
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

// editLog is the log of the edits of a Document since its memos were last empty, as the memos and the
// runs read it: the number of the edits, the last of them, which the runs read, and the composed shift
// index of all of them (edit_index.go), through which a lookup applies to an entry the edits it does
// not account for (advanceEntry), as in the engine (internal/runtime/state/document_ops.go).
type editLog struct {
	n    int
	last documentEdit
	ix   editIndex
	// unitsAt converts an offset of the text that the edits of the log made to its position, in code
	// points, and is nil in Bytes, where offsets are positions; the units by which edits move a value
	// come from it (valueShift).
	unitsAt func(off int) int
	// splicing is the Document whose edit splicingEd the memos apply at once while it is not yet in the
	// log (documentState.editReuse), in code points, and nil otherwise: the positions of the text before
	// the edit come from the text after it (spliceUnitsAt).
	splicing   *documentState
	splicingEd documentEdit
}

// len returns the number of edits of the log; 0 for a nil log.
func (l *editLog) len() int {
	if l == nil {
		return 0
	}
	return l.n
}

// bytes returns the bytes that the log holds, which a Document counts in its history.
func (l *editLog) bytes() uint64 {
	if l == nil {
		return 0
	}
	return uint64(unsafe.Sizeof(*l)) + l.ix.bytes()
}

// add appends the edit ed to the log.
func (l *editLog) add(ed documentEdit) {
	l.n++
	l.last = ed
	l.ix.add(uint32(l.n), int(ed.start), int(ed.end), int(ed.delta), ed.shift != 0)
}

// useEditUnits makes the log of the parse convert the offsets of its text to positions through the
// parse, in code points, and returns the function that ends that, which the parse calls when it ends,
// so that the Document does not keep the parser.
func (p *Parser) useEditUnits() func() {
	log := p.edits
	if log == nil || p.Document.unit != sxirinput.CodePoints {
		return func() {}
	}
	log.unitsAt = p.position
	return func() { log.unitsAt = nil }
}

// spliceKeeps reports whether an entry at the position pos may stay after the edit ed: one strictly
// inside the input that ed replaced examined some of it, as it examined from its position on, and
// starts before the end of that input.
func spliceKeeps(pos int, ed documentEdit) bool {
	return pos <= int(ed.start) || pos >= int(ed.end)
}

// valueShift returns how many position units the value of the entry e moves when the edits that it
// does not account for, none of which replaced input it examined, move it from its position to the
// offset pos, shift bytes further (edit.valueShift): shift where offsets are positions, and otherwise
// the units of the input before pos less those before its old position, which the skew of the entry
// gives (memoExt.skew).
func (l *editLog) valueShift(e *memoSide, pos, shift int) int {
	var units int
	switch {
	case l.splicing != nil:
		units = l.splicing.spliceUnitsAt(pos, l.splicingEd)
	case l.unitsAt != nil:
		units = l.unitsAt(pos)
	default:
		return shift
	}
	return units - (pos - shift - int(e.skewOf()))
}

// applyEdit applies to the entry e, which accounts for the edits before ed, the edit ed, the next of the
// log, which makes gen edits, and reports whether e is still valid: it stays if it examined only input
// before ed, moves by its change in length if it examined only input after it and moves with the input
// or the edit kept the length of the text in positions, and is invalid otherwise, the rule of "Entries
// under edits" in spec/runtime/documents.md that memoAdvance applies for every edit.
func applyEdit(s *memoSides, e *memoSide, ed documentEdit, gen int) bool {
	switch {
	case int(e.examined) <= int(ed.start):
	case e.from >= ed.end && !e.recovered() && (ed.shift == 0 || !e.pinned):
		e.end += ed.delta
		e.from += ed.delta
		e.examined = uint32(int32(e.examined) + ed.delta)
		e.far += ed.delta
		x := e.ext(s)
		x.shift += ed.shift
		x.skew += ed.delta - ed.shift
	default:
		return false
	}
	e.ext(s).vgen = uint32(gen)
	return true
}

// keptAt is an entry that a splice keeps and its position after the edit.
type keptAt[E any] struct {
	e   E
	pos int
}

// joinKept joins the entries of stay that the edit brings to one position under one key, which answer
// the same calls there: those at the start and at the end of a deletion, or an entry and its copy at an
// insertion followed by a deletion of the inserted input. One stays, as a store joins them
// (Parser.joinStored): the one computed outside a lookahead if only one is, with the present sets of
// both; retire, if not nil, takes the other.
func joinKept[E any](stay []keptAt[E], side func(E) *memoSide, sides *memoSides, retire func(E)) []keptAt[E] {
	if len(stay) < 2 {
		return stay
	}
	type keyAt struct {
		pos int
		h   uint64
	}
	seen := make(map[keyAt][]int, len(stay))
	out := stay[:0]
	for _, k := range stay {
		m := side(k.e)
		h, _ := memoKeyHash(m.rule, m.min, false, m.key())
		ka, dup := keyAt{k.pos, h}, -1
		for _, j := range seen[ka] {
			if x := side(out[j].e); x.rule == m.rule && x.min == m.min && sameValues(x.key(), m.key()) {
				dup = j
				break
			}
		}
		if dup < 0 {
			seen[ka] = append(seen[ka], len(out))
			out = append(out, k)
			continue
		}
		keep, drop := out[dup].e, k.e
		if side(keep).silent && !side(drop).silent {
			keep, drop = drop, keep
		}
		side(keep).setPresentSet(sides, side(keep).presentSet()|side(drop).presentSet())
		out[dup].e = keep
		if retire != nil {
			retire(drop)
		}
	}
	return out
}

// emptyAtInsertion reports whether the edit ed, which e has taken and left at its position, inserts
// input at the position of e, which examined nothing and moves with the input: the entries that examined
// input from that position move past the inserted input, and the call of e is evaluated at both ends of
// it in a parse from scratch, so that e stays and a copy of it moves (copyMoved).
func (e *memoSide) emptyAtInsertion(ed documentEdit) bool {
	return ed.start == ed.end && ed.delta != 0 && e.from == ed.start && int64(e.examined) == int64(ed.start) && e.movesWithInput()
}

// copyMoved makes e, a new entry without records, a copy of the entry src, which emptyAtInsertion
// reports for the edit ed, moved past the input that ed inserted. The copy has its own records, from
// sides; the arrays of its expectations and its memo key, which no entry changes, are shared.
func (e *memoSide) copyMoved(sides *memoSides, src *memoSide, ed documentEdit) {
	x := e.x
	*e = *src
	e.x = x
	if src.x != nil {
		ex := e.ext(sides)
		r := ex.rare
		*ex = *src.x
		ex.rare = r
		if src.x.rare != nil {
			*e.rareOf(sides) = *src.x.rare
		}
	}
	e.end += ed.delta
	e.from += ed.delta
	e.examined = uint32(int32(e.examined) + ed.delta)
	e.far += ed.delta
	x = e.ext(sides)
	x.shift += ed.shift
	x.skew += ed.delta - ed.shift
}

// spliceUnitsAt returns the position, in code points, of the offset off of the text before the edit ed,
// which the text after it gives outside the input that ed replaced.
func (d *documentState) spliceUnitsAt(off int, ed documentEdit) int {
	if off <= int(ed.start) {
		return d.positionOf(off)
	}
	return d.positionOf(off+int(ed.delta)) - int(ed.shift)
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
	if d.edits.len() == maxDocumentEdits {
		// The log is full: the next parse starts without the memos and the runs, as a parse from scratch
		// does.
		d.memo, d.typedMemo, d.edits, d.runs = memoTable{}, nil, nil, nil
	} else {
		if d.edits == nil {
			d.edits = &editLog{}
		}
		log := d.edits
		// The splice reads positions of the text before ed, which the text after it gives outside the
		// input that ed replaced.
		if d.unit == sxirinput.CodePoints {
			log.splicing, log.splicingEd = d, ed
		}
		d.memo.splice(log, ed)
		if d.typedMemo != nil {
			d.typedMemo.splice(log, ed)
		}
		log.add(ed)
		log.splicing = nil
	}
	return ed, nil
}

// dropMemo drops the memo of Node parses and the runs that they recorded, and the edit log with them
// unless the typed memo still refers to it.
func (d *documentState) dropMemo() {
	d.memo, d.runs = memoTable{}, nil
	if d.typedMemo == nil {
		d.edits = nil
	}
}

// dropTypedMemo drops the memo of typed parses, and the edit log with it unless the memo of Node
// parses still holds entries that refer to it or runs whose generations count its edits.
func (d *documentState) dropTypedMemo() {
	d.typedMemo = nil
	if len(d.memo.slots) == 0 && d.runs == nil {
		d.edits = nil
	}
}

// maxDocumentEdits bounds the edit log of a Document (documentState.edits): the edit that finds it
// full drops the memo and empties the log instead of adding to it (exec.MaxDocumentEdits, which bounds
// the work of a query of its index).
var maxDocumentEdits = 1 << 16

// splice applies the edit ed, which log does not hold yet, to the memo (memo.splice): the entries at the
// positions it replaced, from its start to its end, both included, are applied the edits of the log
// they do not account for at once (advanceEntry) and then ed, and stay, move by its delta or go; the
// slots of the positions after it follow them through the gap (moveGap), and every other entry is
// applied the edits when a lookup finds it. The hash indexes of the chains are dropped, since slots
// move.
func (t *memoTable) splice(log *editLog, ed documentEdit) {
	t.index, t.indexBytes = nil, 0
	gen := log.len()
	type kept = keptAt[*memoEntry]
	var stay []kept
	for pos := int(ed.start); pos <= int(ed.end); pos++ {
		i := t.slot(pos)
		if i >= len(t.slots) {
			break
		}
		for e := t.slots[i]; e != nil; {
			next := e.next
			// The entry accounts for the edits of the log first, at its slot; ed then keeps it at its
			// position or moves it by the delta. An entry inside the input that ed replaced examined
			// some of it, and goes. The record of the edits comes from the table.
			if spliceKeeps(pos, ed) && (int(e.vgen()) == gen || advanceEntry(e.withExt(&t.sides), log, pos)) {
				to := pos
				if int(e.examined) > int(ed.start) {
					to += int(ed.delta)
				}
				if applyEdit(&t.sides, &e.memoSide, ed, gen+1) {
					stay = append(stay, kept{e, to})
					if e.emptyAtInsertion(ed) {
						// A parse from scratch evaluates the call at both ends of the inserted input.
						c := t.alloc()
						c.node = e.node
						c.copyMoved(&t.sides, &e.memoSide, ed)
						stay = append(stay, kept{c, to + int(ed.delta)})
					}
					e = next
					continue
				}
			}
			t.retire(e)
			e = next
		}
		t.slots[i] = nil
	}
	stay = joinKept(stay, func(e *memoEntry) *memoSide { return &e.memoSide }, &t.sides, t.retire)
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
// earlier parses keep their positions, and none is visited. It always reports true: the values of
// Parse are nodes and basic values, whose positions every backend brings up to date
// (spec/runtime/documents.md#reuse-model). Placing the shift is one step of the Document's work,
// which a parse from scratch does not do (placeStep); an entry without a value has nothing to place.
func (p *Parser) documentMove(e *memoEntry) bool {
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
	if o.control != nil && o.control.limits.Memory != 0 && d.retainedBytes() > o.control.limits.Memory {
		// What the Document retains alone exceeds the limit: the parse starts without it, as after
		// ResetHistory.
		d.resetHistory()
	}
	p := &Parser{unit: d.unit, MaxDepth: o.maxDepth}
	p.setControl(o.control)
	p.setGrammar(d.root.g)
	p.Expectations = o.expectations
	p.Observation = newObservation(&o.observe, p, &d.stats.Resumed)
	defer p.releaseObservation()
	p.useDocumentInput(d)
	p.Document, p.memo = d, d.memo
	p.edits, p.gen = d.edits, uint32(d.edits.len())
	defer p.useEditUnits()()
	// The runs of the last parse: the records of the same text, which this parse takes over, or those
	// of the text before the edits since, which it may resume once.
	p.runs, p.lastRuns = d.runs, d.runs
	if p.runs != nil && d.runGen == p.gen {
		p.lastRuns = nil
	} else {
		p.runs = map[runKey]*runRecord{}
	}
	p.setTracking()
	p.setDeferMemo()
	// Each parse has the whole limit, as a parse from scratch of the text has. The memo keeps no result
	// of a rule that can insert and the runs keep no element that reached an insertion site
	// (runClean), so a later parse reuses no insertion and no attempt of this one. A parse that
	// reaches the limit panics, which drops the memo and the runs.
	p.startMissing(o)
	o.control.attachMemory(p)
	// The parse takes the kept stack, after attachMemory, which gives a pooled parser no stack: this
	// one is the Document's, and the parse counts it as it holds it (heldBytes). A parse that stops
	// on a panic does not give it back.
	p.KidStack, d.kids = d.kids, nil
	if o.control != nil && o.control.limits.Memory != 0 {
		o.control.retained = d.historyBytes()
	}
	d.stats = documentStats{}
	defer func() {
		if x := recover(); x != nil {
			// The parse stopped inside growths and runs: none of its state is kept.
			d.dropMemo()
			panic(x)
		}
		d.memo, d.runs, d.runGen = p.memo, p.runs, p.gen
		// Every pop clears what it takes off, so only what the parse left on the stack holds values.
		clear(p.KidStack)
		d.kids = p.KidStack[:0]
	}()
	p.Control.Check()
	p.startUnits(o)
	defer p.reportUnits()
	v, ok := p.Call(d.root.forParse(p), 0)
	p.Control.Check()
	p.endUnits(!ok || p.Pos != p.n)
	if p.units.memo != nil {
		p.reportMemo(p.memoLines())
	}
	var n *valueimpl.Node
	if ok && p.Pos == p.n {
		n = v
		if len(p.Recovered) > 0 {
			err = sxirvalue.SyntaxErrors(p.recoveredErrors())
		}
	} else {
		if ok {
			p.Expect(p.Pos, IdEndInput)
		}
		err = p.MakeError(p.farthest, p.exp[p.expBase:])
	}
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
	return res, err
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
