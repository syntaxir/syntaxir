package libgo_test

import (
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// fastInputLimitEdit refuses an input of exactly the Input limit.
var fastInputLimitEdit = mutanttest.Edit{File: "pkg/runtime/libgo/lib.go", Old: "if n > max {\n\t\tpanic", New: "if n >= max {\n\t\tpanic"}

// TestFastInputLimitMutant is the proof that TestStartFastInputLimit holds the Input limit at which
// StartFast leaves an input to the exact tier: refusing an input of exactly the limit fails it.
func TestFastInputLimitMutant(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	t.Parallel()
	tests := checkedLibTests(t, "TestStartFastInputLimit")
	overlay := libOverlay(t, func(name, src string) string {
		if name != path.Base(fastInputLimitEdit.File) {
			return src
		}
		out, err := fastInputLimitEdit.Apply(src)
		if err != nil {
			t.Fatal(err)
		}
		return out
	})
	out, err := tests.Mutated(t, overlay).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--- FAIL: TestStartFastInputLimit ") {
		t.Errorf("the mutant passes TestStartFastInputLimit: %v\n%s", err, out)
	}
}
