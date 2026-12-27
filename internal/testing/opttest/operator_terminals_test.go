package opttest

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestOperatorTerminalsEngines checks the engines on the Operators Rules of the differential corpus of
// design record 087 (codegentest.OperatorCases): the closure engine and both VMs agree on the result,
// the expectations and the units of every parse, recognition and parse that may insert missing
// tokens, with the setting operator-terminals on and off; and with it off, every engine parses,
// recognizes, traces and parses as a Document every input with the result, units, events and
// statistics of the default build.
func TestOperatorTerminalsEngines(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(elaborate.OperatorTerminals, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.OperatorCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := compiletest.Parse(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			var runs [2]string
			for k, s := range []pass.Settings{{}, off} {
				prog, err := entry.Compile(g, entry.Options{Settings: s})
				if err != nil {
					t.Fatal(err)
				}
				var out []byte
				for _, in := range c.Inputs {
					for _, mode := range []engine.ParseOptions{{}, {Recognize: true}, {MissingTokens: 2}} {
						var want string
						for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
							o := mode
							var units sxirruntime.ComputeReport
							o.Backend, o.Expectations, o.ComputeReport = b, true, &units
							n, err := prog.ParseWith("", in, o)
							got := fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units.Units)
							if b == engine.Closure {
								want = got
								out = fmt.Appendf(out, "\n%q recognize=%t missing=%d: %s", in, mode.Recognize, mode.MissingTokens, got)
							} else if got != want {
								t.Errorf("%q recognize=%t missing=%d settings %d: %v differs from the closure engine\n closure %s\n %v %s",
									in, mode.Recognize, mode.MissingTokens, k, b, want, b, got)
							}
						}
					}
				}
				runs[k] = string(out)
			}
			if runs[0] != runs[1] {
				t.Errorf("with %s off the closure engine differs from the default build\n default %s\n off     %s", elaborate.OperatorTerminals, runs[0], runs[1])
			}
			if d, o := engineRuns(t, c, pass.Settings{}), engineRuns(t, c, off); d != o {
				t.Errorf("with %s off the engines differ from the default build\n default %s\n off     %s", elaborate.OperatorTerminals, d, o)
			}
		})
	}
}
