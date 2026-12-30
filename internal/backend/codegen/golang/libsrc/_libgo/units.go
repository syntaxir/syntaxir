package libgo

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Logical compute units (design record 076): a parser generated with them (Generator.Logical)
// counts the logical events of a parse in Parser.Units. The call protocol (Call, InvokePlain and
// the printed compositions they run) adds the calls of rules, their keys, the steps of growths and
// the entries of recovered errors taken; the generated code adds the calls it makes directly and the
// input that terminals advance over; the library adds what its matchers advance over and the other
// sized events (values built, string comparisons, the syntax error built). The counter is compared
// with the compute limit, and the context and the memory count are observed, only at checks: on
// cycles (calls of recursive rules, steps of growths and loop iterations), after sized events and at
// the end of the parse. The charges of the budget control are not made: the control of such a parse
// holds the memory limit only, which the checks observe.

// unitsState is the state of the counter of a parse with logical units.
type unitsState struct {
	on    bool
	limit uint64 // the resolved compute limit; 0 sets none
	// adaptive is set for a stream under its default limit, which rises with the furthest position
	// the parse demands (unitsDemand).
	adaptive bool
	// passDefault is set for a parse whose compute limit is the default, which caps each pass on its
	// own (spec/runtime/parsing.md#default-limits): the limit is passBase, the units that the passes
	// before the current one spent, plus the default of the current pass, and unitsDemand and the
	// count of a lazy input keep that base. An explicit limit caps the sum of the passes, with
	// passDefault clear.
	passDefault bool
	passBase    uint64
	// lazy is the input whose code points the parse has not counted, under a default limit that is
	// the budget of a lower bound of them (parseOptions.lazyCount).
	lazy lazyCount
	ctx  context.Context
	// mem is the control that holds a finite memory limit, nil for none.
	mem *BudgetControl
	// obsAt is the count at which the next check observes the context and the memory count.
	obsAt uint64
	// polls counts the steps of work that count no unit (poll) since the last observation they made.
	polls uint64
	out   *uint64 // where the end of the parse reports the count (WithComputeReport)
	memo  *string // where the end of the parse reports the memo (SetMemoReport)
}

// memoReport is where the next parse with logical units stores the state of its memo (SetMemoReport).
var memoReport atomic.Pointer[string]

// SetMemoReport makes the parses that start after it, and that count logical units, store in *out,
// when they end without being stopped, the state of their memo that later calls read: the policy
// counts of each rule, the positions where each rule was called (the seen marks) and the stored
// entries, each chain in its order. A nil out stops the reports. It is a hook for the tests of
// logical units, which compare the memo between parsers that must leave the same state: it holds
// one destination for the whole process, so a test that uses it runs no parse beside it.
//
// SetMemoReport is for generated parsers; not a stable API.
func SetMemoReport(out *string) { memoReport.Store(out) }

// storageReport is where the parses store the storage counts of their nodes (SetStorageReport).
var storageReport atomic.Pointer[valueimpl.StorageCounts]

// SetStorageReport makes the Node parses that end after it store in *out the counts of the storage
// that their nodes took outside the parse's slabs, as the parser state counts them
// (valueimpl.StorageCounts), and a nil out stops the reports. It is a hook for the tests that
// compare the counts of generated parsers with those of the engines: it holds one destination for
// the whole process, so a test that uses it runs no parse beside it.
//
// SetStorageReport is for generated parsers; not a stable API.
func SetStorageReport(out *valueimpl.StorageCounts) { storageReport.Store(out) }

// startUnits starts the counter of a parse with the options o.
func (p *Parser) startUnits(o parseOptions) {
	if !o.controls {
		p.units = unitsState{}
		p.UnitsCheck = math.MaxUint64
		return
	}
	p.Units = 0
	p.units = unitsState{on: true, limit: o.unitsLimit, adaptive: o.unitsAdaptive, passDefault: o.unitsDefault, lazy: o.lazyCount, ctx: o.unitsCtx, obsAt: budgetCheckInterval, out: o.computeOut, memo: memoReport.Load()}
	p.units.mem = p.Control.memoryControl()
	if p.units.ctx != nil {
		if p.units.ctx.Done() == nil {
			p.units.ctx = nil
		} else if err := contextErr(p.units.ctx); err != nil {
			panic(fatal{err: err})
		}
	}
	p.setUnitsCheck()
}

