package libgo

import (
	"context"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The default budget of a parse is defaultBudgetPerUnit for each unit of input, and at least
// defaultBudgetFloor.
const (
	defaultBudgetFloor   = 1 << 20
	defaultBudgetPerUnit = 1024
)

// defaultBudget returns the budget of a parse whose Compute is zero, for an input of n units of the
// position unit of the parse. It counts the work that a parse of the input from scratch does; the
// work that only a Document does is left out of it (documentWork).
func defaultBudget(n uint64) uint64 {
	if n > math.MaxUint64/defaultBudgetPerUnit {
		return math.MaxUint64 - 1
	}
	return max(defaultBudgetFloor, n*defaultBudgetPerUnit)
}

// inputUnits returns the length of s in units of the position unit. Below the size at which the
// default budget leaves its floor the byte length stands in for the count of code points, which it
// bounds from above.
func inputUnits(s string, unit sxirinput.PositionUnit) uint64 {
	if unit == sxirinput.Bytes || len(s) <= defaultBudgetFloor/defaultBudgetPerUnit {
		return uint64(len(s))
	}
	return uint64(utf8.RuneCountInString(s))
}

// lazyInputUnits returns a lower bound of the code points of s, ⌈len(s)/4⌉ since a character of
// UTF-8 has at most four bytes, and reports whether it can give a smaller default budget than their
// count (defaultBudget): a parse in code points under the default budget starts with the budget of the
// bound and counts the code points only when its units pass it (Parser.resolveInputCount), so that
// the decision and the LimitError are those of the exact budget. With the default of today the count
// waits until the parse has counted more than 256 units per byte of its input.
func lazyInputUnits(s string) (uint64, bool) { return lazyBound(uint64(len(s))) }

// lazyBound is lazyInputUnits for an input of n bytes.
func lazyBound(n uint64) (uint64, bool) {
	if n <= defaultBudgetFloor/defaultBudgetPerUnit {
		return n, false
	}
	lower := (n + utf8.UTFMax - 1) / utf8.UTFMax
	// The count lies between the bound and the byte length: where both give the same budget, so does
	// the count, and nothing is pending.
	return lower, defaultBudget(lower) != defaultBudget(n)
}

// limitsDisabled reports whether l needs no control: Compute and Memory are zero or Unlimited. Input is
// checked against the length of the input and Depth by the parser, so neither needs one.
func limitsDisabled(l sxirruntime.Limits) bool {
	return (l.Compute == 0 || l.Compute == sxirruntime.Unlimited) && (l.Memory == 0 || l.Memory == sxirruntime.Unlimited)
}

// mergeLimits returns l with every nonzero field of o in place of the field of l: the limits of a
// later WithLimits over those of an earlier one. A zero field of o keeps the field of l.
func mergeLimits(l, o sxirruntime.Limits) sxirruntime.Limits {
	return sxirruntime.Limits{Compute: nonzero(o.Compute, l.Compute), Memory: nonzero(o.Memory, l.Memory), Input: nonzero(o.Input, l.Input), Depth: nonzero(o.Depth, l.Depth)}
}

// nonzero returns v, or def if v is zero.
func nonzero(v, def uint64) uint64 {
	if v != 0 {
		return v
	}
	return def
}

// budgetCheckInterval is the count of logical units between two observations of cancellation and
// of the memory count (PollUnits).
const budgetCheckInterval = uint64(256)

// BudgetControl is the control of a single parser invocation that has limit controls: a compute limit,
// a compute report, a context or a memory limit, so that a parse without one has none (Parser.Control
// is nil exactly when the parse runs without limit controls, as in the TypeScript library). With a
// finite memory limit it counts the memory of the parse (memoryCounts) and holds the parser state the
// memory check reads; the parser then counts memory (Parser.countsMemory). The compute limit and the
// context of a parse are its counter of logical units (unitsState), which observes the memory count
// at its polls.
// The conversion of a result to typed values runs outside that counter: its control carries the
// context of the parse as well (conversionControl), which Check observes.
//
// BudgetControl is for generated parsers; not a stable API.
type BudgetControl struct {
	limits      sxirruntime.Limits
	interrupted bool // distinguishes limit interruptions from ordinary parse errors
	// ctx is the context of the parse while its result is converted (conversionControl), nil
	// otherwise.
	ctx context.Context

	// memoryCounts are the memory the control counts itself; retained is what a typed Document
	// retains from earlier parses. The memory check adds the counters of the parser and the typed
	// state attached by attachMemory (memoryUsed).
	memoryCounts
	memP   *Parser
	memT   *TParser
	memExt memoryCounter
	// shared is the memory of the strict pass that the recovery pass keeps reachable through strict
	// entries: in a batch or stream parse those that the strict pass handed to it
	// (Parser.handStrictEntries), their keys and expectations, the records of a typed table, and the
	// storage of the strict pass's values when an entry holds one, and in a Document what the strict
	// memo refers to (holdPassStorage). sharedValues reports that the parse counts the storage of the strict pass's
	// values (strictValueBytes), which the handed entries and the checkpoint the recovery pass resumes
	// from (Parser.strictKept) may both keep, once. releasePass keeps both.
	shared       uint64
	sharedValues bool
	// memSeen is the memory count that the last memory check left, after what it released, or the count
	// at the start of the parse before the first (memoryRise).
	memSeen uint64
	// release, when not nil, drops caches of the parse that it may do without rather than stop for
	// memory: the recovery memo of a Document during its strict pass (documentState.armRelease). The
	// first check above the limit calls it, once.
	release func()
}

// newBudgetControl returns the control of the resolved limits, or nil when they set no compute or
// memory limit.
func newBudgetControl(limits sxirruntime.Limits) *BudgetControl {
	if limits.Compute == 0 && limits.Memory == 0 {
		return nil
	}
	return &BudgetControl{limits: limits}
}

// parseControl returns the control of a parse with the resolved limits, the compute report out and
// the context ctx, or nil when the parse has no limit control: no compute or memory limit, no report
// and no context that can be cancelled.
func parseControl(limits sxirruntime.Limits, out *uint64, ctx context.Context) *BudgetControl {
	if c := newBudgetControl(limits); c != nil {
		return c
	}
	if out != nil || ctx != nil && ctx.Done() != nil {
		return &BudgetControl{limits: limits}
	}
	return nil
}

// setControl makes c the control of the parse, and sets memoryLimited when c has a finite memory
// limit, once, so that the gate of the memory accounting (countsMemory) reads one field.
func (p *Parser) setControl(c *BudgetControl) {
	p.Control, p.memoryLimited = c, c != nil && c.limits.Memory != 0
}

// memoryControl returns c if it has a finite memory limit, and nil otherwise: the control that the
// steps of a conversion to typed values observe, which only a memory limit (or the context, which
// conversionControl adds) gives work to.
func (c *BudgetControl) memoryControl() *BudgetControl {
	if c == nil || c.limits.Memory == 0 {
		return nil
	}
	return c
}

// contextPanic attributes a panic to caller-owned context code rather than VM
// execution. Parse boundaries re-raise its original value after cleanup.
type contextPanic struct{ value any }

func contextErr(ctx context.Context) error {
	defer func() {
		if x := recover(); x != nil {
			switch x.(type) {
			case fatal, contextPanic:
				panic(x) // preserve engine interruption and an already attributed panic
			default:
				panic(contextPanic{value: x})
			}
		}
	}()
	return ctx.Err()
}

// Check observes, at an explicit checkpoint, the context of a conversion (conversionControl) and then
// the memory limit. It is safe on a nil receiver.
func (c *BudgetControl) Check() {
	if c == nil {
		return
	}
	if c.ctx != nil {
		if err := contextErr(c.ctx); err != nil {
			panic(fatal{err: err})
		}
	}
	if c.limits.Memory != 0 {
		c.checkMemory()
	}
}

// conversionControl returns the control that a conversion to typed values passes to the converter,
// whose steps observe it every 256 steps (Check): the control c of the parse's memory limit, which
// carries the context ctx of the parse while the conversion runs, or a control of the context alone.
// done ends the conversion: c forgets the context, so that a later parse with the same control
// observes its own.
func conversionControl(ctx context.Context, c *BudgetControl) (_ *BudgetControl, done func()) {
	c = c.memoryControl()
	if ctx == nil || ctx.Done() == nil {
		return c, func() {}
	}
	if c == nil {
		return &BudgetControl{ctx: ctx}, func() {}
	}
	c.ctx = ctx
	return c, func() { c.ctx = nil }
}

// countsMemory reports whether the parse counts the memory of the values it builds: whether it has a
// finite memory limit (memoryLimited), whose control holds the count.
func (p *Parser) countsMemory() bool { return usedFeatures&featureBudget != 0 && p.memoryLimited }

// memoControlled reports whether the memo of the parse takes the lookups and stores of a parse with
// controls (memoGetControlled, memoPutControlled), as the engine's memo does whenever the parse has
// a control: one with a memory limit, or one that counts logical compute units. A rule that only a
// Document memoizes is then looked up by the assignments of the strings of its key at a constant cost
// (identEqual), so that its hits, and with them the units the parse counts, are those of the engine. A
// Document parse takes them without a control too: the walk drops the stale entries (unlinkStale), which
// bounds the history the Document retains, and that bound does not depend on a limit.
func (p *Parser) memoControlled() bool {
	return p.Document != nil || p.countsMemory() || usedFeatures&featureBudget != 0 && p.units.on
}

// The members of the shared mechanisms (core.go) that charge their steps: in the library, as in the
// engine, the work they step through is no event of logical units (spec/runtime/parsing.md#compute-units),
// so they count nothing. A parse with limit controls counts the events of that work itself.

// spendValue is the step of the work on values done in chunks (value_spend.go).
func (p *Parser) spendValue(int) {}

// spendMemo is a step of the work of the dependency memo of left recursion (context_table.go).
func (p *Parser) spendMemo() {}

// abortParse ends the parse with the error err.
func abortParse(err error) { panic(fatal{err: err}) }

// hasLiteralPrefix reports whether the input read in place holds text at the position.
func (p *Parser) hasLiteralPrefix(text string) bool {
	if !literalsInPlace {
		return strings.HasPrefix(p.Src[p.Pos:], text)
	}
	// The first byte before the rest: a literal of one byte, and the miss of most others, take no call
	// to compare strings.
	end := p.Pos + len(text)
	if len(text) == 0 || end > len(p.Src) {
		return end <= len(p.Src)
	}
	return p.Src[p.Pos] == text[0] && (len(text) == 1 || p.Src[p.Pos+1:end] == text[1:])
}

// RunParseConverted shares admission and counters with a Node-to-typed converter.
//
// RunParseConverted is for generated parsers; not a stable API.
func RunParseConverted[T any](r *Rule, input string, o parseOptions, conv func(*valueimpl.Node, *BudgetControl, error) T) (res T, err error) {
	defer recoverParse(&res, &err)
	o = prepareText(o, input)
	n, err := parseConversionInput(r, input, o)
	c, done := conversionControl(o.unitsCtx, o.control)
	defer done()
	c.Check()
	res = conv(n, c, err)
	c.Check()
	return res, err
}

// Ordinary runtime/depth errors retain the configured ParseValue converter's
// historical nil mapping. Budget interruptions bypass conversion without calling
// methods on a caller-owned error to classify it.
func parseConversionInput(r *Rule, input string, o parseOptions) (n *valueimpl.Node, err error) {
	return parseConversion(r, input, nil, o)
}

// parseConversion is parseConversionInput for the input string, or the input of src if src is not
// nil (a reader parse); o is prepared for it.
func parseConversion(r *Rule, input string, src *ReaderSource, o parseOptions) (n *valueimpl.Node, err error) {
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(fatal); ok && (o.control == nil || !o.control.interrupted) {
				n, err = nil, f.err
			} else {
				panic(x)
			}
		}
	}()
	if src == nil {
		return parseResolvedSpend(r, input, o)
	}
	return parseSpend(r, "", src, o)
}

