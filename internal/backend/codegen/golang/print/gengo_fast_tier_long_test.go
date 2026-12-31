//go:build sxir_long

package print_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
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

// TestFastTierRandomGrammars runs the checks of TestFastTierParity on random grammars and inputs: rules that
// only scan a class, with members past ASCII and U+FFFD, calls of them where the rest of a choice or a
// sequence cannot be reached, chains of calls that guards skip, lookaheads, options, repetitions and left
// recursion, over inputs with invalid bytes and runs around the hot span. The seeds are fixed.
func TestFastTierRandomGrammars(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(seed, 7))
			var cases []fastTierCase
			fast := 0
			for i := range 40 {
				c := fastTierCase{name: fmt.Sprint("random ", i), src: randomFastGrammar(rnd), inputs: randomFastInputs(rnd)}
				g, err := parseTest(c.src)
				if err != nil {
					t.Fatalf("%v\n%s", err, c.src)
				}
				files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", RecognizeOnly: true, Lib: common.LibImport, Opt: map[string]int{print.FastTier: 1}})
				if err != nil {
					t.Fatalf("%v\n%s", err, c.src)
				}
				if c.fast = strings.Contains(string(codegentest.MergeGenerated(files)), "StartFast"); c.fast {
					fast++
				}
				cases = append(cases, c)
			}
			t.Logf("%d of %d grammars have a fast tier", fast, len(cases))
			if fast < len(cases)/2 {
				t.Errorf("only %d of %d grammars have a fast tier", fast, len(cases))
			}
			failed := runFastTierFixture(t, cases)
			for _, c := range cases {
				if slices.Contains(failed, c.name) {
					t.Errorf("%s:\n%s", c.name, c.src)
				}
			}
		})
	}
}

// randomFastGrammar returns a random grammar of 5 to 9 rules. A rule calls only later rules before it has
// matched a literal, so that the only left recursion is that of r1, which has the form of an eligible
// leader; the last two rules scan a class.
func randomFastGrammar(rnd *rand.Rand) string {
	classes := []string{"[ ]", "[^a-c()]", "[ab]", "[é]", "[^é]", "[\uFFFD ]", "[a-c é]", "[^\\u0000-\\u007f]"}
	literals := []string{"a", "b", "c", "(", ")", "é", "ab", " "}
	class := func() string { return classes[rnd.IntN(len(classes))] }
	literal := func() string { return strconv.Quote(literals[rnd.IntN(len(literals))]) }
	rules := 5 + rnd.IntN(5)
	term := func(rule int, matched bool) string {
		switch k := rnd.IntN(10); {
		case k < 6:
			if rule+1 < rules {
				return fmt.Sprintf("r%d", rule+1+rnd.IntN(rules-rule-1))
			}
		case k < 7 && matched:
			return fmt.Sprintf("r%d", 1+rnd.IntN(rules-1))
		case k < 8:
			return class() + []string{"", "*", "+", "?"}[rnd.IntN(4)]
		}
		return literal()
	}
	var choice func(rule, depth int) string
	sequence := func(rule, depth int) string {
		var parts []string
		n := 1 + rnd.IntN(3)
		matched := rnd.IntN(5) == 0
		if matched {
			parts = append(parts, literal())
		}
		for range n {
			s := term(rule, matched)
			switch rnd.IntN(9) {
			case 0:
				s = "&(" + s + ")"
			case 1:
				s = "!(" + s + ")"
			case 2:
				s = "(" + s + ")?"
			case 3:
				if depth > 0 {
					s = "(" + choice(rule, depth-1) + ")"
				}
			case 4:
				s = "(" + literal() + " " + s + ")*"
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	choice = func(rule, depth int) string {
		var alts []string
		for range 1 + rnd.IntN(4) {
			alts = append(alts, sequence(rule, depth))
		}
		return strings.Join(alts, " / ")
	}
	var b strings.Builder
	b.WriteString("@start\nrule main = (")
	for range 4 {
		fmt.Fprintf(&b, "r%d %s / ", 1+rnd.IntN(rules-1), literal())
	}
	b.WriteString(".)* $$\n")
	for r := 1; r < rules; r++ {
		switch {
		case r >= rules-2:
			fmt.Fprintf(&b, "rule r%d = %s*\n", r, class())
		case r == 1 && rnd.IntN(3) == 0:
			fmt.Fprintf(&b, "rule r1 = r1 %s / \"a\" / \"(\" r1 \")\"\n", literal())
		default:
			fmt.Fprintf(&b, "rule r%d = %s\n", r, choice(r, 1))
		}
	}
	return b.String()
}

// randomFastInputs returns the empty input and 14 random ones over the characters of randomFastGrammar, an
// invalid byte and a character of no literal, some of them in runs of 14 to 21.
func randomFastInputs(rnd *rand.Rand) []string {
	characters := []string{"a", "b", "c", " ", "é", "B", "\xff", "(", ")", "\uFFFD"}
	inputs := []string{""}
	for range 14 {
		var b strings.Builder
		for range 1 + rnd.IntN(7) {
			n := 1
			if rnd.IntN(12) == 0 {
				n = 14 + rnd.IntN(8)
			}
			b.WriteString(strings.Repeat(characters[rnd.IntN(len(characters))], n))
		}
		inputs = append(inputs, b.String())
	}
	return inputs
}

// TestTypedFastTierSampled runs the checks of TestTypedFastTierParity on the grammars of TestTypedLowering with
// sampled and edited inputs, for a fixed seed, with each of its settings.
func TestTypedFastTierSampled(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const seed = 92
	all := append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...)
	sampled, _ := sampledCases(t, all, seed)
	var cases []fastTierCase
	for _, c := range sampled {
		cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs})
	}
	for _, m := range typedFastModes {
		t.Run(m.name, func(t *testing.T) {
			if failed := parseValueEntry(m.opt).run(t, cases, codegentest.LibCopy()); len(failed) > 0 {
				t.Fatalf("typed fast tier fixture, seed %d: %v failed", seed, failed)
			}
		})
	}
}
