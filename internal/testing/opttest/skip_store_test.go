package opttest

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestSkipStoresAtTheNestingLimit checks that the skip of a guard leaves the memo and the nesting as
// the evaluation of the alternative does on every engine, with and without limit controls, for each
// grammar of codegentest.NestingCases: the stored failure of a call that the skip passes over answers
// a later call without nesting, and a skip whose calls the nesting limit does not allow is refused, so
// every engine parses and recognizes the inputs of each case as the build without guards does under
// each depth limit and, under limit controls, counts its units. The input that the stored failure of codegentest.SkipStoreSrc decides succeeds
// under the limit 5.
func TestSkipStoresAtTheNestingLimit(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassGuards, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.NestingCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			want := enginetest.NestingRuns(t, c, off, engine.Closure, true)
			if !strings.Contains(want, "nesting too deep") {
				t.Fatalf("no input reaches the nesting limit:\n%s", want)
			}
			if c.Src == codegentest.SkipStoreSrc {
				for _, line := range strings.Split(want, "\n") {
					if strings.HasPrefix(line, `5 "x((((y" `) && strings.Contains(line, "nesting too deep") {
						t.Fatalf("the stored failure does not decide the parse under the limit 5: %s", line)
					}
				}
			}
			for k, s := range []pass.Settings{off, {}} {
				for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
					for _, controlled := range []bool{true, false} {
						if k == 0 && b == engine.Closure && controlled {
							continue
						}
						w := want
						if !controlled {
							w = codegentest.NestingUnits.ReplaceAllString(want, " units=-")
						}
						if got := enginetest.NestingRuns(t, c, s, b, controlled); got != w {
							t.Errorf("guards %t, %v, limit controls %t: differs from the build without guards\n got  %s\n want %s", k == 1, b, controlled, got, w)
						}
					}
				}
			}
		})
	}
}
