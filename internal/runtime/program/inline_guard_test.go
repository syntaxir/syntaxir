package program

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// TestShaperOneFlatInlines keeps Shaper.OneFlat inlinable: the engine and the VM call it for every
// expression that takes one element, and call the full Shaper.One only for a chunked list.
func TestShaperOneFlatInlines(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	out, err := childexec.Command("go", "build", "-gcflags=-m=2", "-o", "/dev/null", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "can inline Shaper.OneFlat with cost") {
		t.Errorf("Shaper.OneFlat is no longer inlinable")
	}
}