// passBudget returns the default compute limit of the current pass for an input of n units: the units
// of the passes before it (passBase) plus the default of n (defaultBudget), at most Unlimited - 1.
func (u *unitsState) passBudget(n uint64) uint64 {
	return min(saturatingAdd(u.passBase, defaultBudget(n)), math.MaxUint64-1)
}

// addPass starts the compute limit of a further pass, the recovery pass, which reads the same input,
// after passes that spent the units spent: an explicit limit caps the sum of the passes and stays as
// it is, and under the default the new pass has a limit of its own, the default of the input past
// the units spent so far.
func (u *unitsState) addPass(spent uint64) {
	if !u.passDefault {
		return
	}
	one := u.limit - u.passBase
	u.passBase = spent
	u.limit = min(saturatingAdd(spent, one), math.MaxUint64-1)
}

// setUnitsCheck sets the count above which a check looks at the limit, the context and the memory
// count.
func (p *Parser) setUnitsCheck() {
	c := uint64(math.MaxUint64)
	if p.units.limit != 0 {
		c = p.units.limit
	}
	if p.units.observes() && p.units.obsAt-1 < c {
		c = p.units.obsAt - 1
	}
	p.UnitsCheck = c
}

// observes reports whether the checks of the parse observe anything beside the compute limit: a
// context that can be canceled or a finite memory limit.
func (u *unitsState) observes() bool { return u.ctx != nil || u.mem != nil }

// observeUnits observes the context, then the memory count, and starts the interval to the next
// observation again (spec/runtime/parsing.md, Checks and Interruptions).
func (p *Parser) observeUnits() {
	if p.units.ctx != nil {
		if err := contextErr(p.units.ctx); err != nil {
			panic(fatal{err: err})
		}
	}
	if p.units.mem != nil {
		p.units.mem.checkMemory()
	}
	p.units.obsAt = p.Units + budgetCheckInterval
}

// unitsExceeded stops the parse if the count exceeds the compute limit. A count past a limit of a
// lower bound of the input's length first counts the input and sets the limit of its length. The error
// reports the limit and the count of what the limit caps: the sum of the passes under an explicit
// limit, whose passBase is 0, and the pass that stops under the default, without the units of the
// passes before it (spec/runtime/parsing.md#default-limits).
func (p *Parser) unitsExceeded() {
	if p.units.limit != 0 && p.Units > p.units.limit {
		if p.units.lazy.pending() {
			p.units.limit = p.units.passBudget(p.units.lazy.count(p.units.ctx))
			p.units.lazy = lazyCount{}
			if p.Units <= p.units.limit {
				return
			}
		}
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitCompute, Limit: p.units.limit - p.units.passBase, Used: p.Units - p.units.passBase, Hotspot: p.Observation.hotspot()}})
	}
}

// PollUnits is the slow path of a check of the counter, which the generated code makes when the
// count passes UnitsCheck: once at least budgetCheckInterval units have been counted since the last
// observation it observes the context, then the memory count, and it stops the parse if the count
// exceeds the limit. An error of the context wins over the memory limit, and both over the compute
// limit.
//
// PollUnits is for generated parsers; not a stable API.
func (p *Parser) PollUnits() {
	if !p.units.on {
		p.UnitsCheck = math.MaxUint64
		return
	}
	if p.units.observes() && p.Units >= p.units.obsAt {
		p.observeUnits()
	}
	p.unitsExceeded()
	p.setUnitsCheck()
}

// poll is a step of work that counts no unit (budget.poll), such as a reused element of a run, which
// does not advance the count: it observes the context and the memory count after each
// budgetCheckInterval of these steps.
func (p *Parser) poll() {
	if !p.units.observes() {
		return
	}
	if p.units.polls++; p.units.polls >= budgetCheckInterval {
		p.units.polls = 0
		p.observeUnits()
		p.setUnitsCheck()
	}
}

// reportUnits stores the units the parse counted in its report (WithComputeReport). Each driver
// defers it right after startUnits, so that every end of the parse reports, as the contract of the
// report requires: a success, a syntax error, a stop by a limit or a context, and an error that an
// action raises, which leaves the parse without its end check.
func (p *Parser) reportUnits() {
	if p.units.out != nil {
		*p.units.out = p.Units
	}
}

