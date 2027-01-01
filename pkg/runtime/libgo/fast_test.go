package libgo

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

func fastRule(controls, expectations bool) *Rule {
	return &Rule{Name: "main", g: &grammar{NoBudgetControls: !controls, Expectations: expectations, maxDepth: 100000}}
}

// startFast starts a fast parse as a generated entry point does, which resolves the options first.
func startFast(r *Rule, input string, opts []sxirruntime.ParseOption) (*Parser, bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil {
		return nil, false
	}
	return StartFast(r, input, o)
}

// fastRun returns a fast parse that matches the whole input after counting units with the check of
// the fast tier.
func fastRun(units uint64) func(p *Parser, pos int) (int, bool) {
	return func(p *Parser, pos int) (int, bool) {
		p.Units += units
		if p.Units > p.UnitsCheck {
			p.PollUnits()
		}
		return p.n, true
	}
}

// The fast tier serves a batch parse unless the call asks for what only the exact tier serves, or the
// exact tier must report an error of the options, the input or the context before the parse.
func TestStartFastSelection(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	var out uint64
	for _, tc := range []struct {
		name     string
		controls bool
		opts     []sxirruntime.ParseOption
		want     bool
	}{
		{"none", true, nil, true},
		{"no limit controls", false, nil, true},
		{"unit and report", true, []sxirruntime.ParseOption{sxirruntime.WithUnit(sxirinput.Bytes), sxirruntime.WithComputeReport(&out)}, true},
		{"context", true, []sxirruntime.ParseOption{sxirruntime.WithContext(context.Background())}, true},
		{"unlimited memory", true, []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Memory: sxirruntime.Unlimited})}, true},
		{"missing tokens", true, []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(3)}, false},
		{"expectations", true, []sxirruntime.ParseOption{sxirruntime.WithExpectations()}, false},
		{"trace", true, []sxirruntime.ParseOption{sxirruntime.WithTrace(func(instrument.TraceEvent) {})}, false},
		{"finite memory", true, []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Memory: 1 << 20})}, false},
		{"input limit", true, []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Input: 2})}, false},
		{"canceled context", true, []sxirruntime.ParseOption{sxirruntime.WithContext(canceled)}, false},
		{"invalid option", false, []sxirruntime.ParseOption{sxirruntime.WithContext(context.Background())}, false},
	} {
		p, ok := startFast(fastRule(tc.controls, true), "abc", tc.opts)
		if ok != tc.want {
			t.Errorf("%s: fast tier %v, want %v", tc.name, ok, tc.want)
		}
		if ok {
			if err, done := FinishFast(p, fastRun(0)); !done || err != nil {
				t.Errorf("%s: finish %v, %v", tc.name, err, done)
			}
		}
	}
}

// The fast tier takes an input of exactly the Input limit and leaves one unit more to the exact tier,
// in the units of the parse: the bytes or the characters of the input.
func TestStartFastInputLimit(t *testing.T) {
	for _, tc := range []struct {
		input string
		unit  sxirinput.PositionUnit
		limit uint64
		want  bool
	}{
		{"abc", sxirinput.CodePoints, 3, true},
		{"abc", sxirinput.CodePoints, 2, false},
		{"abc", sxirinput.Bytes, 3, true},
		{"abc", sxirinput.Bytes, 2, false},
		// Two characters of five bytes.
		{"é€", sxirinput.CodePoints, 2, true},
		{"é€", sxirinput.CodePoints, 1, false},
		{"é€", sxirinput.Bytes, 5, true},
		{"é€", sxirinput.Bytes, 4, false},
	} {
		p, ok := startFast(fastRule(true, false), tc.input, []sxirruntime.ParseOption{sxirruntime.WithUnit(tc.unit), sxirruntime.WithLimits(sxirruntime.Limits{Input: tc.limit})})
		if ok != tc.want {
			t.Errorf("%q %v, Input limit %d: fast tier %v, want %v", tc.input, tc.unit, tc.limit, ok, tc.want)
		}
		if ok {
			if err, done := FinishFast(p, fastRun(0)); !done || err != nil {
				t.Errorf("%q %v, Input limit %d: finish %v, %v", tc.input, tc.unit, tc.limit, err, done)
			}
		}
	}
}

