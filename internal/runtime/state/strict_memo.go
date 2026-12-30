package state

import (
	"fmt"
	"slices"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// What a recovery pass takes from the memo of the strict pass before it (Parser.StrictMemo;
// spec/runtime/parsing.md#pass-independent-rules). A rule is pass-independent
// (program.Rule.PassIndependent) when it reaches, through calls, the calls of skips included, no
// #recover whose expression can fail and, when the recovery pass inserts, no #missing literal: the
// two passes give its calls the same outcomes and examined ranges (spec/proofs/strict-first.md,
// Lemma 2), so an entry that the strict pass stored for it answers the recovery pass too.
//
// Answering from an entry hides what the evaluation would have left: the entries of the calls in it,
// their first calls and the records of its repetitions. So a batch parse or a stream takes only the
// entries of adoptable rules (program.Rule.AdoptableIn), whose evaluation leaves nothing but its own
// entry, and leaves its memo and its records as the pass that reads no strict entry does: where that
// pass would evaluate and store, it stores the strict result in its own memo (adoptStrict), and
// where that pass would evaluate a deferred call, it may take the result and store nothing
// (DeferredAnswer). Its units are then those of that pass less the units of the evaluations it
// replaced. The recovery pass of a Document answers the calls of every pass-independent rule and
// stores nothing for them, and is not compared with a pass that reads no strict entry.
//
// The strict memo holds the results of strict passes only: the recovery pass stores in its own memo.
// Results kept in a context (CallBegin's context lookups) never enter a table, so none passes from
// one pass to the other.

// The uses that a recovery pass makes of a rule's strict entries (Rule.strictUse, LinkStrict).
const (
	// useAdopt is that of an adoptable rule, and useAnswer that of one whose deferred calls are
	// answered too (program.Rule.AnswersDeferredIn).
	useAdopt = 1 << iota
	useAnswer
	// useEvery is that of a pass-independent, memoized rule on no left-recursion cycle, which only
	// the mutant ShareEveryRule adopts, and useLinked that of every pass-independent rule, which only
	// the mutants that hand the entries of all of them read.
	useEvery
	useLinked
)

// StrictUses are the uses of strict entries that a recovery pass of a batch parse or a stream makes,
// under a setting of Tuning.ShareMut.
type StrictUses struct {
	// adopt holds the uses whose rules the pass adopts entries of, and answer those whose deferred
	// calls it answers.
	adopt, answer uint8
	// every makes the pass answer every pass-independent rule and store nothing, as that of a
	// Document does, and answer its deferred calls (the mutant ShareContextKept).
	every bool
}

// StrictUsesOf returns the uses under the setting mut of Tuning.ShareMut.
func StrictUsesOf(mut int) StrictUses {
	switch mut {
	case ShareContextKept, ShareDependent:
		return StrictUses{adopt: useLinked, answer: useLinked, every: true}
	case ShareEveryRule:
		return StrictUses{adopt: useEvery, answer: useEvery}
	case ShareDeferredAlways:
		return StrictUses{adopt: useAdopt, answer: useAdopt}
	}
	return StrictUses{adopt: useAdopt, answer: useAnswer}
}

// Reads reports whether a recovery pass with the uses u reads the strict entries of r, a rule of
// its program that LinkStrict linked.
func (u StrictUses) Reads(r *Rule) bool {
	return r.StrictID >= 0 && r.strictUse&u.adopt != 0
}

// ReadStrict makes p, the parser of a recovery pass of a batch parse or a stream, read the strict
// memo t with the uses u. The rules of its program must be linked (LinkStrict).
func (p *Parser) ReadStrict(t *MemoTable, u StrictUses) { p.StrictMemo, p.strictUses = t, u }

// MemoLookup looks up the entry of the call of rule r with the key k (memo.lookup): the entry stored
// under k in the memo of the parse, with the Document edits it does not account for yet applied
// (AdvanceEntry). When there is none, or it is no longer valid, a recovery pass looks up the strict
// memo (strictEntry). A batch parse or a stream takes the entry of an adoptable rule that answers
// the call, and stores it in its own memo first, as the evaluation that it replaces would
// (adoptStrict). A Document takes the entry of any pass-independent rule and stores nothing; an
// entry that does not answer the call then leaves it to be evaluated (CallBegin). An entry of the
// memo of the parse that does not answer the call counts as an entry: the call is evaluated and the
// strict memo is not read.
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
	if found && p.advanced(p.Memo, e) && !p.overSilent(e) {
		return e, true
	}
	if p.StrictMemo == nil || r.StrictID < 0 {
		return e, false
	}
	if p.MemoAll || p.strictUses.every {
		if s, ok := p.strictEntry(r, k); ok {
			return s, true
		}
		return e, false // a miss never hands out an entry of the strict memo
	}
	if r.strictUse&p.strictUses.adopt == 0 {
		return e, false
	}
	s, ok := p.strictEntry(r, k)
	if !ok || s.silent && p.Silent == 0 {
		return e, false
	}
	if p.tune.ShareMeasure {
		p.measureReplaced(r, k.Min, s)
	}
	return p.adoptStrict(k, s), true
}

