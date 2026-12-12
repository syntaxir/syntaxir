package libgo

import (
	"context"
	"errors"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

func fastRule(controls, expectations bool) *Rule {
	return &Rule{Name: "main", g: &grammar{NoBudgetControls: !controls, Expectations: expectations, maxDepth: 100000}}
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
		_, ok := StartFast(fastRule(tc.controls, true), "abc", tc.opts)
		if ok != tc.want {
			t.Errorf("%s: fast tier %v, want %v", tc.name, ok, tc.want)
		}
	}
}

// The checks of the fast tier decide the compute limit exactly: a count equal to the limit passes,
// one above it stops the parse with LimitCompute, and the end reports the count.
func TestFastComputeLimit(t *testing.T) {
	for _, units := range []uint64{100, 101} {
		var out uint64
		f, ok := StartFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 100}), sxirruntime.WithComputeReport(&out)})
		if !ok {
			t.Fatal("no fast tier")
		}
		f.Units = units
		stopped := f.Units > f.Check && !f.Poll()
		err := f.End()
		var le *sxirruntime.LimitError
		if exceeded := units > 100; stopped != exceeded || errors.As(err, &le) != exceeded {
			t.Errorf("units %d: stopped %v, error %v", units, stopped, err)
		}
		if le != nil && (le.Kind != sxirruntime.LimitCompute || le.Limit != 100 || le.Used != units) {
			t.Errorf("units %d: %+v", units, le)
		}
		if out != units {
			t.Errorf("units %d: reported %d", units, out)
		}
	}
	// The final check decides a count that passed the limit after the last check.
	f, _ := StartFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 100})})
	f.Units = 101
	if err := f.End(); err == nil {
		t.Error("the end of the parse passed a count over the limit")
	}
}

// Under the default limit in code points, the fast tier starts with the budget of a lower bound of
// the input's code points and counts them only when the units pass it, so the decision is that of
// the exact budget.
func TestFastLazyDefaultLimit(t *testing.T) {
	in := strings.Repeat("é", 4096) // 8192 bytes, 4096 code points: budget 4096·1024
	f, ok := StartFast(fastRule(true, false), in, nil)
	if !ok {
		t.Fatal("no fast tier")
	}
	f.Units = 4096 * 1024
	if f.Units > f.Check && !f.Poll() {
		t.Fatalf("stopped at the exact budget: %v", f.Err())
	}
	f.Units++
	if f.Units > f.Check && !f.Poll() {
		if le := (*sxirruntime.LimitError)(nil); !errors.As(f.Err(), &le) || le.Limit != 4096*1024 {
			t.Fatalf("error %v", f.Err())
		}
		return
	}
	t.Fatal("passed the exact budget")
}

// A cancellation is observed at a check once 256 units have been counted since the last observation,
// and at the end; the error of the context wins over the compute limit.
func TestFastContext(t *testing.T) {
	ctx := &pollCounter{Context: context.Background(), done: make(chan struct{}), cancelAt: 2}
	f, ok := StartFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx), sxirruntime.WithLimits(sxirruntime.Limits{Compute: 300})})
	if !ok {
		t.Fatal("no fast tier")
	}
	f.Units = 255
	if f.Units > f.Check && !f.Poll() {
		t.Fatal("observed before 256 units")
	}
	f.Units = 400
	if f.Units > f.Check && !f.Poll() {
		if !errors.Is(f.Err(), context.Canceled) {
			t.Fatalf("error %v, want the context's", f.Err())
		}
	} else {
		t.Fatal("no observation after 256 units")
	}
	ctx2 := &pollCounter{Context: context.Background(), done: make(chan struct{}), cancelAt: 2}
	f, _ = StartFast(fastRule(true, false), "abc", []sxirruntime.ParseOption{sxirruntime.WithContext(ctx2)})
	f.Units = 10
	if err := f.End(); !errors.Is(err, context.Canceled) {
		t.Fatalf("the end did not observe the context: %v", err)
	}
}
