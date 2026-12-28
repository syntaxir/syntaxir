//go:build sxir_long

package complexity_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// TestVisitScale measures the grammars of visitCases and holds the classifier to the measurement:
// on every backend a refused grammar costs at least 12 times as much for 400 levels or elements as
// for 100, and a linear one at most 5 times as much. The reference build has no compute limit, so it
// checks the classes alone.
func TestVisitScale(t *testing.T) {
	for _, g := range visitCases() {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			c := visitClass(t, g.src)
			quadratic := g.hook != ""
			if linear := c.Class == complexity.ClassLinear; linear == quadratic {
				t.Errorf("class %v, want linear %v\nreasons %v", c.Class, !quadratic, c.Reasons)
			}
			if !state.BudgetControlsEnabled {
				return
			}
			p, err := complexitytest.Compile(g.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				var cost [2]uint64
				for i, n := range []int{100, 400} {
					// Steps fails on an action error.
					r, err := complexitytest.Steps(p, g.input(n), b, complexitytest.Cap)
					if err != nil {
						t.Fatal(err)
					}
					if r.Capped {
						t.Fatalf("%s: size %d: capped", complexitytest.BackendName(b), n)
					}
					cost[i] = r.Steps
				}
				t.Logf("%s: cost %d for 100 and %d for 400", complexitytest.BackendName(b), cost[0], cost[1])
				switch {
				case quadratic && float64(cost[1]) < 12*float64(cost[0]):
					t.Errorf("%s: cost %d for 100 and %d for 400, want at least 12 times", complexitytest.BackendName(b), cost[0], cost[1])
				case !quadratic && float64(cost[1]) > 5*float64(cost[0]):
					t.Errorf("%s: cost %d for 100 and %d for 400, want at most 5 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
			}
		})
	}
}
