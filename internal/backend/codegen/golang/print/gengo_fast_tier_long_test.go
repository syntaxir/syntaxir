//go:build sxir_long

package print_test

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/examinedref"
)

// TestFastTierParityCases runs the checks of TestFastTierParity on every corpus grammar of
// testdata/grammars with its examples, and on the cases of the scan-site, run-site and skip-run
// analyses, whose inputs also fail and recover errors, where the fast tier bails out and the exact
// tier reports the parse, and on the grammars at the edges of the direct left calls. A grammar
// outside the fast tier's subset must have a recognizer that says why and parses as the exact one.
func TestFastTierParityCases(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	dirs, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", "*", "*.sxir"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []fastTierCase
	for _, d := range dirs {
		name := filepath.Base(filepath.Dir(d))
		if _, err := os.Stat(filepath.Join(filepath.Dir(d), name+".sxir")); err != nil {
			continue
		}
		cases = append(cases, corpusFastTierCase(t, name, false))
	}
	for _, set := range [][]codegentest.Case{codegentest.ScanSiteCases(20), codegentest.RunSiteCases(20, false), codegentest.SkipRunCases(20), codegentest.EqualUnitsCases()} {
		for _, c := range set {
			cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs})
		}
	}
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}

// TestFastTierGrowthRandom runs the checks of TestFastTierGrowth on random inputs: mutants of the
// inputs of each case, and strings over the characters that its grammar names, with more sampled
// inputs of the calculator, which are also mutated. The seeds are fixed. Up to 5% of the inputs of a
// case may pass the reference evaluator's bound; the engine's verdict stands for its on those.
func TestFastTierGrowthRandom(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	rnd := rand.New(rand.NewPCG(98, 2))
	more := func(c codegentest.FastTierCase) []string {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		alphabet := []rune(examinedref.GrammarAlphabet(g))
		char := func() rune { return alphabet[rnd.IntN(len(alphabet))] }
		var inputs []string
		for range 150 {
			in := []rune(c.Inputs[rnd.IntN(len(c.Inputs))])
			for range 1 + rnd.IntN(3) {
				i := rnd.IntN(len(in) + 1)
				j := min(len(in), i+rnd.IntN(4))
				switch rnd.IntN(4) {
				case 0: // delete a part
					in = slices.Delete(in, i, j)
				case 1: // repeat a part
					in = slices.Insert(in, i, slices.Clone(in[i:j])...)
				case 2: // insert a character
					in = slices.Insert(in, i, char())
				case 3: // replace a character
					if i < len(in) {
						in[i] = char()
					}
				}
			}
			inputs = append(inputs, string(in))
		}
		for range 150 {
			in := make([]rune, rnd.IntN(12))
			for i := range in {
				in[i] = char()
			}
			inputs = append(inputs, string(in))
		}
		slices.Sort(inputs)
		return slices.Compact(inputs)
	}
	cases := growthCases(t, 40, more)
	// A mutant of a deeply nested input may pass the reference evaluator's bound.
	for i := range cases {
		cases[i].skipShare = 0.05
	}
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}
