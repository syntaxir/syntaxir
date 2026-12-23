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

// TestReentryPathsScale measures the grammars in which a later alternative of "(" X ")" re-enters
// the growth of the leader R, whose body examines input with K before it reaches X again, and
// holds the classifier to the measurement. On k opening parentheses and "n", the nesting of X
// calls R at each of them, and the first step of the growth of R evaluates K there, which scans
// the rest of the parentheses. The cost of 4k is then at least 12 times that of k on every
// backend, and the classifier does not call the grammar linear. The controls, whose K scans other
// characters, cost at most 5 times as much and are linear. The reference build has no compute
// limit, so it checks the classes alone.
func TestReentryPathsScale(t *testing.T) {
	const tail = "rule X = \"(\" X \")\" / R \"+\"\nrule K = W W\n"
	for _, g := range []struct {
		name, src string
		quadratic bool
	}{
		{"scanning call before the left call", "rule R = \"n\" / K X \"*\"\nrule W = [(]*\n", true},
		{"scanning call through a rule", "rule R = \"n\" / Y \"*\"\nrule Y = K X\nrule W = [(]*\n", true},
		{"optional space before a call of the cycle", "rule R = \"n\" / C Y \"*\"\nrule Y = K X\nrule C = \" \"?\nrule W = [(]*\n", true},
		{"control scanning brackets", "rule R = \"n\" / K X \"*\"\nrule W = [\\[]*\n", false},
		{"control scanning spaces", "rule R = \"n\" / K X \"*\"\nrule W = [ ]*\n", false},
	} {
		t.Run(g.name, func(t *testing.T) {
			src := "@start\nrule main = X $$ / \"?\" K \"?\" K\n" + g.src + tail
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
					r, err := complexitytest.StepsLenient(p, strings.Repeat("(", n)+"n", b, complexitytest.Cap)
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