// endUnits makes the check at the end of a parse, which counts the syntax error it builds if failed:
// it observes the context and the memory count whatever the interval, then compares the count.
func (p *Parser) endUnits(failed bool) {
	if !p.units.on {
		return
	}
	if failed && !p.recovery {
		// The syntax error of a failed parse is an event of one unit. A recovery pass that fails builds
		// none: the parse leaves the strict pass's error (passError).
		p.Units++
	}
	p.observeUnits()
	p.unitsExceeded()
}

// unitsDemand is the check of a stream under its default limit before it demands the input up to
// the position n (spec/runtime/parsing.md, Checks and Interruptions, check 5): it compares the
// events counted so far with the limit before the demand, then raises the limit to the default of n
// units (defaultBudget). The counter holds every event before the demand: a terminal counts the input
// it advances over once it has matched, before it demands more, and a literal is one event when it
// has matched, so the demands inside it come before it. Under any other limit a demand checks
// nothing.
func (p *Parser) unitsDemand(n int) {
	if !p.units.adaptive || n <= 0 {
		return
	}
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if b := p.units.passBudget(uint64(n)); b > p.units.limit {
		p.units.limit = b
		p.setUnitsCheck()
	}
}

// demandCheck is the check of a parse before a demand at which an error or a panic of the reader or the
// Input limit may end it (spec/runtime/parsing.md, Checks and Interruptions, check 6): it observes the
// context, then the memory count, whatever the interval, then compares the count with the compute limit.
// A parse whose count is past the limit ends with the limit whatever the demand yields. The count is
// that at the demand: a guard that skips an alternative reads the input for its test before it counts
// the calls and the trivia that it skips, which the check of such a read does not see. In a parse that
// observes nothing, a count within the limit costs one comparison.
func (p *Parser) demandCheck() {
	switch {
	case !p.units.on:
		p.Control.Check()
		return
	case p.units.observes():
		p.observeUnits()
	case p.Units <= p.UnitsCheck:
		return
	}
	p.unitsExceeded()
	p.setUnitsCheck()
}

// unitsObserve observes the context, then the memory count, whatever the units counted since they
// were last observed, as a stream does around the delivery of an element, and starts the interval to
// the next observation again.
func (p *Parser) unitsObserve() {
	p.observeUnits()
	p.setUnitsCheck()
}

// unitsSized counts a sized event of n units and checks the counter, before the work it covers.
func (p *Parser) unitsSized(n int) {
	if !p.units.on {
		return
	}
	p.Units += uint64(n)
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
}

// valueUnits counts the n units of a sized event of a value (the bytes a string comparison or
// concatenation covers) when the parse counts logical compute units, and reports whether it does: a
// shared mechanism (value_spend.go, action_value.go) then neither charges the budget for the event nor
// reads the bytes in chunks.
func (p *Parser) valueUnits(n int) bool {
	if !p.units.on {
		return false
	}
	p.unitsSized(n)
	return true
}

// SkipUnits counts the n units of the events that a skipped alternative would have made before its
// first terminal fails, none of them of a memoized rule: one for each call. It checks the counter.
//
// SkipUnits is for generated parsers; not a stable API.
func (p *Parser) SkipUnits(n uint64) {
	p.Units += n
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
}

// SkipRunUnits is SkipUnits for a guard through trivia: n units for the calls on the way and the
// position units of the run of the trivia, from the offset from to the current offset.
//
// SkipRunUnits is for generated parsers; not a stable API.
func (p *Parser) SkipRunUnits(n uint64, from int) {
	p.SkipUnits(n + p.unitsIn(from, p.Pos))
}

// SkipCall makes the effects of a call of the memoized rule r that a skipped alternative would
// have made at the position: the call is the alternative's only call, and fails at r's first
// terminal, whose expectation is exp (skipCalls).
//
// SkipCall is for generated parsers; not a stable API.
func (p *Parser) SkipCall(r *Rule, exp ExpID) {
	p.skipCalls([]*Rule{r}, exp)
}

// SkipCalls makes the effects of the calls of rules that a skipped alternative would have made at
// the position: each rule calls the next before its first terminal, and the last fails at its
// first terminal, whose expectation is exp (skipCalls).
//
// SkipCalls is for generated parsers; not a stable API.
func (p *Parser) SkipCalls(exp ExpID, rules ...*Rule) {
	p.skipCalls(rules, exp)
}

