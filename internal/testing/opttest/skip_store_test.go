package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestSkipStoresAtTheNestingLimit checks that the skip of a guard leaves the memo as the evaluation of
// the alternative does on every engine, with and without limit controls: the stored failure of a call
// that the skip passes over answers a later call without nesting, so every engine parses and
// recognizes the inputs of codegentest.SkipStoreSrc as the build without guards does under each depth
// limit, and the input that the stored failure decides succeeds under the limit 5.
func TestSkipStoresAtTheNestingLimit(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassGuards, 0)
	if err != nil {
		t.Fatal(err)
	}
	g, err := compiletest.Parse(codegentest.SkipStoreSrc)
	if err != nil {
		t.Fatal(err)
	}
	var want string
	for k, s := range []pass.Settings{off, {}} {
		prog, err := entry.Compile(g, entry.Options{Settings: s})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			for _, controlled := range []bool{true, false} {
				var out strings.Builder
				for _, limit := range codegentest.SkipStoreLimits {
					for _, in := range codegentest.SkipStoreInputs(limit) {
						for _, recognize := range []bool{false, true} {
							o := engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize,
								Limits: sxirruntime.Limits{Depth: uint64(limit), Compute: sxirruntime.Unlimited}}
							var units uint64
							if controlled {
								o.Limits.Compute = 0
								o.ComputeReport = &units
							}
							n, err := prog.ParseWith("", in, o)
							fmt.Fprintf(&out, "%d %q recognize=%t: %s\n", limit, in, recognize, codegentest.ResultJSON(n, err))
						}
					}
				}
				got := out.String()
				if k == 0 && b == engine.Closure && controlled {
					want = got
					if !strings.Contains(want, "nesting too deep") {
						t.Fatalf("no input reaches the nesting limit:\n%s", want)
					}
					for _, line := range strings.Split(want, "\n") {
						if strings.HasPrefix(line, `5 "x((((y" `) && strings.Contains(line, "nesting too deep") {
							t.Fatalf("the stored failure does not decide the parse under the limit 5: %s", line)
						}
					}
					continue
				}
				if got != want {
					t.Errorf("guards %t, %v, limit controls %t: differs from the build without guards\n got  %s\n want %s", k == 1, b, controlled, got, want)
				}
			}
		}
	}
}
