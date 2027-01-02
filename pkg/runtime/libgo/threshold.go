package libgo

import "unicode/utf8"

// The threshold policy of the rules that call no rule (spec/runtime/parsing.md, Evaluations of Rules):
// a parse that reads no Document and inserts no missing token stores the result of an evaluation of a
// threshold rule exactly when the evaluation is long, and looks an entry up only at a start that the
// start table marks. The calls are the printed composition threshold (call_exec.go); this file holds
// the state it reads and writes.
//
// The parser addresses its input by byte offsets, so the start table has one bit for each offset
// (start_table.go), and the test for long counts position units between two offsets.

// thresholdRule is rule.threshold: whether the parse keeps threshold entries of r. A threshold rule
// calls no rule, so the start rule of a stream that is one is called once, at the top call of the
// stream, which stores nothing.
//
// ThresholdRule is for generated parsers; not a stable API.
func (p *Parser) ThresholdRule(r *Rule) bool { return p.thresholdRule(r) }

func (p *Parser) thresholdRule(r *Rule) bool {
	return r.Threshold && p.ThresholdKeeps() && !(p.Stream != nil && !p.Stream.whole && r.Id == p.Stream.start)
}

// ThresholdKeeps reports whether the parse keeps threshold entries: it reads no Document and inserts
// no missing token. It is ThresholdRule for a threshold rule of a parser that parses no stream, whose
// generated calls test only the kind of the parse.
//
// ThresholdKeeps is for generated parsers; not a stable API.
func (p *Parser) ThresholdKeeps() bool { return p.Document == nil && !p.Inserting() }

// thrEnter is thr.enter: the evaluation of the threshold rule r begins at the offset start.
func (p *Parser) thrEnter(r *Rule, start int) { p.thrStart, p.thrLong = start, r.StoreAll }

// ThresholdEnter begins the evaluation of the threshold rule r at the offset start for a generated call
// that evaluates the body itself, as the printed composition threshold does between its lookup and the
// body: it isolates the expectations of the call from the start (IsolateFrom) and returns the mark, which
// the call ends with ThresholdStore if ThresholdLong reports that the evaluation was long, and with
// ThresholdLeave if not. For a mark that shares the record (ExpMark.Shared), ThresholdLeave changes only
// what a failed evaluation left, which the call may restore itself.
//
// ThresholdEnter is for generated parsers; not a stable API.
func (p *Parser) ThresholdEnter(r *Rule, start int) ExpMark {
	m := p.IsolateFrom(start)
	p.thrEnter(r, start)
	return m
}

// ThresholdLong is thr.long: whether the evaluation of a threshold rule that just ended was long.
//
// ThresholdLong is for generated parsers; not a stable API.
func (p *Parser) ThresholdLong() bool { return p.thrLong }

// ThresholdMarked is thr.marked: whether the start table marks the offset pos, so that a call of a
// threshold rule there looks an entry up (ThresholdHit).
//
// ThresholdMarked is for generated parsers; not a stable API.
func (p *Parser) ThresholdMarked(pos int) bool { return p.starts.marked(pos) }

// ThrReach is thr.reach: a repetition without an upper bound stopped at the position after it consumed
// n units of the input, or with n = 1 the skip of a #recover that consumed input, an operand or the
// application of an operator part ended there. The evaluation of the threshold rule in progress is long
// if n > 0 and the position is the threshold or more position units past its start.
//
// ThrReach is for generated parsers; not a stable API.
func (p *Parser) ThrReach(n int) {
	if n > 0 && p.Pos-p.thrStart >= thresholdUnits && !p.thrLong {
		p.thrLong = p.thrFar()
	}
}

// thrFar reports whether the position is thresholdUnits position units or more past the start of the
// evaluation in progress, from which it is at least that many offsets. In the Bytes unit an offset is
// a position. In code points a character is at most four offsets, so only a distance below four times
// the threshold is counted: the units of fewer than that many bytes, each invalid byte one unit, as
// the parse reads them.
//
// A body also asks where the parse keeps no entry of its rule, with the start of an earlier evaluation
// or none (thr.reach). In a stream the window may have dropped the input from there on, which it never
// does within an evaluation that thrEnter began, so the answer for such a start is not read.
func (p *Parser) thrFar() bool { return p.far(p.thrStart, p.Pos) }

// far is thrFar for the evaluation that began at start, where the position is pos.
func (p *Parser) far(start, pos int) bool {
	if p.WideMask != 0 || pos-start >= utf8.UTFMax*thresholdUnits {
		return true
	}
	if s := p.Stream; s != nil {
		if start < s.base {
			return true
		}
		return utf8.RuneCount(s.bs[start-s.base:pos-s.base]) >= thresholdUnits
	}
	return utf8.RuneCountInString(p.Src[start:pos]) >= thresholdUnits
}

// farFrom is thr.far: whether the position is the threshold or more position units past start.
func (p *Parser) farFrom(start int) bool { return p.Pos-start >= thresholdUnits && p.far(start, p.Pos) }

// thrMarked is thr.marked.
func (p *Parser) thrMarked(pos int) bool { return p.starts.marked(pos) }

// thrMark is thr.mark.
func (p *Parser) thrMark(pos int) {
	floor, loaded := p.heldInput()
	p.starts.mark(pos, floor, loaded, p.Stream == nil)
}

// heldInput returns the offsets [floor, loaded) of the input that the parse holds: the whole input, or
// the window of a stream.
func (p *Parser) heldInput() (floor, loaded int) {
	if s := p.Stream; s != nil {
		return s.base, s.base + len(s.bs)
	}
	return 0, p.n
}
