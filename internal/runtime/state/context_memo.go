package state

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The dependency memo of left recursion (see "Evaluations of Rules" in spec/runtime/parsing.md
// and spec/proofs/memoization.md).
//
// The result of a call of rule A at position p is a function of the growths of A's cycle in
// progress at p, the context: the leaders that grow there, each at a binding level, and the seeds
// they have reached (gamma, gammaAt). A leader called at p at a binding level at which it grows
// there reads its seed; a leader called at a binding level at which it does not grow there grows
// from failure, with the seeds of the context visible. Only growths at p matter: a call
// at p evaluates nothing before p, and a growth at a later position ends before the parse returns
// to p. Nor do growths of other cycles: the call reads none of their seeds.
//
// A rule that is on no left-recursion cycle never reads a seed of the context of its call: a
// leader that grows at p reaches the call there through left calls, so a call that read the
// leader's seed would put the rule on the leader's cycle. Its results are memoized as without
// left recursion. The result of a rule of a cycle called in a context records what it depended on:
//
//   - the seeds it read, each by its identity: a number that the growth step that produced the seed
//     gives it, the same for equal results of the same leader at p (canonicalSeed);
//   - for each lookahead at p whose evaluation read a seed, its outcome (an observation), in place
//     of those seeds;
//   - which growths were in progress at p (the present set), each a leader at a binding level: a
//     growth that was not in progress may have been started from failure within the call, and one
//     that was in progress and was not read did not matter. A leader that grows at one binding
//     level is not growing at another: a call at the other level starts a growth of its own.
//
// A result that read no seed and made no observation is stored in the memo table with its present
// set (memoHit.present) and is reused in any context whose growths it includes. Any other result
// is stored in the table of the context (ctxTable), which exists while its first growth lasts,
// and is reused in a context with the same present set where the seeds it read have the same
// identities and the lookaheads it observed have the same outcomes there. An observation is
// checked against the outcome memoized for the lookahead in the current context; when there is
// none, the check fails and the call is evaluated again, which memoizes the lookahead.
//
// A growth that starts in a context memoizes its steps the same way, with its own seed among the
// seeds a step reads, and records runs of steps that read no seed but their own (jumps): from each
// seed of such a run, the seed at its end, with the observations, the expectations and the
// examined input of the steps from there. Steps and jumps make a growth that is evaluated again in
// another context take only the steps that read the seeds that changed.

// The checks of the dependency memo that Tuning.MemoMut breaks (ctxMut).
const (
	CtxIgnorePresent   = ctxMutIgnorePresent
	CtxNoCanonical     = ctxMutNoCanonical
	CtxKeepSeedResults = ctxMutKeepSeedResults
	CtxNarrowPresent   = ctxMutNarrowPresent
	CtxStrictMissing   = ctxMutStrictMissing
	CtxStoreInserts    = ctxMutStoreInserts
	CtxNoReplayLookup  = ctxMutNoReplayLookup
	CtxKeepInPlace     = ctxMutKeepInPlace
)

// growRec is a growth in progress: the leader's key, its current seed and the seed's identity.
type growRec struct {
	key   MemoKey
	seed  *CtxResult
	id    uint64
	num   int32 // the number of the growth in its cycle (growthNumber)
	cycle int32 // Rule.Cycle
}

// growthNumber returns the number of the growth of the leader r at the binding level min among the
// growths of its cycle (program.GrowthNumber), by which present sets name it.
func growthNumber(r *Rule, min int) int32 {
	return int32(program.GrowthNumber(r.LeaderIndex, r.CycleLeaders, min))
}

// keptSeedResult is a result that read a seed, kept for CtxKeepSeedResults.
type keptSeedResult struct {
	key MemoKey
	e   *CtxResult
}

// KeepSeedResults stores in t, under CtxKeepSeedResults, the results of the parse p that read a
// seed, as if they had not: the negative control of the Document checks, which must detect a later
// parse that reuses them.
func KeepSeedResults(t *MemoTable, p *Parser) {
	if p.tune.MemoMut != CtxKeepSeedResults {
		return
	}
	for _, k := range p.keptSeedResults {
		t.storeResult(k.key, k.e, ^uint32(0), p.Gen)
	}
}

// strictCtx reports that results in a context are not memoized in this parse.
func (p *Parser) strictCtx() bool {
	return p.ContextMemoOff || p.tune.MemoMut == CtxStrictMissing && p.Missing != nil
}

// inserts reports that the results of r depend on the insertions before them in this parse: r
// contains #missing, directly or through the rules it calls, in a parse with missing-token
// insertion. Such a rule is evaluated again at every call, in a context as outside one, and its
// evaluations there record no dependencies of their own: a call of it is part of an evaluation
// of another such rule or of a lookahead, which takes the seeds it reads. Any other rule inserts
// nothing and reads only seeds of leaders that insert nothing, so its results do not depend on
// the insertions, and are kept in contexts as in a parse without insertion.
func (p *Parser) inserts(r *Rule) bool {
	return p.Missing != nil && r.Missing && p.tune.MemoMut != CtxStoreInserts
}

// ctxMut reports that the check m of the dependency memo is broken in this parse (Tuning.MemoMut).
func (p *Parser) ctxMut(m int) bool { return p.tune.MemoMut == m }

// useMem charges n bytes to the memory used (MemUsed).
func (p *Parser) useMem(n uint64) { p.MemUsed += n }

// CtxResult is a result that is no memo entry: the seed of a growth in progress, the result of a growth
// or of one of its steps, or the result of a call that read a seed, which its context keeps. Its
// positions are those of the text of the parse, since it does not outlive the parse.
type CtxResult struct {
	Node *valueimpl.Node
	// Errs are the errors recovered in the call.
	Errs RecEntry
	// Exps are the expectations at Far, the farthest failure position of the call.
	Exps []ExpID
	End  int32
	// Examined and From are the end and start of the examined input (detecting a line start may
	// examine the preceding character, so From is the position of the call or the unit before it).
	Examined uint32
	From     int32
	Far      int32
	Ok       bool
	// silent reports that the result was evaluated inside a lookahead. No expectations were
	// recorded, so it is re-evaluated when referenced outside a lookahead.
	silent bool
	// Positional reports that the result depends on position values (.Start, .End).
	Positional bool
}

// ctxRes is the name of CtxResult in the files that the engine shares with the Go library.
type ctxRes = CtxResult

// succeeded reports whether the result matched.
func (e *CtxResult) succeeded() bool { return e.Ok }

// resultEnd returns the end of the result.
func (e *CtxResult) resultEnd() int { return int(e.End) }

// errFree reports whether the result recovered no errors.
func (e *CtxResult) errFree() bool { return e.Errs.None() }

// examinedEnd and examinedFrom return the range of input that the result examined.
func (e *CtxResult) examinedEnd() int  { return int(e.Examined) }
func (e *CtxResult) examinedFrom() int { return int(e.From) }

// rangeKept reports whether two results that examined different ranges differ: in a Document parse
// (MemoAll), whose reuse after an edit depends on the ranges, and in a parse with
// ContextMemoExamined, which tests check the dependency memo with. Other parses, observed ones
// included, compare growing results and outcomes without their ranges (spec/runtime/parsing.md,
// Evaluations of Rules).
func (p *Parser) rangeKept() bool { return p.MemoAll || p.ContextMemoExamined }

// sameResult reports whether two results are equal, comparing at most *budget pairs of nodes
// (nodesEqual).
func (p *Parser) sameResult(a, b *CtxResult, budget *int) bool {
	return p.nodesEqual(a.Node, b.Node, budget)
}

// gkey returns the key of the growth's leader.
func (g *growRec) gkey() growKey {
	return growKey{rule: int32(g.key.Rule), min: int32(g.key.Min), ms: g.key.MissingSilent}
}

// at returns the position of the growth.
func (g *growRec) at() int { return g.key.Pos }

// maxGrowthBits is the number of growths of a cycle that have a bit in present sets
// (program.MaxGrowthBits).
const maxGrowthBits = program.MaxGrowthBits

// presentSet is a present set: the bits of the growths of a context (growRec.growthBit), or
// presentWide and an identity. The engine computes with a word of 64 bits, but a stored set is
// memoHit.present, a uint32 as in the Go library: its growth bits are below 32 (MaxGrowthBits)
// and presentWide is 1<<31, so the stored value holds every set.
type presentSet = uint64

// missingBit is the missing-silent bit of a key (MemoKey.MissingSilent): the key of a seed of a
// lookahead where missing-token insertion is off. The Go library has the same bit.
type missingBit = bool

// recordsIn reports whether evaluations in a context with the present set present record their
// dependencies, so that their results are kept.
func (p *Parser) recordsIn(present presentSet) bool {
	return !p.ContextMemoOff && (p.tune.MemoMut != CtxNarrowPresent || present&presentWide == 0)
}

// seedRead counts a read of the seed of a growth, or a reuse of a result that depends on seeds, of
// the growths from gamma[i] on.
func (p *Parser) seedRead(i int) {
	p.SeedReads++
	p.readSeed = true
	if p.tune.RunMut == RunOpenGrowthsOnly {
		p.seedReadLog = append(p.seedReadLog, i)
	}
}

// replayRead counts the reuse of the memo entry e as a read of a seed if its evaluation read one. The
// growth of that seed ended within the evaluation, so the reuse reads the seed of none in progress.
func (p *Parser) replayRead(e memoHit[*valueimpl.Node]) {
	if e.readSeed() && p.tune.RunMut != RunForgetsEntryReads {
		p.seedRead(len(p.gamma))
	}
}

// LookBegin starts a lookahead of the given site (lookBegin).
func (p *Parser) LookBegin(site int) { p.lookBegin(site) }

// LookEnd ends the innermost lookahead, whose expression matched if ok (lookEnd). It discards the
// errors recovered and the tokens inserted inside the lookahead, whether it matched or not
// (lookRestore).
func (p *Parser) LookEnd(ok bool) { p.lookEnd(ok) }

// lookMark is what the end of a lookahead restores: the recovered errors and the inserted tokens at
// its start.
type lookMark struct{ rec, missing int }

// lookMark returns the marks of a lookahead that starts now.
func (p *Parser) lookMark() lookMark { return lookMark{rec: len(p.Recovered), missing: p.MissingLen} }

// lookRestore drops the errors recovered and the tokens inserted after the marks m.
func (p *Parser) lookRestore(m lookMark) {
	if p.MissingLen > m.missing {
		p.ResetMissing(m.missing)
	}
	p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, m.rec)
}

// examRange returns the examined range of the current evaluation.
func (p *Parser) examRange() (examined, from int) { return p.Hw, p.lw }

// setExamRange sets the examined range of the current evaluation.
func (p *Parser) setExamRange(examined, from int) { p.Hw, p.lw = examined, from }