// compareStrings applies the comparison operator with the code op (OpEq ... OpGe) to two strings as the
// composition ActionBinary does, without the values boxed.
func (p *Parser) compareStrings(op int, l, r string) (bool, bool) {
	switch op {
	case OpEq:
		return p.TextEqual(l, r), true
	case OpNe:
		return !p.TextEqual(l, r), true
	case OpLt:
		return p.compareText(l, r) < 0, true
	case OpLe:
		return p.compareText(l, r) <= 0, true
	case OpGt:
		return p.compareText(l, r) > 0, true
	case OpGe:
		return p.compareText(l, r) >= 0, true
	}
	return false, false
}

// decodedText returns the text of the input read in place from the offset start to end, a range that
// holds invalid UTF-8, with U+FFFD for each invalid byte. The first such text decodes the whole input
// once (decodeInput), so that every text is a slice and costs a constant
// (spec/runtime/parsing.md, Cost).
func (p *Parser) decodedText(start, end int) string {
	if p.dec == "" {
		p.decodeInput()
	}
	return p.dec[p.decodedOffset(start):p.decodedOffset(end)]
}

// decodeInput sets dec to the input with U+FFFD for each invalid byte, and decInv[b] to the number of
// invalid bytes before the block b of the index.
func (p *Parser) decodeInput() {
	s := p.Src
	b := make([]byte, 0, len(s)+len(s)/8)
	inv := p.decInv[:0]
	invalid := 0
	for i := 0; i < len(s); {
		for len(inv) <= i>>posBlockBits {
			inv = append(inv, int32(invalid))
		}
		c := s[i]
		if c < utf8.RuneSelf {
			b = append(b, c)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, "\uFFFD"...)
			invalid++
		} else {
			b = append(b, s[i:i+size]...)
		}
		i += size
	}
	p.dec, p.decInv = string(b), inv
}

