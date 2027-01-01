package libgo

import (
	"errors"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func typedFastRule() *TRule { return &TRule{Rule: fastRule(true, false)} }

// startTypedFast starts a fast parse as a generated entry point does, which resolves the options first.
func startTypedFast(r *TRule, input string, opts []sxirruntime.ParseOption) (*TParser, bool) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil {
		return nil, false
	}
	return TStartFast(r, input, o)
}

// typedFastRun returns a typed fast parse that matches the whole input with the value v after counting
// units with the check of the fast tier.
func typedFastRun(units uint64, v any) func(p *TParser, pos int) (any, int, bool) {
	run := fastRun(units)
	return func(p *TParser, pos int) (any, int, bool) {
		end, ok := run(p.Parser, pos)
		return v, end, ok
	}
}

func typedFastText(v any) string { return v.(string) + "!" }

// A typed fast parse that matches the whole input returns its converted value, reports its units, and
// decides the compute limit exactly.
func TestTypedFastResult(t *testing.T) {
	for _, units := range []uint64{100, 101} {
		var out uint64
		p, ok := startTypedFast(typedFastRule(), "abc", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 100}), sxirruntime.WithComputeReport(&out)})
		if !ok {
			t.Fatal("no fast tier")
		}
		v, err, done := TFinishFast(p, nil, typedFastRun(units, "v"), typedFastText)
		want := "v!"
		if units > 100 {
			want = ""
		}
		var le *sxirruntime.LimitError
		if !done || v != want || errors.As(err, &le) != (units > 100) {
			t.Errorf("units %d: value %q, error %v, done %v", units, v, err, done)
		}
		if out != units {
			t.Errorf("units %d: reported %d", units, out)
		}
	}
}

// A match without a value is the zero value, which the exact tier returns without a conversion too.
func TestTypedFastNil(t *testing.T) {
	p, ok := startTypedFast(typedFastRule(), "abc", nil)
	if !ok {
		t.Fatal("no fast tier")
	}
	v, err, done := TFinishFast(p, nil, typedFastRun(1, nil), typedFastText)
	if !done || err != nil || v != "" {
		t.Errorf("value %q, error %v, done %v", v, err, done)
	}
}

// A typed parse with an option that only the exact tier serves has no fast parse.
func TestTypedFastSelection(t *testing.T) {
	for name, opts := range map[string][]sxirruntime.ParseOption{
		"missing tokens": {sxirruntime.WithMissingTokens(3)},
		"finite memory":  {sxirruntime.WithLimits(sxirruntime.Limits{Memory: 1 << 20})},
		"input limit":    {sxirruntime.WithLimits(sxirruntime.Limits{Input: 2})},
	} {
		if _, ok := startTypedFast(typedFastRule(), "abc", opts); ok {
			t.Errorf("%s: a fast parse started", name)
		}
	}
}

// A typed fast parse bails out where one of the recognizer does, and at the failure of an action and of
// the conversion of its value, which the exact tier reports. It reports no units, and the parser that it
// returns to the pool raises the failures of the next parse.
func TestTypedFastBail(t *testing.T) {
	action := func(p *TParser) { p.actionFailed("main", evalError{"no value"}) }
	convert := func(p *TParser) { p.TConvertResult(&TRule{Rule: &Rule{NodeType: "T"}, Nt: 1}, 1) }
	for name, run := range map[string]func(p *TParser, pos int) (any, int, bool){
		"fails":      func(p *TParser, pos int) (any, int, bool) { return nil, pos, false },
		"prefix":     func(p *TParser, pos int) (any, int, bool) { return "v", 1, true },
		"bailout":    func(p *TParser, pos int) (any, int, bool) { FastBail(); return "v", p.n, true },
		"action":     func(p *TParser, pos int) (any, int, bool) { action(p); return "v", p.n, true },
		"conversion": func(p *TParser, pos int) (any, int, bool) { convert(p); return "v", p.n, true },
	} {
		var out uint64
		p, ok := startTypedFast(typedFastRule(), "abc", []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&out)})
		if !ok {
			t.Fatal("no fast tier")
		}
		out = 7 // the start clears the report
		if v, err, done := TFinishFast(p, nil, run, typedFastText); done || err != nil || v != "" {
			t.Errorf("%s: value %q, error %v, done %v", name, v, err, done)
		}
		if out != 7 {
			t.Errorf("%s: a bail-out reported %d units", name, out)
		}
		func() {
			defer func() {
				if _, ok := recover().(fatal); !ok {
					t.Errorf("%s: the next parse does not raise the failure of an action", name)
				}
			}()
			q := takeTParser()
			q.setGrammar(typedFastRule().g)
			action(q)
		}()
	}
}
