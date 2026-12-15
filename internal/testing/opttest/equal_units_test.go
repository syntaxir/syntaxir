package opttest

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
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

// TestTriviaGuardsAtTheStreamLimit checks the guards whose skips have events to count before the guard
// reads (codegentest.StreamLimitCases) under the default limit of a stream, which rises with each read:
// the skip checks the counter before each read with the units its evaluation has counted by then, so
// the closure and both VMs end each stream of each case as the build without its guards does, whether
// the reader hands the input over one byte at a time or at once, and the stream that crosses the
// position whose default passes the floor ends the parse with LimitCompute. The module of the default
// build of the case "trivia" holds TRIVIAGUARD instructions; the VMs keep no guard of a first character
// with calls on the way, which only the closure skips.
func TestTriviaGuardsAtTheStreamLimit(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.StreamLimitCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			off, err := pass.Settings{}.With(c.Guards, 0)
			if err != nil {
				t.Fatal(err)
			}
			g, err := compiletest.Parse(c.Grammar)
			if err != nil {
				t.Fatal(err)
			}
			var runs [2]string
			for k, s := range []pass.Settings{{}, off} {
				prog, err := entry.Compile(g, entry.Options{Settings: s})
				if err != nil {
					t.Fatal(err)
				}
				if c.Guards == corepass.PassTriviaGuards {
					if has, want := strings.Contains(prog.Module().Disassemble(), "TRIVIAGUARD"), k == 0; has != want {
						t.Fatalf("the module of settings %v holds TRIVIAGUARD: %t, want %t", s, has, want)
					}
				}
				var out []byte
				for _, n := range c.Runs {
					in := c.Input(n)
					for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
						for _, oneByte := range []bool{true, false} {
							var r io.Reader = strings.NewReader(in)
							if oneByte {
								r = iotest.OneByteReader(r)
							}
							elements := 0
							err := prog.ParseStreamWith("main", r, func(value.Node) error { elements++; return nil }, engine.ParseOptions{Backend: b})
							res := fmt.Sprint(err)
							var le *sxirruntime.LimitError
							if errors.As(err, &le) {
								res = fmt.Sprintf("%v limit %d used %d", le.Kind, le.Limit, le.Used)
							}
							if n == c.Crossing && (le == nil || le.Kind != sxirruntime.LimitCompute) {
								t.Errorf("settings %v, %v, one byte %t: the run of %d gives %s, want LimitCompute", s, b, oneByte, n, res)
							}
							out = fmt.Appendf(out, "\n%d %v one byte %t: %d elements, %s", n, b, oneByte, elements, res)
						}
					}
				}
				runs[k] = string(out)
			}
			if runs[0] != runs[1] {
				t.Errorf("the engines differ from the build without the guards at the stream limit\n on  %s\n off %s", runs[0], runs[1])
			}
		})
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
