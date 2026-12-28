//go:build sxir_long

package complexity_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// TestSharedCopyScale measures the grammars of sharedCopyCases, building values, and holds the
// classifier to the measurement: on every backend a refused grammar costs at least 12 times as much
// for 400 levels as for 100, and a linear one at most 5 times as much. The reference build has no
// compute limit, so it leaves the grammars to TestSharedCopyClasses.
func TestSharedCopyScale(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no compute limit")
	}
	for _, g := range sharedCopyCases() {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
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
					if r.Capped || r.ParseErr != nil {
						t.Fatalf("%s: size %d: capped %v, error %v", complexitytest.BackendName(b), n, r.Capped, r.ParseErr)
					}
					cost[i] = r.Steps
				}
				t.Logf("%s: cost %d for 100 and %d for 400", complexitytest.BackendName(b), cost[0], cost[1])
				switch {
				case g.hook != "" && cost[1] < 12*cost[0]:
					t.Errorf("%s: cost %d for 100 and %d for 400, want at least 12 times", complexitytest.BackendName(b), cost[0], cost[1])
				case g.hook == "" && cost[1] > 5*cost[0]:
					t.Errorf("%s: cost %d for 100 and %d for 400, want at most 5 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
			}
		})
	}
}
