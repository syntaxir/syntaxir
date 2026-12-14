//go:build !sxir_budget_controls_reference

package state_test

import (
	"errors"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// leastLimit returns the least limit, as set by with, under which parse ends without reaching a
// limit: the units that the parse uses, since a parse stops at the first charge beyond its limit.
// Every parse that ends must end with the same error as the parse under the largest limit.
func leastLimit(t *testing.T, with func(n uint64) runtime.Limits, parseFn func(runtime.Limits) error) uint64 {
	t.Helper()
	lo, hi := uint64(1), uint64(1)<<24
	end := parseFn(with(hi))
	var syntax value.SyntaxErrors
	if end != nil && !errors.As(end, &syntax) {
		t.Fatalf("the parse under a limit of %d fails with %v, not a syntax error", hi, end)
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		err := parseFn(with(mid))
		if errors.Is(err, runtime.ErrLimit) {
			lo = mid + 1
			continue
		}
		if (err == nil) != (end == nil) || err != nil && err.Error() != end.Error() {
			t.Fatalf("the parse ends with %v under a limit of %d and with %v under %d", err, mid, end, uint64(1)<<24)
		}
		hi = mid
	}
	return hi
}

// TestBudgetUnrecordedContextCalls pins the compute and memory of a parse whose left-recursive
// calls run in a context that records no dependencies, as for rules that contain #missing with
// missing tokens, or without the context memo: their results go to no table, so such a call
// allocates no entry and copies no recovered errors. It covers missing tokens in the parse on every
// backend and in recognition, and the parse without the context memo on every backend.
func TestBudgetUnrecordedContextCalls(t *testing.T) {
	t.Parallel()
	const grammar = `rule e = f "+" "a" / f "-" "a" / "a" g
rule f = e ("x" / "y" / "z")?
rule g = ";" / "x" #recover(skip=[b]+)`
	// In missingProg, g may call h, so every rule of the cycle contains #missing.
	missingProg, prog := enginetest.MustCompile(t, grammar+" / h\nrule h = \"q\" #missing"), enginetest.MustCompile(t, grammar)
	type run struct {
		backend   engine.Backend
		recognize bool
		missing   int
		ctxOff    bool
	}
	type usage struct{ compute, memory uint64 }
	want := map[run]usage{
		{engine.Closure, false, 10, false}:           {38, 39940},
		{engine.Closure, true, 10, false}:            {38, 5084},
		{engine.Closure, false, 0, true}:             {38, 41484},
		{engine.Bytecode, false, 0, true}:            {38, 70092},
		{engine.BytecodeIterative, false, 0, true}:   {38, 72332},
		{engine.Bytecode, false, 10, false}:          {38, 68548},
		{engine.BytecodeIterative, false, 10, false}: {38, 70156},
		{engine.Bytecode, true, 10, false}:           {38, 29612},
	}
	const source = "abb+a-a+a"
	for r, w := range want {
		if r.recognize && !state.LazyOffsets {
			// The reference build builds a recognition's offset table while decoding: one 4-byte
			// entry per code point and one for the end, which the default defers to the first text.
			w.memory += 4 * uint64(utf8.RuneCountInString(source)+1)
		}
		p := prog
		if r.missing != 0 {
			p = missingProg
		}
		parseFn := func(l runtime.Limits) error {
			_, err := p.ParseWith("e", source, engine.ParseOptions{Backend: r.backend, Recognize: r.recognize, MissingTokens: r.missing, ContextMemoOff: r.ctxOff, Limits: l})
			return err
		}
		got := usage{
			compute: leastLimit(t, func(n uint64) runtime.Limits { return runtime.Limits{Compute: n} }, parseFn),
			memory:  leastLimit(t, func(n uint64) runtime.Limits { return runtime.Limits{Memory: n} }, parseFn),
		}
		if got != w {
			t.Errorf("%+v: used %+v, want %+v", r, got, w)
		}
	}
}

// TestBudgetCallEndTakesErrorsForNoUnit pins the end of a memoized call that takes the entries of
// its recovered errors into its entry: taking them counts no compute unit
// (spec/runtime/parsing.md#compute-units), so the units of the call do not depend on whether its
// result is stored, and no limit interrupts the call between keeping its expectations (Keep) and
// storing its entry. Under the least limit the call keeps its expectations, stores its entry with the
// errors as one list, and counts nothing.
func TestBudgetCallEndTakesErrorsForNoUnit(t *testing.T) {
	t.Parallel()
	p := &state.Parser{Memo: state.NewMemoTable(), MemoAll: true, Expectations: true}
	r := &state.Rule{}
	r.ID, r.Memo = 1, true
	st := &state.CallState{}
	p.CallBegin(r, 0, st)
	p.Expect(0, 7)
	p.Recovered = append(p.Recovered, state.ErrEntry(&value.SyntaxError{}), state.ErrEntry(&value.SyntaxError{}), state.ErrEntry(&value.SyntaxError{}))
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 1})
	if err := statetest.CatchFatal(t, func() { p.CallEnd(r, st, nil, true) }); err != nil {
		t.Fatalf("the end of the call under a limit of 1: %v", err)
	}
	if _, stored := p.Memo.Get(state.MemoKey{Rule: r.ID}); !stored || len(p.LastKept) != 1 {
		t.Fatalf("the call ended without keeping its expectations (%d kept) or storing its entry (%v)", len(p.LastKept), stored)
	}
	if p.Control.Used != 0 {
		t.Fatalf("taking three entries counted %d units, want 0", p.Control.Used)
	}
	if len(p.Recovered) != 1 {
		t.Fatalf("the record holds %d entries after the store, want the one list that took their place", len(p.Recovered))
	}
}