// decodedOffset returns the offset in dec of the offset off of the input, a character boundary: off
// and two more bytes for each invalid byte before it, which U+FFFD replaces.
func (p *Parser) decodedOffset(off int) int {
	if off >= len(p.Src) {
		return len(p.dec)
	}
	blk := off >> posBlockBits
	n := int(p.decInv[blk])
	if !p.idx.builtThrough(off) {
		p.idx.build(off)
	}
	for i := blk<<posBlockBits + int(p.idx.flags[blk]>>posSkipShift); i < off; {
		r, size := utf8.DecodeRuneInString(p.Src[i:])
		if r == utf8.RuneError && size == 1 {
			n++
		}
		i += size
	}
	return off + 2*n
}

// rawValueEqual preserves the interface equality of memo keys and bindings.
// In particular, a typed nil pointer differs from a nil interface. Action
// valueEqual has different nil semantics and must not be used for these keys.
func (p *Parser) rawValueEqual(l, r any) bool {
	if s, ok := l.(string); ok {
		t, ok := r.(string)
		return ok && len(s) == len(t) && p.compareText(s, t) == 0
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
// the call paid for the lookup of its key (keySize), which the size of the key bounds. A lookup of a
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

func (p *Parser) memoGet(rule, pos, min int, key []any, docOnly bool) *memoEntry {
	p.use(featureMemo)
	if p.Stream != nil {
		// A call at a position before the pruned memo needs no entry (a
		// start rule called at 0).
		if pos -= p.Stream.memoBase; pos < 0 {
			return nil
		}
	}
	if p.memoControlled() {
		return p.memoGetControlled(&p.memo, rule, pos, min, key, docOnly)
	}
	return p.memo.get(rule, pos, min, key)
}

// AnswersDeferred reports whether the strict memo that the pass reads may answer a call of the rule r
// whose memoization is deferred (DeferredAnswer): in the recovery pass of a batch parse, which defers
// (deferMemo), for an adoptable rule (adopts) that makes no value or whose program has no
// left-recursion cycle (Rule.deferredAnswers, Rule.deferredAnswersIns). A growth compares the values
// of two steps, and a second value from one strict entry would be the same object where two evaluations
// build two (spec/runtime/parsing.md#pass-independent-rules).
//
// AnswersDeferred is for generated parsers; not a stable API.
func (p *Parser) AnswersDeferred(r *Rule) bool { return p.strictMemo != nil && p.answersDeferred(r) }

// answersDeferred is AnswersDeferred for a pass that reads a strict memo.
func (p *Parser) answersDeferred(r *Rule) bool {
	if !p.deferMemo || r.strictId < 0 {
		return false
	}
	if p.Inserting() {
		return r.deferredAnswersIns
	}
	return r.deferredAnswers
}

// DeferredAnswer answers the deferred call of the rule r at binding level min at the position from the
// strict memo, for a rule that AnswersDeferred accepts, and reports with hit whether an entry answers
// it. It stores nothing: the recovery pass keeps the memo that it would have if it evaluated the call,
// whose evaluation leaves nothing behind but its result.
//
// DeferredAnswer is for generated parsers; not a stable API.
func (p *Parser) DeferredAnswer(r *Rule, min int) (v *valueimpl.Node, ok, hit bool) {
	e := p.strictAnswer(r, p.Pos, min, p.memoEnv(r))
	if e == nil {
		return nil, false, false
	}
	p.Observation.memoHit()
	p.documentTouch(int(e.examined))
	p.MergeExpected(int(e.far), e.exps())
	if !e.ok {
		return nil, false, true
	}
	p.Pos = int(e.end)
	return e.node, true, true
}

// strictAnswer returns the entry of the strict memo that a batch or stream parse handed to its recovery
// pass for the key of the call of the rule r at pos, if it answers the call, and nil otherwise. The
// lookup finds an entry however long the chain at the position is (memoGetIn).
func (p *Parser) strictAnswer(r *Rule, pos, min int, key []any) *memoEntry {
	if pos -= p.strictBase; pos < 0 {
		return nil // below the floor of a stream's strict memo
	}
	if s := p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, false, true, false); s != nil && (!s.silent || p.Silent > 0) {
		return s
	}
	return nil
}

// strictLookup is the lookup of a recovery pass in the strict pass's memo (strictMemo), after the call
// of the rule r found no entry in its own memo that is still valid: e is what memoGet returned there,
// with the key of memoGet, which holds the ID of the rule in the program of the pass where the strict
// memo holds strictId. It returns the entry that the call reuses, and whether there is one. A miss
// returns e, never an entry of the strict memo.
//
// The recovery pass of a Document answers the call of a rule that it reads (readsStrict) from the
// strict entry and stores nothing. The read changes nothing in the strict memo, so that the strict
// pass of a later parse finds what it would find with recovery off
// (spec/runtime/documents.md#recovery): the edits that the entry does not account for yet are applied
// to a copy (strictAdvanced). It compares at most memoScan entries that do not lag and then misses,
// using and building no index; like any lookup it may unlink the lagging entries it passes, which no
// lookup finds.
//
// The recovery pass of a batch or stream parse adopts the entry of an adoptable rule (adopts), so that
// it goes on with the memo that an evaluation of the call would leave (adopt).
func (p *Parser) strictLookup(r *Rule, e *memoEntry, pos, min int, key []any, docOnly bool) (*memoEntry, bool) {
	if p.Document != nil {
		if p.readsStrict(r) {
			if s := p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, docOnly, true, true); s != nil {
				if c, ok := p.strictAdvanced(s); ok {
					return c, true
				}
			}
		}
		return e, false
	}
	if e == nil && adopts(r, p.Inserting()) {
		if s := p.strictAnswer(r, pos, min, key); s != nil {
			return p.adopt(r, s, pos, min, key), true
		}
	}
	return e, false
}

