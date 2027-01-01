package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedTypedFramedCuts(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedFramedCuts)
}

func testGeneratedTypedFramedCuts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	cases := codegentest.TypedFramedCutCases(t)
	for _, c := range cases {
		if c.Name != "typed/framed_cut_LR_elements" {
			operatorLineBodies(t, c, true)
			continue
		}
		// The body of a left-recursive rule is framed in both forms.
		for _, opt := range []map[string]int{typedLoweringOn, typedLoweringOff} {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			opts := common.GenOptions{Package: "framedcuts", Start: "main", Types: true, Recognize: true, Opt: opt}
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			if !strings.Contains(string(code), "TParse(trules") || !strings.Contains(string(code), "(typed LR body inlined)") {
				t.Fatalf("%s: cut-bearing typed body must be exercised (options %v)", c.Name, opt)
			}
		}
	}
	cases = append(cases, codegentest.PrefixPartCutCorpus())
	goBin := "go"
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, codegentest.ConvertRoute())
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, common.GenOptions{Opt: typedLoweringOff}, codegentest.ConvertRoute())
}
