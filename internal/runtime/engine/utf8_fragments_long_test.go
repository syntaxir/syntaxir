//go:build sxir_long && !sxir_budget_controls_reference

package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestReaderUTF8FragmentsMatchString checks the reader parses of the engine against its string
// parses on inputs that mix fragments of invalid UTF-8 with characters of every width at the edges of
// 64-byte blocks, over grammars whose non-ASCII and folded tokens, classes, lookaheads and inserted
// tokens read them: the values, errors with their lines, columns and expectations, and the compute
// units, for every shape of the reads and every variant of the limits.
func TestReaderUTF8FragmentsMatchString(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.UTF8FragmentCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.Src)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.Inputs {
					checkReaderMatchesString(t, prog, in, o)
				}
			})
		})
	}
}