// overSilent reports, under the mutant ShareOverSilent alone, that the entry e of the recovery
// memo, stored in a lookahead, does not answer the call, which the mutant takes for no entry.
func (p *Parser) overSilent(e *MemoEntry) bool {
	return p.tune.ShareMut == ShareOverSilent && p.StrictMemo != nil && e.silent && p.Silent == 0
}

// strictEntry returns the valid entry that the strict memo holds for the call of rule r with the
// key k: that of k with the ID of the rule in the strict program (Rule.StrictID; strictGet, which
// below the commit point of a reader parse reads the anchor of the position), with the edits of a
// Document applied to a copy (strictAdvanced). The entry may be of a call in a lookahead, which
// answers no call outside one. The read changes nothing in the strict memo, so that the strict pass
// of a later parse finds what it would find with recovery off: it stamps no entry as seen and leaves
// each entry's positions, lag and value shift as the strict pass left them. It may unlink the
// entries that lag behind, which no lookup finds. In a Document it compares at most memoScan entries
// that do not lag and uses no index; any other parse finds the entry however many the position has
// (memoGetIn).
func (p *Parser) strictEntry(r *Rule, k MemoKey) (*MemoEntry, bool) {
	k.Rule = r.StrictID
	if p.tune.PassMut == PassStrictOwnID {
		k.Rule = r.ID
	}
	s, found := p.strictGet(k)
	if !found {
		return nil, false
	}
	return p.strictAdvanced(s)
}

// adoptStrict stores in the memo of the parse, under the key k of a call that would be evaluated
// and stored, the entry that its evaluation would store: the result of the strict entry s, which
// answers the call, with the lookahead state of the call. A call in a lookahead records no
// expectations, so its entry holds none. It returns the stored entry.
func (p *Parser) adoptStrict(k MemoKey, s *MemoEntry) *MemoEntry {
	e := p.Memo.adopt(s)
	e.silent = p.Silent > 0
	if e.silent {
		e.Far = int32(k.Pos)
		e.SetExps(p.Memo, nil)
	}
	return p.MemoPut(k, e)
}

// AnswersDeferred reports whether a call of rule r whose memoization is deferred may take its result
// from the strict memo (DeferredAnswer): in the recovery pass of a batch parse, for a rule that
// answers its deferred calls (program.Rule.AnswersDeferredIn). It is false of every rule that the
// pass does not memoize, so the call protocol may ask it of any call that it does not memoize.
func (p *Parser) AnswersDeferred(r *Rule) bool { return r.strictUse&p.strictUses.answer != 0 }

