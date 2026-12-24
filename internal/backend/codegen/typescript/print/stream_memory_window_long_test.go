//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestStreamMemoryWindowStreamsMutants is the negative control of TestStreamMemoryWindowStreams for
// the missing-token insertions: a stream whose commits never drop the insertions before the commit
// point holds one for each element, and a growth that keeps counting the insertions of the seeds it
// replaced, or of its last seed after it ended, counts one for each element, which breaks the count of
// the case that inserts in every line.
func TestStreamMemoryWindowStreamsMutants(t *testing.T) {
	t.Parallel()
	for _, m := range []struct{ name, c, old, new string }{
		{"a stream never drops its insertions", "missing", "this.commitMissing(pos);", ""},
		{"a growth keeps counting the seeds it replaced", "missing left recursion", "    seed.ins = this.missingSeedOf(g.missing);\n", "    if (seed.ins !== null) this.alloc(arrayBytes(seed.ins.length));\n    seed.ins = this.missingSeedOf(g.missing);\n"},
		{"a growth keeps counting its last seed", "missing seed", "    const best = this.gamma[g.gi]!.seed;\n", "    const best = this.gamma[g.gi]!.seed;\n    if (best.ins !== null) this.alloc(arrayBytes(best.ins.length));\n"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			c := -1
			for i, cs := range codegentest.StreamWindowCases {
				if cs.Name == m.c {
					c = i
				}
			}
			if c < 0 {
				t.Fatalf("no %s case among the stream window cases", m.c)
			}
			bad := streamWindowTS(t, c, func(src string) string {
				if strings.Count(src, m.old) != 1 {
					t.Fatalf("the bundle has %d copies of %q, not one", strings.Count(src, m.old), m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			})
			if bad == "" {
				t.Fatalf("the mutant passes the window of the %s case", m.c)
			}
		})
	}
}
