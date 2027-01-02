package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorsEmptyRecordEnds checks on every backend that an expression that is no right operand applies
// an operator that consumes no input whatever an expression before it did
// (codegentest.EmptyRecordPair): the results after an Operators Rule whose last level took a recorded
// failure are those after another rule that matches the same text. The compute units of each parse and
// recognition are the same on every backend; those of generated parsers are compared with the engine's by
// the tests of the generators. The reference build without budget controls counts no units, so there the
// test compares the results only.
func TestOperatorsEmptyRecordEnds(t *testing.T) {
	t.Parallel()
	// parse returns the result of a parse and the units of the parse and of the recognition.
	parse := func(prog *Program, in string, b Backend) (string, [2]uint64) {
		var units [2]uint64
		opts, ropts := ParseOptions{Backend: b}, ParseOptions{Backend: b, Recognize: true}
		if state.BudgetControlsEnabled {
			opts.ComputeReport, ropts.ComputeReport = &units[0], &units[1]
		}
		n, err := prog.ParseWith("", in, opts)
		_, rerr := prog.ParseWith("", in, ropts)
		if (err == nil) != (rerr == nil) {
			t.Errorf("%q with %v: the parse gives %v, the recognition %v", in, b, err, rerr)
		}
		if err != nil {
			return "no match", units // the expectations of the two grammars differ
		}
		return codegentest.ResultJSON(n, nil) + " " + n.String(), units
	}
	matched := 0
	for _, p := range codegentest.EmptyRecordPairs() {
		record, plain := mustCompile(t, p.Record), mustCompile(t, p.Plain)
		for _, in := range codegentest.EmptyRecordInputs() {
			want, _ := parse(plain, in, Closure)
			_, units := parse(record, in, Closure)
			if want != "no match" {
				matched++
			}
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				if got, _ := parse(plain, in, b); got != want {
					t.Errorf("%s\non %q with %v: %s, but %s on %v", p.Plain, in, b, got, want, Closure)
				}
				got, used := parse(record, in, b)
				if got != want {
					t.Errorf("%s\non %q with %v: %s, want %s", p.Record, in, b, got, want)
				}
				if used != units {
					t.Errorf("%s\non %q with %v: %d units of the parse and the recognition, but %d on %v", p.Record, in, b, used, units, Closure)
				}
			}
		}
	}
	if matched == 0 {
		t.Error("no input matches")
	}
	prog := mustCompile(t, codegentest.EmptyRecordSource)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		n, err := prog.ParseWith("", codegentest.EmptyRecordInput, ParseOptions{Backend: b})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := n.String(), `(lhs:[]@v op:[] rhs:[]@v)@v`; got != want {
			t.Errorf("%s\non %q with %v: %s, want %s", codegentest.EmptyRecordSource, codegentest.EmptyRecordInput, b, got, want)
		}
	}
}

// TestOperatorsEmptyRecordAfterEntry checks the same where the last call of w evaluates nothing, because the
// threshold entry of the call before it answers it: a parse stores one entry, so it evaluates w once.
func TestOperatorsEmptyRecordAfterEntry(t *testing.T) {
	t.Parallel()
	for _, p := range codegentest.EmptyRecordTakes() {
		record, plain := mustCompile(t, p.Record), mustCompile(t, p.Plain)
		for _, v := range []string{"", "a", "^", "a^a"} {
			in := codegentest.EmptyRecordLong + v + "z"
			want, err := plain.ParseWith("", in, ParseOptions{})
			for _, b := range engineBackends {
				stats := new(state.HotStats)
				got, gotErr := record.ParseWith("", in, ParseOptions{Backend: b, Tune: state.Tuning{Stats: stats}})
				if n := stats.ThresholdStores.Load(); n != 1 {
					t.Errorf("%s\non %q with %v: %d threshold entries stored, want 1", p.Record, in, b, n)
				}
				if (gotErr == nil) != (err == nil) {
					t.Errorf("%s\non %q with %v: %v, but %v after another rule", p.Record, in, b, gotErr, err)
				} else if err == nil && got.String() != want.String() {
					t.Errorf("%s\non %q with %v: %s, but %s after another rule", p.Record, in, b, got, want)
				}
			}
		}
	}
}
