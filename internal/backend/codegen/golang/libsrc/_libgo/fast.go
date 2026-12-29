package libgo

import (
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The fast tier of a generated parser (design record 092) runs a batch parse of a string with
// functions of its own, which keep the position in a local, and with a host: a Parser of the exact
// tier, set up and started as the exact tier sets up and starts its parser, whose counter, checks,
// nesting count, memo and site records the fast functions use. A parse that the fast tier cannot
// complete as the exact tier would bails out, and the entry point parses again with the exact tier.

// The outcomes of FastLookup, numbered as those of the compositions fastLookup and fastValueLookup
// (internal/ir/code/exec/compose).
const (
	// FastStore: the call evaluates the body and stores its result with FastStore.
	FastStore = iota
	// FastMatched: the memo answers the call with a match, and Pos is at its end.
	FastMatched
	// FastFailed: the memo answers the call with a failure.
	FastFailed
)

// fastBail is the panic with which the fast tier bails out from inside its functions (FastBail).
type fastBail struct{}

// fastTier reports whether the fast tier serves a batch parse with the options o: the call asks for
// nothing that only the exact tier provides, which is missing-token insertion, expectations, a trace, a
// profile or other observation, and a finite Memory limit.
func (o *parseOptions) fastTier() bool {
	if o.missingTokens > 0 || o.expectations || o.observe.trace != nil || o.observe.profile != nil || o.observe.extras != nil {
		return false
	}
	return o.limits.Memory == 0 || o.limits.Memory == sxirruntime.Unlimited
}

// StartFast starts the host of a fast parse of input with the options opts by the grammar of r, a
// rule of a recognizer table. It reports false when the exact tier must run the parse: an option is
// invalid, the input is over its Input limit or the context is already canceled (the exact tier
// reports each), or the call asks for something that only the exact tier serves (fastTier).
// Otherwise the host is a parser of the pool, set up and started as the exact tier's parse of a
// string sets up and starts its own (parseSpend), and FinishFast runs and ends the parse.
//
// StartFast is for generated parsers; not a stable API.
func StartFast(r *Rule, input string, opts []sxirruntime.ParseOption) (p *Parser, ok bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil || !o.fastTier() {
		return nil, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation or the
		// start; the exact tier finds and reports them again.
		if x := recover(); x != nil {
			if p != nil {
				p.release()
			}
			switch x := x.(type) {
			case fatal:
				p, ok = nil, false
			case contextPanic:
				panic(x.value) // the caller's panic, as the exact tier raises it again (recoverParse)
			default:
				panic(x)
			}
		}
	}()
	o = prepareText(o, input)
	if scratchPools {
		p, _ = ppool.Get().(*Parser)
	}
	if p == nil {
		p = &Parser{}
	}
	p.setGrammar(r.g)
	p.setControl(o.control)
	o.control.attachMemory(p)
	p.setTracking()
	p.setDeferMemo()
	p.MaxDepth = o.maxDepth
	p.setSource(input, o.unit)
	p.memo.sparse = p.memo.stride > 64 && sparseInput(p.n, nil)
	p.Control.Check()
	p.startUnits(o)
	return p, true
}

// FinishFast runs the fast parse run on the host p that StartFast started, from offset 0, and ends
// it. It reports done, with the outcome of the invocation, when run matched the whole input, after
// the check at the end of the parse and the report of the units, and when a check or the nesting
// limit stopped the parse with an interruption, which the exact tier would raise at the same point.
// It reports false when the parse bails out: run failed, matched less than the input, or called
// FastBail. A panic of the caller's context is raised again with its own value, after the report of
// the units, as the exact tier raises it. Either way the host returns to the pool.
//
// FinishFast is for generated parsers; not a stable API.
func FinishFast(p *Parser, run func(p *Parser, pos int) (int, bool)) (err error, done bool) {
	defer p.release()
	defer func() {
		if x := recover(); x != nil {
			switch x := x.(type) {
			case fatal:
				p.reportUnits()
				err, done = x.err, true
			case fastBail:
				err, done = nil, false
			case contextPanic:
				// The caller's panic in its context, raised again as the exact tier raises it
				// (recoverParse), after the report of the units that the exact tier defers.
				p.reportUnits()
				panic(x.value)
			default:
				p.reportUnits()
				panic(x)
			}
		}
	}()
	end, ok := run(p, 0)
	if !ok || end != p.n {
		return nil, false
	}
	p.Pos = end
	p.Control.Check()
	p.endUnits(false)
	if p.units.memo != nil {
		p.reportMemo(p.memoLines())
	}
	p.reportUnits()
	return nil, true
}

// TStartFast starts the host of a fast parse of input with the options opts by the typed rule r, as
// StartFast does for a rule of the recognizer table: the host is a typed parser of the pool, set up and
// started as the exact tier's typed parse of a string sets up and starts its own (runSource), and
// TFinishFast runs and ends the parse. It reports false when the exact tier must run the parse.
//
// TStartFast is for generated parsers; not a stable API.
func TStartFast(r *TRule, input string, opts []sxirruntime.ParseOption) (p *TParser, ok bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil || !o.fastTier() {
		return nil, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation; the exact
		// tier finds and reports them again.
		if x := recover(); x != nil {
			if p != nil {
				p.giveBack()
			}
			switch x := x.(type) {
			case fatal:
				p, ok = nil, false
			case contextPanic:
				panic(x.value) // as StartFast raises it
			default:
				panic(x)
			}
		}
	}()
	o = prepareText(o, input)
	p = takeTParser()
	p.setControl(o.control)
	p.setUp(r, input, nil, o, nil)
	p.startUnits(o)
	return p, true
}

// TFinishFast runs the fast parse run on the host p that TStartFast started, from offset 0, with the
// storage ext of the typed values, and ends it. run returns the value of the start rule as the library
// holds it, the end of the match and whether it matched. TFinishFast reports done, with the outcome of
// the invocation, in the cases of FinishFast, and then converts the value with conv as TParse does. It
// reports false when the parse bails out: run failed or matched less than the input, the evaluation of
// an action or the conversion of its value to a node type failed (TParser.bails), or run called
// FastBail. The storage ext of a parse that bailed out holds values of that parse, so the exact tier
// takes another one. Either way the host returns to the pool.
//
// TFinishFast is for generated parsers; not a stable API.
func TFinishFast[T any](p *TParser, ext any, run func(p *TParser, pos int) (any, int, bool), conv func(any) T) (res T, err error, done bool) {
	defer p.giveBack()
	p.Ext = ext
	p.lendStacks(ext)
	v, err, done := p.runFast(run)
	if !done || v == nil {
		return res, err, done
	}
	// The caller's panic in its context is raised again with its own value, and an interruption is the
	// outcome of the parse (recoverParse). The parse is over, so no bail-out follows.
	defer recoverParse(&res, &err)
	p.Control.Check()
	res = conv(v)
	p.Control.Check()
	return res, err, true
}

// runFast runs the fast parse run on the host p from offset 0 and ends it, up to the value of the start
// rule: it makes the events at the end of a parse in the order of runSource. It reports false when the
// parse bails out (TFinishFast).
func (p *TParser) runFast(run func(p *TParser, pos int) (any, int, bool)) (v any, err error, done bool) {
	defer func() {
		if x := recover(); x != nil {
			if _, ok := x.(fastBail); ok {
				v, err, done = nil, nil, false
				return
			}
			p.reportUnits()
			switch x := x.(type) {
			case fatal:
				v, err, done = nil, x.err, true
			case contextPanic:
				panic(x.value) // as FinishFast raises it
			default:
				panic(x)
			}
		}
	}()
	p.bails = true
	v, end, ok := run(p, 0)
	if !ok || end != p.n {
		return nil, nil, false
	}
	p.bails = false
	p.Pos = end
	p.endUnits(false)
	if p.units.memo != nil {
		p.reportMemo(p.memoLines())
	}
	p.Control.Check()
	p.reportUnits()
	return v, nil, true
}

// actionFailed ends the parse with the failure f of the action in where, as Parser.actionFailed does,
// and in a fast parse with a bail-out: the exact tier evaluates the action again and reports its failure.
func (p *TParser) actionFailed(where string, f any) {
	if p.bails {
		FastBail()
	}
	p.Parser.actionFailed(where, f)
}

// FastBail ends the fast parse in which it is called with a bail-out, so that the entry point
// parses again with the exact tier (FinishFast).
//
// FastBail is for generated parsers; not a stable API.
func FastBail() { panic(fastBail{}) }

// FastFirst is FirstCall at the offset pos of the fast tier, for a memoized rule with the index seen
// among the rules whose memoization a parse defers: it records the call and reports whether its
// memoization is deferred. A host always defers (StartFast), so nothing but the record decides it.
//
// FastFirst is for generated parsers; not a stable API.
func (p *Parser) FastFirst(pos, seen int) bool {
	return p.memo.firstNew(pos, seen) || p.memo.first(pos, seen)
}

// FastSkip makes the effects of the memo of a call of rule r that a skipped alternative would have made at
// the offset pos, where r is memoized and the call is counted and does not defer its memoization, as
// SkipCalls does: an entry that answers the call ends it; otherwise inner, unless it is nil, makes the
// effects of the calls that r would make before the terminal that fails, and the failure of r is stored. The
// entry holds no expectations, which only the exact tier reads.
//
// FastSkip is for generated parsers; not a stable API.
func (p *Parser) FastSkip(r *Rule, pos int, inner func(p *Parser, pos int)) {
	p.Pos = pos
	if p.FastLookup(r) != FastStore {
		return
	}
	if inner != nil {
		inner(p, pos)
	}
	p.Pos = pos
	p.FastStore(r, pos, false)
}

// FastSkip is Parser.FastSkip for the fast tier of typed parses, in the memo of p.
//
// FastSkip is for generated parsers; not a stable API.
func (p *TParser) FastSkip(r *TRule, pos int, inner func(p *TParser, pos int)) {
	p.Pos = pos
	if _, outcome := p.FastLookup(r); outcome != FastStore {
		return
	}
	if inner != nil {
		inner(p, pos)
	}
	p.Pos = pos
	p.FastStore(r, pos, nil, false)
}

// FastPeek is PeekOrdinary at the offset pos of the fast tier, for a character that the generated
// code does not read in place.
//
// FastPeek is for generated parsers; not a stable API.
func (p *Parser) FastPeek(pos int) (rune, int, bool) {
	p.Pos = pos
	return p.PeekOrdinary()
}

// FastLiteral matches the literal rs at the offset pos of the fast tier, as MatchLiteralLogical (or
// MatchLiteralFoldLogical with fold) matches it but without an expectation: it counts the input it
// advances over and returns the end of the match and true, or pos and false.
//
// FastLiteral is for generated parsers; not a stable API.
func (p *Parser) FastLiteral(rs []rune, pos int, fold bool) (int, bool) {
	p.Pos = pos
	for _, want := range rs {
		size, ok := p.matchCharOrdinary(want, fold)
		if !ok {
			p.Pos = pos
			return pos, false
		}
		p.Pos += size
	}
	p.Units += p.unitsIn(pos, p.Pos)
	return p.Pos, true
}

// FastHasChar is HasCharOrdinary at the offset pos of the fast tier.
//
// FastHasChar is for generated parsers; not a stable API.
func (p *Parser) FastHasChar(pos int, want rune, fold bool) bool {
	p.Pos = pos
	return p.HasCharOrdinary(want, fold)
}
