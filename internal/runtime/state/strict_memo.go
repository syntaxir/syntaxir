package state

// The entries that a recovery pass shares with the strict pass before it
// (spec/proofs/strict-first.md, (D3) and (D8)). A rule is pass-independent (program.Rule.PassIndependent)
// when it reaches, through calls, the calls of skips included, no #recover whose expression can fail
// and, when the recovery pass inserts, no #missing literal: the two passes give its calls the same
// outcomes and examined ranges (Lemma 2 of that proof), so an entry that the strict pass stored for
// it answers the recovery pass too. The recovery pass reads such entries from the strict pass's
// memo (Parser.StrictMemo) and stores every result it computes in its own memo, so the strict memo
// holds the results of strict passes only. Results kept in a context (CallBegin's context lookups)
// never enter a table, so none passes from one pass to the other.

// MemoLookup looks up the entry of the call of rule r with the key k (memo.lookup): the entry stored
// under k in the memo of the parse, with the Document edits it does not account for yet applied
// (AdvanceEntry), or, when there is none or it is no longer valid and r is pass-independent
// (Rule.StrictID), the entry stored in the strict memo (StrictMemo) under k with the ID of the rule
// in the strict program (strictGet, which below the commit point of a reader parse reads the
// anchor of the position), with the edits applied to a copy (strictAdvanced); an entry that is no
// longer valid is a miss. A read of the strict memo changes nothing in it, so that the strict pass
// of a later parse finds what it would find with recovery off: it stores no result there, stamps
// no entry as seen and leaves each entry's positions, lag and value shift as the strict pass left
// them. It may unlink the entries that lag behind, which no lookup finds, and in a Document it
// compares at most memoScan entries that do not lag and uses no index (memoGetIn).
func (p *Parser) MemoLookup(r *Rule, k MemoKey) (*MemoEntry, bool) {
	if p.EvalStreamTop && r == p.Top && r.Stream && (!r.Rec || p.Depth == 0) && p.tune.DocPassMut != DocPassStreamTopHit {
		// The top call of a start rule with #stream reuses a success that reaches the end of the
		// input, which the parse of the whole input needs, and evaluates its body otherwise, for the
		// checkpoint of the recovery pass (EvalStreamTop).
		if e, found := p.MemoGet(k); found && p.advanced(p.Memo, e) && e.Ok && (int(e.End) == p.Loaded() || p.tune.DocPassMut == DocPassStreamTopShort) {
			return e, true
		}
		return nil, false
	}
	e, found := p.MemoGet(k)
	if found && p.advanced(p.Memo, e) {
		return e, true
	}
	if p.StrictMemo == nil || r.StrictID < 0 {
		return e, false
	}
	k.Rule = r.StrictID
	if p.tune.PassMut == PassStrictOwnID {
		k.Rule = r.ID
	}
	if s, found := p.strictGet(k); found {
		if c, ok := p.strictAdvanced(s); ok {
			return c, true
		}
	}
	return e, false // a miss never hands out an entry of the strict memo
}

// StrictHit reports whether the call of rule r at binding level min at the position finds a result
// in the strict memo (rule.strictHit): in a recovery pass that defers memoization (DeferMemo), for a
// pass-independent rule outside a growing left recursion, a valid entry under the key of the call
// that CallBegin reuses. The engine's call asks it after FirstCall has recorded the call and deferred
// it, and then skips the deferral, whose first calls would otherwise never reach the strict memo, and
// the call is a memo hit; a miss defers as before. CallBegin looks the entry up again (MemoLookup),
// which finds it the same way. It stores nothing and charges nothing.
func (p *Parser) StrictHit(r *Rule, min int) bool {
	if p.StrictMemo == nil || r.StrictID < 0 || !p.DeferMemo || r.Cycle != 0 && len(p.gamma) != 0 {
		return false
	}
	k := MemoKey{Rule: r.StrictID, Pos: p.Pos, Min: min, DocOnly: p.docOnlyMemo(r)}
	if p.tune.PassMut == PassStrictOwnID {
		k.Rule = r.ID
	}
	if len(r.Vars) > 0 {
		k.Env = p.memoEnv(r)
	}
	e, found := p.strictGet(k)
	if !found {
		return false
	}
	e, found = p.strictAdvanced(e)
	return found && (!e.silent || p.Silent > 0)
}