// adopt stores in the memo of a recovery pass the entry that the evaluation of the call of the rule r
// at pos would store, with the result of the strict entry s and the lookahead state of the call, and
// returns it. An entry of a call in a lookahead holds no expectations, as such a call records none.
func (p *Parser) adopt(r *Rule, s *memoEntry, pos, min int, key []any) *memoEntry {
	e := p.memo.alloc()
	e.node, e.next = s.node, nil
	e.reset(memoSide{ok: s.ok, end: s.end, silent: p.Silent > 0})
	e = p.memoPut(r.Id, pos, min, key, false, e)
	e.far = int32(pos)
	if !e.silent {
		e.far = s.far
		e.setExps(&p.memo.sides, s.exps())
	}
	e.examined, e.from = s.examined, s.from
	return e
}

// strictAdvanced returns the entry s of the strict memo with the Document edits that it does not
// account for yet applied, and reports whether it is still valid (advanceEntry). An entry that
// accounts for every edit and holds no shift is returned itself, as the caller then changes nothing
// in it. Any other is copied first and the edits are applied to the copy: the strict entry keeps the
// positions, edit generation and shift that the strict pass left. The copy shares the entry's value,
// key and rare part, which neither changes. The call places the value under the copy's shift
// (documentMove), so two reads, of one entry or of two that hold one node, give the same node at the
// same distance, which the comparison of growing results takes for one value (nodesEqualAt).
func (p *Parser) strictAdvanced(s *memoEntry) (*memoEntry, bool) {
	if s.vgen() == p.gen && s.shift() == 0 {
		return s, true
	}
	c := new(memoEntry)
	*c = *s
	c.next, c.x = nil, new(memoExt)
	if s.x != nil {
		*c.x = *s.x
	}
	return c, c.vgen() == p.gen || p.advanceEntry(c, p.edits)
}

