//go:build sxir_long

package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// TestContinuationLookaheadScale measures the grammars whose deciding unit leaves to its
// continuation a lookahead of a memoized rule that reaches a scanning source, and holds the
// classifier to the measurement. Every level of the nesting of E fails in its first alternative
// and evaluates the lookahead of a later one at its own position, which scans over the rest of the
// input: the memo answers M at one position, not at the next. The cost of 4n levels is then at
// least 12 times that of n on every backend, and the classifier does not call the grammar linear.
// Each of them memoizes M, or it would not witness the rule. The control, whose lookahead calls a
// recursion without a scanning source, costs at most 5 times as much and is linear. The reference
// build has no compute limit, so it checks the classes alone.
func TestContinuationLookaheadScale(t *testing.T) {
	const cxRules = "rule M = \"(\" [(b]* X\nrule X = \"d\"\nrule Z = M\nrule W = \"(\" [(b] W / \"(\"\n"
	const nestRules = "rule F = \"[\" E \"]\" / \"x\"\nrule W = [a-z]*\nrule N = [^!]*\n"
	cxInput := func(n int) string { return strings.Repeat("(", n) + "b" }
	nestInput := func(n int) string { return strings.Repeat("([", n) + "(x" + strings.Repeat("z", n) }
	for _, g := range []struct {
		name, src string
		input     func(int) string
		quadratic bool
	}{
		{"positive lookahead", "rule main = E $$\nrule E = \"(\" E \"c\" / &M \"[\" / \"b\"\n" + cxRules, cxInput, true},
		{"negative lookahead", "rule main = E $$\nrule E = \"(\" E \"c\" / !M \"[\" / \"b\"\n" + cxRules, cxInput, true},
		{"alternative before the match", "rule main = E $$\nrule E = \"(\" E \"c\" / !(M / \"(\") \"x\" / \"b\"\n" + cxRules, cxInput, true},
		{"control without a scan", "rule main = E $$\nrule E = \"(\" E \"c\" / &W \"[\" / \"b\"\n" + cxRules, cxInput, false},
		{"nesting through another rule, recursive M", "rule main = E $$\nrule E = \"(\" F W \"!\" / &M \"#\"\nrule M = \"(\" N / \"[\" M\n" + nestRules, nestInput, true},
		{"nesting through another rule, M called twice", "rule main = E M? $$\nrule E = \"(\" F W \"!\" / &M \"#\"\nrule M = \"(\" N\n" + nestRules, nestInput, true},
		{"nesting through another rule, negative lookahead", "rule main = E $$\nrule E = \"(\" F W \"!\" / !M \"#\"\nrule M = \"(\" N / \"[\" M\n" + nestRules, nestInput, true},
	} {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			src := "@start\n" + g.src
			ast, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			c, err := complexity.ClassifyComplexityControlled(ast, "main", nil)
			if err != nil {
				t.Fatal(err)
			}
			if g.quadratic && !c.Memoized["M"] {
				t.Fatalf("M is not memoized, so the grammar does not witness the rule: %v", c.Memoized)
			}
			if linear := c.Class == complexity.ClassLinear; linear == g.quadratic {
				t.Errorf("class %v, want linear %v\nreasons %v", c.Class, !g.quadratic, c.Reasons)
			}
			if !state.BudgetControlsEnabled {
				return
			}
			p, err := complexitytest.Compile(src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				var cost [2]uint64
				for i, n := range []int{100, 400} {
					r, err := complexitytest.StepsLenient(p, g.input(n), b, complexitytest.Cap)
					if err != nil {
						t.Fatal(err)
					}
					if r.Capped {
						t.Fatalf("%s: size %d: capped", complexitytest.BackendName(b), n)
					}
					cost[i] = r.Steps
				}
				t.Logf("%s: cost %d for 100 and %d for 400", complexitytest.BackendName(b), cost[0], cost[1])
				if g.quadratic && float64(cost[1]) < 12*float64(cost[0]) {
					t.Errorf("%s: cost %d for 100 and %d for 400, want at least 12 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
				if !g.quadratic && float64(cost[1]) > 5*float64(cost[0]) {
					t.Errorf("%s: cost %d for 100 and %d for 400, want at most 5 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
			}
		})
	}
}