// SkipCallsTraced is SkipCalls in a traced rule body: the entries it stores hold the end of the input
// that the skipped calls would examine. want is the first character of their first terminal if that is
// a literal, and -1 if it is a class. The calls are all at the position, and each examines only what
// the terminal examines to fail (failEnd), so one end is that of every call. The guard examined that
// input at the position, so the enclosing call has recorded it.
//
// SkipCallsTraced is for generated parsers; not a stable API.
func (p *Parser) SkipCallsTraced(exp ExpID, want rune, rules ...*Rule) {
	enclosing := p.docExamined
	p.docExamined = p.failEnd(want)
	p.skipCalls(rules, exp)
	p.docExamined = enclosing
}

// failEnd returns the end of the input that a terminal which fails at its first character at the
// position examined: a literal that begins with want, or a class if want is -1. A class decodes the
// character. A literal compares it (compareChar): in code points it examines the character, and in
// bytes the bytes up to the first that differs, except for U+FFFD, which it decodes. The end of the
// input counts as the unit at its position. The guard that rejected the character has read this input,
// so failEnd reads what is loaded and demands nothing of a stream.
func (p *Parser) failEnd(want rune) int {
	var b []byte
	var in string
	if s := p.Stream; s != nil {
		b = s.bs[p.Pos-s.base:]
	} else {
		in = p.Src[p.Pos:p.n]
	}
	if len(b)+len(in) == 0 {
		return p.Pos + 1
	}
	if want < 0 || want == utf8.RuneError || p.unit == sxirinput.CodePoints {
		if b != nil {
			_, size := utf8.DecodeRune(b)
			return p.readEndBytes(b, p.Pos, size)
		}
		_, size := utf8.DecodeRuneInString(in)
		return p.readEnd(in, p.Pos, size)
	}
	var enc [utf8.UTFMax]byte
	n := utf8.EncodeRune(enc[:], want)
	k := 0
	for k < n-1 && (k < len(b) && b[k] == enc[k] || k < len(in) && in[k] == enc[k]) {
		k++
	}
	return p.Pos + k + 1
}

// skipCalls makes the effects that the calls of rules make when the first terminal of the last
// fails at the position with the expectation exp, as the evaluation makes them (Call): each call
// counts its unit, and a call of a memoized rule the units of its key, checked where the evaluation
// checks them. In an observed parse docExamined is the end that the calls examine (SkipCallsTraced),
// which the entries they store hold. A memoized rule records its first call (FirstCall). An
// entry that answers the call ends it, merging the entry's expectations, and the calls it would make
// are not made: when the memoization of the call is deferred, an entry of the strict memo that a deferred
// call may read (AnswersDeferred), which stores nothing, and otherwise an entry of the memo of the parse
// or one that the call adopts from the strict memo (strictLookup). A deferred call without one stores
// nothing and makes the calls after it; otherwise the rest of the calls run in a record of
// their own, and the call stores the failure entry with that record's expectations, after those of
// the calls inside it. The failing terminal records exp. The calls are outside every left-recursion
// context, and outside Documents: a Document's guards skip no call of a rule that it memoizes.
func (p *Parser) skipCalls(rules []*Rule, exp ExpID) {
	if len(rules) == 0 {
		p.Expect(p.Pos, exp)
		return
	}
	r := rules[0]
	p.Units++
	if r.Rec && p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !r.Memo {
		p.skipCalls(rules[1:], exp)
		return
	}
	p.KeyUnits(r)
	if p.FirstCall(r) {
		if p.AnswersDeferred(r) {
			if e := p.strictAnswer(r, p.Pos, 0, p.memoEnv(r)); e != nil {
				p.MergeExpected(int(e.far), e.exps())
				return
			}
		}
		p.skipCalls(rules[1:], exp)
		return
	}
	start := p.Pos
	env := p.memoEnv(r)
	e := p.memoGet(r.Id, start, 0, env, false)
	if e == nil && p.strictMemo != nil {
		e, _ = p.strictLookup(r, nil, start, 0, env, false)
	}
	if e != nil && (!e.silent || p.Silent > 0) {
		p.MergeExpected(int(e.far), e.exps())
		return
	}
	m := p.Isolate(start)
	p.skipCalls(rules[1:], exp)
	far, inner := p.Unisolate(m)
	kept := p.Keep(inner)
	entry := p.memo.alloc()
	entry.node, entry.next = nil, nil
	entry.reset(memoSide{end: int32(start), silent: p.Silent > 0})
	entry.setRecs(&p.memo.sides, p.RecSince(len(p.Recovered)))
	entry = p.memoPut(r.Id, start, 0, env, false, entry)
	if !(p.Silent > 0) || entry.silent {
		entry.far = int32(far)
		entry.setExps(&p.memo.sides, kept)
		if usedFeatures&featureObserve != 0 && p.track {
			entry.examined = uint32(p.docExamined)
		}
	}
	p.MergeExpected(far, inner)
}

