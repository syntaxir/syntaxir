package libgo

import (
	"errors"
	"sync"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The fast tier of a generated parser (design record 092): a copy of a rule table whose bodies leave
// out the diagnostics of the plain evaluation (FastRules), which a batch parse of a string runs first.
// The copy runs on the parser state of the exact tier: the call protocol, the memo, the records of run
// and scan sites, the compute counter, its checks and the depth limit are those of the exact tier, so
// the units, the limit decisions and the memory that a parse counts are the same. A parse that the copy
// does not complete with success, other than one that the compute limit or the context interrupts,
// bails out, and the entry point parses again with the exact tier, which reports its outcome.

// fastCopies maps each rule of a table that has a fast copy to that copy (FastRules).
var fastCopies sync.Map

// FastRules returns the fast copies of rules, one for one: a copy of each rule whose Body and
// OperatorsRule the generated code sets to the forms of the fast tier. A copy starts without them, so
// that a form the generated code leaves out fails instead of running in the exact form.
//
// FastRules is for generated parsers; not a stable API.
func FastRules(rules []*Rule) []*Rule {
	table := make([]Rule, len(rules))
	fast := make([]*Rule, len(rules))
	for i, r := range rules {
		t := &table[i]
		*t = *r
		t.Body, t.OperatorsRule = nil, nil
		fastCopies.Store(r, t)
		fast[i] = t
	}
	return fast
}

// fastBail is the panic value with which the fast tier abandons a parse.
type fastBail struct{}

// FastBail abandons the parse in the fast tier, and the entry point runs the exact tier. The fast tier
// bails out where the plain evaluation recovers an error, whose report needs the diagnostics that the
// fast tier leaves out.
//
// FastBail is for generated parsers; not a stable API.
func FastBail() { panic(fastBail{}) }

// RunFast runs a batch parse of input with the fast copy of the rule r (FastRules) when the options
// opts select the fast tier. It reports done, with the outcome, when the fast tier completed the parse:
// success, or the interruption by the compute limit or the context, which the exact tier would report
// too, since the counter and its checks are those of the exact tier. It reports done false, having
// reported nothing, when the exact tier must run the parse:
//   - the options are invalid, the input is over its Input limit or the context is already canceled,
//     which the exact tier reports;
//   - the call asks for what only the exact tier serves: missing-token insertion, expectations, a
//     trace or a profile, or a finite Memory limit;
//   - the parse fails, recovers an error, or ends with another error, such as that of the Depth limit,
//     which the exact tier reports with its diagnostics.
//
// The report of WithComputeReport is that of the fast parse when it is done, and that of the exact
// parse that follows otherwise.
//
// RunFast is for generated parsers; not a stable API.
func RunFast(r *Rule, input string, opts []sxirruntime.ParseOption) (err error, done bool) {
	c, _ := fastCopies.Load(r)
	f, _ := c.(*Rule)
	if f == nil || f.Body == nil && f.OperatorsRule == nil {
		return nil, false
	}
	o, ok := fastOptions(r, input, opts)
	if !ok {
		return nil, false
	}
	defer func() {
		if x := recover(); x != nil {
			if _, bail := x.(fastBail); !bail {
				panic(x)
			}
			err, done = nil, false
		}
	}()
	if _, err = runParsePrepared(f, input, o); err == nil || fastInterruption(err, o) {
		return err, true
	}
	return nil, false
}

// runParsePrepared parses the whole input with r and the options o, which prepareText prepared.
func runParsePrepared(r *Rule, input string, o parseOptions) (n any, err error) {
	defer recoverParse(&n, &err)
	return parseSpend(r, input, nil, o)
}

// fastInterruption reports whether err is an interruption that the fast tier reports itself: that of
// the compute limit, or the error of the context of the options o.
func fastInterruption(err error, o parseOptions) bool {
	if l := (*sxirruntime.LimitError)(nil); errors.As(err, &l) {
		return l.Kind == sxirruntime.LimitCompute
	}
	ctx := o.unitsCtx
	return ctx != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())
}

// fastOptions resolves the options opts of a batch parse of input by the grammar of r and prepares
// them (prepareText). It reports false when the exact tier must run the parse, as RunFast describes;
// nothing is reported then.
func fastOptions(r *Rule, input string, opts []sxirruntime.ParseOption) (o parseOptions, ok bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil || o.missingTokens > 0 || o.expectations || o.observe.trace != nil || o.observe.profile != nil || o.observe.extras != nil {
		return parseOptions{}, false
	}
	if m := o.limits.Memory; m != 0 && m != sxirruntime.Unlimited {
		return parseOptions{}, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation; the exact
		// tier finds and reports them again.
		if x := recover(); x != nil {
			if _, stop := x.(fatal); !stop {
				panic(x)
			}
			o, ok = parseOptions{}, false
		}
	}()
	return prepareText(o, input), true
}
