package state

// The threshold policy of the rules that call no rule (spec/runtime/parsing.md, Evaluations of Rules):
// a parse that reads no Document and inserts no missing token stores the result of an evaluation of a
// threshold rule exactly when the evaluation is long, and looks an entry up only at a start that the
// start table marks. The calls are the printed compositions ThresholdBegin and ThresholdEnd
// (call_exec.go); this file holds the state they read and write.

// thresholdRule is rule.threshold: whether the parse keeps threshold entries of r. A threshold rule
// calls no rule, so the start rule of a stream that is one is called once, at the top call of the
// stream, which stores nothing.
func (p *Parser) thresholdRule(r *Rule) bool {
	return r.Threshold && !p.tune.ThresholdOff && !p.MemoAll && p.Missing == nil && !(p.Input.Stream && r.ID == p.StreamID)
}

// ThresholdRule reports whether the parse keeps threshold entries of r, for the backends that call
// ThresholdBegin and ThresholdEnd themselves.
func (p *Parser) ThresholdRule(r *Rule) bool { return p.thresholdRule(r) }

// thrEnter is thr.enter: the evaluation of the threshold rule r begins at start.
func (p *Parser) thrEnter(r *Rule, start int) {
	p.thrLimit, p.thrLong = start+thresholdUnits, r.StoreAll
}

// ThrReach is thr.reach: a repetition without an upper bound stopped at the position after it consumed
// n units of the input, or with n = 1 the skip of a #recover that consumed input, an operand or the
// application of an operator part ended there. The evaluation of the threshold rule in progress is long
// if n > 0 and the position is the threshold or more past its start.
func (p *Parser) ThrReach(n int) {
	if n > 0 && p.Pos >= p.thrLimit {
		p.thrLong = true
	}
}

// thrFar is thr.far: whether the position is the threshold or more past start.
func (p *Parser) thrFar(start int) bool { return p.Pos-start >= thresholdUnits }

// thrMarked is thr.marked. Below the floor of the input the anchors of a reader parse answer it.
func (p *Parser) thrMarked(pos int) bool {
	if pos < p.Floor {
		return p.markedBelow(pos)
	}
	return p.starts.marked(pos)
}

// ThrMarked reports whether the start table marks pos.
func (p *Parser) ThrMarked(pos int) bool { return p.thrMarked(pos) }

// thrMark is thr.mark. A store below the floor of the input marks the anchor at its start, beside the
// table, which a parse takes into use at its first store.
func (p *Parser) thrMark(pos int) {
	positions := p.memoPositions()
	p.starts.mark(pos, p.Base, positions-1, positions > 0)
	if pos < p.Floor {
		p.markBelow(pos)
	}
	if s := p.tune.Stats; s != nil {
		s.ThresholdStores.Add(1)
		if p.Memo.few.used() {
			s.StoresByEntry.Add(1)
		}
	}
}
