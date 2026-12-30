package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// nodeSettings returns opts with the settings of generated Go that make the Operators Rules of a Node parser
// faster, all of them on: the levels return their outcomes, the matches keep only the state that the lines
// change, and rules and lines make their values in functions of their own, which read the match that the
// others hold.
func nodeSettings(opts common.GenOptions) common.GenOptions {
	opts.Opt = nodeSettingValues(1, 1, 1)
	return opts
}

// nodeSettingValues are the values of the settings of nodeSettings, each stated, so that a test of one of
// them does not change with the defaults of the others.
func nodeSettingValues(returned, lineState, ruleEnds int) map[string]int {
	return map[string]int{gobackend.ReturnedOperators: returned, gobackend.OperatorLineState: lineState, flowplan.PassRuleEnds: ruleEnds}
}

// withoutNodeSettings generates the parser with every setting of nodeSettings off: the levels of an
// Operators Rule share a carry, its lines keep all state, and the library ends the rules.
var withoutNodeSettings = common.GenOptions{Opt: nodeSettingValues(0, 0, 0)}

// exampleCases are the grammars of examples whose expressions are Operators Rules, calculator and Minilang,
// on inputs of the benchmarks of a small size and on inputs with errors.
func exampleCases(t *testing.T) []codegentest.Case {
	t.Helper()
	read := func(path string) string {
		src, err := os.ReadFile(filepath.Join(codegentest.ModuleRoot(), "examples", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	return []codegentest.Case{
		{Name: "calculator", Src: read("calculator/calc.sxir"), Inputs: []string{inputs.ArithInput(300), "1", " -2 ^ 3 ^ -4.5 * (6 % 7) ", "1 + ", "1 + * 2", "(1", "1)", "2 ^", "--1", ""}},
		{Name: "Minilang", Src: read("minilang/minilang.sxir"), Inputs: []string{inputs.MinilangInput(3, 0), inputs.MinilangInput(3, 3), ""}},
	}
}

// nodeSettingsCases are the cases of each setting of nodeSettings and exampleCases.
func nodeSettingsCases(t *testing.T) []codegentest.Case {
	return append(append(lineStateCases(), ruleEndCases()...), exampleCases(t)...)
}

// TestNodeSettingsTogether compares the parsers with every setting of nodeSettings on with the engine:
// results, expectations, errors and compute units, with and without source information, and in the
// missing-token mode.
func TestNodeSettingsTogether(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	t.Run("units", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", nodeSettingsCases(t), nodeSettings(common.GenOptions{}), nil) {
			t.Error(m)
		}
	})
	t.Run("source information", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersMismatches(t, "go", nodeSettingsCases(t), nodeSettings(common.GenOptions{SourceInfo: true}), nil) {
			t.Error(m)
		}
	})
	t.Run("insertion", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, "go", ruleEndInsertionCases(t), nodeSettings(common.GenOptions{}), 8, nil) {
			t.Error(m)
		}
	})
}

// TestNodeSettingsAgree compares the parsers with every setting of nodeSettings on with those without them on
// what the comparison with the engine leaves out (eachForm): the smallest limits, of which Memory is at most
// that without them, reader parses, traces, the missing-token mode and Documents.
func TestNodeSettingsAgree(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	// The edges of the lines, the ends of lines and rules, the insertions that the settings meet in, and calc.
	insertions := ruleEndInsertionCases(t)
	cases := append(codegentest.OperatorLineStateCases(), returnedEdgeCases()...)
	cases = append(cases, insertions[len(insertions)-3:]...)
	cases = append(cases, codegentest.Case{Name: "line ends", Src: codegentest.LineEnds, Inputs: codegentest.LineEndsInputs},
		codegentest.Case{Name: "rule ends", Src: codegentest.RuleEnds, Inputs: codegentest.RuleEndsInputs}, exampleCases(t)[0])
	eachForm(t, cases, [2]common.GenOptions{nodeSettings(common.GenOptions{}), withoutNodeSettings}, func(c codegentest.Case, k int, parser string) {
		if ends := strings.Contains(parser, "].End = "); ends != (k == 0) {
			t.Fatalf("%s: the parser of form %d has rule ends: %v", c.Name, k, ends)
		}
	}, sameButMemory(t))
}
