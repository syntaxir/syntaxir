package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// coveredNests are bodies of a rule w that a nest of e calls at one start from every level, each level
// with the other of two values of v than the level around it. Every body is covered by records though it
// has a predicate.
var coveredNests = []struct{ name, body string }{
	{"a variable read in the element", `("ab" {v > 0})*`},
	{"a variable read behind the repetition", `("ab")* {v > 0}`},
	{"the length of a list", `x:("ab"*) {len($x) >= v}`},
	{"the length of a list in the element of a repetition", `(x:("ab"*) "ab"? {len($x) >= v})*`},
}

// coveredNest returns the grammar of the nest for the body of w.
func coveredNest(body string) string {
	return "\nvar v int = 1\nrule main = e (\"ab\")* $$\nrule e = \"(\" {v := 3 - v} e? (w \")\")?\nrule w = " + body + "\n"
}

// nestGrowth returns the compute units for each character of the nest of prog at 100 and at 400 levels
// and the number of threshold entries that the parses stored. The reference build without budget controls
// counts no units (thresholdParseTuned), so a comparison of the two numbers says nothing there.
func nestGrowth(t *testing.T, prog *Program, b Backend, tune state.Tuning) (at100, at400 float64, stores int64) {
	t.Helper()
	per := func(k int) float64 {
		input := strings.Repeat("(", k) + strings.Repeat("ab", 2*k)
		_, msg, units, n := thresholdParseTuned(t, prog, input, b, sxirinput.CodePoints, tune)
		if msg != "" {
			t.Fatalf("%v, %d levels: %s", b, k, msg)
		}
		stores += n
		return float64(units) / float64(len(input))
	}
	return per(100), per(400), stores
}

// TestCoveredRuleWithPredicateGrowth checks that a rule covered by records whose predicate reads a
// variable or the length of a capture keeps no threshold entry, and that its calls from one start with
// alternating values of the variable count the same units for each character as the nest deepens. The
// records do it: without them the units for each character grow with the nest. The reference build without
// budget controls checks the entries only.
func TestCoveredRuleWithPredicateGrowth(t *testing.T) {
	t.Parallel()
	for _, c := range coveredNests {
		prog := mustCompile(t, coveredNest(c.body))
		for _, b := range engineBackends {
			lo, hi, stores := nestGrowth(t, prog, b, state.Tuning{})
			if stores != 0 {
				t.Errorf("%s, %v: %d threshold entries stored, want none", c.name, b, stores)
			}
			if !state.BudgetControlsEnabled {
				continue
			}
			if hi > lo*1.05 {
				t.Errorf("%s, %v: %.2f units for each character at 100 levels, %.2f at 400", c.name, b, lo, hi)
			}
			if lo, hi, _ := nestGrowth(t, prog, b, state.Tuning{SkipOff: true}); hi < lo*2 {
				t.Errorf("%s, %v, without records: %.2f units for each character at 100 levels, %.2f at 400: the nest does not show the growth", c.name, b, lo, hi)
			}
		}
	}
}

// TestCoveredRuleReadingCaptureMutant checks why a predicate that reads a capture in another way than by
// its length makes a threshold rule: one that builds a string from the capture costs the length of the
// capture at every call. With the threshold entry the units for each character stay the same; when the
// definition admits such a rule, its records do not keep them. The reference build without budget controls
// checks the entries only.
func TestCoveredRuleReadingCaptureMutant(t *testing.T) {
	defer func() { corepass.ThresholdMutation = 0 }()
	src := coveredNest(`x:("ab"*) {text($x) + "." != "q"}`)
	for _, mutant := range []bool{false, true} {
		corepass.ThresholdMutation = 0
		if mutant {
			corepass.ThresholdMutation = corepass.ThresholdAdmitCaptures
		}
		prog := mustCompile(t, src)
		for _, b := range engineBackends {
			lo, hi, stores := nestGrowth(t, prog, b, state.Tuning{})
			if mutant != (stores == 0) {
				t.Errorf("mutant %t, %v: %d threshold entries stored", mutant, b, stores)
			}
			if !state.BudgetControlsEnabled {
				continue
			}
			if grows := hi > lo*2; grows != mutant {
				t.Errorf("mutant %t, %v: %.2f units for each character at 100 levels, %.2f at 400", mutant, b, lo, hi)
			}
		}
	}
}
