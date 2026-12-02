package sample_test

import (
	"os"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/sample"
)

// TestPythonCoverageFloor holds the coverage of the Python grammar, whose statements depend on
// predicates over the indentation that rules capture as lists of nodes with captures: the generator
// reaches statements and blocks only by deciding them. The search of one seed can stay among inputs
// without statements (a few seeds in ten do, and which ones changes with any edit of the grammar),
// so the floors hold the union of the coverage of four seeds. They are a little below the measured
// union (152 rules and 188 alternatives), so that changes to the search do not trip them.
func TestPythonCoverageFloor(t *testing.T) {
	if testing.Short() {
		t.Skip("generates 4 times 50 Python inputs")
	}
	src, err := os.ReadFile("../../testdata/grammars/python/python.sxir")
	if err != nil {
		t.Fatal(err)
	}
	p, err := enginetest.CompileSource(string(src), "main")
	if err != nil {
		t.Fatal(err)
	}
	var rules, alternatives int
	missedRules := map[string]int{}
	missedAlternatives := map[sample.Alternative]int{}
	const seeds = 4
	for seed := uint64(1); seed <= seeds; seed++ {
		g, err := sample.New(engine.Reference(p), sample.WithSeed(seed), sample.WithCoverage())
		if err != nil {
			t.Fatal(err)
		}
		inputs, err := g.Generate(50)
		if err != nil {
			t.Fatal(err)
		}
		checkParse(t, p, inputs)
		c := g.Coverage()
		t.Logf("seed %d: rules %d/%d, alternatives %d/%d", seed, c.RulesCovered, c.Rules, c.AlternativesCovered, c.Alternatives)
		rules, alternatives = c.Rules, c.Alternatives
		for _, r := range missedRuleNames(c) {
			missedRules[r]++
		}
		for _, a := range c.MissedAlternatives {
			missedAlternatives[a.Alternative]++
		}
	}
	// What every seed missed, and so what the union of their coverage leaves out.
	var neverRules []string
	for r, n := range missedRules {
		if n == seeds {
			neverRules = append(neverRules, r)
		}
	}
	neverAlternatives := 0
	for _, n := range missedAlternatives {
		if n == seeds {
			neverAlternatives++
		}
	}
	rulesCovered, alternativesCovered := rules-len(neverRules), alternatives-neverAlternatives
	t.Logf("union: rules %d/%d, alternatives %d/%d", rulesCovered, rules, alternativesCovered, alternatives)
	if rulesCovered < 140 || alternativesCovered < 170 {
		t.Errorf("union of %d seeds: rules %d/%d, alternatives %d/%d; want at least 140 rules and 170 alternatives", seeds, rulesCovered, rules, alternativesCovered, alternatives)
	}
	for _, r := range []string{"first_stmts", "stmts", "stmt", "simple_stmts", "block"} {
		if slices.Contains(neverRules, r) {
			t.Errorf("no input of any seed exercised rule %s", r)
		}
	}
}
