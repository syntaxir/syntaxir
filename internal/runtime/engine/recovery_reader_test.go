//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestRecoveryPassesReaderMemory checks the memory of a reader parse with recovery enabled, whose
// strict pass keeps the input that its watermark drops for the recovery pass, counted against the
// memory limit:
//   - under the least limit at which the parse of a valid input with recovery off ends, the parse
//     with recovery enabled ends too, as keeping the input would pass the limit and the parse drops
//     it; the mutant that holds the whole input in the window stops at the limit;
//   - under the least limit at which the parse of an input that fails late with recovery off
//     returns its syntax error, the parse with recovery enabled drops the kept input, which lowers
//     its memory count, so its strict pass runs to that error, and the recovery pass, which would
//     read the dropped input again, stops for memory before it starts: the parse returns a memory
//     stop of a count past the limit after one pass, a stop of the recovery pass, whose compute
//     report counts the strict pass alone; the mutant that keeps the input outside the count runs
//     the recovery pass, and the mutant that swaps the labels of the passes labels the stop strict;
//   - without a limit, the recovery pass reads the kept input and the parse gives what the string
//     parse gives.
func TestRecoveryPassesReaderMemory(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]", 1)
	valid := strings.Repeat("a1;\n", 4000)
	invalid := valid + "a1\nb2" + strings.Repeat("a1;\n", 4) + "!"
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(b.String()+"/"+u.String(), func(t *testing.T) {
				o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true}
				passes := 0
				parse := func(o ParseOptions, limit uint64, in string) (string, error) {
					o.Limits.Memory = limit
					passes = 0
					o.Tune.PassEnd = func(*state.Parser, error) { passes++ }
					n, err := prog.parseShape(readerShapes[2], in, o)
					return codegentest.ResultJSON(n, err), err
				}
				off := o
				off.NoRecovery = true
				// least returns the least limit at which the parse of in with recovery off does not
				// stop at the memory limit.
				least := func(in string) uint64 {
					lo, hi := uint64(1), uint64(1<<30)
					for lo < hi {
						var le *runtime.LimitError
						if mid := lo + (hi-lo)/2; func() bool { _, err := parse(off, mid, in); return !errors.As(err, &le) }() {
							hi = mid
						} else {
							lo = mid + 1
						}
					}
					return hi
				}
				memoryStop := func(err error) bool {
					var le *runtime.LimitError
					return errors.As(err, &le) && le.Kind == runtime.LimitMemory
				}

				limit := least(valid)
				if limit >= uint64(len(valid)) {
					t.Fatalf("the parse with recovery off needs %d bytes: it holds the whole input", limit)
				}
				if _, err := parse(o, limit, valid); err != nil {
					t.Errorf("valid input, recovery enabled, limit %d: %v", limit, err)
				}
				mut := o
				mut.Tune.PassMut = state.PassRereadCounted
				if _, err := parse(mut, limit, valid); !memoryStop(err) {
					t.Errorf("mutant holding the input: %v, want a memory stop", err)
				}

				limit = least(invalid)
				want, werr := parse(off, limit, invalid)
				if isSyntaxErrors(werr) || werr == nil {
					t.Fatalf("invalid input with recovery off: %s", want)
				}
				var le *runtime.LimitError
				var report runtime.ComputeReport
				reported := o
				reported.ComputeReport = &report
				if got, err := parse(reported, limit, invalid); !errors.As(err, &le) || le.Kind != runtime.LimitMemory || le.Limit != limit || le.Used <= limit || le.Pass != instrument.PassRecovery || passes != 1 {
					t.Errorf("invalid input, recovery enabled, limit %d: %s in %d passes, want a memory stop of the recovery pass after one", limit, got, passes)
				} else if !strings.Contains(err.Error(), "in the recovery pass") {
					t.Errorf("the memory stop of the recovery pass reads %q", err)
				} else if le.Requested == 0 || le.Requested > le.Used || le.Used-le.Requested > limit {
					// The request is the kept input, the charge that took the count over the limit.
					t.Errorf("the memory stop of the recovery pass: used %d, requested %d, limit %d", le.Used, le.Requested, limit)
				}
				if report.Units == 0 || report.StrictUnits != report.Units || report.RecoveryUnits != 0 {
					t.Errorf("the report of a parse stopped before its recovery pass: %+v", report)
				}
				swapped := o
				swapped.Tune.PassMut = state.PassSwapped
				if _, err := parse(swapped, limit, invalid); !errors.As(err, &le) || le.Pass != instrument.PassStrict {
					t.Errorf("mutant swapping the passes not caught: %v", err)
				}
				mut.Tune.PassMut = state.PassRereadUncounted
				if got, err := parse(mut, limit, invalid); memoryStop(err) && passes == 1 {
					t.Errorf("mutant keeping the input uncounted: %s in one pass", got)
				}

				if got, err := parse(o, 0, invalid); !isSyntaxErrors(err) || passes != 2 {
					t.Errorf("invalid input without a limit: %s in %d passes, want the recovered parse", got, passes)
				}
				checkReaderMatchesString(t, prog, invalid, o)
			})
		}
	}
}
