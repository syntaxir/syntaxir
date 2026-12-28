package libgo

import (
	"fmt"
	"math"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// The passes of a parse (spec/runtime/parsing.md#strict-first-recovery). A parse with recovery enabled
// (recoveryEnabled) first runs its strict pass: the rules of the strict program (forPass), without
// insertion and with every #recover inert (Parser.Strict). If the strict pass succeeds, or stops with
// an error other than a syntax error, its outcome is the parse's. If it fails with a syntax error, the
// recovery pass runs on a fresh parser over the same input: the rules that the parse runs without the
// strict pass (forMissing), with the whole missing-token limit, a memo of its own and fresh records,
// under the same budget control, whose units continue from the strict pass. A batch parse hands the
// recovery pass the entries of the strict memo that it can read (Parser.handStrictEntries). A recovery pass that fails
// with a syntax error, or that the missing-token limit stops, leaves the strict pass's error, and
// one that succeeds carries the strict pass's error as its first diagnostic (passOutcome). A parse
// whose options turn recovery off (WithoutRecovery) runs the strict pass alone; any other parse is
// its own pass, unchanged.

// passKind is the kind of a pass of a parse.
type passKind uint8

const (
	// passOnly is the one pass of a parse without recovery enabled whose options do not turn recovery
	// off: the parse as it runs without passes.
	passOnly passKind = iota
	// passStrict is a strict pass: the parse with recovery off.
	passStrict
	// passRecovery is the recovery pass that follows a strict pass that failed with a syntax error.
	passRecovery
)

// recoveryEnabled reports whether a parse from the rule r with the options o has recovery enabled,
// which is when its strict pass can differ from its recovery pass: its options do not turn recovery
// off, and r reaches a #recover whose expression can fail (Rule.Recovers) or, with a positive
// missing-token limit, a #missing of a grammar that inserts (Rule.Missing).
func recoveryEnabled(r *Rule, o parseOptions) bool {
	if o.noRecovery {
		return false
	}
	return r.Recovers || usedFeatures&featureMissing != 0 && o.missingTokens > 0 && r.Missing && r.g.HasMissing
}

// planPasses returns the kind of the first pass of a parse from the rule r with the options o, and
// whether a recovery pass follows it when it fails with a syntax error.
func planPasses(r *Rule, o parseOptions) (first passKind, recovers bool) {
	switch {
	case o.noRecovery:
		return passStrict, false
	case recoveryEnabled(r, o):
		return passStrict, true
	}
	return passOnly, false
}

// SetStrict makes each rule of rules run as the rule of the same name and value form of strict, the
// table of the strict program of their grammar, in the strict passes (forPass), and read the
// entries of that rule in the memo of a strict pass (strictId), as do the rules of the insertion
// program that the rules run in the missing-token mode (SetInsertion, which the parser sets up
// first). The strict program is the grammar compiled again with the rule flags of its strict pass
// (check.Model.StrictFlags), so its tables have the rules of the grammar, in the order of rules, and
// the value-free twins that its rules call, which may differ from those of rules: a rule that is a
// left-recursion leader in one program only has a twin in the other, and the twins that follow take
// other IDs. A twin that the strict program has no rule of the same form for reads no entry of the
// strict pass, and its strict pass runs the rule of its name. A grammar whose strict pass has the
// rule flags of its program has no strict table, and its strict passes run rules.
//
// SetStrict is for generated parsers; not a stable API.
func SetStrict(rules, strict []*Rule) {
	find := variantRules(strict)
	link := func(r *Rule) {
		r.strictId = -1
		s, same := find(r)
		if s == nil {
			panic(fmt.Sprintf("internal error: the strict table has no rule %s", r.Name))
		}
		if same {
			r.strictId = s.Id
		}
		r.strict = s
	}
	for _, r := range rules {
		link(r)
		if r.ins != nil {
			link(r.ins)
		}
	}
}

// variantRules returns the function that finds the rule of table, the table of a variant of a program
// (SetInsertion, SetStrict), that corresponds to a rule of the program: the one of the same name and
// value form (same), and otherwise, for a value-free twin that the variant does not have, the one of its
// name. It returns nil if table has neither.
func variantRules(table []*Rule) func(r *Rule) (v *Rule, same bool) {
	type form struct {
		name    string
		novalue bool
	}
	forms := make(map[form]*Rule, len(table))
	named := make(map[string]*Rule, len(table))
	for _, v := range table {
		forms[form{v.Name, v.Novalue}] = v
		if _, ok := named[v.Name]; !ok {
			named[v.Name] = v
		}
	}
	return func(r *Rule) (*Rule, bool) {
		if v, ok := forms[form{r.Name, r.Novalue}]; ok {
			return v, true
		}
		return named[r.Name], false
	}
}

// SetTStrict makes each typed rule of trules run as the typed rule of strict, the typed table of the
// strict program of their grammar, whose rule its rule runs in the strict passes (SetStrict, which
// the parser sets up first), in the strict passes of the typed parses (forPass).
//
// SetTStrict is for generated parsers; not a stable API.
func SetTStrict(trules, strict []*TRule) {
	for _, r := range trules {
		s := r.Rule.strict
		if s == nil || s.Id >= len(strict) || strict[s.Id].Rule != s {
			panic(fmt.Sprintf("internal error: the typed strict table has no rule %s", r.Name))
		}
		r.strict = strict[s.Id]
	}
}

// forPass returns the rule that a pass of the kind k of a parse with the options o runs for r: that of
// the strict program in a strict pass, which inserts nothing, and otherwise the rule that the parse
// runs for its insertions (forMissing).
func (r *Rule) forPass(o parseOptions, k passKind) *Rule {
	if k == passStrict {
		if r.strict != nil {
			return r.strict
		}
		return r
	}
	return r.forMissing(o)
}

// forPass returns the typed rule that a pass of the kind k of a parse with the options o runs for r, as
// Rule.forPass does for a rule.
func (r *TRule) forPass(o parseOptions, k passKind) *TRule {
	if k == passStrict {
		if r.strict != nil {
			return r.strict
		}
		return r
	}
	return r.forMissing(o)
}

// startPass sets up the mode of a pass of the kind k with the options o: a strict pass evaluates every
// #recover inertly and inserts nothing; any other pass inserts with the missing-token limit of o.
func (p *Parser) startPass(o parseOptions, k passKind) {
	p.Strict = k == passStrict
	p.recovery = k == passRecovery
	p.pass = sxirinstrument.PassStrict
	if p.recovery {
		p.pass = sxirinstrument.PassRecovery
	}
	if k != passStrict {
		p.startMissing(o)
	}
}

// passError returns the syntax error of a pass that ended without a match of the whole input: ok
// reports that the start rule matched, short of the end. The error of a recovery pass, which the
// driver replaces with the strict pass's (passOutcome), has only the farthest position: the pass
// builds none and counts no unit for one (endUnits), as the engine's does.
func (p *Parser) passError(ok bool) *sxirvalue.SyntaxError {
	if p.recovery {
		return &sxirvalue.SyntaxError{Pos: p.farthest}
	}
	if ok {
		p.Expect(p.Pos, IdEndInput)
	}
	return p.MakeError(p.farthest, p.exp[p.expBase:])
}

// passOutcome returns the error of a parse whose recovery pass ended with err, after a strict pass
// that failed with strictErr, and whether the value of the recovery pass is the parse's
// (spec/runtime/parsing.md#strict-first-recovery). A recovery pass that fails with a syntax error, or that
// the missing-token limit stops (runRecoveryPass), leaves the strict pass's error, without a value. A
// recovery pass that succeeds carries the strict pass's error as its first diagnostic, before the
// errors it recovered, even when it recovered none, as a #recover in a lookahead leaves none; the
// errors it recovered already leave out the first one equal to it (core.StrictError, dropStrict). The
// other stops, such as a compute limit or a cancellation, do not reach it: they end the parse as they
// are.
func passOutcome(strictErr *sxirvalue.SyntaxError, err error) (error, bool) {
	switch e := err.(type) {
	case nil:
		return sxirvalue.SyntaxErrors{strictErr}, true
	case sxirvalue.SyntaxErrors:
		return append(sxirvalue.SyntaxErrors{strictErr}, e...), true
	}
	return strictErr, false
}

// runRecoveryPass runs the recovery pass run and returns the error it ends with, or the strict pass's
// error strictErr when the missing-token limit stops it (missingLimitStop, which is no error of the
// public API), which no other stop of the parse is: those end the parse as they are.
func runRecoveryPass(strictErr *sxirvalue.SyntaxError, run func() error) (err error) {
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(fatal); ok {
				if _, limit := f.err.(*missingLimitStop); limit {
					err = strictErr
					return
				}
			}
			panic(x)
		}
	}()
	return run()
}

