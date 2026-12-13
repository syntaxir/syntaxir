//go:build sxir_long

package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestDocumentGrowthRangesRandomLong searches larger grammars and texts than
// TestDocumentGrowthRangesRandom, from more seeds.
func TestDocumentGrowthRangesRandomLong(t *testing.T) {
	for seed := uint64(2); seed <= 21; seed++ {
		if d := growthRangesSearch(t, seed, 1500, 4, 20, Closure, state.Tuning{}); d != "" {
			t.Fatalf("seed %d: %s", seed, d)
		}
	}
}
