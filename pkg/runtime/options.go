package runtime

import (
	"context"
	"slices"

	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// ParseOptions holds the settings of one parse, which ParseOption functions set. Parsers read it
// after applying the options in order; programs set it through the options.
type ParseOptions struct {
	// Context cooperatively interrupts this invocation. Nil means no cancellation.
	Context context.Context
	// Limits bound the cost of the parse, the length of its input and the nesting of its
	// recursive rule calls.
	Limits Limits
	// MissingTokens bounds attempted #missing insertions. Zero disables insertion.
	MissingTokens int
	// NoRecovery turns recovery off: the parse is the strict parse alone (see WithoutRecovery).
	NoRecovery bool
	// Expectations records what a syntax error expects (see WithExpectations).
	Expectations bool
	// Unit is the position unit. Matching is done per code point regardless of the unit.
	Unit input.PositionUnit
	// Traces receive an event at the start and at the end of every rule call, each function
	// every event, in order. A parser checks for interruption between the functions.
	Traces []func(instrument.TraceEvent)
	// TraceSelection, if not nil, limits the events that the Traces receive. Options replace it
	// instead of changing it, so a Document's defaults can share theirs with each parse.
	TraceSelection *instrument.TraceSelection
	// Profiles record the rule calls of the parse; each records an event before the Traces
	// receive it.
	Profiles []*instrument.Profile
	// DiagnosticCallback receives committed recoveries during stream parsing, immediately
	// before the corresponding element.
	DiagnosticCallback func(*value.SyntaxError) error
	// DiagnosticLimit, when positive, is how many committed stream recoveries are retained: the
	// error of the strict pass, first, and the latest of the others.
	// DiagnosticLimitSet records that a limit was given, an explicit zero included.
	DiagnosticLimit    int
	DiagnosticLimitSet bool
	// ComputeReport, if not nil, receives the compute units that the parse spent when it ends,
	// in total and by pass (see WithComputeReport).
	ComputeReport *ComputeReport
}

// ParseOption configures one parse, or the defaults of a Document.
type ParseOption func(*ParseOptions)

// WithContext selects invocation-local cooperative cancellation. Nil disables it.
func WithContext(ctx context.Context) ParseOption {
	return func(o *ParseOptions) { o.Context = ctx }
}

// WithLimits sets the invocation-local limits field by field: a nonzero field overrides the value
// of an earlier WithLimits, including the construction defaults of a Document, and a zero field
// leaves it unchanged. A field that no option sets takes its default; Unlimited disables a limit.
func WithLimits(l Limits) ParseOption {
	return func(o *ParseOptions) { o.Limits = o.Limits.merge(l) }
}

// merge returns l with each nonzero field of o in place of its own.
func (l Limits) merge(o Limits) Limits {
	pick := func(v, def uint64) uint64 {
		if v != 0 {
			return v
		}
		return def
	}
	return Limits{Compute: pick(o.Compute, l.Compute), Memory: pick(o.Memory, l.Memory), Input: pick(o.Input, l.Input), Depth: pick(o.Depth, l.Depth)}
}

// WithMissingTokens bounds attempted #missing literal insertions in one parse. Zero disables
// insertion; negative limits are invalid. Whole-input parsing, recognition, prefix parsing, stream
// parsing and Documents support insertion on the parsers of package compiler: a prefix parse has
// one limit for the call, a stream one for the whole stream, and a Document fixes the limit at
// construction and gives each parse the whole limit. Generated Go parsers insert in whole-input
// parsing, recognition, stream parsing and Documents, except in typed parses. Positive limits are
// invalid on the other generated parsers and entry points. Options resolve in order.
func WithMissingTokens(limit int) ParseOption {
	return func(o *ParseOptions) { o.MissingTokens = limit }
}

// WithoutRecovery turns recovery off for the parse: #missing inserts nothing and #recover is inert,
// failing when its expression fails, so the parse is the strict parse alone. A failed parse returns
// its syntax error at once, without the recovery pass that a parse with recovery enabled runs after
// a failed strict pass. It takes precedence over WithMissingTokens, whatever their order; a
// negative missing-token limit is still invalid. A Document fixes it at construction.
func WithoutRecovery() ParseOption {
	return func(o *ParseOptions) { o.NoRecovery = true }
}

// WithExpectations records what a syntax error expects. A syntax error then lists the
// expectations at the farthest failure and carries the messages of @error. Without it the error
// reports the farthest failure position, an empty Expected list and no Messages, and parsing does
// not record expectations. A Document fixes it at construction.
func WithExpectations() ParseOption {
	return func(o *ParseOptions) { o.Expectations = true }
}

// WithUnit selects the position unit. Matching always proceeds by code point, whatever the unit.
func WithUnit(u input.PositionUnit) ParseOption {
	return func(o *ParseOptions) { o.Unit = u }
}

// WithComputeReport stores in *out the compute units that the parse spent, when it ends: after a
// success, after a failure, and after a stop by a limit or a context. Units are the units that the
// Compute limit counts, so a parse that succeeded with the report r is accepted by a Compute limit
// of r.Units and rejected by one below it. StrictUnits and RecoveryUnits split them between the
// strict pass and the recovery pass of a parse with recovery enabled (ComputeReport); a parse that
// runs its strict pass alone reports all its units as StrictUnits. A parse rejected before it
// starts (an invalid option, an input over the Input limit) stores zeros. Every entry point that
// runs a parse reports, one that streams when its stream ends. A nil out disables the report. A
// generated Go parser takes the option only if it was generated with limit controls, as it does a
// Compute limit.
func WithComputeReport(out *ComputeReport) ParseOption {
	return func(o *ParseOptions) { o.ComputeReport = out }
}

// WithTrace calls f at the start and at the end of every rule call of the parse, in order, so that
// the events nest like the calls (the depth of an event is in TraceEvent.Depth). It reports the
// calls the parser makes: a call skipped because the next character cannot start the rule is not
// reported. Tracing does not change the result, but it makes the parse several times slower. The
// event's methods (LineCol, Text, Failure) read the parser's state, so call them from f; its
// fields can be kept. A generated Go parser keeps no such state in its events: their methods
// return zero values, and only the fields carry information. With several WithTrace options, each
// function receives every event, in the order of the options. A nil f is ignored. WithTraceFilter
// and WithTraceMaxDepth select the events the functions receive. Generated Go parsers take these
// options and give them the same meaning.
func WithTrace(f func(instrument.TraceEvent)) ParseOption {
	return func(o *ParseOptions) {
		if f != nil {
			// Clip: the trace functions of a Document's defaults are shared by its parses.
			o.Traces = append(slices.Clip(o.Traces), f)
		}
	}
}

// WithTraceFilter limits the events that the trace functions receive to the calls of the named
// rules and the calls nested in them. A name that is not a rule matches no call; with no names,
// every call is selected. The last WithTraceFilter of a parse applies. It does not change the
// parse or what WithProfile records.
func WithTraceFilter(rules ...string) ParseOption {
	names := slices.Clone(rules)
	return func(o *ParseOptions) { o.traceSelection().Rules = names }
}

// WithTraceMaxDepth limits the events that the trace functions receive to the calls at most n
// deep, counting the start rule as 1. Zero or a negative n sets no limit. The last
// WithTraceMaxDepth of a parse applies. It does not change the parse or what WithProfile records.
func WithTraceMaxDepth(n int) ParseOption {
	return func(o *ParseOptions) { o.traceSelection().MaxDepth = n }
}

// traceSelection gives o a copy of its trace selection to change and returns it: the selection
// of a Document's defaults is shared with each of its parses.
func (o *ParseOptions) traceSelection() *instrument.TraceSelection {
	s := new(instrument.TraceSelection)
	if o.TraceSelection != nil {
		*s = *o.TraceSelection
	}
	o.TraceSelection = s
	return s
}

// WithProfile adds the cost of the parse to prof. It traces the parse (see WithTrace), so the parse
// is several times slower, and the times in prof are meaningful relative to each other only; they
// do not include the time of the functions given WithTrace. prof records every call, whatever
// WithTraceFilter and WithTraceMaxDepth select. With several WithProfile options, each profile
// records the parse. A nil prof is ignored.
func WithProfile(prof *instrument.Profile) ParseOption {
	return func(o *ParseOptions) {
		if prof != nil {
			// Clip: the profiles of a Document's defaults are shared by its parses.
			o.Profiles = append(slices.Clip(o.Profiles), prof)
		}
	}
}

// WithDiagnosticCallback reports each committed #recover error during stream parsing,
// immediately before the corresponding stream element. Speculative recoveries are not reported.
// The callback receives an independent copy; returning an error stops parsing and suppresses that
// element. A nil callback disables delivery. Non-nil callbacks are invalid with whole-input
// parsing, prefix parsing and Documents. With or without this option, recovered errors remain
// available at stream completion.
func WithDiagnosticCallback(f func(*value.SyntaxError) error) ParseOption {
	return func(o *ParseOptions) { o.DiagnosticCallback = f }
}

// WithDiagnosticLimit retains at most n committed stream recoveries. A positive n keeps the error of
// the strict pass, first in the list, and the latest n - 1 of the others
// (spec/runtime/streaming.md, Recovered Errors). Zero retains every error, as in an unconfigured stream parse. Negative values are invalid. This
// option is valid only with stream parsing, including when n is zero. When errors are dropped,
// the terminal error is *value.TruncatedSyntaxErrors.
func WithDiagnosticLimit(n int) ParseOption {
	return func(o *ParseOptions) {
		o.DiagnosticLimit = n
		o.DiagnosticLimitSet = true
	}
}