// strictAdvanced returns the entry s of the strict memo with the Document edits that it does not
// account for yet applied, and reports whether it is still valid. An entry that accounts for every
// edit and holds no shift to place is returned itself, as the caller then changes nothing in it.
// Any other is copied first and the edits are applied to the copy, which the caller may place under
// its shift (shiftResult): the strict entry keeps the positions, lag and shift that the strict pass
// left, and each read applies the edits again. The copy shares the entry's value and rare part,
// which neither changes.
func (p *Parser) strictAdvanced(s *MemoEntry) (*MemoEntry, bool) {
	if m := p.tune.DocPassMut; m == DocPassStrictReadWrites || m == DocPassStrictAdvances {
		return s, p.advanced(p.StrictMemo, s)
	}
	if s.Vgen() == p.Gen && s.shift() == 0 {
		return s, true
	}
	c := *s
	c.Next = nil
	c.x = new(memoExt)
	if s.x != nil {
		*c.x = *s.x
	}
	if c.Vgen() != p.Gen && !p.AdvanceEntry(&c, p.Edits[:p.Gen]) {
		return &c, false
	}
	if f := p.tune.StrictRead; f != nil {
		f(&c)
	}
	return &c, true
}

// seenFirst records a call of the rule with the seen index s at pos and reports whether its
// memoization is deferred (seen.first), in the record of the parse's memo (MemoTable.first). Under
// the mutant ShareStrictHit it reads the strict memo first (strictHitMutant).
func (p *Parser) seenFirst(s, pos int) bool {
	if p.strictHitRules != nil {
		return p.strictHitMutant(s, pos)
	}
	return p.Memo.first(pos, s)
}

// SetStrictHitRules gives the recovery pass the rules of its program by seen index (Rule.Seen),
// which only the mutant ShareStrictHit reads.
func (p *Parser) SetStrictHitRules(rules []*Rule) {
	seen := []*Rule{}
	for _, r := range rules {
		if r == nil || r.Seen < 0 {
			continue
		}
		if r.Seen >= len(seen) {
			seen = append(seen, make([]*Rule, r.Seen+1-len(seen))...)
		}
		seen[r.Seen] = r
	}
	p.strictHitRules = seen
}

// strictHitMutant is seenFirst under the mutant ShareStrictHit: a call of the rule with the seen
// index s whose result the strict memo holds at binding level 0 (the level of every call of the case
// that catches the mutant) is not deferred and not recorded as a call, as when the call protocol
// asked rule.strictHit before firstCall; any other call is recorded as in any parse.
func (p *Parser) strictHitMutant(s, pos int) bool {
	r := p.strictHitRules[s]
	if r == nil || r.StrictID < 0 || r.Cycle != 0 && len(p.gamma) != 0 {
		return p.Memo.first(pos, s)
	}
	k := MemoKey{Rule: r.StrictID, Pos: pos, DocOnly: p.docOnlyMemo(r)}
	if len(r.Vars) > 0 {
		k.Env = p.memoEnv(r)
	}
	if e, found := p.strictGet(k); !found || !p.advanced(p.StrictMemo, e) || e.silent && p.Silent == 0 {
		return p.Memo.first(pos, s)
	}
	return false
}

// advanced applies to the entry e of the table t the Document edits that it does not account for
// yet and reports whether it is still valid.
func (p *Parser) advanced(t *MemoTable, e *MemoEntry) bool {
	return e.Vgen() == p.Gen || p.AdvanceEntry(e.withExt(t), p.Edits[:p.Gen])
}

// LinkStrict sets the StrictID of each rule of rules, the rules by ID of the program of a recovery
// pass that inserts missing tokens or not as inserts says, to the ID of the rule of strict, the rules
// of its strict program by ID, with the same name and Novalue, when both are pass-independent in
// that pass, and to -1 otherwise. The Missing and Recovers facts of the rules of
// every backend are exact: a VM program takes them from the marks of its module, which a loader
// checks.
func LinkStrict(rules, strict []*Rule, inserts bool) {
	type key struct {
		name    string
		novalue bool
	}
	ids := map[key]int{}
	for _, s := range strict {
		if s != nil && s.PassIndependent(inserts) {
			ids[key{s.Name, s.Novalue}] = s.ID
		}
	}
	for _, r := range rules {
		if r == nil {
			continue
		}
		r.StrictID = -1
		if id, ok := ids[key{r.Name, r.Novalue}]; ok && r.PassIndependent(inserts) {
			r.StrictID = id
		}
	}
}
