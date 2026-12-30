package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// rawValueEqual preserves the interface equality of memo keys and bindings.
// In particular, a typed nil pointer differs from a nil interface. Action
// ValueEqual has different nil semantics and must not be used for these keys.
func (p *Parser) rawValueEqual(l, r any) bool {
	if s, ok := l.(string); ok {
		t, ok := r.(string)
		return ok && s == t
	}
	return l == r
}

func (p *Parser) memoKeyEqual(l, r []any) bool {
	if len(l) != len(r) {
		return false
	}
	for i, v := range l {
		if !p.rawValueEqual(v, r[i]) {
			return false
		}
	}
	return true
}

// bindControlled is Bind under budget controls, which counts the memory of the levels+1 nodes that a
// rebind copies on the path to the slot. A binding is no event: it counts no compute unit.
func (p *Parser) bindControlled(slot int, val any) {
	if p.rawValueEqual(p.Env.Get(slot, p.envLevels), val) {
		return
	}
	// Saved environments are immutable; only publish a completed path.
	p.Env = p.Env.Set(slot, p.envLevels, p.binding(val))
	p.chargeValueBytes(int(uint64(p.envLevels+1) * envNodeBytes))
}

// memoGet looks up the entry for k, or none. The lookup charges nothing: the call paid for the lookup of
// its key (ChargeKey), and the walk of the chain at the position costs at most a constant plus the size of
// the key (memoTable.get). It drops the entries that lag behind too many edits before it compares anything
// with them, which bounds the entries of earlier texts that a Document retains.
func (p *Parser) memoGet(k MemoKey) memoHit[*valueimpl.Node] {
	if k.Pos < p.CommitPoint {
		if e, table := p.memoBelow(k); !table {
			return e
		}
	}
	return p.Memo.get(k.Pos, k.key(), p.Gen)
}

// hashMemoKey hashes the key of a record of a skip run for the index of its records. Hashing is
// no event: the walk counts the key of the site (walkKeyUnits).
func (p *Parser) hashMemoKey(rule, min int32, silent bool, env []any) uint64 {
	h, _ := memoKeyHash(rule, min, silent, env)
	return h
}

// memoPut stores the new entry e for k, unless the join with the entry stored there keeps that entry
// (joinStored), and returns the entry it keeps. The store charges nothing: it follows the evaluation of a
// body that counted, and its walk of the chain at the position costs what that of memoGet does. Growing
// the table charges nothing either: it takes slots for positions of counted calls, up to those of the
// whole input, and once.
func (p *Parser) memoPut(k MemoKey, e memoHit[*valueimpl.Node]) memoHit[*valueimpl.Node] {
	if k.Pos < p.CommitPoint {
		if x, table := p.memoPutBelow(k, e); !table {
			return x
		}
	}
	p.noteStored(k.Pos)
	return p.Memo.put(e, k.key(), p.Gen, p.memoPositions(), p.joinStored)
}

// ChargeKey counts the key of a call of r, a rule that a parse from scratch memoizes, a sized event
// (budget.chargeKey): one unit for each variable r reads and one for each byte of each string value
// among them, whether or not the call looks the key up.
func (p *Parser) ChargeKey(r *Rule) {
	if len(r.VarSlots) == 0 || !BudgetControlsEnabled || p.Control == nil {
		return
	}
	n := uint64(len(r.VarSlots))
	for _, slot := range r.VarSlots {
		if slot < 0 {
			continue
		}
		if s, ok := p.Env.Get(slot, p.envLevels).(string); ok {
			n += uint64(len(s))
		}
	}
	p.SpendN(n)
}

// pendingEditLimit is the number of edits that a memo entry may lag behind when a lookup finds it
// (exec.PendingEditLimit, which the generated parsers use).
const pendingEditLimit = 128
