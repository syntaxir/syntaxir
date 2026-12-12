package engine

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestElementRanges checks the ranges of the values that actions build inside map, filter and fold
// lambdas, on every engine backend, against the ranges that spec/language/actions.md gives them.
func TestElementRanges(t *testing.T) {
	t.Parallel()
	testRanges(t, codegentest.ElementRangeCases())
}

// TestOperatorRanges checks the ranges of the applications of the operators of an Operators Rule, on
// every engine backend, against the ranges that spec/language/operators-rule.md gives them.
func TestOperatorRanges(t *testing.T) {
	t.Parallel()
	testRanges(t, codegentest.OperatorRangeCases())
}

func testRanges(t *testing.T, cases []codegentest.RangeCase) {
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			program := compileBare(t, c.Src)
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
					for i, in := range c.Inputs {
						n, err := program.ParseWith("main", in, ParseOptions{Backend: backend, Unit: unit})
						if got := codegentest.RangeResult(n, err); got != c.Want[i] {
							t.Errorf("%s: input %q\n got  %s\n want %s", fmt.Sprint(backend, "/", unit), in, got, c.Want[i])
						}
					}
				}
			}
		})
	}
}
