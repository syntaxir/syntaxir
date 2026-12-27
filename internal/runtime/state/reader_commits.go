package state

import (
	"fmt"
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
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
	// memo holds the memo entries at Pos, linked through Next: those that the anchor took when the
	// memo was pruned past it, and those stored at Pos since. Only the first anchor at a position
	// holds them (anchorAt).
	memo *MemoEntry
	// strict holds, in a recovery pass that reads the strict memo (Parser.StrictMemo), the entries
	// of that memo at Pos that the anchor took when the watermark pruned the strict memo past it,
	// under their keys in the strict program. The recovery pass stores none there.
	strict *MemoEntry
}

// farRecord is a farthest failure position with its line and column (ok), recorded before the
// watermark drops the input at it.
type farRecord struct {
	pos, line, col int
	ok             bool
}

// kept returns the number of units that the anchor keeps.
func (a *Anchor) kept() int { return len(a.bs) + len(a.rs) }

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
	// maxAnchors is the most anchors that the parse has held at once.
	maxAnchors int
}

// MaxAnchors returns the most anchors that the parse has held at once.
func (p *Parser) MaxAnchors() int { return p.maxAnchors }

// The mutants of the watermark (Tuning.CommitMut).
const (
	CommitDropBefore = 1 + iota
	CommitDropKept
	CommitDropAnchorMemo
	CommitKeepInsertions
)

// PoisonUnit is the unit that Tuning.PoisonDropped writes: a byte that is never valid UTF-8, and in
// code points a character that the test grammars do not match.
const PoisonUnit = 0xFF

// BeginCommits prepares the commit points of a parse before its top call: a reader parse runs the call
// in a committed frame and anchors its start. When the call resumes from a checkpoint, the input before
// the commit point is let go first (resumeCommits).
func (p *Parser) BeginCommits() {
	p.readerCommits = readerCommits{Anchors: p.Anchors[:0]}
	p.anchored = nil
	if p.ReaderCommits {
		p.anchored = &p.readerCommits
		p.keepLines = p.Tr != nil
		if ck := p.StreamResume(); ck != nil {
			p.resumeCommits(ck)
		}
		p.commitCall = true
		p.Anchor(p.Pos, 0)
	}
}

// resumeCommits puts a reader parse whose recovery pass resumes from ck in the state that the strict
// pass had at the commit point: the watermark is there, and anchors that it has passed hold the line
// and column of the start of the call and of the end of each item that the resume replays, where the
// expressions on the path to the streaming repetition begin and record anchors of their own. When the
// parse reads its source again, it drops the input before the unit before the commit point as it
// reads it.
func (p *Parser) resumeCommits(ck *StreamCheckpoint) {
	f := ck.pos - 1
	if f <= 0 {
		return
	}
	p.Anchors = append(p.Anchors, Anchor{Pos: 0, passed: true, Line: 1, Col: 1})
	for _, it := range ck.items {
		p.Anchors = append(p.Anchors, Anchor{Pos: it.end, passed: true, Line: it.line, Col: it.col})
	}
	p.maxAnchors = len(p.Anchors)
	for p.Loaded() < f && p.fill(min(f, p.Loaded()+rereadReuse)) {
		p.Discard(min(f, p.Loaded()))
	}
	p.Floor = max(p.Floor, min(f, p.Loaded()))
	p.CommitPoint, p.Memo.Base = ck.pos, ck.pos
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
	if p.anchored != nil {
		p.dropBelow(p.Pos)
	}
}

