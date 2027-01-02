package opttest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestEqualUnitsEngines checks that the closure engine and both VMs agree on the grammars of the
// differential tests of design record 083 (codegentest.EqualUnitsCases): the result, the
// expectations and the units of every parse and recognition. Documents run none of the record's
// mechanisms. The generated parsers are compared with the engine on the same corpus by
// TestEqualUnitsCorpus.
func TestEqualUnitsEngines(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.EqualUnitsCases() {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		prog, err := entry.Compile(g, entry.Options{Settings: pass.Settings{}})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, in := range c.Inputs {
			for _, recognize := range []bool{false, true} {
				var want string
				for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
					var units uint64
					n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize, ComputeReport: &units})
					got := fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units)
					if b == engine.Closure {
						want = got
					} else if got != want {
						t.Errorf("%s %q recognize=%t: %v differs from the closure engine\n closure %s\n %v %s", c.Name, in, recognize, b, want, b, got)
					}
				}
			}
		}
	}
}

// TestScanWalksBelowTheMinimumCountTheirRunThreeTimes checks the units of five walks of a scan site from
// one start that fall short of the minimum: the first two turn the site hot, the third stores its record
// and the others take it, so three of them count the characters after the hot span. The generated
// parsers are held to these units by TestEqualUnitsCorpus and TestEqualUnitsTSCorpus.
func TestScanWalksBelowTheMinimumCountTheirRunThreeTimes(t *testing.T) {
	t.Parallel()
	g, err := compiletest.Parse(codegentest.ScanBelowMinimumUnits)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: pass.Settings{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		units := func(n int) uint64 {
			var u uint64
			if _, err := prog.ParseWith("", strings.Repeat("x", n), engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &u}); err == nil {
				t.Fatalf("%v: a run of %d characters parses", b, n)
			}
			return u
		}
		if got := units(99) - units(20); got != 3*(99-20) {
			t.Errorf("%v: 79 more characters count %d more units, want %d", b, got, 3*(99-20))
		}
	}
}

// TestEqualUnitsSettingsKeepTheEngines checks each setting of design record 083 on the engines: with
// it turned off, the closure engine and both VMs parse and recognize every input of the
// equal-units corpus with the result, the expectations and the units of the default build, and a
// Document parses it with the same result and statistics, which counts the evaluations: Documents
// run none of the record's mechanisms.
func TestEqualUnitsSettingsKeepTheEngines(t *testing.T) {
	t.Parallel()
	cases := codegentest.EqualUnitsCases()
	defaults := make([]string, len(cases))
	for i, c := range cases {
		defaults[i] = engineRuns(t, c, pass.Settings{})
	}
	for _, name := range []string{corepass.PassTriviaGuards, elaborate.DirectLeftCalls} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := pass.Settings{}.With(name, 0)
			if err != nil {
				t.Fatal(err)
			}
			for i, c := range cases {
				if got := engineRuns(t, c, s); got != defaults[i] {
					t.Errorf("%s: with %s off the engines differ from the default build\n default %s\n off     %s", c.Name, name, defaults[i], got)
				}
			}
		})
	}
}

// TestStreamUnitsOfTheStoreAllControl checks that the grammar "threshold rule, stream elements" of the
// equal-units corpus tells the units of a stream parse under threshold-store-all from the default ones,
// on every engine that streams, and that the engines agree in each mode: a comparison of the control's
// generated parsers with the default engine would fail on it.
func TestStreamUnitsOfTheStoreAllControl(t *testing.T) {
	t.Parallel()
	const name = "threshold rule, stream elements"
	cases := codegentest.EqualUnitsCases()
	i := slices.IndexFunc(cases, func(c codegentest.Case) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no case %q", name)
	}
	g, err := compiletest.Parse(cases[i].Src)
	if err != nil {
		t.Fatal(err)
	}
	all, err := pass.Settings{}.With(elaborate.ThresholdStoreAll, 1)
	if err != nil {
		t.Fatal(err)
	}
	// The three calls of w at the start of the element: evaluated each time by default, and answered
	// from the entry of the first in the control.
	const in = "aa;"
	var runs [2]uint64
	for k, s := range []pass.Settings{{}, all} {
		prog, err := entry.Compile(g, entry.Options{Settings: s})
		if err != nil {
			t.Fatal(err)
		}
		for j, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			var units uint64
			if err := prog.ParseStreamWith("main", strings.NewReader(in), nil, engine.ParseOptions{Backend: b, ComputeReport: &units}); err != nil {
				t.Fatalf("%v: %v", b, err)
			}
			if j == 0 {
				runs[k] = units
			} else if units != runs[k] {
				t.Errorf("mode %d: %v counts %d units, the closure engine %d", k, b, units, runs[k])
			}
		}
	}
	if runs[1] >= runs[0] {
		t.Errorf("the control counts %d stream units and the default mode %d, want fewer in the control", runs[1], runs[0])
	}
}

