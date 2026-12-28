package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// Direct calls of a direct left recursion (design record 083, Mechanism C). A step rule of a leader
// L (core.Policy.Step) is called only from L's body, and its body begins with the left call of L. In
// a parse that is not a Document, not observed and inserts no tokens, the call of the step rule
// leaves out the generic dispatch of Call, and the left call is answered from the growth of L in
// progress at the position, without looking it up. Each makes the events of the call it replaces,
// in the same order: the same units, checks, nesting, expectations and growth bookkeeping. Where its
// conditions do not hold, each is the plain Call.

// directCalls reports whether the parse may take the direct calls: it is not a Document parse, not
// observed and inserts no tokens.
func (p *Parser) directCalls() bool {
	return (usedFeatures&featureDocument == 0 || p.Document == nil) &&
		(usedFeatures&featureObserve == 0 || p.Observation == nil) && !p.Inserting()
}

// StepCall calls the step rule r from the body of its leader at binding level 0, as Call calls a
// rule that is neither memoized nor a leader: one unit, checked if r is recursive, then the body in
// a frame of its own, restoring the position and the recovered errors on failure.
//
// StepCall is for generated parsers; not a stable API.
func (p *Parser) StepCall(r *Rule) (*valueimpl.Node, bool) {
	if !p.directCalls() {
		return p.Call(r, 0)
	}
	p.callUnit(r.Rec)
	start, rec := p.Pos, len(p.Recovered)
	v, ok := p.invoke(r, 0)
	if !ok {
		p.Pos = start
		p.Recovered = p.Recovered[:rec]
	}
	return v, ok
}

// leftSeed is the answer of the left call of the leader r at binding level 0 at the start of the
// body of one of its step rules. Where the last growth in progress is the growth of r at the
// position, at level 0 and outside a lookahead of the missing-token mode, and no other growth of its
// cycle is in progress at the position, Call would find that growth (ctxEnter) and answer from its
// current result: one unit, checked, the key of r, the read of the result, and the result's end,
// errors and value. A leader with direct calls reads no variables, so its key holds none. leftSeed
// makes the events up to the read and returns the result; it reports false, making none, where the
// conditions do not hold or the parse takes no direct calls.
func (p *Parser) leftSeed(r *Rule) (*ctxResult, bool) {
	n := len(p.gamma)
	if n == 0 || !p.directCalls() {
		return nil, false
	}
	g := &p.gamma[n-1]
	if g.rule != int32(r.Id) || g.at() != p.Pos || g.min != 0 || g.ms || n > 1 && p.gamma[n-2].at() == p.Pos && p.gamma[n-2].cycle == g.cycle {
		return nil, false
	}
	p.callUnit(r.Rec)
	p.KeyUnits(r)
	p.noteSeedRead(n - 1)
	return p.seedAt(n - 1), true
}

// LeftAnswer is the left call of the leader r at binding level 0 at the start of the body of one of
// its step rules: the answer of leftSeed where it applies, and Call otherwise.
//
// LeftAnswer is for generated parsers; not a stable API.
func (p *Parser) LeftAnswer(r *Rule) (*valueimpl.Node, bool) {
	seed, direct := p.leftSeed(r)
	if !direct {
		return p.Call(r, 0)
	}
	if !seed.ok {
		return nil, false
	}
	p.Pos = seed.end
	p.RecAdd(seed.errs)
	return seed.node, true
}

// LeftAnswer is Parser.LeftAnswer for the typed library.
//
// LeftAnswer is for generated parsers; not a stable API.
func (p *TParser) LeftAnswer(r *TRule) (any, bool) {
	seed, direct := p.leftSeed(r.Rule)
	if !direct {
		return p.Call(r, 0)
	}
	if !seed.ok {
		return nil, false
	}
	p.Pos = seed.end
	p.RecAdd(seed.errs)
	return seed.val, true
}

// Activation is an evaluation of the body of a rule that a framed growth-loop function makes in place
// of a call (OpenRule): the capture frame of the rule, the frame that was current before it, and the
// heights of the capture trail and of the frame stack where it began.
//
// Activation is for generated parsers; not a stable API.
type Activation struct {
	frame, prev *CaptureFrame
	trail       int
	frames      FrameMark
}

// OpenRule begins an evaluation of the body of r in place, as invoke begins one: it takes a frame of
// r's scope and makes it the current one. The growth loops, which make the evaluations, keep the nesting
// level themselves and run no body that binds a variable or cuts outside its own backtracking points,
// so the environment and the cut flag are the caller's throughout.
//
// OpenRule is for generated parsers; not a stable API.
func (p *Parser) OpenRule(r *Rule) Activation {
	a := Activation{prev: p.Frame, trail: len(p.Trail), frames: p.FrameTop()}
	a.frame = p.OpenFrame(len(r.Scope), r.FreshFrame)
	p.Frame = a.frame
	return a
}

// FinishRule ends the evaluation a of the body of r, which matched v from start to the position, and
// returns the value of r, as invoke ends one (Finish).
//
// FinishRule is for generated parsers; not a stable API.
func (p *Parser) FinishRule(r *Rule, a Activation, v *valueimpl.Node, start int) *valueimpl.Node {
	p.Frame = a.prev
	p.Trail = p.Trail[:a.trail]
	v = p.Finish(r, a.frame, v, start)
	p.RewindFrames(a.frames)
	return v
}

// DropRule ends the evaluation a of a rule's body without a value, as invoke ends one that failed. The
// position is the caller's to restore.
//
// DropRule is for generated parsers; not a stable API.
func (p *Parser) DropRule(a Activation) {
	p.Frame = a.prev
	p.Trail = p.Trail[:a.trail]
	p.RewindFrames(a.frames)
}
