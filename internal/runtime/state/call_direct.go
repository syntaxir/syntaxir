package state

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// Direct calls of a direct left recursion (design record 083, Mechanism C). A step rule of a leader
// L (core.Policy.Step) is called only from L's body, and its body begins with the left call of L.
// The call sites of the inlined family (Family), which no traced parse and no Document runs, call a
// step rule without the generic dispatch of Call and answer the left call from the growth of L in
// progress at the position, without looking it up. Each makes the events of the call it replaces,
// in the same order. In a parse that inserts tokens, each is Call.

// StepCall calls the step rule r from the body of its leader at binding level 0, as Call calls a
// rule that is neither memoized nor a leader in a parse from scratch: one unit, then the body,
// restoring the position and the recovered errors on failure.
func (p *Parser) StepCall(r *Rule) (*valueimpl.Node, bool) {
	if p.Missing != nil {
		return p.Call(r, 0)
	}
	p.Spend()
	p.CheckUnits()
	if len(r.Scope.Names) == 0 {
		return p.InvokePlain(r, 0)
	}
	start, rec := p.Pos, len(p.Recovered)
	v, ok := p.invoke(r, 0)
	if !ok {
		p.Pos = start
		p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, rec)
	}
	return v, ok
}

// LeftAnswer is the left call of the leader r at binding level 0 at the start of the body of one of
// its step rules: the answer of LeftAnswerDirect where it applies, and Call otherwise.
func (p *Parser) LeftAnswer(r *Rule) (*valueimpl.Node, bool) {
	if v, ok, answered := p.LeftAnswerDirect(r); answered {
		return v, ok
	}
	return p.Call(r, 0)
}

// LeftAnswerDirect answers the left call of the leader r at binding level 0 at the start of the body
// of one of its step rules, and reports whether it did. Where the last growth in progress is the
// growth of r at the position at level 0, and no other growth of its cycle is in progress at the
// position, Call would find that growth (ctxEnter) and answer from its current result: one unit, the
// key of r, the read of the result, its examined range, and its end, errors and value.
// LeftAnswerDirect makes those events without the lookup. Otherwise, and in a parse that inserts
// tokens, it makes none and reports false.
func (p *Parser) LeftAnswerDirect(r *Rule) (*valueimpl.Node, bool, bool) {
	n := len(p.gamma)
	if n == 0 || p.Missing != nil {
		return nil, false, false
	}
	g := &p.gamma[n-1]
	if g.key.Rule != r.ID || g.at() != p.Pos || g.key.Min != 0 || g.key.MissingSilent ||
		n > 1 && p.gamma[n-2].at() == p.Pos && p.gamma[n-2].cycle == g.cycle {
		return nil, false, false
	}
	p.Spend()
	p.CheckUnits()
	p.ChargeKey(r)
	start := p.Pos
	p.noteSeedRead(n - 1)
	seed := g.seed
	p.touch(int(seed.Examined))
	if int(seed.From) < start {
		p.lw = Min2(p.lw, start-1)
	}
	p.Stats.Reused++
	if !seed.Ok {
		return nil, false, true
	}
	p.Pos = int(seed.End)
	p.RecAdd(seed.Recs())
	return seed.Node, true, true
}