// readsStrict reports whether the call of the rule r of the recovery pass of a Document reads the
// entries of the strict memo under the ID of its rule in the strict program (strictId): the strict
// program has a rule of its form, and both are pass-independent (passIndependent).
func (p *Parser) readsStrict(r *Rule) bool {
	inserting := p.Inserting()
	return r.strictId >= 0 && passIndependent(r, inserting) && (r.strict == nil || passIndependent(r.strict, inserting))
}

// adopts reports whether the recovery pass of a batch or stream parse, which inserts missing tokens
// when inserting is set, takes the results of the rule r from the strict pass: the rule is adoptable in
// such a pass (Rule.adoptable, Rule.adoptableIns), and the strict program has a rule of its form.
func adopts(r *Rule, inserting bool) bool {
	return r.strictId >= 0 && (inserting && r.adoptableIns || !inserting && r.adoptable)
}

// passIndependent reports whether the rule r of a recovery pass computes the same results in the
// strict pass, in a parse that inserts missing tokens when inserting is set: it reaches no #recover
// that can fail (Rule.Recovers) and, in a parse that inserts missing tokens, no #missing
// (Rule.Missing).
func passIndependent(r *Rule, inserting bool) bool {
	return !r.Recovers && !(r.Missing && inserting)
}

// memoGetControlled is memoGet under a memory limit. The lookup charges nothing: the call paid for
// the lookup of its key (keySize). The walk compares at most memoScan entries and then probes the
// index of the position, so it costs at most a constant plus the size of the key. t is the memo of
// the parse.
func (p *Parser) memoGetControlled(t *memoTable, rule, pos, min int, key []any, ident bool) *memoEntry {
	return p.memoGetIn(t, rule, pos, min, key, ident, false, false)
}

