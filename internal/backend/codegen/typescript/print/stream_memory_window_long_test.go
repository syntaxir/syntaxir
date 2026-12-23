//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestStreamMemoryWindowStreamsMutants is the negative control of TestStreamMemoryWindowStreams for
// the missing-token insertions: a stream whose commits never drop the insertions before the commit
// point holds one for each element, and a growth that keeps counting the insertions of the seeds it
// replaced, or of its last seed after it ended, counts one for each element, which breaks the count of
// the case that inserts in every line. Each edit changes the library, which the bundle holds once.
func TestStreamMemoryWindowStreamsMutants(t *testing.T) {
	t.Parallel()
	for _, m := range []struct {
		name, c string
		edit    mutanttest.Edit
	}{
		{"a stream never drops its insertions", "missing", mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old: "  commitMissing(pos: number): void {\n    const s = this.missing;\n",
			New: "  commitMissing(pos: number): void {\n    const s = pos < 0 ? this.missing : null;\n"}},
		{"a growth keeps counting the seeds it replaced", "missing left recursion", mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old: "this.releaseMissingSeed(old);", New: ""}},
		{"a growth keeps counting its last seed", "missing seed", mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old: "this.releaseMissingSeed(best.ins);", New: ""}},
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
				out, err := m.edit.Apply(src)
				if err != nil {
					t.Fatalf("the bundle: %v", err)
				}
				return out
			})
			if bad == "" {
				t.Fatalf("the mutant passes the window of the %s case", m.c)
			}
		})
	}
}
