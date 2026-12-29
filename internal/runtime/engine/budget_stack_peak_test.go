//go:build !sxir_budget_controls_reference

package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestMemoryHoldsStacksAtTheirPeak checks that the memory count holds a working stack at the most it
// has held at once (spec/runtime/parsing.md#memory-limit), on every backend, with the case that the
// generated Go and TypeScript parsers check too (codegentest.StackPeakGrammar): the child stack holds the
// elements of the first list, then shrinks before the second list fills it again. The two inputs
// build the same nodes and lists, but the child stack of one holds more of them at once, which is
// all that the smallest limit under which each parse succeeds differs by, at a slot for each element:
// neither the capacity that the stack grew to nor the length that a check happens to find counts.
func TestMemoryHoldsStacksAtTheirPeak(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.StackPeakGrammar)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(b.String(), func(t *testing.T) {
			t.Parallel()
			var mem [2]uint64
			for i, in := range codegentest.StackPeakInputs() {
				mem[i] = minMemory(t, func(m uint64) error {
					_, err := prog.ParseWith("main", in, ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: m}})
					return err
				})
			}
			if got, want := int64(mem[0])-int64(mem[1]), int64(codegentest.StackPeakExtra)*8; got != want {
				t.Fatalf("the parse whose child stack holds %d more elements at once counts %d bytes, the other %d: %d more, want %d",
					codegentest.StackPeakExtra, mem[0], mem[1], got, want)
			}
		})
	}
}