// The checks of the host decide the compute limit exactly: a count equal to the limit passes, one
// above it stops the parse with LimitCompute, and the end reports the count.
func TestFastComputeLimit(t *testing.T) {
	for _, units := range []uint64{100, 101} {
		var out uint64
		p, ok := startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 100}), sxirruntime.WithComputeReport(&out)})
		if !ok {
			t.Fatal("no fast tier")
		}
		err, done := FinishFast(p, fastRun(units))
		var le *sxirruntime.LimitError
		if exceeded := units > 100; !done || errors.As(err, &le) != exceeded {
			t.Errorf("units %d: done %v, error %v", units, done, err)
		}
		if le != nil && (le.Kind != sxirruntime.LimitCompute || le.Limit != 100 || le.Used != units) {
			t.Errorf("units %d: %+v", units, le)
		}
		if out != units {
			t.Errorf("units %d: reported %d", units, out)
		}
	}
	// The final check decides a count that passed the limit after the last check.
	p, _ := startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 100})})
	err, done := FinishFast(p, func(p *Parser, _ int) (int, bool) { p.Units = 101; return p.n, true })
	if !done || err == nil {
		t.Error("the end of the parse passed a count over the limit")
	}
}

// Under the default limit in code points, the host starts with the budget of a lower bound of the
// input's code points and counts them only when the units pass it, so the decision is that of the
// exact budget.
func TestFastLazyDefaultLimit(t *testing.T) {
	in := strings.Repeat("é", 4096) // 8192 bytes, 4096 code points: budget 4096·1024
	p, ok := startFast(fastRule(true, false), in, nil)
	if !ok {
		t.Fatal("no fast tier")
	}
	if err, done := FinishFast(p, fastRun(4096*1024)); !done || err != nil {
		t.Fatalf("stopped at the exact budget: %v", err)
	}
	p, _ = startFast(fastRule(true, false), in, nil)
	err, done := FinishFast(p, fastRun(4096*1024+1))
	if le := (*sxirruntime.LimitError)(nil); !done || !errors.As(err, &le) || le.Limit != 4096*1024 {
		t.Fatalf("passed the exact budget: %v", err)
	}
}

// A cancellation is observed at a check once 256 units have been counted since the last observation,
// and at the end; the error of the context wins over the compute limit.
func TestFastContext(t *testing.T) {
	// The context is canceled from the first observation after the start, which observes it as the
	// exact tier's start does.
	ctx := &pollCounter{Context: context.Background(), done: make(chan struct{})}
	p, ok := startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx), sxirruntime.WithLimits(sxirruntime.Limits{Compute: 300})})
	if !ok {
		t.Fatal("no fast tier")
	}
	started := ctx.polls
	ctx.cancelAt = started + 1
	err, done := FinishFast(p, func(p *Parser, _ int) (int, bool) {
		fastRun(255)(p, 0)
		if ctx.polls != started {
			t.Errorf("observed %d times before 256 units", ctx.polls-started)
		}
		return fastRun(145)(p, 0)
	})
	if !done || !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want the context's", err)
	}
	// The context is canceled from the first observation after the start.
	ctx2 := &pollCounter{Context: context.Background(), done: make(chan struct{})}
	p, ok = startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx2)})
	if !ok {
		t.Fatal("no fast tier")
	}
	ctx2.cancelAt = ctx2.polls + 1
	if err, _ := FinishFast(p, fastRun(10)); !errors.Is(err, context.Canceled) {
		t.Fatalf("the end did not observe the context: %v", err)
	}
}

