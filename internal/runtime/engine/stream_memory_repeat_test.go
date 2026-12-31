//go:build !sxir_budget_controls_reference

package engine_test

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamMemoryIsTheSameInEveryRun checks that a stream needs the same memory limit each time it is parsed:
// every run passes at the least limit that passed once, and none below it. The records that hold the recovered
// errors are in Go maps, whose order differs from run to run.
func TestStreamMemoryIsTheSameInEveryRun(t *testing.T) {
	t.Parallel()
	prog, err := enginetest.CompileSource(codegentest.HeldErrorsGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode} {
		for seed := range int64(4) {
			in := codegentest.HeldErrorsStream(seed)
			tail := int(seed%2) * 1000
			passes := func(limit uint64) bool {
				err := prog.ParseStream(strings.NewReader(in), func(value.Node) error { return nil }, engine.WithBackend(b),
					engine.WithLimits(runtime.Limits{Memory: limit}), engine.WithDiagnosticLimit(tail))
				return !errors.Is(err, runtime.ErrLimit)
			}
			least, most := uint64(1), uint64(1<<40)
			for least < most {
				if mid := least + (most-least)/2; passes(mid) {
					most = mid
				} else {
					least = mid + 1
				}
			}
			at, below := 0, 0
			const runs = 12
			for range runs {
				if passes(least) {
					at++
				}
				if passes(least - 1) {
					below++
				}
			}
			if at != runs || below != 0 {
				t.Errorf("backend %v, seed %d: of %d runs, %d pass at the limit %d and %d just below it", b, seed, runs, at, least, below)
			}
		}
	}
}
