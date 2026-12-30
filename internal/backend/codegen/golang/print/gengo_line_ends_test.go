package print_test

import (
	"bytes"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

var (
	// applyFunc matches the function that applies the operators of an Operators Rule, and operandFunc the one
	// of an operand line (print.OperatorsEnds).
	applyFunc   = regexp.MustCompile(`(?s)\nfunc applyOf\w+\(p .*?\n\}\n`)
	operandFunc = regexp.MustCompile(`(?s)\nfunc operand\d+Of\w+\(p .*?\n\}\n`)
)

// TestLineEnds checks which lines of Operators Rules make their values in functions of their own with
// rule-ends: every line of LineEnds with an action, except those whose operator is a tuple that the action
// reads and those of which only the run time knows whether the value is a struct that the action made, and
// each operand line that passes its value on. Its negative controls are parsers in which a function loses the
// range of a struct, the start of the left operand, the conversion of an operator's value or the name of the
// rule of an operand, which must not agree with the engine; TestRuleEnds and TestRuleEndsAgree compare the
// parsers that lose nothing. The mark that a value is final has no control: the end of the Operators Rule
// marks its value again, so no parse shows whether the line did.
func TestLineEnds(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testLineEnds)
}

func testLineEnds(t *testing.T) {
	g, err := parseTest(codegentest.LineEnds)
	if err != nil {
		t.Fatal(err)
	}
	generate := func(opts common.GenOptions) []byte {
		t.Helper()
		opts.Package, opts.Start = "g", "main"
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	if off := generate(common.GenOptions{}); applyFunc.Match(off) || operandFunc.Match(off) {
		t.Error("a parser without rule-ends makes the values of lines in functions of their own")
	}
	on := generate(ruleEndOptions(common.GenOptions{}))
	applications := applyFunc.FindAll(on, -1)
	cases := 0
	for _, f := range applications {
		cases += bytes.Count(f, []byte("\n\tcase "))
	}
	// Every rule but general, whose operators the library applies, in the order of the grammar: 6, 5, 4, 3, 3, 2, 2.
	if len(applications) != 7 || cases != 25 {
		t.Errorf("%d functions apply %d operators in place, want 7 and 25", len(applications), cases)
	}
	if n := len(operandFunc.FindAll(on, -1)); n != 14 {
		t.Errorf("%d operand lines have a function of their own, want 14", n)
	}
	if testing.Short() {
		t.Skip("builds generated code")
	}
	ends := []codegentest.Case{{Name: "line ends", Src: codegentest.LineEnds, Inputs: codegentest.LineEndsInputs}}
	for _, m := range []struct {
		name, from, to string
		opts           common.GenOptions
	}{
		{"the range of a struct", "p.FinishMade(", "lineAsIs(p, ", common.GenOptions{}},
		{"the start of the left operand", "p.OperatorStart(lhs, a.Start)", "p.At(a.Start)", common.GenOptions{}},
		{"the conversion of an operator's value", "p.FinishOperator(", "lineUnconverted(p, ", common.GenOptions{SourceInfo: true}},
		{"the name of the rule of an operand", "p.FinishLine(", "lineUnconverted(p, ", common.GenOptions{SourceInfo: true}},
	} {
		mutate := func(src []byte) []byte {
			edited := 0
			edit := func(f []byte) []byte {
				edited += bytes.Count(f, []byte(m.from))
				return bytes.ReplaceAll(f, []byte(m.from), []byte(m.to))
			}
			out := operandFunc.ReplaceAllFunc(applyFunc.ReplaceAllFunc(src, edit), edit)
			if edited == 0 {
				t.Errorf("the control that loses %s changes nothing", m.name)
			}
			return append(out, []byte(`
func lineAsIs(_ *rt.Parser, n *rt.StoredNode, _, _ int32) *rt.StoredNode { return n }
func lineUnconverted(_ *rt.Parser, _ *rt.Rule, n *rt.StoredNode) *rt.StoredNode { return n }
`)...)
		}
		if len(codegentest.GeneratedParsersMismatches(t, "go", ends, ruleEndOptions(m.opts), mutate)) == 0 {
			t.Errorf("a parser whose lines lose %s agrees with the engine", m.name)
		}
	}
}
