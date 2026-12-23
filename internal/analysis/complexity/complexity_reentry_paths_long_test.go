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

// TestReentryPathsScale measures the grammars in which a later alternative of the first
// alternative of X re-enters the growth of the leader R, and holds the classifier to the
// measurement. In the first three R examines input with K before it reaches X again: on k opening
// parentheses and "n", the nesting of X calls R at each of them, and the first step of the growth
// of R evaluates K there, which scans the rest of the parentheses. In the fourth the path of R
// reaches X again after a call that it shares with the alternative and that consumes one
// character, so the alternative runs again one position later, and its scan reads the rest of
// the input from there. In the fifth the path consumes a character of the word with which the
// alternative begins before it reaches X again, with the same effect. The cost of 4k is then at
// least 12 times that of k on every backend, and the classifier does not call the grammar linear.
// The controls, whose shared or examining call reads other characters, cost at most 5 times as
// much and are linear. The reference build has no compute limit, so it checks the classes alone.
func TestReentryPathsScale(t *testing.T) {
	const kTail = "rule X = \"(\" X \")\" / R \"+\"\nrule K = W W\n"
	const kMain = "@start\nrule main = X $$ / \"?\" K \"?\" K\n"
	const tMain = "@start\nrule main = X $$ / \"?\" T \"?\" T / \"?\" U \"?\" U\nrule R = \"n\" / T X \"*\"\nrule U = V V\n"
	parens := func(n int) string { return strings.Repeat("(", n) + "n" }
	dashes := func(n int) string { return strings.Repeat("-", n) + "n" }
	as := func(n int) string { return strings.Repeat("a", n) + "n" }
	for _, g := range []struct {
		name, src string
		input     func(int) string
		quadratic bool
	}{
		{"scanning call before the left call", kMain + "rule R = \"n\" / K X \"*\"\nrule W = [(]*\n" + kTail, parens, true},
		{"scanning call through a rule", kMain + "rule R = \"n\" / Y \"*\"\nrule Y = K X\nrule W = [(]*\n" + kTail, parens, true},
		{"optional space before a call of the cycle", kMain + "rule R = \"n\" / C Y \"*\"\nrule Y = K X\nrule C = \" \"?\nrule W = [(]*\n" + kTail, parens, true},
		{"shared optional character", tMain + "rule X = T U \")\" / R \"+\"\nrule T = \"-\"?\nrule V = [-]*\n", dashes, true},
		{"word consumed by an optional call", "@start\nrule main = X $$ / \"?\" U \"?\" U\nrule R = \"n\" / M X \"*\"\nrule X = \"aa\" U \")\" / R \"+\"\nrule M = \"a\" / \"\"\nrule U = V V\nrule V = [-a]*\n", as, true},
		{"control scanning brackets", kMain + "rule R = \"n\" / K X \"*\"\nrule W = [\\[]*\n" + kTail, parens, false},
		{"control scanning spaces", kMain + "rule R = \"n\" / K X \"*\"\nrule W = [ ]*\n" + kTail, parens, false},
		{"control sharing spaces", tMain + "rule X = T U \")\" / R \"+\"\nrule T = W W\nrule W = [ ]*\nrule V = [-]*\n", dashes, false},
	} {
		t.Run(g.name, func(t *testing.T) {
			src := g.src
			ast, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			c, err := complexity.ClassifyComplexityControlled(ast, "main", nil)
			if err != nil {
				t.Fatal(err)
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
