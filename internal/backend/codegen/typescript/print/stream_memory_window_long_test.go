//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestStreamMemoryWindowStreamsMutants is the negative control of TestStreamMemoryWindowStreams for
// the missing-token insertions: a stream whose commits never drop the insertions before the commit
// point holds one for each element, which breaks the count of the case that inserts in every line.
func TestStreamMemoryWindowStreamsMutants(t *testing.T) {
	t.Parallel()
	c := -1
	for i, cs := range codegentest.StreamWindowCases {
		if cs.Name == "missing" {
			c = i
		}
	}
	if c < 0 {
		t.Fatal("no missing case among the stream window cases")
	}
	const call = "this.commitMissing(pos);"
	bad := streamWindowTS(t, c, func(src string) string {
		if strings.Count(src, call) != 1 {
			t.Fatalf("the bundle has %d copies of %q, not one", strings.Count(src, call), call)
		}
		return strings.Replace(src, call, "", 1)
	})
	if bad == "" {
		t.Fatal("a stream that never drops its insertions passes the window")
	}
}