// strictReads reports, by the rule IDs of the strict program, the rules whose entries of the strict
// memo the recovery pass of a batch or stream parse reads, which runs the rule rec with the options o:
// the rules of the strict program for the adoptable rules of its table (adopts). It returns nil when
// there is none.
func strictReads(rec *Rule, o parseOptions) []bool {
	inserting := usedFeatures&featureMissing != 0 && o.missingTokens > 0 && rec.g.HasMissing
	var read []bool
	for _, r := range rec.g.rules {
		if r == nil || !adopts(r, inserting) {
			continue
		}
		if r.strictId >= len(read) {
			read = append(read, make([]bool, r.strictId+1-len(read))...)
		}
		read[r.strictId] = true
	}
	return read
}

// reads reports whether read, the result of strictReads, holds the rule of ID rule.
func reads(read []bool, rule int32) bool { return int(rule) < len(read) && read[rule] }

// handStrictEntries gives q, the parser of the recovery pass of a batch or stream parse that runs the
// rule rec with the options o after the strict pass that ended on p, the entries of p's memo that the
// recovery pass may read (strictMemo, strictLookup): those of the rules that strictReads reports, at
// or after the floor of p's memo (memoFloor) and the commit point that the recovery pass resumes at,
// if p recorded a checkpoint there (resumeFloor), below which the recovery pass reads nothing. They are copied into a table of their own,
// which q reads and never stores in, with records and sets of expectations of their own, so that the
// storage of p's memo, of its other entries and of its first-call records goes with p's scratch
// (release). The dependency memo keeps the results that read a growing seed in the contexts of its
// growths, never in the table, so none passes over. A table without entries is not handed over.
//
// The memory of the handed entries stays counted: the table by its own count, which memoryUsed reads
// through q, and the keys and the copied expectations of the entries, and the storage of the strict
// pass's values when an entry holds one, in the control's shared count (chargeHanded).
func (p *Parser) handStrictEntries(q *Parser, rec *Rule, o parseOptions) {
	read := strictReads(rec, o)
	base, ok := p.memoFloor()
	if read == nil || !ok {
		return
	}
	from := min(max(p.resumeFloor()-base, 0), len(p.memo.slots))
	t := &memoTable{}
	var held handedBytes
	values := false
	for i, e := range p.memo.slots[from:] { // the slot i holds the entries at base+from+i
		for ; e != nil; e = e.next {
			if !reads(read, e.rule) {
				continue
			}
			n := t.alloc()
			n.node = e.node
			held.adopt(&n.memoSide, &e.memoSide, &t.sides)
			t.put(int(e.rule), i, int(e.min), e.key(), n, nil, p.memoPositions())
			values = values || e.node != nil
		}
	}
	if held.entries == 0 {
		return
	}
	q.strictMemo, q.strictBase = t, base+from
	p.chargeHanded(held.bytes, values)
}

