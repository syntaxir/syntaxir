package libgo

import (
	"fmt"
	"math"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// The passes of a parse (spec/runtime/parsing.md#strict-first-recovery). A parse with recovery enabled
// (recoveryEnabled) first runs its strict pass: the rules of the strict program (forStrict), without
// insertion and with every #recover inert (Parser.Strict). If the strict pass succeeds, or stops with
// an error other than a syntax error, its outcome is the parse's. If it fails with a syntax error, the
// recovery pass runs on a fresh parser over the same input: the rules that the parse runs without the
// strict pass (forMissing), with the whole missing-token limit, a fresh memo and fresh records, under
// the same budget control, whose units continue from the strict pass. A recovery pass that fails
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

// strictOnly returns the kind of the one pass of a parse that does not fall back to a recovery pass,
// a stream: a strict pass when its options turn recovery off, and the parse as it runs without passes
// otherwise.
func strictOnly(o parseOptions) passKind {
	if o.noRecovery {
		return passStrict
	}
	return passOnly
}

// SetStrict makes each rule of rules run as the rule of the same name and value form of strict, the
// table of the strict program of their grammar, in the strict passes (forStrict). The strict program
// is the grammar compiled again with the rule flags of its strict pass (check.Model.StrictFlags), so
// its tables have the rules of the grammar, in the order of rules, and the value-free twins that its
// rules call, which may differ from those of rules: a rule that is a left-recursion leader in one
// program only has a twin in the other, and the twins that follow take other IDs. A twin that the
// strict program has no rule of the same form for runs the rule of its name in its strict pass. A
// grammar whose strict pass has the rule flags of its program has no strict table, and its strict
// passes run rules.
//
// SetStrict is for generated parsers; not a stable API.
func SetStrict(rules, strict []*Rule) {
	type form struct {
		name    string
		novalue bool
	}
	forms := make(map[form]*Rule, len(strict))
	named := make(map[string]*Rule, len(strict))
	for _, s := range strict {
		forms[form{s.Name, s.Novalue}] = s
		if _, ok := named[s.Name]; !ok {
			named[s.Name] = s
		}
	}
	for _, r := range rules {
		s, ok := forms[form{r.Name, r.Novalue}]
		if !ok {
			if s, ok = named[r.Name]; !ok {
				panic(fmt.Sprintf("internal error: the strict table has no rule %s", r.Name))
			}
		}
		r.strict = s
	}
}

// SetTStrict makes each typed rule of trules run as the typed rule of strict, the typed table of the
// strict program of their grammar, whose rule its rule runs in the strict passes (SetStrict, which
// the parser sets up first), in the strict passes of the typed parses (forStrict).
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

// passReleaser is implemented by the chunks of the typed values of a generated parser (the generated
// tslabs): ReleasePass drops the values of a strict pass that failed, which no result refers to,
// before the recovery pass allocates its own.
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
