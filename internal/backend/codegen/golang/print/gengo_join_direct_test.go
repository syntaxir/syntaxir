package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// goFunc returns the declaration of the function name in the Go source src, up to the next
// top-level declaration, or "" if src declares none.
func goFunc(src, name string) string {
	i := strings.Index(src, "\nfunc "+name+"(")
	if i < 0 {
		return ""
	}
	body := src[i+1:]
	if j := strings.Index(body, "\n}\n"); j >= 0 {
		body = body[:j+3]
	}
	return body
}

// A direct typed parser without typed-lowering converts a value to a join of structs and named string nodes without
// looking up the public form of the value's node type: the constructor calls the join's helper, which
// returns a struct member as it is and converts a string node by its node type. The members it
// cannot convert so, an unnamed node or an error value of an open join, fall through to the
// general conversion. The values themselves are compared with the engine's by
// TestGeneratedTypes (codegentest.JoinConversionCases).
func TestTypedJoinConversionIsDirect(t *testing.T) {
	codegentest.EachMode(t, testTypedJoinConversionIsDirect)
}

func testTypedJoinConversionIsDirect(t *testing.T) {
	for _, c := range codegentest.JoinConversionCases {
		t.Run(c.Name, func(t *testing.T) {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "joins", Start: "main", Types: true, Opt: typedLoweringOff})
			if err != nil {
				t.Fatal(err)
			}
			src := string(code)
			ctor := goFunc(src, "tmk_Doc")
			if ctor == "" {
				t.Fatal("the parser declares no constructor of Doc")
			}
			if strings.Contains(ctor, "TPubIn") {
				t.Errorf("the constructor of Doc converts a join through the public form of its node type:\n%s", ctor)
			}
			var helper string
			for _, part := range strings.Split(src, "\nfunc ")[1:] {
				if strings.HasPrefix(part, "conv") && strings.Contains(part[:strings.Index(part, "\n")], ") J {") {
					helper = part
				}
			}
			if helper == "" {
				t.Fatal("the parser declares no helper that converts to J")
			}
			// The merged code names the generated types unqualified; the first type each grammar
			// declares is a struct member of J.
			wants := []string{"\tcase *" + strings.Fields(c.Src)[1] + ":\n\t\treturn x\n", "case *rt.TMatch:\n\t\tswitch x.Nt {", "return rt.TAs[J](rt.TPubIn("}
			if strings.Contains(c.Src, "error") {
				// The open join's other members take the general conversion, not the kind switch.
				if strings.Contains(helper, "TName()") {
					t.Errorf("the helper of an open join switches on the node kind:\n%s", helper)
				}
			}
			for _, w := range wants {
				if !strings.Contains(helper, w) {
					t.Errorf("the helper of J lacks %q:\n%s", w, helper)
				}
			}
		})
	}
}
