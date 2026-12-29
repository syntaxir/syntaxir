package program

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/inlinetest"
)

// TestShaperOneFlatInlines keeps Shaper.OneFlat inlinable: the engine and the VM call it for every
// expression that takes one element, and call the full Shaper.One only for a chunked list.
func TestShaperOneFlatInlines(t *testing.T) {
	out := string(inlinetest.Decisions(t, "", "."))
	if !strings.Contains(out, "can inline Shaper.OneFlat with cost") {
		t.Errorf("Shaper.OneFlat is no longer inlinable")
	}
}
