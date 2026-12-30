package state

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

// identEqual compares two key values for a lookup of a rule that only a Document parse memoizes
// (memoBindings): two strings are equal if the same assignment bound them, the stamps of the
// assignments being equal, which costs a constant, or if no assignment bound either and they are equal,
// as the initial values of a variable are, which the grammar bounds. A string that another assignment
// bound, even an equal one, is a miss, and a miss is sound, since the rule is then evaluated and that
// work counts.
func (p *Parser) identEqual(l, r any) bool {
	switch l := l.(type) {
	case assigned:
		m, ok := r.(assigned)
		return ok && l.stamp == m.stamp
	case string:
		m, ok := r.(string)
		return ok && l == m
	}
	return l == r
}

// memoKeyIdentical is keysEqual under identEqual.
func (p *Parser) memoKeyIdentical(l, r []any) bool {
	if len(l) != len(r) {
		return false
	}
	for i, v := range l {
		if !p.identEqual(v, r[i]) {
			return false
		}
	}
	return true
}

// keyMatches compares a memo key under the lookup that ident selects. The comparison charges nothing:
// the call paid for the lookup of its key (ChargeKey), which the size of the key bounds. A lookup of a
// rule that only a Document memoizes compares the assignments of strings (identEqual), which costs a
// constant per variable.
func (p *Parser) keyMatches(l, r []any, ident bool) bool {
	if ident {
		return p.memoKeyIdentical(l, r)
	}
	return keysEqual(l, r)
}

// keysEqual reports whether two memo keys are equal under the interface equality of rawValueEqual,
// without charges.
func keysEqual(l, r []any) bool {
	if len(l) != len(r) {
		return false
	}
	for i, v := range l {
		if s, ok := v.(string); ok {
			if t, ok := r[i].(string); !ok || s != t {
				return false
			}
		} else if v != r[i] {
			return false
		}
	}
	return true
}

// current reports whether e was stored or answered a lookup in this parse: in a Document, an entry that
// an earlier parse stored and this one has not touched is not.
func (p *Parser) current(e *MemoEntry) bool {
	return e.Seen() == p.Gen
}

// lagged reports whether a lookup treats e as a miss because it lags behind more than PendingEditLimit
// edits (AdvanceEntry).
func (p *Parser) lagged(e *MemoEntry) bool {
	return !e.Growing && p.Gen-e.Vgen() > PendingEditLimit
}

// outOfReach reports whether no lookup of this parse or of a later one finds an entry under the key: it
// holds the value of an assignment of an earlier parse (assigned), whose stamp the counter of the table
// had passed when this parse started (Parser.Reach), before its first pass: an assignment of the strict
// pass is in reach of the recovery pass, which may resume with it. A parse starts with the initial values of
// the variables and stamps every assignment anew, so no variable holds the value of an earlier parse again. An initial value is
// a plain string, which keeps no entry out of reach.
func (p *Parser) outOfReach(key []any) bool {
	if p.Reach == 0 {
		return false
	}
	for _, v := range key {
		if a, ok := v.(assigned); ok && a.stamp <= p.Reach {
			return true
		}
	}
	return false
}

// unlinkStale removes from a chain of the table t, starting at the link, the stale entries among the
// next limit entries that are not stale, or among all of them if limit is negative, and reports where the
// walk ends: the link before the first entry it did not visit. An entry is stale if it lags behind
// (lagged) or is out of reach (outOfReach). When a recovery pass reads the strict memo (strict), only an
// entry that lags is. Removing an entry charges nothing, as the walk does not (memo.lookup): each entry is
// removed once, after the counted call that stored it. No index holds an entry that it removes
// (memoChainIndex). A Document drops such entries where a walk meets them, so the entries of earlier
// texts and parses that it retains, and the work of a walk that compares them, stay bounded.
func (p *Parser) unlinkStale(t *MemoTable, link **MemoEntry, limit int, strict bool) **MemoEntry {
	for kept := 0; *link != nil && kept != limit; {
		e := *link
		if !p.lagged(e) && (strict || !p.outOfReach(e.EnvKey())) {
			link, kept = &e.Next, kept+1
			continue
		}
		*link = e.Next
		t.Retire(e)
	}
	return link
}

