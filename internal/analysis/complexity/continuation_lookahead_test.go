package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/parser"
)

// continuationLookaheadCase is a grammar whose deciding unit leaves to its continuation a
// lookahead of a rule M, with the input of n levels of its nesting. A quadratic one memoizes M,
// which reaches a scanning source; the control calls a recursion without one.
type continuationLookaheadCase struct {
	name, src string
	input     func(int) string
	quadratic bool
}

// continuationLookaheadCases returns the grammars of TestContinuationLookaheadScale and
// TestContinuationLookaheadMemoMutant.
func continuationLookaheadCases() []continuationLookaheadCase {
	const cxRules = "rule M = \"(\" [(b]* X\nrule X = \"d\"\nrule Z = M\nrule W = \"(\" [(b] W / \"(\"\n"
	const nestRules = "rule F = \"[\" E \"]\" / \"x\"\nrule W = [a-z]*\nrule N = [^!]*\n"
	cxInput := func(n int) string { return strings.Repeat("(", n) + "b" }
	nestInput := func(n int) string { return strings.Repeat("([", n) + "(x" + strings.Repeat("z", n) }
	return []continuationLookaheadCase{
		{"positive lookahead", "rule main = E $$\nrule E = \"(\" E \"c\" / &M \"[\" / \"b\"\n" + cxRules, cxInput, true},
		{"negative lookahead", "rule main = E $$\nrule E = \"(\" E \"c\" / !M \"[\" / \"b\"\n" + cxRules, cxInput, true},
		{"alternative before the match", "rule main = E $$\nrule E = \"(\" E \"c\" / !(M / \"(\") \"x\" / \"b\"\n" + cxRules, cxInput, true},
		{"control without a scan", "rule main = E $$\nrule E = \"(\" E \"c\" / &W \"[\" / \"b\"\n" + cxRules, cxInput, false},
		{"nesting through another rule, recursive M", "rule main = E $$\nrule E = \"(\" F W \"!\" / &M \"#\"\nrule M = \"(\" N / \"[\" M\n" + nestRules, nestInput, true},
		{"nesting through another rule, M called twice", "rule main = E M? $$\nrule E = \"(\" F W \"!\" / &M \"#\"\nrule M = \"(\" N\n" + nestRules, nestInput, true},
		{"nesting through another rule, negative lookahead", "rule main = E $$\nrule E = \"(\" F W \"!\" / !M \"#\"\nrule M = \"(\" N / \"[\" M\n" + nestRules, nestInput, true},
	}
}

// TestContinuationLookaheadMemoMutant checks that the rule on the memoized calls is what refuses
// the grammars of TestContinuationLookaheadScale: each of them memoizes M and is not classified
// linear, and with a memoized call that reaches a scanning source taken as a constant in a
// lookahead that only the continuation evaluates (the mutant) each is classified linear. The
// control is linear both ways. The hook is a package variable, so the test does not run in
// parallel.
func TestContinuationLookaheadMemoMutant(t *testing.T) {
	for _, g := range continuationLookaheadCases() {
		ast, err := parser.Parse("@start\n" + g.src)
		if err != nil {
			t.Fatalf("%s: %v", g.name, err)
		}
		for _, mutant := range []bool{false, true} {
			restore := complexity.SetFreshMemo(mutant)
			c, err := complexity.ClassifyComplexityControlled(ast, "main", nil)
			restore()
			if err != nil {
				t.Fatalf("%s: %v", g.name, err)
			}
			if g.quadratic && !c.Memoized["M"] {
				t.Fatalf("%s: M is not memoized, so the grammar does not witness the rule: %v", g.name, c.Memoized)
			}
			if linear, want := c.Class == complexity.ClassLinear, !g.quadratic || mutant; linear != want {
				t.Errorf("%s, mutant %v: class %v, want linear %v\nreasons %v", g.name, mutant, c.Class, want, c.Reasons)
			}
		}
	}
}
