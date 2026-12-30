//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestRunSiteShortWalkUnits checks that a walk of a run site that is shorter than the hot span leaves the
// site as it is on every backend (spec/runtime/parsing.md#run-sites): the nested calls of the grammar walk
// the site back from the end of the input, the first of them over no input, and the site turns hot at the
// same walk everywhere, so the parse counts the same units. A recognition makes no list, so its units
// differ only by where the site turns hot, and not by the copies of elements.
func TestRunSiteShortWalkUnits(t *testing.T) {
	t.Parallel()
	for _, char := range []string{"a", "é"} {
		prog := mustCompile(t, fmt.Sprintf(`@start
rule main = %[1]q main "!" / x*
rule x = %[1]q`, char))
		for _, c := range []struct {
			hot, n    int
			recognize bool
		}{{1, 8, false}, {1, 8, true}, {0, 200, false}, {0, 200, true}} { // 0 is the hot span of the charge model
			var want uint64
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				var units uint64
				stats := new(state.HotStats)
				o := ParseOptions{Backend: b, Recognize: c.recognize, Tune: state.Tuning{RunHot: c.hot, Stats: stats}, ComputeReport: &units}
				if _, err := prog.ParseWith("main", strings.Repeat(char, c.n), o); err != nil {
					t.Fatal(err)
				}
				if stats.RunHotTurns.Load() == 0 {
					t.Errorf("%v, %d of %q, recognize %t: no run site turned hot", b, c.n, char, c.recognize)
				}
				if b == Closure {
					want = units
				} else if units != want {
					t.Errorf("%v, %d of %q, recognize %t: %d units, the closure backend counts %d", b, c.n, char, c.recognize, units, want)
				}
			}
		}
	}
}