// memoGetIn is memoGetControlled in the table t: the memo of the pass, or, when strict is set, the strict
// memo that a recovery pass reads (unlinkStale). When bounded is set, it misses after the walk instead of
// probing the index of the position: the read of a Document's strict memo by its recovery pass
// (strictLookup).
func (p *Parser) memoGetIn(t *memoTable, rule, pos, min int, key []any, ident, strict, bounded bool) *memoEntry {
	// ident is set for a rule that only a Document parse memoizes: the lookup compares the assignments of
	// the strings of keys (identEqual).
	i := t.slot(pos)
	if i >= len(t.slots) {
		return nil
	}
	link := p.unlinkStale(t, &t.slots[i], memoScan, strict)
	for e := t.slots[i]; e != nil && e != *link; e = e.next {
		if e.rule == int32(rule) && e.min == int32(min) && p.keyMatches(e.key(), key, ident) {
			return e
		}
	}
	if bounded {
		return nil
	}
	ix := p.memoChainIndex(t, i, link, strict)
	if ix == nil {
		return nil
	}
	_, x := ix.probe(keyHash(int32(rule), int32(min), key), func(x *memoEntry) bool {
		return x.rule == int32(rule) && x.min == int32(min) && p.keyMatches(x.key(), key, ident)
	})
	return x
}

// memoChainIndex returns the index of the chain at the slot i of the table t, for a walk that passed the
// first memoScan entries and stopped at link, or nil if no entry stands behind them. The walk that builds
// the index removes the stale entries of the rest of the chain first (unlinkStale, with strict), so that the
// index holds none. An index belongs to one parse (memoTable.dropIndexes), during which no entry becomes
// stale: while the position has one, nothing is left to remove.
func (p *Parser) memoChainIndex(t *memoTable, i int, link **memoEntry, strict bool) memoIndex[memoEntry] {
	if *link == nil {
		return nil
	}
	if ix := t.index[i]; ix != nil {
		return ix
	}
	if p.unlinkStale(t, link, -1, strict); *link == nil {
		return nil
	}
	return t.indexAt(i)
}

// lagged reports whether a lookup treats e as a miss because it lags behind more than pendingEditLimit
// edits (advanceEntry).
func (p *Parser) lagged(e *memoEntry) bool {
	return p.gen-e.vgen() > pendingEditLimit
}

// outOfReach reports whether no lookup of this pass or of a later one finds an entry of its memo under
// the key: it holds the value of an assignment of an earlier parse (assigned), whose stamp the Document's
// counter had passed when this parse started (Parser.reach). A parse starts with the initial values of the
// variables and stamps every assignment anew, so no variable holds that value again. An initial value is
// a plain string, which keeps no entry out of reach.
func (p *Parser) outOfReach(key []any) bool {
	if p.reach == 0 {
		return false
	}
	for _, v := range key {
		if a, ok := v.(assigned); ok && a.stamp <= p.reach {
			return true
		}
	}
	return false
}