// TestTriviaGuardsAtTheNestingLimit checks the nesting limit of the guards through trivia on the
// engines: with a small depth limit, every engine parses and recognizes nestings of signs from below
// the limit to past it, each sign followed by trivia, with the result, the error and its position and
// the units of the build without the guards. A guard skips only where the calls on its way stay within
// the limit; at the limit and one past it the ordinary evaluation raises the error.
func TestTriviaGuardsAtTheNestingLimit(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassTriviaGuards, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.EqualUnitsCases() {
		if c.Name != "calculator, left recursion" && c.Name != "long trivia chain" {
			continue
		}
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var runs [2]string
		for k, s := range []pass.Settings{{}, off} {
			prog, err := entry.Compile(g, entry.Options{Settings: s})
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			var out []byte
			// A sign nests two recursive rules in each grammar, so two limits of each parity put the
			// guard of the innermost alternative at the limit and one past it.
			for limit := 12; limit <= 15; limit++ {
				for _, in := range codegentest.NestingLimitInputs(limit) {
					for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
						for _, recognize := range []bool{false, true} {
							var units uint64
							n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize,
								Limits: sxirruntime.Limits{Depth: uint64(limit)}, ComputeReport: &units})
							out = fmt.Appendf(out, "\n%d %q %v recognize=%t: %s units=%d", limit, in, b, recognize, codegentest.ResultJSON(n, err), units)
						}
					}
				}
			}
			runs[k] = string(out)
		}
		if runs[0] != runs[1] {
			t.Errorf("%s: the engines differ from the build without guards through trivia at the nesting limit\n on  %s\n off %s", c.Name, runs[0], runs[1])
		}
		if !strings.Contains(runs[0], "nesting too deep") {
			t.Errorf("%s: no input reaches the nesting limit:%s", c.Name, runs[0])
		}
	}
}

// TestTriviaGuardsInLoadedModules checks the guards through trivia of a compiled grammar: the module of
// the default build holds TRIVIAGUARD instructions and the module of the build without the setting
// none, and each, written to a file and loaded, parses and recognizes every input of the corpus case
// on both VMs with the result, the expectations and the units of the other: the module without them
// evaluates the alternatives.
func TestTriviaGuardsInLoadedModules(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassTriviaGuards, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.EqualUnitsCases() {
		if c.Name != "calculator, left recursion" && c.Name != "long trivia chain" {
			continue
		}
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var runs [2]string
		for k, s := range []pass.Settings{{}, off} {
			prog, err := entry.Compile(g, entry.Options{Settings: s})
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			var out []byte
			// A file holds the module of one mode: the parse mode's parses, the recognize mode's
			// recognizes.
			for _, recognize := range []bool{false, true} {
				mode := engine.CompiledParse
				if recognize {
					mode = engine.CompiledRecognize
				}
				data, err := prog.Marshal("", mode)
				if err != nil {
					t.Fatalf("%s: %v", c.Name, err)
				}
				loaded, _, err := engine.LoadProgram(data)
				if err != nil {
					t.Fatalf("%s: %v", c.Name, err)
				}
				if has, want := strings.Contains(loaded.Module().Disassemble(), "TRIVIAGUARD"), k == 0; has != want {
					t.Fatalf("%s: the loaded %v module of settings %v holds TRIVIAGUARD: %t, want %t", c.Name, mode, s, has, want)
				}
				for _, in := range c.Inputs {
					for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
						var units uint64
						n, err := loaded.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize, ComputeReport: &units})
						out = fmt.Appendf(out, "\n%q %v recognize=%t: %s units=%d", in, b, recognize, codegentest.ResultJSON(n, err), units)
					}
				}
			}
			runs[k] = string(out)
		}
		if runs[0] != runs[1] {
			t.Errorf("%s: the loaded module without guards through trivia parses otherwise\n on  %s\n off %s", c.Name, runs[0], runs[1])
		}
	}
}
