package frontend_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestThresholdCorpusHasThresholdRules checks that the grammars of the differential corpus that are
// written for the threshold policy have the threshold rules that they name: the comparison of the
// backends on them covers the policy only then.
func TestThresholdCorpusHasThresholdRules(t *testing.T) {
	want := map[string]string{
		"threshold rule, repetition":                            "w",
		"threshold rule, empty iteration":                       "w",
		"threshold rule, text":                                  "w v",
		"threshold rule, recovery with a nullable skip":         "w",
		"threshold rule, lookahead and failure":                 "w v",
		"threshold rule, recovery":                              "w",
		"threshold rule, Operators Rule":                        "e",
		"threshold rule, variable":                              "w g",
		"threshold rule, trivia with an action":                 "count constant",
		"threshold rule, below the minimum of a scan site":      "r",
		"threshold rule, past a walk below the minimum":         "r",
		"threshold rule, stream start":                          "main",
		"threshold rule, stream start with a repetition inside": "main",
		"threshold rule, stream elements":                       "w",
	}
	seen := 0
	for _, c := range codegentest.EqualUnitsCases() {
		if !strings.HasPrefix(c.Name, "threshold rule") {
			continue
		}
		seen++
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		prog, err := frontend.Check(g, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var got []string
		for _, r := range prog.RuleList {
			if r.Threshold {
				got = append(got, r.Name)
			}
		}
		if w, ok := want[c.Name]; !ok || strings.Join(got, " ") != w {
			t.Errorf("%s: threshold rules %v, want %q", c.Name, got, w)
		}
	}
	if seen != len(want) {
		t.Errorf("the corpus has %d grammars of the threshold policy, want %d", seen, len(want))
	}
}
