package libgo

import (
	"context"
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
func TestFastSelection(t *testing.T) {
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
		_, ok := fastOptions(fastRule(tc.controls, true), "abc", tc.opts)
		if ok != tc.want {
			t.Errorf("%s: fast tier %v, want %v", tc.name, ok, tc.want)
		}
	}
}
