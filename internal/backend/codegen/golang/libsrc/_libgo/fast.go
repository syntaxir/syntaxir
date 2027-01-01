package libgo

import (
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The fast tier of a generated parser (design record 092) runs a batch parse of a string with
// functions of its own, which keep the position in a local, and with a host: a Parser of the exact
// tier, set up and started as the exact tier sets up and starts its parser, whose counter, checks,
// nesting count, memo and site records the fast functions use. A parse that the fast tier cannot
// complete as the exact tier would bails out, and the entry point parses again with the exact tier.

// The outcomes of FastLookup, numbered as those of the compositions fastLookup and fastLookupValue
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

// StartFast starts the host of a fast parse of input by the grammar of r, a rule of a table of nodes or
// of a recognizer, with the options o, which the entry point resolved for that grammar (ResolveOptions) and
// passes to the exact tier too, so that the options of the call apply once. It reports false when the exact
// tier must run the parse: the input is over its Input limit or the context is already canceled (the exact
// tier reports each), or the call asks for something that only the exact tier serves (fastTier).
// Otherwise the host is a parser of the pool, set up and started as the exact tier's parse of a
// string sets up and starts its own (parseSpend), and FinishFast runs and ends the parse.
//
// StartFast is for generated parsers; not a stable API.
func StartFast(r *Rule, input string, o parseOptions) (p *Parser, ok bool) {
	if !o.fastTier() {
		return nil, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation or the
		// start; the exact tier finds and reports them again.
		if x := recover(); x != nil {
			if p != nil {
				p.release()
			}
			p, ok = nil, false
			refuseFast(x)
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

// refuseFast handles the panic x of the start of a fast parse: an interruption leaves the parse to the exact tier,
// and another panic is raised again, that of the caller's context as the exact tier raises it (recoverParse).
func refuseFast(x any) {
	switch x := x.(type) {
	case fatal:
	case contextPanic:
		panic(x.value)
	default:
		panic(x)
	}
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
	return finishFast(p, func() (int, bool) { return run(p, 0) })
}

// FinishFastNode is FinishFast for the fast tier of Parse: run, the function of the start rule, also takes and
// returns the number of continuation bytes before its position, and returns the value of the rule, which is that of
// the parse. An action that fails makes the parse bail out (Parser.bails).
//
// FinishFastNode is for generated parsers; not a stable API.
func FinishFastNode(p *Parser, run func(p *Parser, pos, adj int) (*valueimpl.Node, int, int, bool)) (n sxirvalue.Node, err error, done bool) {
	var v *valueimpl.Node
	err, done = finishFast(p, func() (end int, ok bool) {
		p.bails = true
		v, end, _, ok = run(p, 0, 0)
		p.bails = false
		return end, ok
	})
	if err != nil || !done {
		return sxirvalue.Node{}, err, done
	}
	return sxirvalue.NodeOf(v), nil, true
}

// finishFast is FinishFast for the parse run, which returns the end of the match and whether it matched.
func finishFast(p *Parser, run func() (int, bool)) (err error, done bool) {
	defer p.release()
	return p.runFast(run, func() {
		p.Control.Check()
		p.endUnits(false)
		if p.units.memo != nil {
			p.reportMemo(p.memoLines())
		}
	})
}

// runFast runs the fast parse run on the host p, which returns the end of the match and whether it matched, and
// ends a parse that matched the whole input with finish, the events at the end of a parse in the order of the exact
// tier, and the report of its units. It reports done as FinishFast does. The host stays the caller's.
func (p *Parser) runFast(run func() (int, bool), finish func()) (err error, done bool) {
	defer func() {
		if x := recover(); x != nil {
			if _, ok := x.(fastBail); ok {
				err, done = nil, false
				return
			}
			p.reportUnits()
			switch x := x.(type) {
			case fatal:
				err, done = x.err, true
			case contextPanic:
				// The caller's panic in its context, raised again as the exact tier raises it
				// (recoverParse), after the report of the units that the exact tier defers.
				panic(x.value)
			default:
				panic(x)
			}
		}
	}()
	end, ok := run()
	if !ok || end != p.n {
		return nil, false
	}
	p.Pos = end
	finish()
	p.reportUnits()
	return nil, true
}

// TStartFast starts the host of a fast parse of input by the typed rule r with the options o, which the
// entry point resolved for the grammar of r (ResolveOptions), as StartFast does for a rule of the
// recognizer table: the host is a typed parser of the pool, set up and started as the exact tier's typed
// parse of a string sets up and starts its own (runSource), and TFinishFast runs and ends the parse. It
// reports false when the exact tier must run the parse.
//
// TStartFast is for generated parsers; not a stable API.
func TStartFast(r *TRule, input string, o parseOptions) (p *TParser, ok bool) {
	if !o.fastTier() {
		return nil, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation; the exact
		// tier finds and reports them again.
		if x := recover(); x != nil {
			if p != nil {
				p.giveBack()
			}
			p, ok = nil, false
			refuseFast(x)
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
// an action or the conversion of its value to a node type failed (Parser.bails), or run called
// FastBail. The storage ext of a parse that bailed out holds values of that parse, so the exact tier
// takes another one. Either way the host returns to the pool.
//
// TFinishFast is for generated parsers; not a stable API.
func TFinishFast[T any](p *TParser, ext any, run func(p *TParser, pos int) (any, int, bool), conv func(any) T) (res T, err error, done bool) {
	defer p.giveBack()
	p.Ext = ext
	p.lendStacks(ext)
	var v any
	err, done = p.runFast(func() (end int, ok bool) {
		p.bails = true
		v, end, ok = run(p, 0)
		p.bails = false
		return end, ok
	}, func() {
		p.endUnits(false)
		if p.units.memo != nil {
			p.reportMemo(p.memoLines())
		}
		p.Control.Check()
	})
	if err != nil || !done || v == nil {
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

// The operations of the fast tier of Parse, whose functions hold with the position pos the number adj of
// continuation bytes before it, 0 in a parse in bytes, so that pos-adj is the position in the unit of the parse.

// FastPeekValid is FastPeek for the fast tier of Parse: it bails out at an invalid byte, so that the text of every
// match is its bytes in the input.
//
// FastPeekValid is for generated parsers; not a stable API.
func (p *Parser) FastPeekValid(pos int) (rune, int, bool) {
	if pos >= p.n {
		return 0, 0, false
	}
	r, size := utf8.DecodeRuneInString(p.Src[pos:])
	if r == utf8.RuneError && size == 1 {
		FastBail()
	}
	return r, size, true
}

// FastLiteralAt is FastLiteral with the number adj of continuation bytes before pos, and returns that of the end.
//
// FastLiteralAt is for generated parsers; not a stable API.
func (p *Parser) FastLiteralAt(rs []rune, pos, adj int, fold bool) (int, int, bool) {
	end, ok := p.FastLiteral(rs, pos, fold)
	if ok {
		adj += (end - pos - len(rs)) &^ p.WideMask
	}
	return end, adj, ok
}

// FastMoved returns the position of the host, which an operation moved, and the number of continuation bytes
// before it.
//
// FastMoved is for generated parsers; not a stable API.
func (p *Parser) FastMoved() (pos, adj int) { return p.Pos, p.Pos - int(p.At(p.Pos)) }

// FastLiteralText is LiteralText for a match from start to end.
//
// FastLiteralText is for generated parsers; not a stable API.
func (p *Parser) FastLiteralText(start, end int, text string) string {
	if p.unit == sxirinput.Bytes && end-start != len(text) {
		return p.Src[start:end]
	}
	return text
}

// FastElems returns the elements of n, which is nil or a node that is no box, no shift stands for and whose elements
// are one slice. An action of the fast tier of Parse takes the elements of such a capture with it.
//
// FastElems is for generated parsers; not a stable API.
func FastElems(n *valueimpl.Node) []*valueimpl.Node {
	if n == nil {
		return nil
	}
	return D(n).MaterializeElems(nil)
}

// FastList is ActionHull for a list whose elements no shift stands for, made by an action of a rule with the range
// [start, end) in positions.
//
// FastList is for generated parsers; not a stable API.
func (p *Parser) FastList(start, end int32, kids []*valueimpl.Node) *valueimpl.Node {
	lo, hi, first := start, start, true
	for _, k := range kids {
		if k == nil {
			continue
		}
		s, e := D(k).Start, D(k).End
		if D(k).Kind() == valueimpl.BoxKind {
			s, e = start, end
		}
		if first {
			lo, hi, first = s, e, false
			continue
		}
		lo, hi = min(lo, s), max(hi, e)
	}
	return p.buildNodeElems(valueimpl.NewData(valueimpl.ListValueKind, lo, hi, 0), kids)
}

// FastStruct returns the struct of the kind k, whose layout names each of the values vals once, that the action of a
// rule makes as its value, with the range [start, end) of the rule in positions.
//
// FastStruct is for generated parsers; not a stable API.
func (p *Parser) FastStruct(k *valueimpl.Kind, start, end int32, vals ...any) *valueimpl.Node {
	return p.buildNode(valueimpl.NewData(k, start, end, 0).WithValues(append(p.values(len(vals)), vals...)))
}

// FastAttach is AttachCaptures for the captures vals, which the fast tier holds in locals, and a range in
// positions.
//
// FastAttach is for generated parsers; not a stable API.
func (p *Parser) FastAttach(v *valueimpl.Node, names []string, start, end int32, own bool, vals ...*valueimpl.Node) *valueimpl.Node {
	found, wrap := attachForm(v, vals, own)
	if !found {
		return v
	}
	if wrap {
		v = p.wrapAttached(v, start, end, own)
	}
	return p.attach(v, names, vals)
}
