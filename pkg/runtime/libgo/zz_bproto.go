package libgo

import sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"

// Prototype of design record 083 Mechanism B for timing only: the memo entry of the leading call of
// m in P is held, and the second call of m in the choice is answered from it when its key matches.

type bproto struct {
	hold     bool
	held     *memoEntry
	heldRule int32
	heldPos  int32
}

type tbproto struct {
	thold     bool
	theld     *tmemoEntry
	theldRule int32
	theldPos  int32
}

// HoldCall is Call of the memoized rule r at level 0 that holds the entry it reads or stores.
func (p *Parser) HoldCall(r *Rule) (*sxirvalue.Node, bool) {
	if p.directCalls() && !p.memoryLimited {
		p.hold = true
	}
	return p.Call(r, 0)
}

// HeldCall is Call of the memoized rule r at level 0, answered from the held entry when it is the
// entry of r at the position: the events of Call's memo hit.
func (p *Parser) HeldCall(r *Rule) (*sxirvalue.Node, bool) {
	e := p.held
	p.held = nil
	if e == nil || p.heldRule != int32(r.Id) || int(p.heldPos) != p.Pos || !p.directCalls() || p.memoryLimited || e.vgen != p.gen || e.silent && p.Silent == 0 {
		return p.Call(r, 0)
	}
	p.callUnit(r.Rec)
	p.KeyUnits(r)
	p.FirstCall(r)
	p.MergeExpected(int(e.far), e.exps())
	if !e.ok {
		return nil, false
	}
	p.Pos = int(e.end)
	p.recAdd(e.recs())
	return e.node, true
}

// THold makes the next CallMemo hold its entry.
func (p *TParser) THold() {
	if p.directCalls() && !p.memoryLimited {
		p.thold = true
	}
}

// TDrop drops a hold that no CallMemo took.
func (p *TParser) TDrop() { p.thold = false }

// THeld answers the call of r at level 0 from the held entry when it is the entry of r at the
// position, making the events of the typed wrapper and CallMemo's memo hit; hit is false otherwise.
func (p *TParser) THeld(r *TRule) (v any, ok, hit bool) {
	e := p.theld
	p.theld = nil
	if e == nil || p.theldRule != int32(r.Id) || int(p.theldPos) != p.Pos || !p.directCalls() || p.memoryLimited || e.vgen != p.gen || e.silent && p.Silent == 0 {
		return nil, false, false
	}
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	p.FirstCall(r.Rule)
	p.MergeExpected(int(e.far), e.exps())
	if !e.ok {
		return nil, false, true
	}
	p.Pos = int(e.end)
	p.recAdd(e.recs())
	return e.val, true, true
}
