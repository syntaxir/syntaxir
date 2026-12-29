package state

import (
	"fmt"
	"unicode/utf8"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The commit points of a reader parse (spec/runtime/parsing.md#reader-input). A parse that reads a
// reader runs its top call in a committed frame, and a committed call made in a committed frame runs
// its callee in one when its guard, if any, holds. The operations of commit points (bytecode
// FlowCommit, FlowAnchor and the others) act only in a committed frame: a commit point there moves the
// commit point of the parse, the watermark, below which the parse drops its input except what its
// anchors keep. A parse of a string commits no frame, so the operations do nothing in it.
//
// The engine's positions are its offsets: its input is a window of units of the parse (Input.Bs or
// Input.In), so a position below the base needs no conversion, and the texts of nodes are copies
// (Input.Text) that reference no dropped input. The watermark drops the input below the unit before
// the commit point, and, once a window of input has been committed since it last did, the memo
// entries, records and slot marks below the commit point, as a stream prunes them. What a position
// below it still needs, the anchors keep: their line and column, the units that the later
// alternatives of a choice read, and the memo entries at their positions. Every other access below it
// ends the parse with the error of invalid bytecode (the run-time floor).

// Anchor is an anchor of a reader parse: the start of an expression on a committed path, which a
// commit point keeps, with the units after it that the later alternatives of a choice read before
// they fail (Keep, 0 for an anchor that is no choice's).
type Anchor struct {
	Pos, Keep int
	// passed reports that the watermark has passed Pos, which then lies below the floor of the
	// input; Line and Col are the line and column of Pos, recorded when it did.
	passed    bool
	Line, Col int
	// bs and rs are the units of the input from Pos that the anchor keeps (bs in bytes, rs in code
	// points), copied as the watermark passes them, up to Pos+Keep.
	bs []byte
	rs []rune
	// memo is the link to the first of the memo entries at Pos: those that the anchor took when the
	// memo was pruned past it, and those stored at Pos since (MemoTable.detach). first holds the first
	// evaluations at Pos, a bit for each rule whose memoization the parse defers (Rule.Seen) that has
	// been called there: those that the anchor took when the record of first calls was pruned past it,
	// and those made at Pos since. Only the first anchor at a position holds them (anchorAt).
	memo  uint64
	first []uint64
}

// farRecord is a farthest failure position with its line and column (ok), recorded before the
// watermark drops the input at it.
type farRecord struct {
	pos, line, col int
	ok             bool
}

// kept returns the number of units that the anchor keeps.
func (a *Anchor) kept() int { return len(a.bs) + len(a.rs) }

// bytes returns the memory count of what the anchor keeps of its own: the units that it copied, at
// the size of their element type, and the words of its first evaluations. Its memo entries are
// counted where they were allocated, in the chunks of the memo.
func (a *Anchor) bytes() uint64 {
	return uint64(len(a.bs)) + uint64(len(a.rs))*4 + uint64(len(a.first))*8
}

// anchorsHeldBytes returns the memory count of the held anchors of a reader parse with commit
// points (budget_memory.go): the stack of anchors at the most that the parse has held at once, which
// does not depend on what an earlier parse left in a reused parser, what each anchor keeps, and the
// farthest positions that the open expectation records set aside, a working stack at its most
// (stackPeaks).
func (p *Parser) anchorsHeldBytes() uint64 {
	if p.anchored == nil {
		return 0
	}
	return uint64(p.maxAnchors)*uint64(unsafe.Sizeof(Anchor{})) + p.anchorBytes +
		notePeak(&p.farMarksPeak, p.farMarks)*uint64(unsafe.Sizeof(farRecord{}))
}

// readerCommits is the state of the commit points of a parse.
type readerCommits struct {
	// commitCall reports that the next rule body that starts runs in a committed frame: a committed
	// call made in a committed frame sets it before it calls, the body takes it when it starts
	// (TakeCommitCall), and the call clears it when it returns, as the callee may be answered without
	// running its body. A body that starts while it is clear runs in a frame that is not committed.
	commitCall bool
	// CommitPoint is the furthest commit point that a committed frame has marked, 0 before any: the
	// base of a reader parse, below which it drops its memo entries, records and slot marks, and its
	// input but for the unit before it, except what the anchors keep.
	CommitPoint int
	// Anchors are the anchors recorded on the committed paths, from the outermost.
	Anchors []Anchor
	// settled is the number of anchors from the outermost that the watermark has passed and whose
	// units it has copied in full: a drop looks at the anchors after them only.
	settled int
	// pruned is the number of anchors from the outermost that lay below the commit point of the last
	// pruning (pruneBelow): the memo holds nothing at their positions, so a pruning looks at the
	// anchors after them only.
	pruned int
	// far holds the line and column of the farthest failure position when the watermark passed it,
	// or when the anchor at it was released after the watermark had passed the anchor (Unanchor),
	// for the error that the parse makes there. farPrev holds those of the farthest position of the
	// record that the last Unisolate ended, when the watermark had passed it, as the record around it
	// may merge that position after far is restored to its own (Parser.Unisolate).
	far, farPrev farRecord
	// farMarks holds, for each expectation record open in the parse, the farthest position of the
	// record around it, which the record set aside when it began, with its line and column
	// (Parser.Isolate): a commit point inside the record can move the watermark past that position,
	// and the record around it may end the parse with the error there.
	farMarks []farRecord
	// farMarksPeak is the most elements that farMarks has held at once (notePeak).
	farMarksPeak int
	// maxAnchors is the most anchors that the parse has held at once.
	maxAnchors int
	// anchorBytes is the memory count of what the held anchors keep (Anchor.bytes): the units that
	// they copied as the watermark passed them and the bits of their first evaluations.
	anchorBytes uint64
}

// MaxAnchors returns the most anchors that the parse has held at once.
func (p *Parser) MaxAnchors() int { return p.maxAnchors }

// AnchorOrder counts, in the parses that carry it (Tuning.AnchorOrder), the moves of the watermark that meet
// anchors at more than one position (Moves), and those of them where the position of an anchor lies before that
// of one recorded earlier (Falls), which no parser compiled from a grammar makes (pruneBelow).
type AnchorOrder struct{ Moves, Falls int }

func (o *AnchorOrder) count(anchors []Anchor) {
	differ, fall := false, false
	for i := 1; i < len(anchors); i++ {
		differ = differ || anchors[i].Pos != anchors[i-1].Pos
		fall = fall || anchors[i].Pos < anchors[i-1].Pos
	}
	if differ {
		o.Moves++
	}
	if fall {
		o.Falls++
	}
}

// The mutants of the watermark (Tuning.CommitMut).
const (
	CommitDropBefore = 1 + iota
	CommitDropKept
	CommitDropAnchorMemo
	CommitDropAnchorFirst
)

// The mutants of the memory count of the input (Tuning.MemoryMut).
const (
	MemoryCountsReadAhead = 1 + iota
	MemoryLeavesOutAnchors
	MemoryObservesReads
	MemorySkipsDemandChecks
)

// PoisonUnit is the unit that Tuning.PoisonDropped writes: a byte that is never valid UTF-8, and in
// code points a character that the test grammars do not match.
const PoisonUnit = 0xFF

// BeginCommits prepares the commit points of a parse before its top call: a reader parse runs the call
// in a committed frame and anchors its start.
func (p *Parser) BeginCommits() {
	p.readerCommits = readerCommits{Anchors: p.Anchors[:0]}
	p.anchored = nil
	if p.ReaderCommits {
		p.anchored = &p.readerCommits
		p.keepLines = p.Tr != nil
		p.commitCall = true
		p.Anchor(p.Pos, 0)
	}
}

// SetCommitCall sets whether the next rule body that starts runs in a committed frame.
func (p *Parser) SetCommitCall(committed bool) { p.commitCall = committed }

// TakeCommitCall reports whether the rule body that starts runs in a committed frame, and clears it
// for the bodies that the body starts.
func (p *Parser) TakeCommitCall() bool {
	c := p.commitCall
	p.commitCall = false
	return c
}

// MarkCommitPoint marks a commit point of a committed frame at the position, and moves the watermark
// of a reader parse there (dropBelow).
func (p *Parser) MarkCommitPoint() {
	if c := p.tune.Commits; c != nil {
		*c = append(*c, p.Pos)
	}
	if p.Pos <= p.CommitPoint {
		return
	}
	p.CommitPoint = p.Pos
	if o := p.tune.AnchorOrder; o != nil {
		o.count(p.Anchors)
	}
	if p.anchored != nil {
		p.dropBelow(p.Pos)
	}
}

// Anchor records an anchor at pos that keeps keep units after it, and returns the number of anchors
// before it. An anchor below the floor of the input is one that a later alternative of a choice
// records when it enters an expression at the choice's start, the position of an anchor that the
// watermark has passed; it takes that anchor's line and column, and its reads find the units that
// the anchors before it keep, as the input there is gone. Any other ends the parse with the error of
// invalid bytecode. So does a first anchor at a position that the memo has pruned (the unit before
// the commit point, which the floor keeps): the memo entries and the first evaluations there went with
// the prune, so only an anchor that held the position then answers for it (pruneBelow).
func (p *Parser) Anchor(pos, keep int) int {
	n := len(p.Anchors)
	a := Anchor{Pos: pos, Keep: keep}
	if pos < p.Floor && p.anchored != nil {
		b := p.anchorAt(pos)
		if b == nil || !b.passed {
			p.floorFail("an anchor at %d", pos)
		}
		a.Keep, a.passed, a.Line, a.Col = 0, true, b.Line, b.Col
	} else if pos < p.Memo.base && p.anchored != nil && p.anchorAt(pos) == nil {
		p.floorFail("an anchor at %d", pos)
	}
	p.Anchors = append(p.Anchors, a)
	p.maxAnchors = max(p.maxAnchors, len(p.Anchors))
	return n
}

// Unanchor releases the anchors recorded after the first n, with the memo entries that they hold. A
// failure can have become the farthest at one of them after the watermark passed it, as when a later
// alternative of a choice fails at the choice's start; far then takes the line and column of that
// anchor, since the error that the parse makes there outlives it.
func (p *Parser) Unanchor(n int) {
	n = max(n, 0)
	if n >= len(p.Anchors) {
		return
	}
	if p.Farthest < p.Floor && p.anchored != nil {
		p.keepFar(p.Anchors[n:])
	}
	for i := n; i < len(p.Anchors); i++ {
		p.anchorBytes -= p.Anchors[i].bytes()
	}
	clear(p.Anchors[n:])
	p.Anchors = p.Anchors[:n]
	p.settled = min(p.settled, n)
	p.pruned = min(p.pruned, n)
}

// keepFar records in far the line and column of the farthest failure position, which lies below the
// floor, from the anchor at it among released, unless far or farPrev holds them already. The position
// that far held is behind the farthest position and no error is made there: the records around this
// one hold theirs in farMarks.
func (p *Parser) keepFar(released []Anchor) {
	pos := p.Farthest
	if p.far.ok && p.far.pos == pos || p.farPrev.ok && p.farPrev.pos == pos {
		return
	}
	for i := range released {
		if a := &released[i]; a.Pos == pos && a.passed {
			p.far = farRecord{pos, a.Line, a.Col, true}
			return
		}
	}
}

// anchorAt returns the first anchor at pos, nil if none.
func (p *Parser) anchorAt(pos int) *Anchor {
	for i := range p.Anchors {
		if p.Anchors[i].Pos == pos {
			return &p.Anchors[i]
		}
	}
	return nil
}

// floorFail ends the parse with the error of invalid bytecode for an access below the base of a
// reader parse that no anchor answers: a parser compiled from a grammar never makes one.
func (p *Parser) floorFail(format string, args ...any) { p.Input.belowFail(format, args...) }

// belowFail is floorFail for the input.
func (in *Input) belowFail(format string, args ...any) {
	panic(Fatal{Err: fmt.Errorf("invalid bytecode: %s below the commit point %d of a reader parse", fmt.Sprintf(format, args...), in.anchored.CommitPoint)})
}

// dropBelow moves the watermark to the commit point w. The anchors that it passes record their line
// and column and copy the units that they keep, the farthest failure position that it passes records
// its line and column, and the window drops the input below w-1. Once a window of input has been
// committed since the last pruning, it prunes the memo, the records and the slot marks below w
// (pruneBelow).
func (p *Parser) dropBelow(w int) {
	f := w - 1 // the unit before w stays, for a line-start anchor
	if p.tune.CommitMut == CommitDropBefore {
		f = w
	}
	if f <= p.Floor {
		return
	}
	for i := p.settled; i < len(p.Anchors); i++ {
		a := &p.Anchors[i]
		if a.Pos >= f {
			continue
		}
		if !a.passed {
			a.passed = true
			a.Line, a.Col = p.lineCol(a.Pos)
		}
		p.copyKept(a, f)
	}
	for p.settled < len(p.Anchors) {
		a := &p.Anchors[p.settled]
		if !a.passed || a.Pos+a.Keep > f {
			break
		}
		p.settled++
	}
	if fp := p.Farthest; fp >= p.Floor && fp < f {
		p.far = p.farAt(fp)
	}
	if w-p.Memo.base >= 1024 {
		p.pruneBelow(w)
	}
	if p.tune.PoisonDropped {
		p.lineCol(f) // the line starts below f are found before the units go
		p.poison(f)
	}
	p.Discard(f)
	p.Floor = f
}

// copyKept copies the units below f that the anchor a keeps, which the window still holds.
func (p *Parser) copyKept(a *Anchor, f int) {
	if p.tune.CommitMut == CommitDropKept {
		return
	}
	before := a.bytes()
	for i := a.Pos + a.kept(); i < min(a.Pos+a.Keep, f); i++ {
		if p.Unit == input.Bytes {
			a.bs = append(a.bs, p.Bs[i-p.Base])
		} else {
			a.rs = append(a.rs, p.In[i-p.Base])
		}
	}
	p.anchorBytes += a.bytes() - before
}

// pruneBelow prunes the memo, the records and the slot marks below w, and moves the memo entries and
// the first evaluations at the positions of anchors into the first anchor at each: it empties the slot,
// so a later anchor there finds no entry to take, and, as anchors at one position are adjacent where
// positions do not fall, an anchor after one at its position takes no first evaluations. The anchors
// of a compiled parser never fall in position at a commit point, so each prune passes the anchors below w for good, and all prunes look at each anchor once,
// and once more for each that lies at w or past it. Where they fall, as invalid bytecode can make
// them, the anchors after the first at w or past it are looked at again. It returns its steps, the
// anchors it looked at.
func (p *Parser) pruneBelow(w int) (steps int) {
	t := p.Memo
	passing := true
	for i := p.pruned; i < len(p.Anchors); i++ {
		steps++
		a := &p.Anchors[i]
		if a.Pos >= w {
			passing = false
			continue
		}
		if passing {
			p.pruned = i + 1
		}
		if a.Pos < t.base {
			continue
		}
		// An anchor after one at its position takes no first evaluations (anchorAt reads the first).
		if p.tune.CommitMut != CommitDropAnchorFirst && (i == 0 || p.Anchors[i-1].Pos != a.Pos) {
			before := a.bytes()
			a.first = t.firstCalls.calledAt(a.Pos, a.first)
			p.anchorBytes += a.bytes() - before
		}
		if p.tune.CommitMut == CommitDropAnchorMemo {
			continue
		}
		at := a.Pos - t.base
		if head := t.slot(at); head != nil && *head != 0 {
			a.memo = t.detach(at, head, a.memo)
		}
	}
	t.Prune(w)
	t.firstCalls.dropBefore(w)
	p.pruneSkipRecords(w)
	return steps
}

// poison overwrites the units of the window below f with PoisonUnit.
func (p *Parser) poison(f int) {
	for i := p.Base; i < f; i++ {
		if p.Unit == input.Bytes {
			p.Bs[i-p.Base] = PoisonUnit
		} else {
			p.In[i-p.Base] = PoisonUnit
		}
	}
}

// keptUnits returns the units from position i below the floor that an anchor keeps, continued by up
// to n units of the window when the anchor's units reach the floor, and whether an anchor keeps i.
func (in *Input) keptUnits(i, n int) (bs []byte, rs []rune, ok bool) {
	for k := range in.anchored.Anchors {
		a := &in.anchored.Anchors[k]
		if !a.passed || i < a.Pos || i >= a.Pos+a.kept() {
			continue
		}
		bs, rs = a.bs[min(i-a.Pos, len(a.bs)):], a.rs[min(i-a.Pos, len(a.rs)):]
		if a.Pos+a.kept() == in.Floor {
			from := in.Floor - in.Base
			if in.Unit == input.Bytes {
				bs = append(bs[:len(bs):len(bs)], in.Bs[from:min(len(in.Bs), from+n)]...)
			} else {
				rs = append(rs[:len(rs):len(rs)], in.In[from:min(len(in.In), from+n)]...)
			}
		}
		return bs, rs, true
	}
	return nil, nil, false
}

// decodeBelow is Decode at a position below the floor of a reader parse: it reads the units that an
// anchor keeps, and ends the parse with the error of invalid bytecode where none keeps the character.
// A character that the kept units leave incomplete where they reach the end of what the parse has
// read is decoded as Decode decodes it: with the units that the reader still supplies, or, at the end
// of the input, as an invalid character.
func (in *Input) decodeBelow(i int) (r rune, size, examined int, ok bool) {
	bs, rs, ok := in.keptUnits(i, utf8.UTFMax)
	if !ok {
		in.belowFail("a read at %d", i)
	}
	if in.Unit == input.CodePoints {
		return rs[0], 1, i + 1, true
	}
	for !utf8.FullRune(bs) {
		if i+len(bs) < in.Loaded() {
			in.belowFail("a read at %d", i) // the anchor keeps less than the character
		}
		if in.Eof {
			break
		}
		in.fill(in.Loaded() + 1)
		bs, _, _ = in.keptUnits(i, utf8.UTFMax)
	}
	r, size = utf8.DecodeRune(bs)
	if r == utf8.RuneError && size == 1 {
		return r, size, i + invalidLen(bs), true
	}
	return r, size, i + size, true
}

// unitBelow is the unit at position i below the floor of a reader parse that an anchor keeps, or the
// error of invalid bytecode.
func (in *Input) unitBelow(i int) rune {
	bs, rs, ok := in.keptUnits(i, 1)
	if !ok {
		in.belowFail("a read at %d", i)
	}
	if in.Unit == input.Bytes {
		return rune(bs[0])
	}
	return rs[0]
}

// textBelow is the text of [start, end) for a range that begins below the floor of a reader parse:
// the units that an anchor keeps, or the error of invalid bytecode.
func (in *Input) textBelow(start, end int) string {
	if start == end {
		return ""
	}
	bs, rs, ok := in.keptUnits(start, end-start)
	if !ok || len(bs)+len(rs) < end-start {
		in.belowFail("the text of [%d, %d)", start, end)
	}
	if in.Unit == input.Bytes {
		return string(bs[:end-start])
	}
	return string(rs[:end-start])
}

// lineColBelow is the line and column of a position below the floor of a reader parse: those of a
// farthest failure position that the watermark passed or whose anchor was released (far, farPrev), or
// of an anchor at it, or the error of invalid bytecode.
func (in *Input) lineColBelow(pos int) (int, int) {
	rc := in.anchored
	for _, r := range [...]*farRecord{&rc.far, &rc.farPrev} {
		if r.ok && r.pos == pos {
			return r.line, r.col
		}
	}
	for k := range rc.Anchors {
		if a := &rc.Anchors[k]; a.Pos == pos && a.passed {
			return a.Line, a.Col
		}
	}
	in.belowFail("the line and column of %d", pos)
	return 0, 0
}

// firstCall is seen.first: it records a call of the rule with seen index r at pos and reports whether
// its memoization is deferred (firstCalls.first). Below the commit point of a reader parse, whose
// position must be an anchor's, the record answers while it still holds the position, and the first
// anchor at the position after, as for the memo (memoBelow).
func (p *Parser) firstCall(pos, r int) bool {
	if pos < p.CommitPoint {
		if first, table := p.firstBelow(pos, r); !table {
			return first
		}
	}
	return p.Memo.first(pos, r)
}

// firstBelow is firstCall for a position below the commit point: it reports that the record answers
// (table) while it still holds the position, and otherwise records the call in the first anchor at the
// position and counts it as the record counts calls.
func (p *Parser) firstBelow(pos, r int) (first, table bool) {
	a := p.anchorAt(pos)
	if a == nil {
		p.floorFail("a first call at %d", pos)
	}
	if pos >= p.Memo.base {
		return false, true
	}
	f := &p.Memo.firstCalls
	if len(f.calls) != f.stride {
		f.startCalls()
	}
	c := &f.calls[r]
	if c.eager {
		return false, false
	}
	c.call()
	w, b := r>>6, uint64(1)<<(r&63)
	if w >= len(a.first) {
		p.anchorBytes += uint64(w+1-len(a.first)) * 8
		a.first = append(a.first, make([]uint64, w+1-len(a.first))...)
	}
	if a.first[w]&b == 0 {
		a.first[w] |= b
		return true, false
	}
	c.repeat()
	return false, false
}

// memoBelow is memoGet for a key below the commit point of a reader parse, whose position must be an
// anchor's: while the memo still holds the position, it reports that the memo answers (table);
// after, the first anchor at the position does.
func (p *Parser) memoBelow(k MemoKey) (e memoHit[*valueimpl.Node], table bool) {
	a := p.anchorAt(k.Pos)
	if a == nil {
		p.floorFail("a memo lookup at %d", k.Pos)
	}
	if k.Pos >= p.Memo.base {
		return e, true
	}
	t, key := &p.Memo.memoTable, k.key()
	link, c := p.Memo.findIn(&a.memo, &key)
	if c == nil {
		return e, false
	}
	return memoHit[*valueimpl.Node]{t, c, memoRef(*link & memoRefMask), k.Pos}, false
}

// memoStoreBelow is memoStore for a key below the commit point of a reader parse, as memoBelow: it stores
// d in the anchor, or reports false if the memo still holds the position and takes the store.
func (p *Parser) memoStoreBelow(k MemoKey, d *memoDraft[*valueimpl.Node]) bool {
	a := p.anchorAt(k.Pos)
	if a == nil {
		p.floorFail("a memo store at %d", k.Pos)
	}
	i := k.Pos - p.Memo.base
	if i >= 0 {
		return false
	}
	key := k.key()
	packed := key.packed()
	// The chain of an anchor has no index, as no slot below the base does.
	if _, c := p.Memo.findIn(&a.memo, &key); c != nil {
		p.Memo.update(i, &a.memo, c, d, &key, packed, p.Gen, p.memoCurrent)
		return true
	}
	setLink(&a.memo, p.Memo.write(nil, a.memo, d, &key, packed, p.Gen))
	return true
}

// recordFloor ends the parse with the error of invalid bytecode for a lookup of a record or a slot
// mark below the commit point of a reader parse: no walk after a commit point takes one below it.
func (p *Parser) recordFloor(pos int) {
	if pos < p.CommitPoint {
		p.floorFail("a record lookup at %d", pos)
	}
}

// farAt returns the farthest failure position pos with its line and column, which the input still
// holds unless the watermark has passed pos, in which case far or farPrev holds them.
func (p *Parser) farAt(pos int) farRecord {
	for _, r := range [...]*farRecord{&p.far, &p.farPrev} {
		if r.ok && r.pos == pos {
			return *r
		}
	}
	if n := len(p.farMarks); n > 0 && p.farMarks[n-1].pos == pos {
		return p.farMarks[n-1]
	}
	line, col := p.lineCol(pos)
	return farRecord{pos, line, col, true}
}

// markFar records the farthest position of the record that Isolate sets aside, with its line and
// column, and returns its index in farMarks. A commit point inside the new record can move the
// watermark past that position, which is no anchor, and the record around it may then end the parse
// with the error there.
func (p *Parser) markFar() int32 {
	p.farMarks = append(p.farMarks, p.farAt(p.Farthest))
	return int32(len(p.farMarks) - 1)
}

// restoreFar restores the record of the farthest position that markFar recorded at index i, when
// Unisolate gives the record around it back that position: if the watermark has passed it, far
// becomes its record, and farPrev keeps that of inner, the farthest position of the record that
// ends, which the record around it may merge, when the watermark has passed inner too.
func (p *Parser) restoreFar(i int32, inner int) {
	r := p.farMarks[i]
	p.farMarks = cutStack(&p.farMarksPeak, p.farMarks, int(i))
	if r.pos >= p.Floor {
		return
	}
	if inner < p.Floor && inner != r.pos {
		p.farPrev = p.farAt(inner)
	}
	p.far = r
}
