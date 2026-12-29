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
		p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, rec)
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
