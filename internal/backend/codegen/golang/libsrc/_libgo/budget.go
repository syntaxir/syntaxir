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
	// parseCtx is the context of a parse that builds typed values itself, which Observe observes.
	parseCtx context.Context

	// memoryCounts are the memory the control counts itself; retained is what a Document retains
	// from earlier parses. The memory check adds the counters of the parser and the typed
	// state attached by attachMemory (memoryUsed).
	memoryCounts
	memP   *Parser
	memT   *TParser
	memExt memoryCounter
	// parsed is what the parser that memP was held when it was released (detachMemory): the storage
	// that the parse took into use stays counted while its result is converted.
	parsed uint64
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

// Observe observes, while a parse builds typed values, the context of the parse and then the memory
// limit (Check). It is safe on a nil receiver.
//
// Observe is for generated parsers; not a stable API.
func (c *BudgetControl) Observe() {
	if c == nil {
		return
	}
	if c.parseCtx != nil {
		if err := contextErr(c.parseCtx); err != nil {
			panic(fatal{err: err})
		}
	}
	c.Check()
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

// memoGet returns the memo entry of the rule at pos, or none. ident is set for a rule that only a
// Document parse memoizes: the lookup compares the assignments of the strings of keys (keysIdentical).
// The lookup charges nothing: the call paid for the lookup of its key (keySize).
func (p *Parser) memoGet(rule, pos, min int, key []any, ident bool) memoHit[*valueimpl.Node] {
	p.use(featureMemo)
	if p.memo.vacant(pos) {
		return memoHit[*valueimpl.Node]{}
	}
	return p.memo.get(pos, &memoKey{rule: int32(rule), min: int32(min), env: key, ident: ident}, p.gen)
}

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
// would, so a lookup through the index costs the size of the key, times the search factor
// in expectation, not the number of records (Searches by Hash in spec/runtime/parsing.md).
func (p *Parser) hashMemoKey(rule, min int32, env []any) uint64 {
	return uint64(keyHash(rule, min, false, env))
}

// memoStore stores the draft d under the key, joined with the entry stored there (memoTable.store). The
// store charges nothing: it follows the evaluation of a body that counted. It offers the draft to put only in a
// parse of a text without pending edits: after an edit put seldom takes the entry, and store does the work again.
func (p *Parser) memoStore(rule, min int, key []any, ident bool, d *memoDraft[*valueimpl.Node]) {
	if p.Stream != nil && p.countsMemory() {
		p.Control.noteStored(d.pos)
	}
	if p.gen == 0 && len(key) == 0 && d.plain() && p.memo.put(d.v, d.ref, d.pos, d.end, d.examined, d.reach, d.far, d.exps, packedKey(int32(rule), int32(min), false), p.gen) {
		return
	}
	p.memo.store(d, &memoKey{rule: int32(rule), min: int32(min), env: key, ident: ident}, p.gen, p.memoPositions(), p.memoCurrent)
}

// memoCurrent reports whether a lookup would return the entry x of the memo, and brings it up to date
// with the edits of the Document. One that lags behind an edit it cannot be advanced past (advanceEntry)
// is not current.
func (p *Parser) memoCurrent(x memoHit[*valueimpl.Node]) bool {
	return x.vgen() == p.gen || advanceEntry(x, x.pos, p.edits)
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
