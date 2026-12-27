package print_test

import (
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestCorpusVerifiesEveryPass generates a Go parser for every grammar of the corpus, in the default-tier option
// sets of codegentest.VerifyVariants, with the verification after every pass (Debug.VerifyEach), without building
// or running it. The bulk tests generate without it (codegentest.GenerateRaw), so this is the default-tier coverage
// of the per-pass verification: a pass that breaks the IR of the corpus fails here at the pass that broke it.
// The other option sets run in TestCorpusVerifiesEveryPassLong (build tag sxir_long).
func TestCorpusVerifiesEveryPass(t *testing.T) {
	verifyCorpus(t, func(v codegentest.VerifyVariant) bool { return !v.Long })
}

// verifyCorpus generates every corpus grammar in the option sets that keep returns true for, and requires that the
// counter of a set that names one (VerifyVariant.Counter) counts something in some grammar.
func verifyCorpus(t *testing.T, keep func(codegentest.VerifyVariant) bool) {
	codegentest.PinOrdinary(t)
	reached := map[string]bool{}
	for _, c := range codegentest.CorpusWithParsers(t) {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, v := range codegentest.VerifyVariants() {
			if !keep(v) || (v.Stream && !strings.Contains(c.Src, "#stream")) {
				continue
			}
			opts := v.Opts
			opts.Package = "verifyeach"
			opts.Start = "main"
			opts.Debug.VerifyEach = true
			var stats strings.Builder
			if v.Counter != "" {
				opts.Debug.Stats, opts.Debug.Output = true, &stats
			}
			_, err := codegentest.GenerateCode(t, g, opts)
			// A #stream repetition that is not at the top level of the start rule is refused by design (as in
			// codegentest.reference); only that refusal skips the stream variant.
			if v.Stream && err != nil && strings.Contains(err.Error(), "needs a #stream repetition") {
				continue
			}
			if err != nil {
				t.Errorf("%s (%s): %v", c.Name, v.Name, err)
			}
			if v.Counter != "" && regexp.MustCompile(` `+regexp.QuoteMeta(v.Counter)+` [1-9]`).MatchString(stats.String()) {
				reached[v.Name] = true
			}
		}
	}
	for _, v := range codegentest.VerifyVariants() {
		if keep(v) && v.Counter != "" && !reached[v.Name] {
			t.Errorf("%s: no grammar of the corpus counts %s", v.Name, v.Counter)
		}
	}
}
