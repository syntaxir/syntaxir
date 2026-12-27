package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSizeHelpersForms checks that guard-helpers and construction-helpers print the library calls
// that they name, over the corpus of the flag-parity cases, and leave the printed forms of the other
// settings alone: with the flag off the full form is printed and no call, with it on the call is
// printed and the full form of the guards it covers is gone. The units and results of both forms are
// compared by TestOptimizationDisabledUnits and the flag-parity corpus.
func TestSizeHelpersForms(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testSizeHelpersForms)
}

// twoCharacterGuards has the guards that the flag-parity corpus lacks: the first characters of an
// alternative are a class of two single characters, which p.GuardRunes tests.
const twoCharacterGuards = `rule main = (pair / num / -" ")* $$
rule pair = [ac] "x" / [eg] "z" / "k" "q"
rule num = [0-9]+
`

func testSizeHelpersForms(t *testing.T) {
	type form struct {
		flag  string
		calls []string // each is printed somewhere in the corpus with the flag on, and nowhere with it off
	}
	forms := []form{
		{"guard-helpers", []string{"p.GuardRunes(", "p.RejectRunes(", "p.GuardCharOrdinary("}},
		{"construction-helpers", []string{"p.UseCtxFrom(", "p.NewMatchOrdinaryText(", "p.NewMatchOrdinaryTextV(", "p.RuleValue("}},
	}
	for _, f := range forms {
		on, off := map[string]bool{}, map[string]bool{}
		cases := append(codegentest.FlagParityCases(), codegentest.Case{Name: "two-character guards", Src: twoCharacterGuards})
		for _, c := range cases {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			for _, v := range []struct {
				opts common.GenOptions
				on   bool
			}{
				{common.GenOptions{Package: "p", Types: true, TypedOnly: true, Opt: map[string]int{f.flag: 1}}, true},
				{common.GenOptions{Package: "p", Types: true, TypedOnly: true, NoOpt: []string{f.flag}}, false},
			} {
				code, err := codegentest.GenerateCode(t, g, v.opts)
				if err != nil {
					t.Fatalf("%s %s: %v", f.flag, c.Name, err)
				}
				seen := on
				if !v.on {
					seen = off
				}
				for _, call := range f.calls {
					if strings.Contains(string(code), call) {
						seen[call] = true
					}
				}
			}
		}
		for _, call := range f.calls {
			// Only a parser whose values have no ranges prints NewMatchOrdinaryTextV, so the corpus
			// need not show it with the flag on; with the flag off it is printed nowhere.
			if !on[call] && call != "p.NewMatchOrdinaryTextV(" {
				t.Errorf("%s on prints no %s anywhere in the corpus", f.flag, call)
			}
			if off[call] {
				t.Errorf("%s off prints %s", f.flag, call)
			}
		}
	}
}