// SkipCall is Parser.SkipCall for the typed library, whose memo it stores in.
func (p *TParser) SkipCall(r *Rule, exp ExpID) {
	p.skipCalls([]*Rule{r}, exp)
}

// SkipCalls is Parser.SkipCalls for the typed library, whose memo it stores in.
func (p *TParser) SkipCalls(exp ExpID, rules ...*Rule) {
	p.skipCalls(rules, exp)
}

// SkipCallsTraced is Parser.SkipCallsTraced for the typed library, whose memo it stores in.
func (p *TParser) SkipCallsTraced(exp ExpID, want rune, rules ...*Rule) {
	enclosing := p.docExamined
	p.docExamined = p.failEnd(want)
	p.skipCalls(rules, exp)
	p.docExamined = enclosing
}

// skipCalls is Parser.skipCalls for the typed library, as the entries of typed rules and CallMemo
// make the calls.
func (p *TParser) skipCalls(rules []*Rule, exp ExpID) {
	if len(rules) == 0 {
		p.Expect(p.Pos, exp)
		return
	}
	r := rules[0]
	p.Units++
	if r.Rec && p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !r.Memo {
		p.skipCalls(rules[1:], exp)
		return
	}
	p.KeyUnits(r)
	if p.FirstCall(r) {
		if p.AnswersDeferred(r) {
			if e := p.strictAnswer(r, p.Pos, 0, p.memoEnv(r)); e != nil {
				p.MergeExpected(int(e.far), e.exps())
				return
			}
		}
		p.skipCalls(rules[1:], exp)
		return
	}
	start := p.Pos
	env := p.memoEnv(r)
	e := p.memoGet(r.Id, start, 0, env, false)
	if e == nil && p.strictTyped != nil {
		e, _ = p.strictLookup(r, nil, start, 0, env, false)
	}
	if e != nil && (!e.silent || p.Silent > 0) {
		p.MergeExpected(int(e.far), e.exps())
		return
	}
	m := p.Isolate(start)
	p.skipCalls(rules[1:], exp)
	far, inner := p.Unisolate(m)
	kept := p.Keep(inner)
	entry := p.memoSlab.one()
	entry.val, entry.next = nil, nil
	entry.reset(memoSide{end: int32(start), silent: p.Silent > 0})
	entry.setRecs(&p.memoSides, p.RecSince(len(p.Recovered)))
	entry = p.memoPut(r.Id, start, 0, env, false, entry)
	if !(p.Silent > 0) || entry.silent {
		entry.far = int32(far)
		entry.setExps(&p.memoSides, kept)
		if usedFeatures&featureObserve != 0 && p.track {
			entry.examined = uint32(p.docExamined)
		}
	}
	p.MergeExpected(far, inner)
}

// callUnit counts the unit of a call that does not go through Call, and checks the counter if the
// rule is on a cycle of the call graph (rec), as the call protocol does.
func (p *Parser) callUnit(rec bool) {
	p.Units++
	if rec && p.Units > p.UnitsCheck {
		p.PollUnits()
	}
}

// KeyUnits counts the key of a call of the memoized rule r, and checks the counter if it counts any.
// A parse that does not count logical units leaves its key unread.
//
// KeyUnits is for generated parsers; not a stable API.
func (p *Parser) KeyUnits(r *Rule) {
	if p.units.on && len(r.varSlots) > 0 {
		p.unitsSized(int(p.keySize(r)))
	}
}

// The matchers of logical units below count the input they advance over. A parse that tracks the
// examined input (a Document, or an observed parse, which runs the traced bodies) matches with the
// traced form, which records it also on a stream; any other parse with the ordinary form.

