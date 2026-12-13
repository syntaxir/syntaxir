//go:build sxir_long

package state_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestDocumentGrowthCompareRandomLong is TestDocumentGrowthCompareRandom over more grammars, from other
// seeds.
func TestDocumentGrowthCompareRandomLong(t *testing.T) {
	t.Parallel()
	for _, b := range engineBackends {
		t.Run(b.String(), func(t *testing.T) {
			t.Parallel()
			for seed := uint64(2); seed < 12; seed++ {
				if d := growthCompareSearch(t, seed, 1000, b, state.Tuning{}); d != "" {
					t.Fatalf("seed %d:\n%s", seed, d)
				}
			}
		})
	}
}
