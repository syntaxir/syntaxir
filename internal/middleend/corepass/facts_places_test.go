package corepass_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestTransientCountsWrittenPlaces pins which rules an ordinary parse leaves unmemoized because they
// are called from at most one place in the grammar (spec/runtime/parsing.md, Evaluations of Rules).
// The facts count the calls of the Core module; each case is a form whose lowering could change that
// count from the one of the written grammar: the lines of an Operators Rule, an inline action, whose
// hidden rule holds the calls inside it, a repetition with a minimum, a level-restricted call, and the
// twin of a caller. A rule that calls no rule is transient whatever calls it, so every counted rule
// calls d, and each form called at one place is paired with the same form and a second place.
func TestTransientCountsWrittenPlaces(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		transient map[string]bool
	}{
		{"one call", `
rule s = n
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": true}},
		{"two calls", `
rule s = n "x" / n
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": false}},
		{"one operand line", `
rule s = e
rule e = #operators { operand n; level { infix left "+" } }
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": true}},
		{"two operand lines", `
rule s = e
rule e = #operators { operand n "x"; operand n; level { infix left "+" } }
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": false}},
		{"one operand line under several levels", `
rule s = e
rule e = #operators { operand n; level { infix left "+" }; level { infix left "*" }; level { prefix "-" } }
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": true}},
		{"an operand line and an operator part", `
rule s = e
rule e = #operators { operand n; level { infix left "+" n } }
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": false}},
		{"the skip of an Operators Rule", `
rule s = e
rule e = #operators { skip ws; operand d; level { infix left "+" } }
rule ws = (d "_")*
rule d = [0-9]
`, map[string]bool{"ws": true}},
		{"the skip and another call", `
rule s = ws e
rule e = #operators { skip ws; operand d; level { infix left "+" } }
rule ws = (d "_")*
rule d = [0-9]
`, map[string]bool{"ws": false}},
		{"a call inside an inline action", `
rule s = (n "!" => 1) / "x"
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": true}},
		{"calls inside and outside an inline action", `
rule s = (n "!" => 1) / n
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": false}},
		{"a repetition with a minimum", `
rule s = n+
rule n = d d
rule d = [0-9]
`, map[string]bool{"n": true}},
		{"a level-restricted call", `
rule s = level(e, sum) ";"
rule e = #operators { operand d; level sum { infix left "+" } }
rule d = [0-9]
`, map[string]bool{"e": true}},
		{"a level-restricted call and a plain one", `
rule s = level(e, sum) ";" / e
rule e = #operators { operand d; level sum { infix left "+" } }
rule d = [0-9]
`, map[string]bool{"e": false}},
		{"a caller with a twin", `
rule s = !a "z" / a
rule a = n "?"
rule n = d d
rule d = [0-9]
`, map[string]bool{"a": false, "n": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, err := compiletest.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := compiletest.Compile(g, check.Options{})
			if err != nil {
				t.Fatal(err)
			}
			m, err := elaborate.CoreFrom(prog, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range m.Rules {
				if r != nil {
					r.Policy = core.Policy{}
				}
			}
			f := corepass.Compute(m, nil)
			seen := map[string]bool{}
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				want, ok := tc.transient[r.Name]
				if !ok {
					continue
				}
				seen[r.Name] = true
				if got := f.Rules[r.ID].Transient; got != want {
					t.Errorf("rule %s: transient %v, want %v", r.Name, got, want)
				}
			}
			for name := range tc.transient {
				if !seen[name] {
					t.Errorf("no rule %s in the Core module", name)
				}
			}
		})
	}
}