// A parse that fails, matches less than the input or calls FastBail bails out, and the exact tier
// parses again.
func TestFastBail(t *testing.T) {
	for name, run := range map[string]func(p *Parser, pos int) (int, bool){
		"fails":   func(p *Parser, pos int) (int, bool) { return pos, false },
		"prefix":  func(p *Parser, pos int) (int, bool) { return 1, true },
		"bailout": func(p *Parser, pos int) (int, bool) { FastBail(); return p.n, true },
	} {
		p, _ := startFast(fastRule(true, false), "abc", nil)
		if err, done := FinishFast(p, run); done || err != nil {
			t.Errorf("%s: done %v, error %v", name, done, err)
		}
	}
}

// panicContext panics with its value at the observation after cancelAt observations.
type panicContext struct {
	context.Context
	done     chan struct{}
	polls    int
	cancelAt int
	value    any
}

func (c *panicContext) Done() <-chan struct{} { return c.done }
func (c *panicContext) Err() error {
	c.polls++
	if c.cancelAt > 0 && c.polls >= c.cancelAt {
		panic(c.value)
	}
	return nil
}

// A panic of the caller's context, at the start or in the parse, reaches the caller with its own
// value, as the exact tier raises it, and the units of the parse are reported.
func TestFastContextPanic(t *testing.T) {
	type mine struct{ n int }
	catch := func(f func()) (x any) {
		defer func() { x = recover() }()
		f()
		return nil
	}
	ctx := &panicContext{Context: context.Background(), done: make(chan struct{}), cancelAt: 1, value: mine{1}}
	if x := catch(func() {
		startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx)})
	}); x != (mine{1}) {
		t.Fatalf("start: recovered %#v", x)
	}
	ctx = &panicContext{Context: context.Background(), done: make(chan struct{}), value: mine{2}}
	var units uint64
	p, ok := startFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx), sxirruntime.WithComputeReport(&units)})
	if !ok {
		t.Fatal("no fast tier")
	}
	ctx.cancelAt = ctx.polls + 1
	if x := catch(func() { FinishFast(p, fastRun(300)) }); x != (mine{2}) {
		t.Fatalf("parse: recovered %#v", x)
	}
	if units != 300 {
		t.Errorf("reported %d units, want 300", units)
	}
}

// FastFirst decides every call of a sequence as the general function of the first-call record does, and
// leaves the same record, in both forms of it: with first calls, repeated calls, rules that turn eager,
// positions past the storage and in other pages, and counters at their rescaling.
func TestFastFirst(t *testing.T) {
	const stride, positions = 3, 5000
	for _, sparse := range []bool{false, true} {
		for seed := range uint64(20) {
			rng := rand.New(rand.NewPCG(seed, 107))
			start := []seenCalls{{}, {calls: math.MaxInt32 - 2, repeats: 5}, {calls: 100}}
			var p Parser
			p.memo.firstCalls = firstCalls{stride: stride, sparse: sparse, calls: slices.Clone(start)}
			want := firstCalls{stride: stride, sparse: sparse, calls: slices.Clone(start)}
			if seed%2 == 0 { // the state after a reset, without counters
				p.memo.calls, want.calls = nil, nil
			}
			pos := 0
			for i := range 20000 {
				if pos += rng.IntN(5) - 1; pos < 0 || rng.IntN(500) == 0 {
					pos = rng.IntN(positions)
				}
				r := rng.IntN(stride)
				if got, first := p.FastFirst(pos, r), want.first(pos, r); got != first {
					t.Fatalf("sparse %t, seed %d, call %d of rule %d at %d: FastFirst %t, first %t", sparse, seed, i, r, pos, got, first)
				}
				if !slices.Equal(p.memo.calls, want.calls) {
					t.Fatalf("sparse %t, seed %d, call %d of rule %d at %d: counters %+v, want %+v", sparse, seed, i, r, pos, p.memo.calls, want.calls)
				}
			}
			if !reflect.DeepEqual(p.memo.firstCalls.seen, want.seen) || p.memo.pageBytes != want.pageBytes || !reflect.DeepEqual(p.memo.pages, want.pages) {
				t.Errorf("sparse %t, seed %d: the records differ", sparse, seed)
			}
		}
	}
}