// Anchor records an anchor at pos that keeps keep units after it, and returns the number of anchors
// before it. An anchor below the floor of the input is one that a later alternative of a choice
// records when it enters an expression at the choice's start, the position of an anchor that the
// watermark has passed; it takes that anchor's line and column, and its reads find the units that
// the anchors before it keep, as the input there is gone. Any other ends the parse with the error of
// invalid bytecode.
func (p *Parser) Anchor(pos, keep int) int {
	n := len(p.Anchors)
	a := Anchor{Pos: pos, Keep: keep}
	if pos < p.Floor && p.anchored != nil {
		b := p.anchorAt(pos)
		if b == nil || !b.passed {
			p.floorFail("an anchor at %d", pos)
		}
		a.Keep, a.passed, a.Line, a.Col = 0, true, b.Line, b.Col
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
	clear(p.Anchors[n:])
	p.Anchors = p.Anchors[:n]
	p.settled = min(p.settled, n)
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
	if w-p.Memo.Base >= 1024 {
		p.pruneBelow(w)
	}
	if r := p.reread; r != nil {
		r.keepUnits(&p.Input, f)
		if c := p.Control; c != nil && c.Limits.Memory != 0 {
			// Keeping them can pass a limit that the strict pass is within.
			used, rise := c.memoryCheck()
			for used > c.Limits.Memory && p.dropKept(c.Limits.Memory, used, rise) {
				used = c.MemoryUsed()
				c.memSeen = used
			}
		}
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
	for i := a.Pos + a.kept(); i < min(a.Pos+a.Keep, f); i++ {
		if p.Unit == input.Bytes {
			a.bs = append(a.bs, p.Bs[i-p.Base])
		} else {
			a.rs = append(a.rs, p.In[i-p.Base])
		}
	}
}

// pruneBelow prunes the memo, the records and the slot marks below w, and moves the memo entries at
// the positions of anchors into the first anchor at each. A strict pass that keeps entries for its
// recovery pass keeps a copy of those below w first (keepBelow).
func (p *Parser) pruneBelow(w int) {
	t := p.Memo
	p.keepBelow(w)
	for i := range p.Anchors {
		a := &p.Anchors[i]
		if a.Pos < t.Base || a.Pos >= w || p.anchorAt(a.Pos) != a || p.tune.CommitMut == CommitDropAnchorMemo {
			continue
		}
		j := t.slot(a.Pos - t.Base)
		if j >= len(t.Slots) || t.Slots[j] == nil {
			continue
		}
		last := t.Slots[j]
		for last.Next != nil {
			last = last.Next
		}
		last.Next, a.memo = a.memo, t.Slots[j]
		t.Slots[j] = nil
		t.dropIndex(a.Pos)
	}
	t.Prune(w)
	p.pruneStrictBelow(w)
	p.pruneSkipRecords(w)
	p.CommitMissing(w)
}

// pruneStrictBelow prunes the strict memo that a recovery pass reads (StrictMemo) below w, as
// pruneBelow prunes the pass's own memo: the entries at the positions of anchors move into the
// first anchor at each (Anchor.strict), where a lookup below the commit point finds them
// (strictGet), and the others are dropped, as a parse below the commit point reads only at anchors.
func (p *Parser) pruneStrictBelow(w int) {
	t := p.StrictMemo
	if t == nil || w <= t.Base {
		return
	}
	for i := range p.Anchors {
		a := &p.Anchors[i]
		if a.Pos < t.Base || a.Pos >= w || p.anchorAt(a.Pos) != a || p.tune.ShareMut == ShareAnchorDrop {
			continue
		}
		j := t.slot(a.Pos - t.Base)
		if j >= len(t.Slots) || t.Slots[j] == nil {
			continue
		}
		last := t.Slots[j]
		for last.Next != nil {
			last = last.Next
		}
		last.Next, a.strict = a.strict, t.Slots[j]
		t.Slots[j] = nil
		t.dropIndex(a.Pos)
	}
	t.Prune(w)
}

// strictGet looks up the entry under k, a key of the strict program, in the strict memo
// (StrictMemo): below the commit point of a reader parse, at the anchor of the position, whose
// entries the strict memo held there until a prune (pruneStrictBelow), and in the table otherwise.
func (p *Parser) strictGet(k MemoKey) (*MemoEntry, bool) {
	t := p.StrictMemo
	if k.Pos < p.CommitPoint {
		a := p.anchorAt(k.Pos)
		if a == nil {
			p.floorFail("a strict memo lookup at %d", k.Pos)
		}
		if k.Pos >= t.Base {
			return p.memoGetIn(t, k, true)
		}
		for e := a.strict; e != nil; e = e.Next {
			if e.Rule == int32(k.Rule) && e.Min == int32(k.Min) && e.missingSilent == k.MissingSilent && keysEqual(e.EnvKey(), k.Env) {
				return e, true
			}
		}
		return nil, false
	}
	return p.memoGetIn(t, k, true)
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

// memoBelow is MemoGet for a key below the commit point of a reader parse, whose position must be an
// anchor's: while the memo still holds the position, it reports that the memo answers (table);
// after, the first anchor at the position does.
func (p *Parser) memoBelow(k MemoKey) (e *MemoEntry, found, table bool) {
	a := p.anchorAt(k.Pos)
	if a == nil {
		p.floorFail("a memo lookup at %d", k.Pos)
	}
	if k.Pos >= p.Memo.Base {
		return nil, false, true
	}
	for e := a.memo; e != nil; e = e.Next {
		if e.Rule == int32(k.Rule) && e.Min == int32(k.Min) && e.missingSilent == k.MissingSilent && keysEqual(e.EnvKey(), k.Env) {
			return e, true, false
		}
	}
	return nil, false, false
}

// memoPutBelow is MemoPut for a key below the commit point of a reader parse, as memoBelow: it
// reports that the memo takes the store (table), or stores e in the anchor, unless the join with the
// entry stored there keeps that entry (joinStored), and returns the entry it keeps.
func (p *Parser) memoPutBelow(k MemoKey, e *MemoEntry) (kept *MemoEntry, table bool) {
	a := p.anchorAt(k.Pos)
	if a == nil {
		p.floorFail("a memo store at %d", k.Pos)
	}
	if k.Pos >= p.Memo.Base {
		return nil, true
	}
	for link := &a.memo; *link != nil; link = &(*link).Next {
		x := *link
		if x.Rule == int32(k.Rule) && x.Min == int32(k.Min) && x.missingSilent == k.MissingSilent && keysEqual(x.EnvKey(), k.Env) {
			if p.joinStored(x, e) == x {
				return x, false
			}
			setKey(e, k)
			e.Next = x.Next
			*link = e
			p.keepEntry(k, e)
			return e, false
		}
	}
	setKey(e, k)
	e.Next = a.memo
	a.memo = e
	p.keepEntry(k, e)
	return e, false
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
	p.farMarks = p.farMarks[:i]
	if r.pos >= p.Floor {
		return
	}
	if inner < p.Floor && inner != r.pos {
		p.farPrev = p.farAt(inner)
	}
	p.far = r
}
