package corepass_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestSeededRepeats checks which repetitions may start inside a growth that their element reads
// (Facts.SeededRepeats), by the names of the rules that hold a seeded one.
func TestSeededRepeats(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"no left recursion", "rule main = x* $$\nrule x = \"a\" \";\"", nil},
		{"list of left-recursive expressions", "rule main = stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+", nil},
		{"element calls its rule", "rule main = r $$\nrule r = x*\nrule x = r \"c\" / \"c\"", []string{"r"}},
		{"after a nullable prefix", "rule main = r $$\nrule r = \"a\"? x* \"!\"\nrule x = r \"c\" / \"c\"", []string{"r"}},
		{"after consumed input", "rule main = expr $$\nrule expr = expr \"(\" (expr \",\")* \")\" / [a-z]", nil},
		{"in a lookahead", "rule main = r $$\nrule r = &(x* \"!\") \"c\" / \"b\"\nrule x = r \"c\" / \"c\"", []string{"r"}},
		{"element reads the leader from a lookahead", "rule main = &r r \"!\" / l $$\nrule l = r \"?\" / \"x\"+ \"?\" \"z\"\nrule r = x*\nrule x = &l \"x\"", []string{"r"}},
		{"element on another cycle", "rule main = a $$\nrule a = b* a \"+\" / \"n\"\nrule b = b \"x\" / \"y\"", nil},
		{"several leaders", "rule main = r \"!\" / m \"?\"\nrule m = m \"m\" / l\nrule l = l \"l\" / m \"k\" / r\nrule r = x*\nrule x = l \"c\" / \"c\"", []string{"r"}},
		{"cycle only with token insertion", "rule main = r $$\nrule r = x*\nrule x = \"v\" #missing r \"c\" / \"c\"", []string{"r"}},
		{"in an operand", "rule main = e $$\nrule e = #operators {\n operand x* \"n\"\n level { infix left \"+\" }\n}\nrule x = e \"c\" / \"c\"", []string{"e"}},
		{"in an Operators skip", "rule main = e $$\nrule e = #operators {\n skip x*\n operand \"n\"\n level { infix left \"+\" }\n}\nrule x = e \"c\" / \"c\"", []string{"e"}},
		{"element reads the leader from an Operators skip", "rule main = r $$\nrule r = x*\nrule x = o \"c\"\nrule o = #operators {\n skip r\n operand \"n\"\n level { infix left \"+\" }\n}", []string{"r"}},
		{"in the skip of a recovery", "rule main = r $$\nrule r = \"a\" #recover(skip=x+)\nrule x = r \"c\" / \"c\"", []string{"r"}},
		{"element reads the leader from the skip of a recovery", "rule main = r $$\nrule r = x*\nrule x = \"v\" #recover(skip=r \"c\")", []string{"r"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := compiletest.Parse(c.src)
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
			seeded := corepass.Compute(m, nil).SeededRepeats()
			var got []string
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				core.Walk(r.Body, func(n core.Node) {
					if rep, ok := n.(*core.Repeat); ok && seeded[rep] && !slices.Contains(got, r.Name) {
						got = append(got, r.Name)
					}
				})
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("rules with a seeded repetition %q, want %q", got, c.want)
			}
		})
	}
}
