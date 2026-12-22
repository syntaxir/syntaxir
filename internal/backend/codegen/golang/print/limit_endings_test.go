package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedLimitEndings checks the end check of generated Go parses that end early, by the
// run-time error of an action or by the nesting limit, through each entry point: a Compute limit below
// the units of the parse stops it with LimitCompute, and any other limit lets it end as it does
// without one (codegentest.LimitEndings).
func TestGeneratedLimitEndings(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	for _, c := range codegentest.LimitEndings {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			runs := codegentest.ParseLimitEndingRuns(t, codegentest.LimitEndingsGo(t, c, nil))
			for _, p := range codegentest.LimitEndingProblems(c, runs) {
				t.Error(p)
			}
		})
	}
}

// TestGeneratedLimitEndingsMutants is the negative control of TestGeneratedLimitEndings: a library whose
// action failure or nesting limit ends the parse without the end check fails it.
func TestGeneratedLimitEndingsMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	for _, m := range []struct {
		name, old string
		c         int
	}{
		{"action failure", "func (p *Parser) actionFailed(where string, f any) {\n\tp.endUnits(false)\n", 0},
		{"nesting limit", "func (p *Parser) TooDeep() {\n\tp.endUnits(false)\n", 4},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var edits atomic.Int32
			mutate := func(path, src string) string {
				if n := strings.Count(src, m.old); n > 0 {
					edits.Add(int32(n))
					return strings.ReplaceAll(src, m.old, strings.TrimSuffix(m.old, "\tp.endUnits(false)\n"))
				}
				return src
			}
			c := codegentest.LimitEndings[m.c]
			runs := codegentest.ParseLimitEndingRuns(t, codegentest.LimitEndingsGo(t, c, mutate))
			if edits.Load() != 1 {
				t.Fatalf("the library has %d copies of %q, want 1", edits.Load(), m.old)
			}
			if len(codegentest.LimitEndingProblems(c, runs)) == 0 {
				t.Fatal("the mutant passes")
			}
		})
	}
}
