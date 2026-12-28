package state_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestTriviaGuardReadsAreLinear checks the work that a guard through trivia adds to the walks of its
// scan site. A guard reads the run of its class ahead of the walk, which counts no unit, so its
// reading must cost no more than the walk that follows it: it takes the record that the walk takes.
// The grammars evaluate a guard once for each level of a nest at one position and once for each
// position inside a run; a guard that read each run to its end would read a number of characters
// quadratic in the input.
func TestTriviaGuardReadsAreLinear(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.TriviaGuardWorkCases {
		prog := enginetest.MustCompile(t, c.Src)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			for _, recognize := range []bool{false, true} {
				for _, n := range []int{500, 2000} {
					stats := new(state.HotStats)
					in := c.Input(n)
					o := engine.ParseOptions{Backend: b, Recognize: recognize, Tune: state.Tuning{Stats: stats}}
					prog.ParseWith("main", in, o)
					reads := stats.GuardReads.Load()
					// Each evaluation reads the characters before its first crossing and at most one stride
					// more, and the walks before the site has records read the run a few times.
					span := int64(o.Tune.ScanHotSpan() + state.ScanStride + 8)
					if max := span * int64(len(in)); reads > max {
						t.Errorf("%s, %s, recognize=%t: the guards read %d characters over an input of %d, want at most %d", c.Name, b, recognize, reads, len(in), max)
					}
					if reads < int64(n) {
						t.Errorf("%s, %s, recognize=%t: the guards read %d characters: the grammar has no guard over the run", c.Name, b, recognize, reads)
					}
				}
			}
		}
	}
}
