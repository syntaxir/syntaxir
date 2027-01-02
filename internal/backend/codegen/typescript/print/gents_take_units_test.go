package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTSTakeUnitsOfStreams holds the units of the streams of generated TypeScript whose walks take records
// (codegentest.TakeCases) to the engine's stream parse, in every chunking and both position units. Of the
// cases at the hot span it streams the runs next to the span of each character.
func TestTSTakeUnitsOfStreams(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.TakeCases() {
		inputs := c.Inputs[:1]
		if strings.Contains(c.Name, "hot span") {
			inputs = nil
			for _, char := range []string{"é", "日", "\xff"} {
				inputs = append(inputs, strings.Repeat(char, 64)+";", strings.Repeat(char, 65)+";")
			}
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, m := range streamOracleMismatches(t, c.Src, inputs, streamOptions{}, nil) {
				t.Error(m)
			}
		})
	}
}
