//go:build sxir_reference_no_carry

package state

import (
	"fmt"
	"sync/atomic"
)

// CarryShadow makes the carries of the Operators Rule a check instead of a saving. The reference
// build never takes a carry nor a recorded failure of a right operand. Where the ordinary build
// takes one, it opens a region and evaluates instead: the skip and the operator parts for a carry,
// the right operand for a recorded failure. When the region ends, it checks that the evaluation
// settled what the carry holds (the same operator part and range, cut and cut failure, recovered
// errors and inserted tokens, the same binding or none; the failure again), leaves the carry as the
// ordinary build leaves it, and gives back the units of the outermost region, so that the parse
// counts the units of the carry-on parse and CarryShadowRepeated counts the units that the carry
// saves. The compute limit is lifted in the outermost region: the units it gives back are not the
// parse's.
const CarryShadow = true

// carryRegion is an evaluation in place of a carry (fail unset) or of a recorded failure (fail set),
// opened at the depth depth with the carry carry. The outermost region keeps the counter, the
// Document units and the compute limit of the control when it opened.
type carryRegion struct {
	fail       bool
	depth, pos int
	carry      OperatorsRuleCarry
	cutFailed  bool
	used, doc  uint64
	limit      uint64
	control    *BudgetControl
}

type carryShadow struct{ regions []carryRegion }

var carryRepeated atomic.Uint64

// CarryShadowRepeated returns the units that the reference build has evaluated again in place of a
// carry or a recorded failure, over all its parses: those of the outermost regions.
func CarryShadowRepeated() uint64 { return carryRepeated.Load() }

// sameCarry reports whether the carries a and b are the same carry.
func sameCarry(a, b *OperatorsRuleCarry) bool {
	return a.valid == b.valid && a.Pos == b.Pos && a.Depth == b.Depth && a.Newest == b.Newest && a.Env == b.Env &&
		a.CutFailed == b.CutFailed && a.FailOp == b.FailOp && a.FailMin == b.FailMin &&
		a.A.Op == b.A.Op && a.A.Start == b.A.Start && a.A.End == b.A.End && a.A.Frame == b.A.Frame && a.A.V == b.A.V
}

func (p *Parser) shadowFatal(format string, args ...any) {
	panic(fmt.Sprintf("sxir_reference_no_carry: "+format, args...))
}

// shadowCheck checks that no region of a recorded failure is open at the current depth or an
// enclosing one: the right operand that it evaluated has returned, so it matched, which the failure
// that the carry records says it does not.
func (p *Parser) shadowCheck() {
	rs := p.shadow.regions
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].fail && rs[i].depth >= p.Depth {
			p.shadowFatal("the right operand at %d, whose failure the carry records, matched", rs[i].pos)
		}
	}
}

func (p *Parser) shadowOpen(fail bool) {
	p.shadowCheck()
	r := carryRegion{fail: fail, depth: p.Depth, pos: p.Pos, carry: p.carry, cutFailed: p.carry.CutFailed}
	if len(p.shadow.regions) == 0 && BudgetControlsEnabled && p.Control != nil {
		c := p.Control
		r.control, r.used, r.doc, r.limit = c, c.Used, c.Doc, c.Limits.Compute
		if !c.freeing {
			c.Limits.Compute = 0
		}
	}
	p.shadow.regions = append(p.shadow.regions, r)
}

func (p *Parser) shadowClose() {
	n := len(p.shadow.regions) - 1
	r := p.shadow.regions[n]
	p.shadow.regions = p.shadow.regions[:n]
	if c := r.control; c != nil {
		carryRepeated.Add(c.Used - r.used)
		c.Used, c.Doc, c.Limits.Compute = r.used, r.doc, r.limit
	}
}

// shadowTake opens the region of an iteration that takes the carry.
func (p *Parser) shadowTake() { p.shadowOpen(false) }

// shadowFailed opens the region of a right operand whose failure the carry records. The operator
// of a recorded failure passed no cut (Operator Carries proof, Theorem: Carries Keep the Outcome):
// the failure of a right operand after a cut fails every level up to where the carry is restored,
// cleared or dropped, so no level takes it, and the composition checks no cut there.
func (p *Parser) shadowFailed() {
	if p.carry.A.Cut {
		p.shadowFatal("at %d a level took the recorded failure of a right operand whose operator passed a cut", p.carry.Pos)
	}
	p.shadowOpen(true)
}

// shadowKeep ends the region of the iteration that began at m if one is open, checks that a is the
// outcome that the carry holds, and reports true: the carry stays as the ordinary build leaves it
// when it takes the carry. It reports false for an iteration that has no region.
func (p *Parser) shadowKeep(m Mark, a OperatorsRuleAttempt) bool {
	rs := p.shadow.regions
	if len(rs) == 0 {
		return false
	}
	r := &rs[len(rs)-1]
	if r.fail || r.depth != p.Depth || r.pos != m.Pos || !sameCarry(&r.carry, &p.carry) {
		return false
	}
	c := &r.carry.A
	switch {
	case a.Op != c.Op || a.Start != c.Start || a.End != c.End || a.Cut != c.Cut:
		p.shadowFatal("at %d the operator parts settled %v [%d, %d) cut %v, the carry holds %v [%d, %d) cut %v",
			m.Pos, opName(a.Op), a.Start, a.End, a.Cut, opName(c.Op), c.Start, c.End, c.Cut)
	case p.cutFailed != r.cutFailed:
		p.shadowFatal("at %d the operator parts settled the cut failure %v, the carry holds %v", m.Pos, p.cutFailed, r.cutFailed)
	case a.Errs.None() != c.Errs.None() || len(a.missing) != len(c.missing):
		p.shadowFatal("at %d the operator parts recovered other errors or inserted other tokens than the carry holds", m.Pos)
	case (a.Env == m.Env) != (c.Env == r.carry.Env):
		p.shadowFatal("at %d the operator parts bound variables differently from the carry", m.Pos)
	case (a.V == nil) != (c.V == nil):
		p.shadowFatal("at %d the operator parts built a value differently from the carry", m.Pos)
	}
	p.shadowClose()
	return true
}

// shadowRecord ends the region of the right operand whose failure the carry records, when the
// failure recorded is that one.
func (p *Parser) shadowRecord() {
	rs := p.shadow.regions
	if len(rs) == 0 {
		return
	}
	r := &rs[len(rs)-1]
	if !r.fail || r.depth != p.Depth || !sameCarry(&r.carry, &p.carry) {
		return
	}
	p.shadowClose()
}

func opName(op *OperatorsRuleOp) string {
	if op == nil {
		return "no part"
	}
	return fmt.Sprintf("%s part %d", op.Kind, op.Id)
}
