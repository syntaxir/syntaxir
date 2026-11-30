package opttest

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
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