// resumeFloor returns the commit point that the recovery pass after the strict pass on p resumes at
// (resumeAt), or 0 when it starts at the beginning of the input.
func (p *Parser) resumeFloor() int {
	if ck := p.ckpt.ck; ck != nil && ck.count > 0 {
		return ck.pos
	}
	return 0
}

// handStrictEntries is Parser.handStrictEntries for a typed batch parse, the only typed parse that
// hands entries over: it gives q the typed entries of p's memo that the recovery pass may read,
// copied into chains of their own (strictTyped), and reports whether one holds a value, which may be
// in the arenas of p: the parse then keeps p until it ends (keepStrictPass). The control's shared
// count holds the chains and their records besides what Parser.handStrictEntries counts.
func (q *TParser) handStrictEntries(p *TParser, rec *Rule, o parseOptions) (values bool) {
	read := strictReads(rec, o)
	if base, ok := p.memoFloor(); read == nil || p.TypedDocument != nil || !ok || base != 0 {
		return false
	}
	from := min(p.resumeFloor(), len(p.memoSlots))
	count := 0
	for _, e := range p.memoSlots[from:] {
		for ; e != nil; e = e.next {
			if reads(read, e.rule) {
				count++
			}
		}
	}
	if count == 0 {
		return false
	}
	entries := make([]tmemoEntry, count)
	slots := make([]*tmemoEntry, len(p.memoSlots)) // a batch parse's memo has no gap
	var held handedBytes
	var sides memoSides
	k := 0
	for i, e := range p.memoSlots[from:] {
		link := &slots[from+i]
		for ; e != nil; e = e.next {
			if !reads(read, e.rule) {
				continue
			}
			n := &entries[k]
			k++
			n.val = e.val
			held.adopt(&n.memoSide, &e.memoSide, &sides)
			*link, link = n, &n.next
			values = values || e.val != nil
		}
	}
	q.strictTyped = &typedDocumentState{slots: slots}
	held.bytes = saturatingAdd(held.bytes, uint64(len(slots))*ptrBytes+uint64(count)*uint64(unsafe.Sizeof(tmemoEntry{}))+sides.bytes)
	p.chargeHanded(held.bytes, values)
	return values
}

