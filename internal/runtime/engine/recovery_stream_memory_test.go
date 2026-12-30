//go:build !sxir_budget_controls_reference

package engine_test

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// streamForms are the forms of a parse of a start rule with a #stream repetition, each of which returns
// the error of the parse.
var streamForms = []struct {
	name string
	run  func(p *engine.Parser, input string, opts ...engine.ParseOption) error
}{
	{"parse", func(p *engine.Parser, input string, opts ...engine.ParseOption) error {
		_, err := p.Parse(input, opts...)
		return err
	}},
	{"recognize", func(p *engine.Parser, input string, opts ...engine.ParseOption) error {
		return p.Recognize(input, opts...)
	}},
	{"reader", func(p *engine.Parser, input string, opts ...engine.ParseOption) error {
		_, err := p.ParseReader(strings.NewReader(input), opts...)
		return err
	}},
	{"prefix", func(p *engine.Parser, input string, opts ...engine.ParseOption) error {
		_, err := p.ParsePrefix(p.Start(), input, opts...)
		return err
	}},
	{"stream", func(p *engine.Parser, input string, opts ...engine.ParseOption) error {
		return p.ParseStream(strings.NewReader(input), func(value.Node) error { return nil }, opts...)
	}},
}

// memoryStop returns the memory stop that a parse ended with, nil if it ended otherwise.
func memoryStop(err error) *runtime.LimitError {
	var le *runtime.LimitError
	if errors.As(err, &le) && le.Kind == runtime.LimitMemory {
		return le
	}
	return nil
}

// leastMemory returns the least memory limit at which parse ends without a memory stop.
func leastMemory(parse func(limit uint64) error) uint64 {
	lo, hi := uint64(1), uint64(1<<30)
	for lo < hi {
		if mid := lo + (hi-lo)/2; memoryStop(parse(mid)) != nil {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return hi
}

// TestStreamRecoveryCheckpointMemory checks the memory of the checkpoint of a start rule with a
// #stream repetition (spec/runtime/parsing.md#memory-limit), in every form of a parse, at the least
// limit at which the parse with recovery off ends, which only the checkpoint passes:
//   - a valid input still parses: the strict pass drops the checkpoint;
//   - an input whose strict pass then fails returns the memory stop of the recovery pass, which would
//     resume from the dropped checkpoint, without starting that pass; Used is the count with the
//     checkpoint, past the limit, and Requested its rise since a check within the limit;
//   - the mutant that leaves the checkpoint uncounted starts the recovery pass.
//
// Under the least limit at which both passes end, the parse recovers.
func TestStreamRecoveryCheckpointMemory(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[1].grammar, streamCases[1].start)
	if err != nil {
		t.Fatal(err)
	}
	elements := strings.Repeat("ax", 3000)
	valid, invalid := "h("+elements+")", "h("+elements+"b"+strings.Repeat("a;", 10)+")"
	for _, b := range streamBackends {
		for _, e := range streamForms {
			t.Run(b.String()+"/"+e.name, func(t *testing.T) {
				passes := 0
				parse := func(input string, limit uint64, mut int, opts ...engine.ParseOption) error {
					passes = 0
					q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
					opts = append(opts, engine.WithLimits(runtime.Limits{Memory: limit}), engine.WithTrace(func(ev engine.TraceEvent) {
						if ev.Kind == engine.TraceEnter && ev.Depth == 1 {
							passes++
						}
					}))
					return e.run(q, input, opts...)
				}
				least := func(input string, opts ...engine.ParseOption) uint64 {
					return leastMemory(func(limit uint64) error { return parse(input, limit, 0, opts...) })
				}
				limit := least(valid, engine.WithoutRecovery())
				if err := parse(valid, limit, 0, engine.WithMissingTokens(8)); err != nil || passes != 1 {
					t.Errorf("valid input at limit %d: %v in %d passes, want the strict parse", limit, err, passes)
				}
				limit = least(invalid, engine.WithoutRecovery())
				le := memoryStop(parse(invalid, limit, 0, engine.WithMissingTokens(8)))
				switch {
				case le == nil || passes != 1:
					t.Errorf("invalid input at limit %d: memory stop %v in %d passes, want one after the strict pass", limit, le, passes)
				case le.Limit != limit || le.Used <= limit || le.Requested == 0 || le.Requested > le.Used || le.Used-le.Requested > limit:
					t.Errorf("memory stop at limit %d: limit %d, used %d, requested %d", limit, le.Limit, le.Used, le.Requested)
				}
				if err := parse(invalid, limit, state.PassUncountedCheckpoint, engine.WithMissingTokens(8)); passes != 2 {
					t.Errorf("the mutant that leaves the checkpoint uncounted is not caught: %v in %d passes", err, passes)
				}
				both := least(invalid, engine.WithMissingTokens(8))
				if err := parse(invalid, both, 0, engine.WithMissingTokens(8)); !isSyntaxErrors(err) || passes != 2 || both <= limit {
					t.Errorf("at limit %d, over the %d of recovery off: %v in %d passes, want the recovered parse", both, limit, err, passes)
				}
			})
		}
	}
}

// TestStreamRecoveryValueMemory checks that the recovery pass of a batch parse counts the storage of the
// values that the checkpoint keeps from the strict pass, until the parse ends: the least memory limit
// at which the parse recovers is larger, by at least the elements' share of it, than that of a driver
// that leaves them out.
func TestStreamRecoveryValueMemory(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	const elements = 3000
	input := strings.Repeat("ax", elements) + "b" + strings.Repeat("a;", elements)
	for _, b := range streamBackends {
		least := func(mut int) uint64 {
			q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
			return leastMemory(func(limit uint64) error {
				_, err := q.Parse(input, engine.WithMissingTokens(8), engine.WithLimits(runtime.Limits{Memory: limit}))
				return err
			})
		}
		// Each element is a node, of more than 32 bytes.
		if counted, uncounted := least(0), least(state.PassUncountedCheckpoint); counted < uncounted+32*elements {
			t.Errorf("%v: least memory %d with the strict pass's values, %d without", b, counted, uncounted)
		}
	}
}
