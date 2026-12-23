package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestNullableLeaderAttributeScale measures two grammars whose call of the cycle after the left
// call of a nullable leader lies in or after an @error, and holds the classifier to the
// measurement. Where the leader R matches nothing, the call of S runs at the position where the
// growth of R started and grows S there, in every step of the growth of S around it, so the cost
// on "q" and n times "yq" is not linear on any backend, and the classifier does not call the
// grammars linear. The reference build has no compute limit, so it checks the classes alone.
func TestNullableLeaderAttributeScale(t *testing.T) {
	const head = "@start\nrule main = S $$\nrule S = S \"w\" / R \"q\"\n"
	for _, tc := range []struct{ name, rule string }{
		{"call in an @error", `rule R = R (S "y") @error(message="m") / "c" / &"q"`},
		{"call after an @error that can match nothing", `rule R = R ("z"? @error(message="m")) S "y" / "c" / &"q"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := head + tc.rule + "\n"
			ast, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			c, err := complexity.ClassifyComplexityControlled(ast, "main", nil)
			if err != nil {
				t.Fatal(err)
			}
			if c.Class == complexity.ClassLinear {
				t.Errorf("classified linear")
			}
			if !state.BudgetControlsEnabled {
				return
			}
			g, err := enginetest.ParseGrammar(src)
			if err != nil {
				t.Fatal(err)
			}
			p, err := enginetest.Compile(starttest.MarkAll(g), "main")
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				s := complexitytest.Series{Sizes: []int{100, 200, 400}}
				for _, n := range s.Sizes {
					cost, err := complexitytest.StepsLenient(p, "q"+strings.Repeat("yq", n), b, complexitytest.Cap)
					if err != nil {
						t.Fatalf("%s: size %d: %v", complexitytest.BackendName(b), n, err)
					}
					s.Costs = append(s.Costs, cost)
					if cost.ParseErr != nil || cost.Capped {
						t.Fatalf("%s: size %d: the parse failed: %+v", complexitytest.BackendName(b), n, cost)
					}
				}
				t.Logf("%s: costs %v (slopes %.2f)", complexitytest.BackendName(b), s.Costs, s.Slopes())
				if got := complexitytest.Classify(s); got == complexitytest.Linear {
					t.Errorf("%s: costs %v (slopes %.2f) measured linear", complexitytest.BackendName(b), s.Costs, s.Slopes())
				}
			}
		})
	}
}
