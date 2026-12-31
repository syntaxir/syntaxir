package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/inlinetest"
)

// TestMemoWrappersInline keeps the lookups and stores by position inlined into the calls of rules: they
// find the slot and pass it to the function that the threshold rules share with them, and are at the
// compiler's inlining budget. A call that is not inlined costs every memoized rule its frame.
func TestMemoWrappersInline(t *testing.T) {
	out := string(inlinetest.Decisions(t, "", "."))
	for _, name := range []string{"(*TParser).memoGet", "(*TParser).memoPut", "(*memoTable).put"} {
		if !strings.Contains(out, "can inline "+name+" with cost") {
			t.Errorf("%s is no longer inlinable", name)
		}
	}
}
