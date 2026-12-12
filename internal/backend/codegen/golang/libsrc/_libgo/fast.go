package libgo

import (
	"context"
	"math"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// Fast is the state that a parse in the fast tier of a generated parser (design record 092) keeps
// beside its own position and values: the compute counter, the checks that compare it with the
// compute limit and observe the context, and the depth limit, resolved from the options as the exact
// tier resolves them. The fast tier counts the units of the plain evaluation in blocks; a check is
// "if f.Units > f.Check && !f.Poll() { stop }", and the parse ends with End. A parse that bails out
// abandons its Fast, and the entry point runs the exact tier with the same options, which resolves
// and reports them again from the start.
//
// Fast is for generated parsers; not a stable API.
type Fast struct {
	// Units is the count of the units of the events performed, added by the generated code.
	Units uint64
	// Check is the count above which a check calls Poll: the compute limit, or the count before the
	// next observation of the context if that comes first. It is the largest uint64 in a parser
	// without limit controls.
	Check uint64
	// MaxDepth is the resolved Depth limit: the nesting of recursive rule calls that a parse may
	// reach.
	MaxDepth int
	// Unit is the position unit of the parse, in which the input that terminals advance over counts.
	Unit sxirinput.PositionUnit

	limit uint64 // the resolved compute limit; 0 sets none
	// lazy is the input whose code points the parse has not counted, under a default limit that is
	// the budget of a lower bound of them (lazyInputUnits).
	lazy  lazyCount
	ctx   context.Context // a context that can be canceled, or nil
	obsAt uint64          // the count at which the next check observes the context
	out   *uint64         // where the end of the invocation reports the count (WithComputeReport)
	err   error           // the interruption that stopped the parse
}

// StartFast resolves the options opts of a batch parse of input by the grammar of r for the fast
// tier. It reports false when the exact tier must run the parse: an option is invalid or the input
// is over its Input limit (the exact tier reports either), the context is already canceled, or the
// call asks for something that only the exact tier serves: missing-token insertion, expectations, a
// trace or a profile, or a finite Memory limit. Otherwise f holds the resolved limits and context,
// and nothing has been reported yet.
//
// StartFast is for generated parsers; not a stable API.
func StartFast(r *Rule, input string, opts []sxirruntime.ParseOption) (f Fast, ok bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil || o.missingTokens > 0 || o.expectations || o.observe.trace != nil || o.observe.profile != nil || o.observe.extras != nil {
		return Fast{}, false
	}
	if m := o.limits.Memory; m != 0 && m != sxirruntime.Unlimited {
		return Fast{}, false
	}
	defer func() {
		// The Input limit and a context that is already canceled interrupt the preparation; the
		// exact tier finds and reports them again.
		if x := recover(); x != nil {
			if _, stop := x.(fatal); !stop {
				panic(x)
			}
			f, ok = Fast{}, false
		}
	}()
	o = prepareText(o, input)
	f = Fast{MaxDepth: o.maxDepth, Unit: o.unit, Check: math.MaxUint64}
	if !o.controls {
		return f, true
	}
	f.limit, f.lazy, f.out, f.obsAt = o.unitsLimit, o.lazyCount, o.computeOut, budgetCheckInterval
	if ctx := o.unitsCtx; ctx != nil && ctx.Done() != nil {
		f.ctx = ctx
	}
	f.setCheck()
	return f, true
}

// setCheck sets the count above which a check looks at the limit and the context.
func (f *Fast) setCheck() {
	c := uint64(math.MaxUint64)
	if f.limit != 0 {
		c = f.limit
	}
	if f.ctx != nil && f.obsAt-1 < c {
		c = f.obsAt - 1
	}
	f.Check = c
}

// Poll is the slow path of a check, which the generated code makes when Units passes Check: once at
// least 256 units have been counted since the last observation it observes the context, and then it
// compares the count with the compute limit (spec/runtime/parsing.md, Checks and Interruptions). It
// reports false when the parse must stop with Err: an error of the context, which wins, or the
// compute limit exceeded. Both decide the invocation, since the count is the exact sum of the events
// performed and only grows.
//
// Poll is for generated parsers; not a stable API.
func (f *Fast) Poll() bool {
	if f.ctx != nil && f.Units >= f.obsAt {
		if !f.observe() {
			return false
		}
	}
	if f.exceeded() {
		return false
	}
	f.setCheck()
	return true
}

// observe observes the context and starts the interval to the next observation again.
func (f *Fast) observe() bool {
	if f.ctx != nil {
		if err := contextErr(f.ctx); err != nil {
			f.err = err
			return false
		}
	}
	f.obsAt = f.Units + budgetCheckInterval
	return true
}

// exceeded reports whether the count exceeds the compute limit, and sets the error if it does. A count
// past a limit of a lower bound of the input's length first counts the input and sets the limit of
// its length.
func (f *Fast) exceeded() bool {
	if f.limit == 0 || f.Units <= f.limit {
		return false
	}
	if f.lazy.pending() {
		f.limit = defaultBudget(f.lazy.count(f.ctx))
		f.lazy = lazyCount{}
		if f.Units <= f.limit {
			return false
		}
	}
	f.err = &sxirruntime.LimitError{Kind: sxirruntime.LimitCompute, Limit: f.limit, Used: f.Units}
	return true
}

// End is the check at the end of a parse that the fast tier completed or stopped: it observes the
// context whatever the interval, compares the count with the limit unless the parse already stopped,
// stores the count in the report of WithComputeReport, and returns the error that ends the
// invocation, nil for a success.
//
// End is for generated parsers; not a stable API.
func (f *Fast) End() error {
	if f.err == nil && f.observe() {
		f.exceeded()
	}
	if f.out != nil {
		*f.out = f.Units
	}
	return f.err
}

// Err is the interruption that stopped the parse, nil while none has.
//
// Err is for generated parsers; not a stable API.
func (f *Fast) Err() error { return f.err }