// DeferredAnswer makes the deferred call of rule r at binding level min at the position from the
// strict memo, after the call was counted and recorded (FirstCall): it returns the result of the
// entry that answers the call, with hit set, and moves the position, the expectations, the
// examined range and the count of seeds read as the evaluation does. It stores nothing, since the evaluation of a deferred call
// stores nothing, and counts nothing. Without such an entry, hit is false and nothing changes, and
// the call evaluates its body. The caller asks AnswersDeferred first.
func (p *Parser) DeferredAnswer(r *Rule, min int) (v *valueimpl.Node, ok, hit bool) {
	start := p.Pos
	k := MemoKey{Pos: start, Min: min}
	if len(r.Vars) > 0 {
		k.Env = p.memoEnv(r)
	}
	s, found := p.strictEntry(r, k)
	if !found || s.silent && p.Silent == 0 {
		return nil, false, false
	}
	if p.tune.ShareMeasure {
		p.measureReplaced(r, min, s)
	}
	// An adoptable rule recovers no error and inserts no token, so the entry holds none.
	p.touch(int(s.Examined))
	if int(s.From) < start {
		p.lw = Min2(p.lw, start-1)
	}
	p.Stats.Reused++
	p.replayRead(s)
	p.MergeExpected(int(s.Far), s.Exps())
	if !s.Ok {
		return nil, false, true
	}
	p.Pos = int(s.End)
	return s.Node, true, true
}

// measureReplaced evaluates the body of rule r at binding level min at the position, where the
// strict entry s replaces that evaluation, and adds the units it counts to HandoffStats.Replaced
// (Tuning.ShareMeasure). The evaluation leaves the parse where it was, but what it stores or
// records stays, as an adoptable rule stores and records nothing. It also compares the outcome with
// the entry and checks that the evaluation leaves the storage of the memo as it was
// (MemoTable.storage); HandoffStats.Unlike describes the first difference. The backend must run rules
// through Rule.Body.
func (p *Parser) measureReplaced(r *Rule, min int, s *MemoEntry) {
	st := p.tune.Handoff
	if st == nil || p.Control == nil || r.Body == nil {
		return
	}
	start, rec, mm, reused, evaluated := p.Pos, len(p.Recovered), p.missingMark(), p.Stats.Reused, p.Stats.Evaluated
	oldExamined, oldLow := p.Hw, p.lw
	p.Hw, p.lw = start, start
	m := p.Isolate(start)
	stored, used := p.Memo.storage(), p.Control.Used
	_, ok := p.invoke(r, min)
	st.Replaced += p.Control.Used - used
	st.Taken++
	far, exps := p.Unisolate(m)
	differs := ""
	switch {
	case ok != s.Ok || ok && p.Pos != int(s.End):
		differs = "outcome"
	case uint32(p.Hw) != s.Examined:
		differs = "examined range"
	case p.Silent == 0 && (far != int(s.Far) || !slices.Equal(exps, s.Exps())):
		differs = "expectations"
	case p.Memo.storage() != stored:
		differs = "stored entries"
	}
	if differs != "" && st.Unlike == "" {
		st.Unlike = fmt.Sprintf("rule %s at %d: %s", r.Name, start, differs)
	}
	p.Pos, p.Recovered = start, p.Recovered[:rec]
	if p.Missing != nil {
		p.ResetMissing(mm)
	}
	p.Hw, p.lw = oldExamined, oldLow
	p.Stats.Reused, p.Stats.Evaluated = reused, evaluated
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
// asked the strict memo before firstCall; any other call is recorded as in any parse.
func (p *Parser) strictHitMutant(s, pos int) bool {
	r := p.strictHitRules[s]
	if r == nil || r.StrictID < 0 || !p.AnswersDeferred(r) {
		return p.Memo.first(pos, s)
	}
	k := MemoKey{Rule: r.StrictID, Pos: pos}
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
// that pass, and to -1 otherwise, and records what a batch parse or a stream may take from the
// strict entries of the rule (strictUse). The facts of the rules of every backend are exact: a VM
// program takes them from the marks of its module.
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
		r.StrictID, r.strictUse = -1, 0
		id, ok := ids[key{r.Name, r.Novalue}]
		if !ok || !r.PassIndependent(inserts) {
			continue
		}
		r.StrictID, r.strictUse = id, useLinked
		if r.AdoptableIn(inserts) {
			r.strictUse |= useAdopt
		}
		if r.AnswersDeferredIn(inserts) {
			r.strictUse |= useAnswer
		}
		if r.Cycle == 0 && r.Memo && !r.Transient {
			r.strictUse |= useEvery
		}
	}
}
