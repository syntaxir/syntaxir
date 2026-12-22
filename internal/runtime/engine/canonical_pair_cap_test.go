//go:build !sxir_budget_controls_reference

package engine_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestCanonicalPairCap checks where the cap of 64 pairs cuts the comparison of the results of growth
// steps (spec/runtime/parsing.md, Evaluations of Rules), on every backend: on the inputs of
// codegentest.CanonicalPairBoundarySrc, each letter adds one pair to the comparison and the same
// units to the parse, while the results compare equal; the comparison that would visit a 65th pair
// finds them different, so its parse evaluates again what it would have reused, and counts more.
func TestCanonicalPairCap(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(codegentest.CanonicalPairBoundarySrc, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		units := map[int]uint64{}
		for pairs := 62; pairs <= 66; pairs++ {
			var n uint64
			if _, err := p.Parse(codegentest.CanonicalPairBoundaryInput(pairs), engine.WithBackend(backend), engine.Use(runtime.WithComputeReport(&n))); err != nil {
				t.Fatalf("%s, %d pairs: %v", backend, pairs, err)
			}
			units[pairs] = n
		}
		step := units[63] - units[62]
		for pairs, want := range map[int]uint64{64: step, 65: step + 1, 66: step} {
			if got := units[pairs] - units[pairs-1]; got != want {
				t.Errorf("%s: the input of %d pairs counts %d units more than that of %d, want %d (units %v)", backend, pairs, got, pairs-1, want, units)
			}
		}
	}
}