// memoChainIndex returns the index of the chain at pos of the table t that starts at head, for a walk
// that passed the first memoScan entries and stopped at link, or nil if no entry stands behind them. The
// walk that builds the index removes the stale entries of the rest of the chain first (unlinkStale), so
// that the index holds none. An index belongs to one parse (MemoTable.DropIndexes), during which no entry
// becomes stale: while the position has one, nothing is left to remove.
func (p *Parser) memoChainIndex(t *MemoTable, pos int, head *MemoEntry, link **MemoEntry, strict bool) memoIndex[MemoEntry] {
	if *link == nil {
		return nil
	}
	if ix := t.Index[pos]; ix != nil {
		return ix
	}
	if p.unlinkStale(t, link, -1, strict); *link == nil {
		return nil
	}
	return t.indexAt(pos, head)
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

// walksMemo reports whether the memo lookups and stores take the walk that drops the stale entries
// (unlinkStale): a parse under budget controls, and any parse of a Document. The bound on the
// history a Document retains does not depend on a limit, so a Document without controls, in the
// reference build or under an unlimited compute budget, keeps and retires the same entries.
func (p *Parser) walksMemo() bool { return BudgetControlsEnabled && p.Control != nil || p.MemoAll }

// MemoGet looks up the entry for k. The lookup charges nothing: the call paid for the lookup of its key
// (ChargeKey). The walk of the chain at the position compares at most memoScan entries and then probes the
// index of the position, so it costs at most a constant plus the size of the key, and building the index
// hashes entries that counted calls stored. The walk drops the stale entries (unlinkStale) before it
// compares anything with them.
func (p *Parser) MemoGet(k MemoKey) (*MemoEntry, bool) {
	if k.Pos < p.CommitPoint {
		if e, found, table := p.memoBelow(k); !table {
			return e, found
		}
	}
	return p.memoGetIn(p.Memo, k, false)
}

// memoGetIn is MemoGet in the table t, at a position that no commit point has passed. A read of
// the strict memo by a recovery pass (strict) changes no entry: it stamps none as seen. In a
// Document (MemoAll) it also compares at most memoScan entries that do not lag and then misses,
// using and building no index (spec/runtime/documents.md#recovery). Like any lookup it may unlink
// the lagging entries that it passes, which no lookup finds.
func (p *Parser) memoGetIn(t *MemoTable, k MemoKey, strict bool) (*MemoEntry, bool) {
	if strict && p.tune.DocPassMut == DocPassStrictReadWrites {
		strict = false
	}
	if !p.walksMemo() {
		return t.Get(k)
	}
	ident := k.DocOnly // see MemoKey.DocOnly
	if p.MemoAll {
		defer p.FreeEnd(p.FreeBegin(true))
	}
	head := t.at(k.Pos - t.Base)
	if head == nil || *head == nil {
		return nil, false
	}
	link := p.unlinkStale(t, head, memoScan, strict)
	for e := *head; e != nil && e != *link; e = e.Next {
		if e.Rule == int32(k.Rule) && e.Min == int32(k.Min) && e.missingSilent == k.MissingSilent && p.keyMatches(e.EnvKey(), k.Env, ident) {
			if !strict || p.tune.DocPassMut == DocPassStrictStamps {
				e.setSeen(t, p.Gen)
			}
			return e, true
		}
	}
	if strict && (p.MemoAll && p.tune.DocPassMut != DocPassStrictIndex || p.tune.ShareMut == ShareScanBound) {
		if *head == nil && p.tune.DocPassMut != DocPassSlotStays {
			t.dropSlot(k.Pos - t.Base)
		}
		return nil, false
	}
	ix := p.memoChainIndex(t, k.Pos, *head, link, strict)
	if ix == nil {
		if *head == nil && p.tune.DocPassMut != DocPassSlotStays {
			t.dropSlot(k.Pos - t.Base)
		}
		return nil, false
	}
	h, _ := memoKeyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
	_, x := ix.probe(h, func(x *MemoEntry) bool {
		return x.Rule == int32(k.Rule) && x.Min == int32(k.Min) && x.missingSilent == k.MissingSilent && p.keyMatches(x.EnvKey(), k.Env, ident)
	})
	if x != nil && !strict {
		x.setSeen(t, p.Gen)
	}
	return x, x != nil
}

// hashMemoKey hashes the key of a record of a skip run for the index of its records. Hashing is
// no event: the walk counts the key of the site (walkKeyUnits).
func (p *Parser) hashMemoKey(rule, min int32, silent bool, env []any) uint64 {
	h, _ := memoKeyHash(rule, min, silent, env)
	return h
}

// MemoPut stores e for k, unless the join with the entry stored there keeps that entry (joinStored),
// and returns the entry it keeps. The store charges nothing: it follows the evaluation of a body that
// counted, and its walk of the chain at the position costs what MemoGet's walk does. Growing the table
// charges nothing either.
func (p *Parser) MemoPut(k MemoKey, e *MemoEntry) *MemoEntry {
	if k.Pos < p.CommitPoint {
		if x, table := p.memoPutBelow(k, e); !table {
			return x
		}
	}
	if !p.walksMemo() {
		return p.Memo.put(k, e, p)
	}
	p.noteStored(k.Pos)
	ident := k.DocOnly
	if p.MemoAll {
		defer p.FreeEnd(p.FreeBegin(true))
	}
	t := p.Memo
	i := k.Pos - t.Base
	if i < 0 {
		return e
	}
	// Taking slots charges no unit: the table takes them for positions of counted calls, up to those of
	// the whole input, and once.
	var head **MemoEntry
	if p.tune.DocPassMut != DocPassStoreUnmarked {
		head = t.held(i)
	} else {
		head = t.at(i)
	}
	if head == nil {
		head = t.need(i, p.memoPositions())
	}
	link := head
	var replaced *MemoEntry
	same := func(x *MemoEntry) bool {
		return x.Rule == int32(k.Rule) && x.Min == int32(k.Min) && x.missingSilent == k.MissingSilent && p.keyMatches(x.EnvKey(), k.Env, ident)
	}
	end := p.unlinkStale(t, link, memoScan, false)
	for x := *link; x != nil && link != end; link, x = &x.Next, x.Next {
		if same(x) {
			replaced = x
			break
		}
	}
	var ixSlot uint64
	var ix memoIndex[MemoEntry]
	if replaced == nil {
		// Past the first entries of a long chain, the index finds the entry to replace.
		ix = p.memoChainIndex(t, k.Pos, *head, link, false)
	}
	if ix != nil {
		h, _ := memoKeyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
		ixSlot, replaced = ix.probe(h, same)
		if replaced != nil {
			// Walk to the link of the entry.
			link = head
			for *link != replaced {
				link = &(*link).Next
			}
		}
	}
	if replaced != nil && ix == nil {
		// The entry replaced among the first of a long chain is indexed too.
		if ix = t.Index[k.Pos]; ix != nil {
			h, _ := memoKeyHash(replaced.Rule, replaced.Min, replaced.missingSilent, replaced.EnvKey())
			ixSlot, _ = ix.probe(h, func(y *MemoEntry) bool { return y == replaced })
		}
	}
	if replaced != nil && p.joinStored(replaced, e) == replaced {
		return replaced
	}
	// No checkpoint may separate the link swap from retiring its old entry.
	// In particular, do not publish a partially copied key.
	e.Rule, e.Min = int32(k.Rule), int32(k.Min)
	e.SetEnvKey(k.Env)
	e.setSeen(t, p.Gen)
	e.missingSilent = k.MissingSilent
	if ix != nil {
		n := len(ix)
		ix[ixSlot] = e
		t.IndexBytes += uint64(len(ix)-n) * memoIndexEntryBytes
	}
	if replaced != nil {
		e.Next = replaced.Next
		*link = e
		if replaced != e {
			t.Retire(replaced)
		}
		return e
	}
	e.Next = *head
	*head = e
	return e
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

// PendingEditLimit is the number of edits that a memo entry may lag behind when a lookup finds it
// (exec.PendingEditLimit, which the generated parsers use).
const PendingEditLimit = 128