// unlinkStale removes from a chain of the table t, starting at the link, the stale entries among the next
// limit entries that are not stale, or among all of them if limit is negative, and reports where the walk
// ends: the link before the first entry it did not visit. An entry is stale if it lags behind (lagged) or is
// out of reach (outOfReach). When a recovery pass reads the strict memo (strict), only an entry that lags
// is, as the entries that no pass of this parse can find belong to the strict pass, which removes them.
// Removing an entry charges nothing, as the walk does not (memo.lookup): each entry is removed once, after
// the counted call that stored it. No index holds an entry that it removes (memoChainIndex). A Document
// drops such entries where a walk meets them, so the entries of earlier texts and parses that it retains,
// and the work of a walk that compares them, stay bounded.
func (p *Parser) unlinkStale(t *memoTable, link **memoEntry, limit int, strict bool) **memoEntry {
	for kept := 0; *link != nil && kept != limit; {
		e := *link
		if !p.lagged(e) && (strict || !p.outOfReach(e.key())) {
			link, kept = &e.next, kept+1
			continue
		}
		*link = e.next
		t.retire(e)
	}
	return link
}

// keyHash hashes a memo key for the index of a long chain, without charges: the call paid for the
// lookup of its key (keySize), and an entry is hashed once, when it joins the index.
func keyHash(rule, min int32, env []any) uint64 {
	h, _ := memoKeyHash(rule, min, false, env)
	return h
}

// entryHash is keyHash for the key of e.
func entryHash(e *memoEntry) uint64 { return keyHash(e.rule, e.min, e.key()) }

// keySize returns the units of the memo key of a call of r (keySize).
func (p *Parser) keySize(r *Rule) uint64 {
	n := uint64(len(r.varSlots))
	for _, slot := range r.varSlots {
		if slot < 0 {
			continue
		}
		if s, ok := p.Env.get(slot, p.envDepth).(string); ok {
			n += uint64(len(s))
		}
	}
	return n
}

// hashMemoKey hashes the key of a record of a skip run for the index of its records. The hash costs
// one step plus one per variable of the key, and the bytes of string values as a value comparison
// would, so a lookup through the index costs the size of the key, not the number of records.
func (p *Parser) hashMemoKey(rule, min int32, env []any) uint64 {
	h, _ := memoKeyHash(rule, min, false, env)
	return h
}

// memoPut stores e under the key, unless the join with the entry stored there keeps that entry
// (joinStored), and returns the entry it keeps.
func (p *Parser) memoPut(rule, pos, min int, key []any, docOnly bool, e *memoEntry) *memoEntry {
	if p.Stream != nil {
		if p.countsMemory() {
			p.Control.noteStored(pos)
		}
		if pos -= p.Stream.memoBase; pos < 0 {
			return e
		}
	}
	if p.memoControlled() {
		return p.memoPutControlled(rule, pos, min, key, docOnly, e)
	}
	return p.memo.put(rule, pos, min, key, e, p.joinStored, p.memoPositions())
}

// joinStored returns the entry that a store of e keeps under the key of x, the entry stored there:
// the join of the two, which answers every call that either answers. A store never narrows the
// calls that a current entry answers (see "Evaluations of Rules" in spec/runtime/parsing.md). x
// stays if it was computed outside a lookahead and e inside one; otherwise e replaces it and takes
// its present set, to which the caller adds that of e's context. The entry kept notes a read of a
// seed if the evaluation of either read one (readSeed). Both read no growing result, so
// each is the result of the call outside every context: neither makes a call at the position that
// a growth of either present set would answer, and the result holds in every context whose growths
// are in their union.
// An entry that a lookup would not return, one that lags behind an edit it cannot be advanced past
// (advanceEntry), is not current: e replaces it as before.
func (p *Parser) joinStored(x, e *memoEntry) *memoEntry {
	if x == e || x.vgen() != p.gen && !advanceEntry(x.withExt(&p.memo.sides), p.edits) {
		return e
	}
	if !x.silent && e.silent {
		x.setReadSeed(x.readSeed() || e.readSeed())
		return x
	}
	e.setPresentSet(&p.memo.sides, x.presentSet())
	e.setReadSeed(e.readSeed() || x.readSeed())
	return e
}

