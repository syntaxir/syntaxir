package print_test

import (
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The comments of the two functions that the typed table prints for a line of an Operators Rule: a body that
// matches into a capture frame, and a function that returns the value of the line, which typed-lowering gives the
// operand lines that it lowers.
const (
	framedLineBody = "(typed OperatorsRule body inlined)"
	valueLineBody  = " of the Operators Rule, body inlined)"
)

// operatorLineBodies generates the typed parser of c with typed-lowering on and off and returns its code without
// it. Without it, every line has a framed body. With it, the operand lines that it lowers have value functions and
// the other lines their framed bodies, so that each line has a body in one of the two forms; lowered says whether
// c has a line of the first kind.
func operatorLineBodies(t *testing.T, c codegentest.Case, lowered bool) string {
	t.Helper()
	gen := func(opt map[string]int) (code string, framed, values int) {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		out, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "operators", Start: "main", Types: true, Recognize: true, Opt: opt})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		code = string(out)
		if !strings.Contains(code, "TParse(trules") {
			t.Fatalf("%s: typed library is not exercised", c.Name)
		}
		return code, strings.Count(code, framedLineBody), strings.Count(code, valueLineBody)
	}
	_, framed, values := gen(typedLoweringOn)
	off, offFramed, offValues := gen(typedLoweringOff)
	if offValues != 0 || framed+values != offFramed || (values > 0) != lowered {
		t.Errorf("%s: %d framed bodies and %d value functions with typed-lowering (want value functions: %v), %d and %d without typed-lowering",
			c.Name, framed, values, lowered, offFramed, offValues)
	}
	return off
}

func TestGeneratedTypedOperatorsRuleBodies(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedOperatorsRuleBodies)
}

func testGeneratedTypedOperatorsRuleBodies(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	calculator, err := os.ReadFile("../../../../../examples/calculator/calc.sxir")
	if err != nil {
		t.Fatal(err)
	}
	cases := append([]codegentest.Case(nil), codegentest.TypedOperatorsRuleBodyCases...)
	cases = append(cases, codegentest.Case{Name: "typed/OperatorsRule_calculator", Src: string(calculator), Inputs: []string{"1", "1+2*3", "2^3^4", "-(1+2)", "1+", "(1+2", "é", ""}})
	cases = append(cases, codegentest.PrefixPartCutCorpus())
	for _, c := range cases {
		// An operand line with recovery keeps its framed body.
		code := operatorLineBodies(t, c, c.Name != "typed/OperatorsRule_recovery")
		inlined := strings.Contains(code, framedLineBody)
		fallback := strings.HasSuffix(c.Name, "_fallback")
		if inlined == fallback {
			t.Fatalf("%s: incorrect OperatorsRule body route (inline=%v)", c.Name, inlined)
		}
		if c.Name == "typed/OperatorsRule_mixed_routes" && strings.Count(code, framedLineBody) != 3 {
			t.Fatal("mixed routes: all three operands must use unfinished bodies")
		}
	}
	goBin := "go"
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, codegentest.ConvertRoute())
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, common.GenOptions{Opt: typedLoweringOff}, codegentest.ConvertRoute())
}
