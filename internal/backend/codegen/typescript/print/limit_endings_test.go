package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestLimitEndings checks the end check of generated TypeScript parses that end early, by the
// run-time error of an action or by the nesting limit, through each entry point: a Compute limit below
// the units of the parse stops it with a compute-limit interruption, and any other limit lets it end
// as it does without one (codegentest.LimitEndings).
func TestLimitEndings(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, c := range codegentest.LimitEndings {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			runs := codegentest.ParseLimitEndingRuns(t, codegentest.LimitEndingsTS(t, c, nil))
			for _, p := range codegentest.LimitEndingProblems(c, runs) {
				t.Error(p)
			}
		})
	}
}

// TestLimitEndingsMutants is the negative control of TestLimitEndings: a library whose action failure or
// nesting limit ends the parse without the end check fails it.
func TestLimitEndingsMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, m := range []struct {
		name, old, new string
		c              int
	}{
		{"action failure", "    this.p.endUnits(false);\n", "", 0},
		{"nesting limit", "  tooDeep(): never {\n    this.endUnits(false);\n", "  tooDeep(): never {\n", 4},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			mutate := func(src string) string {
				if n := strings.Count(src, m.old); n != 1 {
					t.Fatalf("the bundle has %d copies of %q, want 1", n, m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			}
			c := codegentest.LimitEndings[m.c]
			runs := codegentest.ParseLimitEndingRuns(t, codegentest.LimitEndingsTS(t, c, mutate))
			if len(codegentest.LimitEndingProblems(c, runs)) == 0 {
				t.Fatal("the mutant passes")
			}
		})
	}
}
