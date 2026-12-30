package opttest

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/actionlower"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var concatBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// concatPrograms compiles src with the setting concat-fusion on and off.
func concatPrograms(t *testing.T, src string) (on, off *engine.Program) {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	unfused, err := pass.Settings{}.Without(actionlower.ConcatFusion)
	if err != nil {
		t.Fatal(err)
	}
	if on, err = entry.Compile(g, entry.Options{}); err != nil {
		t.Fatal(err)
	}
	if off, err = entry.Compile(g, entry.Options{Settings: unfused}); err != nil {
		t.Fatal(err)
	}
	return on, off
}

// TestConcatFusionCountsWhatConcatCounts pins the units of parses whose action fails inside a map under
// concat: the list that map would build counts its elements once it is complete, and not at all when the
// function fails before that, whether the concat is fused or not.
func TestConcatFusionCountsWhatConcatCounts(t *testing.T) {
	t.Parallel()
	on, off := concatPrograms(t, "@start\nrule main = xs:(w:word -\",\")* $$ => concat(map($xs, (x) => 1 / len(x.$w)))\nrule word = [a-z]*\n")
	for _, c := range []struct {
		in    string
		units uint64
	}{{"a,", 8}, {"a,b,", 14}, {",", 5}, {"a,,", 9}, {"a,b,,", 13}, {"a,,b,", 12}} {
		for _, b := range concatBackends {
			for name, prog := range map[string]*engine.Program{"on": on, "off": off} {
				var units uint64
				_, _ = prog.ParseWith("", c.in, engine.ParseOptions{Backend: b, ComputeReport: &units})
				if units != c.units {
					t.Errorf("%q on %v with concat-fusion %s: %d units, want %d", c.in, b, name, units, c.units)
				}
			}
		}
	}
}

// TestConcatFusionStopsWhereConcatStops checks the parses of codegentest.ConcatFailures under every Compute
// limit up to the units of the parse: with concat-fusion on and off, a parse has the same result or
// error and the same units, and it ends with the limit error if and only if its units without a limit exceed
// the limit, also where its action would fail later.
func TestConcatFusionStopsWhereConcatStops(t *testing.T) {
	t.Parallel()
	on, off := concatPrograms(t, codegentest.ConcatFailures)
	for _, b := range concatBackends {
		for _, in := range codegentest.ConcatFailureInputs() {
			run := func(prog *engine.Program, limit uint64) (string, uint64, bool) {
				var units uint64
				n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &units, Limits: sxirruntime.Limits{Compute: limit}})
				var stop *sxirruntime.LimitError
				return fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units), units, errors.As(err, &stop) && stop.Kind == sxirruntime.LimitCompute
			}
			_, total, _ := run(off, 0)
			for limit := range total + 2 {
				want, _, stopped := run(off, limit)
				if stopped != (limit != 0 && total > limit) {
					t.Errorf("%q on %v under %d units: stopped at the limit: %t, but the parse counts %d", in, b, limit, stopped, total)
				}
				if got, _, _ := run(on, limit); got != want {
					t.Errorf("%q on %v under %d units:\n fused   %s\n unfused %s", in, b, limit, got, want)
				}
			}
		}
	}
}

// TestConcatFusionMemoryStops checks where a Memory limit ends a parse while the action gathers the elements of
// the first list that the fusion does not build. The specification does not promise that two settings
// stop at the same units (spec/runtime/parsing.md#memory-limit: the count depends on the artifact), but until
// that list is made they take the same storage into use up to the registers of the action, so away from a
// threshold they end with the same kind of error after the same units. That holds for the choice between
// two exceeded limits as well: the list counts after the storage of its values.
func TestConcatFusionMemoryStops(t *testing.T) {
	t.Parallel()
	// slack bounds by how much the registers make the memory count of the unfused parse larger. The hundred
	// values of the list take 1600 bytes and more, so a count before their pushes shows.
	const slack = 128
	for _, b := range concatBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			type stop struct {
				kind  sxirruntime.LimitKind
				units uint64
			}
			run := func(prog *engine.Program, in string, limits sxirruntime.Limits) (s stop, limited bool) {
				_, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &s.units, Limits: limits})
				var l *sxirruntime.LimitError
				if errors.As(err, &l) {
					s.kind = l.Kind
					return s, true
				}
				return s, false
			}
			// compare runs in under the Memory limits that end the unfused parse with fewer than end units, and
			// returns the units at which they ended it.
			compare := func(on, off *engine.Program, in string, end uint64) map[uint64]bool {
				ends := map[uint64]bool{}
				for m := uint64(slack); ; m += slack {
					want, limited := run(off, in, sxirruntime.Limits{Memory: m})
					if !limited || want.units >= end {
						return ends
					}
					if above, _ := run(off, in, sxirruntime.Limits{Memory: m + slack}); above != want {
						continue // a threshold is near
					}
					ends[want.units] = true
					// Alone, and with a Compute limit that the same event exceeds.
					for _, compute := range []uint64{0, want.units - 1} {
						limits := sxirruntime.Limits{Memory: m, Compute: compute}
						ref, _ := run(off, in, limits)
						if ref != want {
							t.Errorf("%d letters, %+v: unfused %+v, want %+v", len(in), limits, ref, want)
						}
						if got, _ := run(on, in, limits); got != want {
							t.Errorf("%d letters, %+v: fused %+v, unfused %+v", len(in), limits, got, want)
						}
					}
				}
			}
			on, off := concatPrograms(t, codegentest.ConcatStops.List)
			atList := 0
			for _, n := range []int{150, 180, 240} {
				in := strings.Repeat("a", n)
				total, _ := run(off, in, sxirruntime.Limits{})
				// The list that concat makes counts a hundred units, after the list that list makes.
				list := total.units - 100
				if compare(on, off, in, list+1)[list] {
					atList++
				}
			}
			if atList == 0 {
				t.Error("no Memory limit ended a parse where the list is complete")
			}
			on, off = concatPrograms(t, codegentest.ConcatStops.Map)
			in := strings.Repeat("a", 400)
			total, _ := run(off, in, sxirruntime.Limits{})
			// After the loop, the list that map makes and the one that concat makes count 400 units each. In
			// it, each element counts a visit and a list of two.
			loop := total.units - 2*400
			within := 0
			for units := range compare(on, off, in, loop) {
				if units > loop-3*400 {
					within++
				}
			}
			if within == 0 {
				t.Error("no Memory limit ended a parse within the loop of map")
			}
		})
	}
}
