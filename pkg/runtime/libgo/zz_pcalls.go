package libgo

import sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"

// Prototype of printed calls (record 085) for timing only.

// DirectCalls reports whether the parse may take printed calls: not a Document parse, not observed, no
// insertion.
func (p *Parser) DirectCalls() bool { return p.directCalls() }

// NodeCallMemo is the memoized part of Call of the rule r at level 0, after its unit, key and FirstCall.
func (p *Parser) NodeCallMemo(r *Rule) (*sxirvalue.Node, bool) {
	const min = 0
	var v *sxirvalue.Node
	var ok bool
	start := p.Pos
	env := p.memoEnv(r)
	var c ctxCallState
	var seed *ctxResult
	if r.Cycle != 0 && len(p.gamma) != 0 {
		seed = p.ctxEnter(&c, r, min)
	}
	if seed != nil {
		if !seed.ok {
			return nil, false
		}
		p.Pos = seed.end
		if p.inserting() {
			p.replayMissing(seed.ins, seed.errs, true)
		} else {
			p.recAdd(seed.errs)
		}
		return seed.node, true
	}
	e := p.memoGet(r.Id, start, min, env, (r.DocMemo && !r.Memo && !r.Leader && !p.insertsRule(r)))
	found := e != nil
	if found && e.vgen != p.gen && !p.advanceEntry(e, p.edits) {
		found = false
	}
	if found && c.memoAllows(e.present) && (!e.silent || p.Silent > 0) && !p.insertsRule(r) {
		p.MergeExpected(int(e.far), e.exps())
		if !e.ok {
			return nil, false
		}
		p.Pos = int(e.end)
		p.recAdd(e.recs())
		return e.node, true
	}
	if c.ctx {
		held := p.ctxLookup(&c, r.Id, min, env)
		if held != nil {
			p.MergeExpected(held.far, held.expected)
			if !held.ok {
				return nil, false
			}
			p.Pos = held.end
			if p.inserting() {
				p.replayMissing(held.ins, held.errs, true)
			} else {
				p.recAdd(held.errs)
			}
			return held.node, true
		}
	}
	rec := len(p.Recovered)
	p.ctxPush(&c)
	m := p.Isolate(start)
	if r.Leader {
		v, ok = p.grow(r, min)
	} else {
		{
			mm := p.MissingLen()
			v, ok = p.invoke(r, min)
			if !ok {
				p.Recovered = p.Recovered[:rec]
				p.ResetMissing(mm)
			}
		}
	}
	far, inner := p.Unisolate(m)
	kept := p.Keep(inner)
	store := p.ctxPop(&c)
	if store == storeMemo {
		if (len(p.Recovered) - rec) > 0 {
			p.Units += uint64(len(p.Recovered) - rec)
			if p.Units > p.UnitsCheck {
				p.PollUnits()
			}
		}
		entry := p.memo.alloc()
		*entry = memoEntry{node: v, ok: ok, end: int32(p.Pos), silent: p.Silent > 0, vgen: p.gen, ngen: p.gen}
		entry.setRecs(p.recSince(rec))
		entry = p.memoPut(r.Id, start, min, env, (r.DocMemo && !r.Memo && !r.Leader && !p.insertsRule(r)), entry)
		entry.present |= c.present
		if !(p.Silent > 0) || entry.silent {
			entry.far = int32(far)
			entry.setExps(kept)
		}
	} else if store == storeCtx {
		if (len(p.Recovered) - rec) > 0 {
			p.Units += uint64(len(p.Recovered) - rec)
			if p.Units > p.UnitsCheck {
				p.PollUnits()
			}
		}
		p.ctxKeep(&c, r.Id, start, min, env, &ctxResult{node: v, ok: ok, end: p.Pos, examined: p.examinedNow(), from: p.fromNow(), silent: p.Silent > 0, errs: p.recSince(rec), far: far, expected: kept})
	}
	p.ctxDone(&c)
	p.MergeExpected(far, inner)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

// NodeCallDirect is the evaluation of Call of the rule r at level 0 when its memoization is deferred.
func (p *Parser) NodeCallDirect(r *Rule) (*sxirvalue.Node, bool) {
	if len(r.Scope) == 0 {
		return p.invokePlainBody(r, 0)
	}
	start, rec := p.Pos, len(p.Recovered)
	mm := p.MissingLen()
	v, ok := p.invoke(r, 0)
	if !ok {
		p.Pos = start
		p.Recovered = p.Recovered[:rec]
		p.ResetMissing(mm)
	}
	return v, ok
}