// memoFloor returns the position of the first slot of the memo of p, whose slot i holds the entries
// at that position plus i: 0 for a batch parse, of a string or of the whole input of a reader, and the
// position of the last prune for a stream (streamInput.memoBase). ok is false for a Document, whose
// slots have a gap.
func (p *Parser) memoFloor() (base int, ok bool) {
	if p.Document != nil {
		return 0, false
	}
	if p.Stream != nil {
		return p.Stream.memoBase, true
	}
	return 0, true
}

// handedBytes counts the entries that a strict pass hands to its recovery pass and the bytes that
// they keep besides their table: each key once, and the sets of expectations copied for them.
type handedBytes struct {
	entries int
	bytes   uint64
	keys    map[*any]struct{}
}

// adopt makes m, the record of a handed entry, the record of x, an entry of the strict memo, with
// records from s and a set of expectations of its own: those of x are in the scratch of the strict
// pass (Keep's arena), which the next parse of its parser reuses. The errors that x recovered and its
// key are not scratch.
func (h *handedBytes) adopt(m, x *memoSide, s *memoSides) {
	h.entries++
	*m = *x
	m.x, m.exp, m.form, m.present = nil, 0, 0, 0
	exps := x.exps()
	if len(exps) > 1 {
		exps = append([]ExpID(nil), exps...)
		h.bytes = saturatingAdd(h.bytes, uint64(len(exps))*expIDBytes)
	}
	m.setExps(s, exps)
	m.setPresentSet(s, x.presentSet())
	m.setRecs(s, x.recs())
	if x.envN != 0 {
		if h.keys == nil {
			h.keys = map[*any]struct{}{}
		}
		if _, met := h.keys[x.envp]; !met {
			h.keys[x.envp] = struct{}{}
			h.bytes = saturatingAdd(h.bytes, uint64(x.envN)*anyBytes)
		}
	}
}

