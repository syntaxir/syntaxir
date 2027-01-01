package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedTypedFrameLayouts(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedFrameLayouts)
}

func testGeneratedTypedFrameLayouts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	cases := append([]codegentest.Case(nil), codegentest.TypedFrameLayoutCases...)
	for _, c := range codegentest.TypedLRBodyCases {
		if c.Name == "typed/LR_unreachable_capture" {
			cases = append(cases, c)
		}
	}
	for _, c := range codegentest.TypedOperatorsRuleBodyCases {
		if c.Name == "typed/OperatorsRule_unreachable_capture" {
			cases = append(cases, c)
		}
	}
	for _, c := range cases {
		if !strings.Contains(c.Name, "/LR_") {
			operatorLineBodies(t, c, true)
			continue
		}
		// The body of a left-recursive rule is framed in both forms.
		for _, opt := range []map[string]int{typedLoweringOn, typedLoweringOff} {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			opts := common.GenOptions{Package: "layouts", Start: "main", Types: true, Recognize: true, Opt: opt}
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			if !strings.Contains(string(code), "TParse(trules") || !strings.Contains(string(code), "(typed LR body inlined)") {
				t.Fatalf("%s: candidate route not exercised (options %v)", c.Name, opt)
			}
		}
	}
	goBin := "go"
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, codegentest.ConvertRoute())
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, common.GenOptions{Opt: typedLoweringOff}, codegentest.ConvertRoute())
}
