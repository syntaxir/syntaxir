package state

import "syntaxir.dev/sxir/pkg/runtime/value"

// Prototype of design record 083 Mechanism B for timing only.

type bproto struct {
	hold              bool
	held              *MemoEntry
	heldRule, heldPos int
	lastHit, lastPut  *MemoEntry
}

// HoldCall is Call of the memoized rule r at level 0 that holds the entry it reads or stores.
func (p *Parser) HoldCall(r *Rule) (*value.Node, bool) {
	if !p.MemoAll && p.Tr == nil && p.Missing == nil && !p.countsMemory() {
		p.hold = true
	}
	return p.Call(r, 0)
}

// HeldCall is Call of the memoized rule r at level 0, answered from the held entry when it is the
// entry of r at the position: the events of Call's memo hit.
func (p *Parser) HeldCall(r *Rule) (*value.Node, bool) {
	e := p.held
	p.held = nil
	if e == nil || p.heldRule != r.ID || p.heldPos != p.Pos || p.MemoAll || p.Tr != nil || p.Missing != nil || p.countsMemory() ||
		e.Vgen != p.Gen || e.silent && p.Silent == 0 || e.shifted || r.Cycle != 0 || len(r.Vars) > 0 {
		return p.Call(r, 0)
	}
	start := p.Pos
	p.Spend()
	p.CheckUnits()
	p.ChargeKey(r)
	p.FirstCall(r)
	e.Seen = p.Gen
	p.touch(e.Examined)
	if e.From < e.Pos {
		p.lw = Min2(p.lw, start+-1)
	}
	p.Stats.Reused++
	p.MergeExpected(e.Far, e.Expected)
	if !e.Ok {
		return nil, false
	}
	p.Pos = e.End
	p.recAdd(e.Errs)
	return e.Node, true
}