// MatchLiteralLogical is MatchLiteralOrdinary, or MatchLiteralTraced in a parse that tracks the
// examined input, that counts the input it advances over.
//
// MatchLiteralLogical is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralLogical(rs []rune, text string, desc ExpID, build bool) (v *valueimpl.Node, ok bool) {
	if literalsInPlace && p.UntrackedInPlace && !build {
		// The in-place comparison that a parser prints for a short literal, so that a parser that
		// prints none loses only the call. A literal without U+FFFD matches where its text is the
		// input's and is as wide as its code points, or its bytes in the Bytes unit.
		if !p.hasLiteralPrefix(text) {
			p.Expect(p.Pos, desc)
			return nil, false
		}
		p.Pos += len(text)
		p.Units += uint64(len(rs) + (len(text)-len(rs))&p.WideMask)
		return nil, true
	}
	start := p.Pos
	if p.track {
		v, ok = p.MatchLiteralTraced(rs, text, desc, build)
	} else {
		v, ok = p.MatchLiteralOrdinary(rs, text, desc, build)
	}
	if ok {
		p.Units += p.unitsIn(start, p.Pos)
	}
	return v, ok
}

// MatchLiteralReplacementLogical is MatchLiteralLogical for a literal that has U+FFFD
// (MatchLiteralReplacement).
//
// MatchLiteralReplacementLogical is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralReplacementLogical(rs []rune, text string, desc ExpID, build bool) (v *valueimpl.Node, ok bool) {
	start := p.Pos
	if p.track {
		v, ok = p.MatchLiteralReplacementTraced(rs, text, desc, build)
	} else {
		v, ok = p.MatchLiteralReplacementOrdinary(rs, text, desc, build)
	}
	if ok {
		p.Units += p.unitsIn(start, p.Pos)
	}
	return v, ok
}

// MatchLiteralFoldLogical is MatchLiteralFoldOrdinary, or MatchLiteralFoldTraced in a parse that
// tracks the examined input, that counts the input it advances over.
//
// MatchLiteralFoldLogical is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralFoldLogical(rs []rune, desc ExpID, build bool) (v *valueimpl.Node, ok bool) {
	start := p.Pos
	if p.track {
		v, ok = p.MatchLiteralFoldTraced(rs, desc, build)
	} else {
		v, ok = p.MatchLiteralFoldOrdinary(rs, desc, build)
	}
	if ok {
		p.Units += p.unitsIn(start, p.Pos)
	}
	return v, ok
}

// MatchAnyLogical is MatchAnyOrdinary, or MatchAny in a parse that tracks the examined input, that
// counts the input it advances over.
//
// MatchAnyLogical is for generated parsers; not a stable API.
func (p *Parser) MatchAnyLogical(build bool) (v *valueimpl.Node, ok bool) {
	start := p.Pos
	if p.track {
		v, ok = p.MatchAny(build)
	} else {
		v, ok = p.MatchAnyOrdinary(build)
	}
	if ok {
		p.Units += p.unitsIn(start, p.Pos)
	}
	return v, ok
}

// ClassFastLogical is ClassFast that counts the character it consumes.
//
// ClassFastLogical is for generated parsers; not a stable API.
func (p *TParser) ClassFastLogical(c *Class) bool {
	if p.ClassFast(c) {
		p.Units++
		return true
	}
	return false
}

// ClassSkipLogical is ClassSkip that counts the character it consumes.
//
// ClassSkipLogical is for generated parsers; not a stable API.
func (p *TParser) ClassSkipLogical(c *Class, id ExpID) bool {
	start := p.Pos
	if p.ClassSkip(c, id) {
		p.Units += p.unitsIn(start, p.Pos)
		return true
	}
	return false
}

// ClassesSkipLogical is ClassesSkip that counts the characters it consumes, also those of the
// classes that match before one fails. On a stream it counts each character before the demand of the
// next, at which the reader may end the parse.
//
// ClassesSkipLogical is for generated parsers; not a stable API.
func (p *TParser) ClassesSkipLogical(steps []ClassStep) bool {
	if p.Stream != nil {
		for i := range steps {
			if !p.ClassSkipLogical(steps[i].C, steps[i].ID) {
				return false
			}
		}
		return true
	}
	start := p.Pos
	ok := p.ClassesSkip(steps)
	p.Units += p.unitsIn(start, p.Pos)
	return ok
}

// SkipTerminalLogical is SkipTerminal that counts the input that each of its terminals advances over,
// again after the program backtracks.
//
// SkipTerminalLogical is for generated parsers; not a stable API.
func (p *TParser) SkipTerminalLogical(t *TerminalProgram) bool {
	return p.skipTerminalL(t, 0)
}

