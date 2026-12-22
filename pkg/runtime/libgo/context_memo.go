package libgo

import (
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The dependency memo of left recursion, the same as the engine's (see "Evaluations of Rules" in
// spec/runtime/parsing.md and spec/proofs/memoization.md). Parser and TParser share it: the results
// it keeps hold a node or a typed value (ctxResult).
//
// The result of a call of rule A at position p is a function of the growths of A's cycle in
// progress at p, the context: the leaders that grow there, each at a binding level, and the seeds
// they have reached (gamma, gammaAt). A leader called at p at a binding level at which it grows
// there reads its seed; a leader called at a binding level at which it does not grow there grows
// from failure, with the seeds of the context visible. Only growths at p matter: a call
// at p evaluates nothing before p, and a growth at a later position ends before the parse returns
// to p. Nor do growths of other cycles: the call reads none of their seeds.
//
// A rule that is on no left-recursion cycle never reads a seed of the context of its call, and its
// results are memoized as without left recursion. The result of a rule of a cycle called in a
// context records what it depended on:
//
//   - the seeds it read, each by its identity: a number that the growth step that produced the seed
//     gives it, the same for equal results of the same leader at p (canonicalSeed);
//   - for each lookahead at p whose evaluation read a seed, its outcome (an observation), in place
//     of those seeds;
//   - which growths were in progress at p (the present set), each a leader at a binding level.
//
// A result that read no seed and made no observation is stored in the memo with its present set
// (memoEntry.present) and is reused in any context whose growths it includes. Any other result is
// kept in the table of the context (ctxTable), which exists while its first growth lasts, and is
// reused in a context with the same present set where the seeds it read have the same identities
// and the lookaheads it observed have the same outcomes there. An observation is checked against
// the outcome memoized for the lookahead in the current context; when there is none, the check
// fails and the call is evaluated again, which memoizes the lookahead.
//
// A growth that starts in a context memoizes its steps the same way, with its own seed among the
// seeds a step reads, and records runs of steps that read no seed but their own (jumps): from each
// seed of such a run, the seed at its end, with the observations, the expectations and the
// examined input of the steps from there.
//
// The examined input of a result is the Document examined range [from, examined) (Parser.docLow,
// Parser.docExamined); outside a Document parse it is not tracked and is 0.

// maxGrowthBits is the number of growths of a cycle that have a bit in present sets, those numbered
// below it (growthNumber), the same on every backend (program.MaxGrowthBits in the engine). A
// context holds growths of one cycle only, so the bits are given for each cycle. The present set of
// a context with any other growth is the identity that intern gives its words of bits, tagged
// presentWide.
const maxGrowthBits = 31

// growthNumber returns the number of the growth of the leader r at the binding level min among the
// growths of its cycle at a position, as program.GrowthNumber gives it in the engine: each leader
// and binding level of a cycle has its own, and the growths at binding level 0 have the numbers of
// their leaders.
func growthNumber(r *Rule, min int32) int32 { return r.leaderIndex + r.cycleLeaders*min }

// presentSet is a present set: the bits of the growths of a context, or presentWide and an
// identity. The engine holds the same sets in words of 64 bits.
type presentSet = uint32

// missingBit is the missing-silent bit of a key: the key of a seed of a lookahead in the
// missing-token mode, where no site inserts (missingSilent), as MemoKey.MissingSilent is the
// engine's.
type missingBit = bool

// ctxResult is a result that a context keeps: a seed, the result of a growth step, or the result of
// a call that read a seed. It holds a node (Parser) or a typed value (TParser).
//
// A result records the range of input it examined, as a memo entry does, and a call that reuses it
// in a Document parse extends its own examined range by it: the memo entry of a leader that grew
// from context steps examined what those steps examined, and no more, so an edit next to the leader
// leaves it as it leaves the engine's.
type ctxResult struct {
	node     *valueimpl.Node
	val      any
	errs     recEntry
	expected []ExpID
	end      int
	far      int
	examined int // the examined end of a Document parse (Parser.docExamined)
	from     int // the examined start of a Document parse (Parser.docLow)
	ok       bool
	silent   bool
	// ins is the insertions of a seed of a growth in the missing-token mode (missingSeed).
	ins missingSeed
}

// growRec is a growth in progress: the leader's key, its cycle and number (growthNumber), its
// current seed and the seed's identity. A growth in no context holds its seed in inl (seed is nil), which no table
// shares, so that its steps allocate nothing.
type growRec struct {
	rule, min int32
	pos       int
	cycle     int32
	num       int32
	// ms reports a growth in a lookahead of the missing-token mode, whose seeds are its own
	// (missingSilent).
	ms   bool
	seed *ctxResult
	id   uint64
	inl  ctxResult
}

// ctxCallState is the context of a memoized call of a rule of a cycle (ctxEnter).
type ctxCallState struct {
	gp      int    // the index in gamma of the first growth of the context
	present uint32 // the present set
	ctx     bool   // the call is in a context
	framed  bool   // the call records its dependencies
}

// numberLeaders numbers the leaders of each cycle of rules (Rule.leaderIndex) and gives each the
// number of leaders of its cycle (Rule.cycleLeaders).
func numberLeaders(rules []*Rule) {
	n := map[int32]int32{}
	for _, r := range rules {
		r.leaderIndex, r.cycleLeaders = 0, 0
		if r.Leader && r.Cycle != 0 {
			r.leaderIndex = n[r.Cycle]
			n[r.Cycle]++
		}
	}
	for _, r := range rules {
		if r.Leader && r.Cycle != 0 {
			r.cycleLeaders = n[r.Cycle]
		}
	}
}

// seedAt returns the seed of gamma[i].
func (p *Parser) seedAt(i int) *ctxResult {
	if g := &p.gamma[i]; g.seed != nil {
		return g.seed
	}
	return &p.gamma[i].inl
}

// examinedNow returns the examined input of the current evaluation: its examined end, or 0 in a parse
// that does not track it.
func (p *Parser) examinedNow() int {
	if p.track {
		return p.docExamined
	}
	return 0
}

// fromNow returns the start of the input that the current evaluation examined, or 0 in a parse that
// does not track it.
func (p *Parser) fromNow() int {
	if p.track {
		return p.docLow
	}
	return 0
}

// ctxMut reports that the check m of the dependency memo is broken in this parse. The library
// breaks none; the engine's tests break each.
func (*Parser) ctxMut(int) bool { return false }

// useMem charges n bytes to the memory used (memUsed).
func (p *Parser) useMem(n uint64) { p.memUsed += n }

// lookMark is what the end of a lookahead restores; the library restores nothing there (the printed
// lookahead drops its own errors), so the type is empty.
type lookMark = struct{}

// lookMark returns the marks of a lookahead that starts now.
func (*Parser) lookMark() lookMark { return lookMark{} }

// lookRestore restores nothing in the library.
func (*Parser) lookRestore(lookMark) {}

// examRange returns the examined range of the current evaluation in a Document parse, or zeros.
func (p *Parser) examRange() (examined, from int) { return p.examinedNow(), p.fromNow() }

// setExamRange sets the examined range of the current evaluation in a Document parse.
func (p *Parser) setExamRange(examined, from int) {
	if p.track {
		p.docExamined, p.docLow = examined, from
	}
}

// recordsIn reports whether evaluations in a context with the present set present record their
// dependencies: always in the library.
func (*Parser) recordsIn(presentSet) bool { return true }

// ctxRes is the result type of the shared context memo (context_table.go).
type ctxRes = ctxResult

// succeeded reports whether the result matched.
func (e *ctxResult) succeeded() bool { return e.ok }

// resultEnd returns the end of the result.
func (e *ctxResult) resultEnd() int { return e.end }

// errFree reports whether the result recovered no errors.
func (e *ctxResult) errFree() bool { return e.errs.None() }

// examinedEnd and examinedFrom return the range of input that the result examined in a Document
// parse; both are 0 in a parse that does not track it.
func (e *ctxResult) examinedEnd() int  { return e.examined }
func (e *ctxResult) examinedFrom() int { return e.from }

// rangeKept reports whether two results that examined different ranges differ: in a Document parse,
// whose reuse after an edit depends on the ranges. Other parses, observed ones included, compare
// growing results and outcomes without their ranges (spec/runtime/parsing.md, Evaluations of Rules).
func (p *Parser) rangeKept() bool { return usedFeatures&featureDocument != 0 && p.Document != nil }

// sameResult reports whether two results are equal, comparing at most *budget pairs of distinct
// nodes and values (nodesEqual, valuesEqual).
func (p *Parser) sameResult(a, b *ctxResult, budget *int) bool {
	return p.nodesEqual(a.node, b.node, budget) && p.valuesEqual(a.val, b.val, budget)
}

// gkey returns the key of the growth's leader.
func (g *growRec) gkey() growKey { return growKey{rule: g.rule, min: g.min, ms: g.ms} }

// at returns the position of the growth.
func (g *growRec) at() int { return g.pos }

// ctxEnter computes the context of a memoized call of r, a rule of a cycle, at the current position
// and level min. When r is a leader that grows there, it returns the seed, which the call reads
// whatever its variable values; the seed is valid until the next growth begins.
func (p *Parser) ctxEnter(c *ctxCallState, r *Rule, min int) *ctxResult {
	p.use(featureLeftRecursion)
	gp := p.gammaAt(p.Pos, r.Cycle)
	*c = ctxCallState{gp: gp}
	if gp == len(p.gamma) {
		return nil
	}
	if r.Leader {
		if i := p.gammaFind(gp, growKey{rule: int32(r.Id), min: int32(min), ms: p.missingSilent(r)}); i >= 0 {
			p.noteSeedRead(i)
			return p.seedAt(i)
		}
	}
	if p.insertsRule(r) {
		// Its results depend on the insertions before them: none is kept in the context.
		return nil
	}
	c.ctx = true
	c.present = p.present(gp)
	return nil
}

// memoAllows reports whether a result in the memo with the present set present answers a call
// in the context c: every growth in progress there, a leader at a binding level, was in progress
// when it was evaluated, and did not matter to it.
func (c *ctxCallState) memoAllows(present uint32) bool {
	return !c.ctx || c.present&^present == 0
}

// ctxLookup returns the result kept in the context c for a call of rule at level min with the
// variable values env, or nil.
func (p *Parser) ctxLookup(c *ctxCallState, rule, min int, env []any) *ctxResult {
	if !c.ctx {
		return nil
	}
	s := p.ctxFind(p.Pos, c.gp, ctxHeadKey{kind: ctxCall, id: int32(rule), min: int32(min), present: c.present}, env)
	if s == nil || !p.reusable(s.e.silent) {
		return nil
	}
	p.seedRead(c.gp)
	p.replayDeps(p.Pos, c.gp, c.present, s.deps)
	return s.e
}

// ctxPush starts recording the dependencies of a call in the context c.
func (p *Parser) ctxPush(c *ctxCallState) {
	if c.ctx {
		p.pushFrame(p.Pos, c.gp)
		c.framed = true
	}
}

// The ways a memoized call stores its result (ctxPop).
const (
	storeMemo = iota // in the memo, with the present set of the call
	storeCtx         // in the table of the context (ctxKeep)
)

// ctxPop ends the dependencies of a call in the context c and returns how the call stores its
// result: in the table of the context if it read a seed or made an observation or its present set
// has no word of bits (presentWide), and otherwise in the memo. The dependencies stay readable for ctxKeep until ctxDone.
func (p *Parser) ctxPop(c *ctxCallState) int {
	switch {
	case c.framed:
		_, p.popped = p.popFrame()
		if c.present&presentWide != 0 {
			return storeCtx
		}
		for _, d := range p.popped {
			if d.kind != depShadow {
				return storeCtx
			}
		}
		return storeMemo
	}
	return storeMemo
}

// ctxKeep keeps the result res of a call of rule at start and level min with the variable values
// env in the table of the context c, with the dependencies that ctxPop ended.
func (p *Parser) ctxKeep(c *ctxCallState, rule, start, min int, env []any, res *ctxResult) {
	sd, _ := p.stored(p.popped)
	p.ctxStore(start, c.gp, ctxHeadKey{kind: ctxCall, id: int32(rule), min: int32(min), present: c.present}, sd, &ctxSlot{e: res, env: env})
}

// ctxDone passes the dependencies that ctxPop ended to the enclosing frame.
func (p *Parser) ctxDone(c *ctxCallState) {
	if c.framed {
		p.mergeDeps(p.popped)
		p.popped = nil
	}
}

// LookBegin starts a lookahead of the given site (lookBegin). In a context at the current position, the
// lookahead records what it reads, so that a result that depends on it records its outcome
// instead of the seeds it read (LookEnd). Where no frame records dependencies, a lookahead records
// nothing, and the frames are the same at its end.
//
// LookBegin is for generated parsers; not a stable API.
func (p *Parser) LookBegin(site int) {
	if len(p.frames) != 0 {
		p.lookBegin(site)
	}
}

// LookEnd ends the innermost lookahead, whose expression matched if ok.
//
// LookEnd is for generated parsers; not a stable API.
func (p *Parser) LookEnd(ok bool) {
	if len(p.frames) != 0 {
		p.lookEnd(ok)
	}
}

// --- Growths ---

// growState is the state of the growth of a leader.
type growState struct {
	rule, min int32
	// ms reports a growth in a lookahead of the missing-token mode (growRec.ms).
	ms    bool
	start int
	// missing is the number of insertions on the path when the growth began, after which the insertions
	// of a step are its seed's (missingSince).
	missing int
	gi      int // the index of the growth in gamma
	gp      int // the index in gamma of the first growth of the leader's cycle at the position
	// ctx reports a growth in a context, whose steps are memoized with the present set present.
	ctx     bool
	present uint32
	// evaluated reports that a growth in a context evaluated the body for a step (growIsolate); one that
	// took every step from the context memo evaluated nothing, and its call reuses that memo (growEnd). A
	// growth outside a context evaluates every step and does not set it.
	evaluated bool
	// The step being evaluated in a context: the Document examined range and the expectation record it
	// is kept apart from.
	savedExamined, savedFrom int
	exp                      ExpMark
	// run holds the steps since the last step that read a seed other than the leader's own.
	run []runStep
	// The step that growKeepStep returned last, until growAdoptStep adopts it: its identity as a seed and
	// what it recorded.
	pendID   uint64
	pendStep runStep
}

func (g *growState) growKey() growKey { return growKey{rule: g.rule, min: g.min, ms: g.ms} }

// growBegin starts the growth of the leader r at level min at the current position from a failure.
// A growth in a context, where another leader of its cycle grows, memoizes its steps (growMemoStep, growKeepStep);
// the body is evaluated repeatedly, and the result at the point where the match stops growing is
// adopted.
func (p *Parser) growBegin(r *Rule, min int) growState {
	p.use(featureLeftRecursion)
	// One compute unit before each evaluation of the body, the seed's included.
	g := growState{rule: int32(r.Id), min: int32(min), ms: p.missingSilent(r), start: p.Pos, gi: len(p.gamma), missing: p.MissingLen()}
	g.gp = p.gammaAt(p.Pos, r.Cycle)
	// A growth of a rule that inserts takes its steps outside a context: none of its results is kept in
	// one.
	ctx := g.gp < g.gi && !p.insertsRule(r)
	// The record is written in place: a growth is pushed for every call of a leader that misses.
	if g.gi < cap(p.gamma) {
		p.gamma = p.gamma[:g.gi+1]
	} else {
		p.gamma = append(p.gamma, growRec{})
	}
	rec := &p.gamma[g.gi]
	rec.rule, rec.min, rec.ms, rec.pos, rec.cycle, rec.num, rec.id = g.rule, g.min, g.ms, g.start, r.Cycle, growthNumber(r, g.min), failSeed
	if ctx {
		// The seeds of a growth in a context can be shared by equal results (canonicalSeed).
		rec.seed = &ctxResult{end: g.start, examined: p.examinedNow(), from: g.start}
		rec.inl = ctxResult{}
	} else {
		// A growth in no context allocates nothing.
		rec.seed = nil
		rec.inl = ctxResult{end: g.start, examined: p.examinedNow(), from: g.start}
	}
	if ctx {
		// The present set of the steps includes the leader's own growth.
		g.present, g.ctx = p.present(g.gp), true
	}
	return g
}

// growLonger reports whether a step of a growth outside a context, with success ok and ending at the
// position, matched more than the seed.
func (p *Parser) growLonger(g *growState, ok bool) bool {
	best := &p.gamma[g.gi].inl
	return ok && (!best.ok || p.Pos > best.end)
}

// growAdopt adopts the successful longer step of a growth outside a context, a node or a typed value,
// with the errors errs that it recovered, as its seed, and returns to the start of the growth. The
// caller drops the errors after the growth's mark.
func (p *Parser) growAdopt(g *growState, node *valueimpl.Node, val any, errs recEntry) {
	p.gamma[g.gi].inl = ctxResult{node: node, val: val, ok: true, end: p.Pos, examined: p.examinedNow(), from: p.fromNow(), errs: errs,
		ins: p.missingSeedOf(g.missing)}
	p.gamma[g.gi].id = p.nextSeedID()
	p.Pos = g.start
}

// growKeepStep ends the evaluation of a step of a growth in a context that growIsolate began, with its
// result, a node or a typed value, and the errors errs that it recovered if it succeeded, keeps the result
// in the table of the context and returns it. It does not change the recovered errors: the printed growth
// lists the errors of the step with recSince and drops them after the step.
func (p *Parser) growKeepStep(g *growState, node *valueimpl.Node, val any, ok bool, errs recEntry) *ctxResult {
	ds, st := p.growStepEnd(g)
	res := &ctxResult{node: node, val: val, ok: ok, end: p.Pos, examined: st.examined, from: st.from, silent: st.silent}
	if ok {
		res.errs = errs
	} else {
		res.end = g.start
	}
	return p.growKeep(g, res, ds, st)
}

// growth is the state of a growth that the shared steps read (context_grow.go).
type growth = growState

// touchRange extends the examined range of the current evaluation in a Document parse by a reused
// result's.
func (p *Parser) touchRange(examined, from int) {
	p.documentTouch(examined)
	p.documentTouchFrom(from)
}

// setSeed makes e, with identity id, the seed of the growth in a context.
func (p *Parser) setSeed(g *growState, e *ctxResult, id uint64) {
	p.gamma[g.gi].seed, p.gamma[g.gi].id = e, id
}

// growEnd ends the growth and returns its last result, which the call stores. It does not change the
// recovered errors: the printed growth drops the entries after the growth's mark and records the errors
// of the result.
func (p *Parser) growEnd(g *growState) ctxResult {
	if g.ctx && !g.evaluated {
		// Every step came from the context memo: the call reuses memoized results without evaluating
		// its body, like a memo hit (Memo=true, Evals=0), and a Document counts the reuse.
		p.Observation.memoHit()
		if p.track && p.Document != nil {
			p.Document.stats.Reused++
		}
	}
	p.recordJumps(g)
	p.dropTable(g.gi)
	best := *p.seedAt(g.gi)
	clear(p.gamma[g.gi:]) // release the seeds
	p.gamma = p.gamma[:g.gi]
	if g.gi == 0 && len(p.interned) > 0 {
		clear(p.interned)
		p.internSeq = 0
	}
	p.Pos = best.end
	return best
}

// valuesEqual reports whether two typed values are equal, comparing at most *budget pairs of
// composites (false beyond), by the rule of nodesEqualAt: two values that are one value are equal
// without a look inside; every other pair of composites (a tuple or list node or value, a string node,
// an error or missing value, a struct value) counts one pair before its parts compare; ints, strings
// and bools compare by ==. The representation state of a value (whether it is fresh, the published
// node of a match cell) is not part of it. A string node, an error value and a missing value are made
// by terminals, a tuple or list by none, and a tuple node's captures are output exactly when the
// parse keeps source information; these answers are constants of the Go types and of the parse, so
// they need no comparison. A struct value compares by the method TEqual that the generator prints
// for its type (tequaler). Any other value is equal to no other value, which only evaluates again
// what the parse could have reused.
func (p *Parser) valuesEqual(a, b any, budget *int) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int:
		y, ok := b.(int)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case *TSeq:
		y, ok := b.(*TSeq)
		if !ok || !tequalRef(x, y, budget) {
			return ok && x == y
		}
		if x.Typ != y.Typ || x.nt != y.nt || x.Start != y.Start || x.End != y.End ||
			len(x.Kids) != len(y.Kids) || len(x.fields) != len(y.fields) {
			return false
		}
		for i := range x.Kids {
			if !p.valuesEqual(x.Kids[i], y.Kids[i], budget) {
				return false
			}
		}
		for i := range x.fields {
			if x.fields[i].name != y.fields[i].name || !p.valuesEqual(x.fields[i].val, y.fields[i].val, budget) {
				return false
			}
		}
		return true
	case *TMatch:
		y, ok := b.(*TMatch)
		if !ok || !tequalRef(x, y, budget) {
			return ok && x == y
		}
		return x.Value == y.Value && x.start == y.start && x.end == y.end && x.Nt == y.Nt
	case *TMatchV:
		y, ok := b.(*TMatchV)
		if !ok || !tequalRef(x, y, budget) {
			return ok && x == y
		}
		return x.Value == y.Value && x.Nt == y.Nt
	case *TError:
		y, ok := b.(*TError)
		if !ok || !tequalRef(x, y, budget) {
			return ok && x == y
		}
		return x.Span == y.Span && x.Message == y.Message
	case *TMissing:
		y, ok := b.(*TMissing)
		if !ok || !tequalRef(x, y, budget) {
			return ok && x == y
		}
		return x.Span == y.Span && x.Expected == y.Expected && x.Message == y.Message
	case tequaler:
		return a == b || x.TEqual(b, budget)
	}
	return false
}

// tequalRef reports whether the distinct, non-nil values x and y of one Go type are a pair of
// composites to compare by their parts, which it counts toward *budget; it is false for one value
// (equal), a nil one, and a pair beyond the budget (both different), which the caller tells apart by
// x == y.
func tequalRef[T any](x, y *T, budget *int) bool {
	if x == y || x == nil || y == nil {
		return false
	}
	*budget--
	return *budget >= 0
}

// tequaler is a struct value of the generated code, whose TEqual reports whether it equals o, at most
// *budget pairs of composites, as valuesEqual compares (the generator prints it for each struct type).
type tequaler interface {
	TEqual(o any, budget *int) bool
}