// chargeHanded counts in the control of the parse, until it ends, the memory n that the entries that
// the strict pass on p handed to its recovery pass keep besides their table, and, when one holds a
// value (values), the storage of the strict pass's values (strictValueBytes), unless the checkpoint
// that the recovery pass resumes from counts it already (BudgetControl.sharedValues). p is still
// attached to the control.
func (p *Parser) chargeHanded(n uint64, values bool) {
	c := p.Control.memoryControl()
	if c == nil || c.memP != p {
		return
	}
	if values && !c.sharedValues {
		n = saturatingAdd(n, p.strictValueBytes(c))
		c.sharedValues = true
	}
	c.shared = saturatingAdd(c.shared, n)
}

// passUnits is the counter of a strict pass that has ended, which the recovery pass after it continues
// (continueUnits).
type passUnits struct {
	units uint64
	state unitsState
}

// endPassUnits returns the counter of p, the parser of a strict pass that has ended, before p is
// released.
func (p *Parser) endPassUnits() *passUnits { return &passUnits{units: p.Units, state: p.units} }

// continueUnits makes the counter of q, the parser of a recovery pass, continue from the counter c of
// the strict pass before it: the units of the passes add up, an explicit compute limit caps their sum
// and the default caps each pass (unitsState.addPass), and the memory that the counter observes is
// that of q (spec/runtime/parsing.md#compute-units).
func (q *Parser) continueUnits(c *passUnits) {
	q.Units, q.units = c.units, c.state
	q.units.strict = c.units // what the report gives the strict pass of a recovery pass
	if !q.units.on {
		q.UnitsCheck = math.MaxUint64
		return
	}
	q.units.addPass(c.units)
	q.units.mem = q.Control.memoryControl()
	q.setUnitsCheck()
}

// releasePass returns the memory that the counters of c hold for a pass that has ended, before the
// next pass starts on a parser that attachMemory attaches: the values, errors and memo records that
// the pass built are no longer reachable. What a Document retains stays counted. It changes no
// compute count: the units of the passes add up. It is safe on a nil receiver.
func (c *BudgetControl) releasePass() {
	if c == nil {
		return
	}
	c.memoryCounts = memoryCounts{retained: c.retained}
	c.memP, c.memT, c.memExt = nil, nil, nil
}

// holdPassStorage keeps counted under c, across releasePass, the storage that the strict pass of a
// Document that ended on p built and that its memo, which the recovery pass reads, keeps reachable: the
// keys of its entries and the recovered error lists that they hold, and the storage of its values, in a
// typed pass that of its arenas too. The chunks of a typed parser's ext stay attached. The memo itself
// counts apart (memoryUsed, documentState.retainedBytes). It is safe on a nil c.
func (c *BudgetControl) holdPassStorage(p *Parser) {
	if c == nil || c.limits.Memory == 0 || c.memP != p {
		return
	}
	n := saturatingAdd(c.memoHeld, p.strictValueBytes(c))
	if t := c.memT; t != nil {
		n = saturatingAdd(n, t.valueBytes())
	}
	c.shared, c.sharedValues = saturatingAdd(c.shared, n), true
}

// passReleaser is implemented by the chunks of the typed values of a generated parser (the generated
// tslabs) whose grammar has a #recover or a #missing: ReleasePass drops the values of a strict pass that
// failed, which no result refers to, before the recovery pass allocates its own.
type passReleaser interface{ ReleasePass() }

// moveReaderInput moves the input of p, the parser of a reader or stream parse whose strict pass has
// ended, to q, the parser of its recovery pass, which reads it from its start: the window keeps all
// that the reader yielded (streamInput.whole), so the reader is not read again, and the reads that
// follow observe the counter of q.
func (p *Parser) moveReaderInput(q *Parser) {
	s := p.Stream
	p.Stream = nil
	q.Stream = s
	q.unit, q.WideMask = p.unit, p.WideMask
	q.runOff, q.runEnd, q.runShift = 0, 0, 0
	q.setFast(math.MaxInt)
	if q.unit == sxirinput.CodePoints {
		q.runEnd = 0
		q.setFast(0)
		if posASCIIPrefix {
			q.setFast(s.ascii)
		}
	}
	if s.units != nil {
		s.units.p = q
	}
}