func (p *TParser) skipTerminalL(t *TerminalProgram, pc int) bool {
	code := t.Code
	switch code[pc] {
	case TerminalClass:
		c := t.Classes[code[pc+2]]
		start := p.Pos
		if p.ClassFast(c) || p.classSkip(c, ExpID(code[pc+3])) {
			p.Units += p.unitsIn(start, p.Pos)
			return true
		}
		return false
	case TerminalLiteral:
		lit := &t.Literals[code[pc+2]]
		start := p.Pos
		ok := p.matchTerminalText(lit, ExpID(code[pc+3]))
		if ok {
			p.Units += p.unitsIn(start, p.Pos)
		}
		return ok
	case TerminalSeq:
		return p.skipTerminalSeqL(t, pc+2, pc+int(code[pc+1]))
	case TerminalChoice:
		return p.skipTerminalChoiceL(t, pc)
	case TerminalOptional:
		start := p.Pos
		if !p.skipTerminalL(t, pc+2) {
			p.Pos = start
		}
		return true
	case TerminalNot:
		start := p.Pos
		p.Silent++
		ok := p.skipTerminalL(t, pc+2)
		p.Silent--
		p.Pos = start
		return !ok
	}
	panic("sxir: unknown terminal operation")
}

func (p *TParser) skipTerminalSeqL(t *TerminalProgram, pc, end int) bool {
	code := t.Code
	for ; pc < end; pc += int(code[pc+1]) {
		if !p.skipTerminalL(t, pc) {
			return false
		}
	}
	return true
}

func (p *TParser) skipTerminalChoiceL(t *TerminalProgram, pc int) bool {
	code := t.Code
	start, end := p.Pos, pc+int(code[pc+1])
	var ch rune
	size, peeked, more := 0, false, false
	k := pc + 3
	if slot := code[pc+2]; slot != TerminalNoTable && (p.Silent > 0 || start < p.farthest) {
		if ch, more = p.asciiAt(); more {
			size = 1
		} else {
			ch, size, more = p.PeekOrdinary()
		}
		peeked = true
		if table := &t.tables[slot]; table.ok && more && uint32(ch) < 128 {
			for _, at := range table.alts[table.at[ch]:table.at[ch+1]] {
				if p.skipTerminalAltL(t, pc+int(at), size) {
					return true
				}
				p.Pos = start
			}
			k = pc + int(table.end)
		}
	}
	for ; k < end; k += int(code[k+1]) {
		if op := code[k]; op == TerminalGuard || op == TerminalGuardClass {
			if !peeked {
				if ch, more = p.asciiAt(); more {
					size = 1
				} else {
					ch, size, more = p.PeekOrdinary()
				}
				peeked = true
			}
			if !more || !t.Classes[code[k+2]].Has(ch) {
				p.Expect(start, ExpID(code[k+3]))
				continue
			}
			if p.skipTerminalAltL(t, k, size) {
				return true
			}
		} else if p.skipTerminalL(t, k) {
			return true
		}
		p.Pos = start
	}
	return false
}

func (p *TParser) skipTerminalAltL(t *TerminalProgram, pc, size int) bool {
	code := t.Code
	if code[pc] == TerminalGuardClass {
		p.Pos += size
		p.Units += p.width(size)
		return p.skipTerminalSeqL(t, pc+4, pc+int(code[pc+1]))
	}
	return p.skipTerminalL(t, pc+4)
}

// MakeErrorLogical is MakeError that counts the syntax error it builds for a recovery, an event of one
// compute unit (flow.makeError).
//
// MakeErrorLogical is for generated parsers; not a stable API.
func (p *Parser) MakeErrorLogical(pos int, expected []ExpID) *sxirvalue.SyntaxError {
	p.Units++
	return p.MakeError(pos, expected)
}

// ActionHullLogical is ActionHull that counts one unit for each element of the list or tuple it builds.
//
// ActionHullLogical is for generated parsers; not a stable API.
func (p *Parser) ActionHullLogical(c *ActCtx, tuple bool, kids []*valueimpl.Node) *valueimpl.Node {
	p.unitsSized(len(kids))
	return p.ActionHull(c, tuple, kids)
}

// ActionHullLogical is the typed ActionHull that counts one unit for each element it builds.
func (p *TParser) ActionHullLogical(c *TActCtx, tuple bool, kids []any) TVal {
	p.unitsSized(len(kids))
	return p.ActionHull(c, tuple, kids)
}

