package print

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// TestGrowthBitsMatchModel checks that the generated TypeScript parsers give a bit in present sets to
// as many growth identities of a cycle as the executable model does, which the conformance cases of
// the dependency memo assume.
func TestGrowthBitsMatchModel(t *testing.T) {
	if maxGrowthBits != ref.CtxGrowthBits {
		t.Fatalf("maxGrowthBits = %d, the model gives a bit to %d growth identities", maxGrowthBits, ref.CtxGrowthBits)
	}
}
