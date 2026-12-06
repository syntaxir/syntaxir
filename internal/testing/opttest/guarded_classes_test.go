package opttest

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestGuardedClassesKeepTheEngines checks guarded-classes on the VMs, whose ordinary module it
// changes, over grammars whose guarded alternatives begin with classes of one and several bytes, of
// invalid UTF-8 and of truncated sequences: on each grammar the pass changes the module of both VMs;
// with it on, both VMs parse and recognize every input with the result, the expectations and the
// units of the closure engine, which runs no Flow pass; and with it off, every engine parses,
// recognizes, traces and parses as a Document every input as with it on.
func TestGuardedClassesKeepTheEngines(t *testing.T) {
	t.Parallel()
	f, ok := pass.Lookup(flowpass.PassGuardedClasses)
	if !ok {
		t.Fatalf("%s is not registered", flowpass.PassGuardedClasses)
	}
	off, err := pass.Settings{}.With(f.Name, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.GuardedClassCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := compiletest.Parse(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range []pass.Backend{pass.BackendRecursiveVM, pass.BackendIterativeVM} {
				if observable(t, g, b, nil) == observable(t, g, b, toggled(f)) {
					t.Errorf("turning %s off leaves the %s module unchanged", f.Name, b)
				}
			}
			prog, err := entry.Compile(g, entry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range c.Inputs {
				for _, recognize := range []bool{false, true} {
					run := func(b engine.Backend) string {
						var units uint64
						n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize, ComputeReport: &units})
						return fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units)
					}
					want := run(engine.Closure)
					for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
						if got := run(b); got != want {
							t.Errorf("%q recognize=%t: %v %s, closure %s", in, recognize, b, got, want)
						}
					}
				}
			}
			if on, off := engineRuns(t, c, pass.Settings{}), engineRuns(t, c, off); on != off {
				t.Errorf("with %s off the engines differ from the default build\n default %s\n off     %s", f.Name, on, off)
			}
		})
	}
}
