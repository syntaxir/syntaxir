package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestFastInputLimitMutant is the proof that TestStartFastInputLimit holds the Input limit at which
// StartFast leaves an input to the exact tier: refusing an input of exactly the limit fails it.
func TestFastInputLimitMutant(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	t.Parallel()
	overlay := mutatedLib(t, "lib.go", "func ", "prepareText", "if n > max {\n\t\tpanic", "if n >= max {\n\t\tpanic")
	out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestStartFastInputLimit$").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--- FAIL: TestStartFastInputLimit ") {
		t.Errorf("the mutant passes TestStartFastInputLimit: %v\n%s", err, out)
	}
}