// TextEqualLogical is TextEqual that counts the length of the shorter string.
//
// TextEqualLogical is for generated parsers; not a stable API.
func (p *Parser) TextEqualLogical(l, r string) bool {
	p.unitsSized(min(len(l), len(r)))
	return l == r
}

// NewListLogical is NewList for the list that map makes of a projection: it counts the elements that
// map visits and those of the list it builds.
//
// NewListLogical is for generated parsers; not a stable API.
func (c *ActCtx) NewListLogical(items []*valueimpl.Node) *valueimpl.Node {
	c.P.unitsSized(2 * len(items))
	return c.NewList(items)
}

// NewListLogical is the typed NewList that counts as ActCtx.NewListLogical does.
func (c *TActCtx) NewListLogical(items []any) any {
	c.P.unitsSized(2 * len(items))
	return c.NewList(items)
}

// UnitsSized counts a sized event of n units and checks the counter.
//
// UnitsSized is for generated parsers; not a stable API.
func (p *Parser) UnitsSized(n int) { p.unitsSized(n) }

// UnitsOfItems counts k units for each element of the list or tuple v, and checks the counter.
//
// UnitsOfItems is for generated parsers; not a stable API.
func (p *Parser) UnitsOfItems(v any, k int) {
	if n, ok := valLen(v); ok {
		p.unitsSized(k * n)
	}
}

// UnitsOfItems is the typed Parser.UnitsOfItems.
func (p *TParser) UnitsOfItems(v any, k int) {
	if items, ok := tvalItems(v); ok {
		p.unitsSized(k * len(items))
	}
}

// reportMemo stores the report of SetMemoReport, with the lines of the entries of the memo that
// the parse stored them in.
func (p *Parser) reportMemo(entries []string) {
	if !p.units.on || p.units.memo == nil {
		return
	}
	var b strings.Builder
	t := &p.memo
	for s, c := range t.calls {
		fmt.Fprintf(&b, "policy %d: calls %d repeats %d eager %t\n", s, c.calls, c.repeats, c.eager)
	}
	for s := 0; s < t.stride; s++ {
		var at []int
		for pos := 0; pos <= p.n; pos++ {
			if t.isSeen(pos, s) {
				at = append(at, pos)
			}
		}
		if len(at) > 0 {
			fmt.Fprintf(&b, "seen %d: %v\n", s, at)
		}
	}
	for _, l := range entries {
		b.WriteString(l)
	}
	*p.units.memo = b.String()
}

// isSeen reports whether the rule with the seen index s was called at pos (markSeen).
func (t *memoTable) isSeen(pos, s int) bool {
	if t.sparse {
		if s >= len(t.pages) || pos>>10 >= len(t.pages[s].pages) {
			return false
		}
		page := t.pages[s].pages[pos>>10]
		return page != nil && page[(pos>>6)&15]&(uint64(1)<<(pos&63)) != 0
	}
	i := pos*t.stride + s
	return i>>6 < len(t.seen) && t.seen[i>>6]&(uint64(1)<<(i&63)) != 0
}

// memoLines returns the lines of the report of SetMemoReport for the entries of the memo of a
// Node parse: per position, its chain in order, with the number of Document edits each entry
// accounts for.
func (p *Parser) memoLines() []string {
	var out []string
	t := &p.memo
	for i, e := range t.slots {
		pos := i
		if i >= t.gap {
			pos -= t.gapLen
		}
		for ; e != nil; e = e.next {
			out = append(out, fmt.Sprintf("entry %d: rule %d min %d env %v ok %t end %d silent %t far %d expected %v errs %d vgen %d present %d\n",
				pos, e.rule, e.min, e.key(), e.ok, e.end, e.silent, e.far, e.exps(), e.recs().len(), e.vgen(), e.presentSet()))
		}
	}
	return out
}

// memoLines is Parser.memoLines for the memo of a typed parse.
func (p *TParser) memoLines() []string {
	var out []string
	for i, e := range p.memoSlots {
		pos := i
		if i >= p.memoGap.gap {
			pos -= p.memoGap.gapLen
		}
		for ; e != nil; e = e.next {
			out = append(out, fmt.Sprintf("entry %d: rule %d min %d env %v ok %t end %d silent %t far %d expected %v errs %d vgen %d present %d\n",
				pos, e.rule, e.min, e.key(), e.ok, e.end, e.silent, e.far, e.exps(), e.recs().len(), e.vgen(), e.presentSet()))
		}
	}
	return out
}
