package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestRuleEndsCorpus checks that the parsers of the corpus with rule-ends give the engine's values and
// errors, with and without source information and with the library embedded. The default tier runs the
// representative cases; the long tier runs every case and the checked-in grammars. The
// controls of TestRuleEnds show that the comparison catches an end that makes another value.
func TestRuleEndsCorpus(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testRuleEndsCorpus)
}

func testRuleEndsCorpus(t *testing.T) {
	goBin := skipRunsGoBin(t)
	cases := codegentest.Representative(codegentest.GenCorpus(t))
	if codegentest.Long() {
		cases = append(codegentest.GenCorpus(t), codegentest.GrammarCases(t)...)
	}
	t.Run("plain", func(t *testing.T) {
		codegentest.GeneratedParsersCorpus(t, goBin, cases, ruleEndOptions(common.GenOptions{}))
	})
	t.Run("source information", func(t *testing.T) {
		codegentest.LongOnly(t, "the default tier compares the ranges of the cases of TestRuleEnds")
		codegentest.GeneratedParsersCorpus(t, goBin, cases, ruleEndOptions(common.GenOptions{SourceInfo: true}))
	})
	t.Run("embedded library", func(t *testing.T) {
		if !codegentest.Long() {
			cases = ruleEndCases()
		}
		codegentest.GeneratedParsersEmbedCorpus(t, goBin, cases, ruleEndOptions(common.GenOptions{}))
	})
}