// memoPutControlled is memoPut under a memory limit. The store charges nothing: it follows the
// evaluation of a body that counted, and its walk costs what memoGetControlled's does.
func (p *Parser) memoPutControlled(rule, pos, min int, key []any, ident bool, e *memoEntry) *memoEntry {
	t := &p.memo
	i := t.slot(pos)
	slots := t.slots
	if i >= len(slots) {
		// Growing the slot array charges no unit (it grows to positions of counted calls, by
		// doubling up to the whole input).
		var added int
		slots, added = growSlots(slots, i, p.memoPositions())
		t.memBytes += uint64(added) * ptrBytes
	}
	link := &slots[i]
	var replaced *memoEntry
	same := func(x *memoEntry) bool {
		return x == e || x.rule == int32(rule) && x.min == int32(min) && p.keyMatches(x.key(), key, ident)
	}
	end := p.unlinkStale(t, link, memoScan, false)
	for x := *link; x != nil && link != end; link, x = &x.next, x.next {
		if same(x) {
			replaced = x
			break
		}
	}
	var ix memoIndex[memoEntry]
	var ixSlot uint64
	if replaced == nil {
		// Past the first entries of a long chain, the index finds the entry to replace.
		ix = p.memoChainIndex(t, i, link, false)
	}
	if ix != nil {
		ixSlot, replaced = ix.probe(keyHash(int32(rule), int32(min), key), same)
		if replaced != nil {
			link = &slots[i]
			for *link != replaced {
				link = &(*link).next
			}
		}
	} else if replaced != nil {
		// The entry replaced among the first of a long chain is indexed too.
		if ix = t.index[i]; ix != nil {
			ixSlot, _ = ix.probe(keyHash(replaced.rule, replaced.min, replaced.key()), func(y *memoEntry) bool { return y == replaced })
		}
	}
	if replaced != nil && p.joinStored(replaced, e) == replaced {
		return replaced
	}
	// Commit the completed key/slot array and link together, with no further
	// checkpoint between mutations. A resident self-entry retains its successor.
	t.slots = slots
	e.rule, e.min = int32(rule), int32(min)
	e.setKey(key)
	if ix != nil {
		n := len(ix)
		ix[ixSlot] = e
		t.indexBytes += uint64(len(ix)-n) * memoIndexEntryBytes
	}
	if replaced != nil {
		e.next = replaced.next
		*link = e
		if replaced != e {
			t.retire(replaced)
		}
		return e
	}
	e.next = slots[i]
	slots[i] = e
	return e
}

// Graph helpers account for normal construction and capture restoration.
// Release/recycle, DropKids/DropTrail and arena reset remain unconditional.
func (p *Parser) valueField(fs valueimpl.Fields, name string) (any, bool) {
	return fs.Get(name)
}

func (p *Parser) setValueField(n *valueimpl.Node, name string, v any) {
	p.countFieldWrites(D(n).SetField(name, v))
}

// countFieldWrites counts the storage that writes of fields made outside the parse's slabs, as the
// parser state does: the lists that grew by reallocating in fieldGrowth, and a struct converted from
// values to pairs in valuesConverted, with each new list in memUsed by its capacity and the list of
// pairs of a conversion by its size.
func (p *Parser) countFieldWrites(w valueimpl.FieldWrites) {
	p.fieldGrowth += w.Grew
	bytes := uint64(w.GrewPairs)*fieldBytes + uint64(w.GrewValues)*anyBytes
	if w.Pairs > 0 {
		p.valuesConverted++
		bytes += uint64(w.Pairs) * fieldBytes
	}
	p.memUsed += bytes
	p.fieldMemory += bytes
}
func (p *Parser) pushKid(v *valueimpl.Node) { p.KidStack = append(p.KidStack, v) }

// undoCaptures is frame.undo, which charges nothing: captures are not an item of the cost.
func (p *Parser) undoCaptures(from int) {
	for i := len(p.Trail) - 1; i >= from; i-- {
		u := p.Trail[i]
		p.liveFrame(u.f)
		u.f.Vals[u.slot] = u.old
	}
}

// evalErrorValue returns the failure of an action expression with the message that format makes of args, which a
// composition returns (see actionError).
func (p *Parser) evalErrorValue(format string, args ...any) evalError {
	return evalError{fmt.Sprintf(format, args...)}
}

// wrapEvalError is the error that ends the parse when the action in where fails with message.
func (p *Parser) wrapEvalError(where, message string) error {
	return fmt.Errorf("action in %s: %s", where, message)
}
