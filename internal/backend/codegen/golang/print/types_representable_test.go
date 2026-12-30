package print_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestRepresentableRules checks which rules have values that the typed library can build, for rules that several
// paths reach and rules on cycles, and that each rule is looked into once.
func TestRepresentableRules(t *testing.T) {
	t.Parallel()
	rule := func(name string) types.Ty { return common.Vrule{Name: name} }
	tuple := func(elems ...types.Ty) types.Ty { return types.TupleTy{Elems: elems} }
	optNode := types.NodeTy{Value: types.OptTy{Elem: types.TyString}} // which the library does not build
	check := func(name string, values map[string]types.Ty, refused ...string) {
		t.Helper()
		built, looks := print.RepresentableRules(values)
		if looks != len(values) {
			t.Errorf("%s: %d looks into %d rules, want one for each", name, looks, len(values))
		}
		want := map[string]bool{}
		for _, r := range refused {
			want[r] = true
		}
		for r, ok := range built {
			if ok == want[r] {
				t.Errorf("%s: rule %s: representable %v, want %v", name, r, ok, !want[r])
			}
		}
	}
	const n = 2000
	for _, last := range []types.Ty{types.TyString, optNode} {
		chain, all := map[string]types.Ty{"r0": last}, []string{"r0"}
		for i := 1; i < n; i++ {
			below := rule(fmt.Sprint("r", i-1))
			chain[fmt.Sprint("r", i)] = types.JoinTy{Alts: []types.Ty{tuple(below, below), types.ListTy{Elem: below}}}
			all = append(all, fmt.Sprint("r", i))
		}
		if last == types.TyString {
			all = nil
		}
		check("chain", chain, all...)
	}
	check("a cycle without another part", map[string]types.Ty{"a": rule("b"), "b": tuple(rule("a"))})
	check("a cycle that reaches a refused type", map[string]types.Ty{
		"a": tuple(rule("b"), types.TyString), "b": types.ListTy{Elem: rule("c")}, "c": tuple(rule("a"), rule("bad")),
		"bad": optNode, "good": tuple(types.TyString), "user": tuple(rule("good"), rule("a")), "self": types.OptTy{Elem: rule("self")},
	}, "a", "b", "c", "bad", "user")
	check("a cycle beside a refused type", map[string]types.Ty{
		"a": rule("b"), "b": types.OptTy{Elem: rule("a")}, "bad": tuple(optNode, rule("a")),
	}, "bad")
}

// TestGenerateSharedRules generates a parser of a chain of rules without a type, each of which uses the one before
// it on several paths: a generator that follows every path does not end.
func TestGenerateSharedRules(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	var src strings.Builder
	src.WriteString("rule main = r60 $$\nrule r0 = [a-z]\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&src, "rule r%[1]d = r%[2]d \"x\" r%[2]d / r%[2]d \"y\"\n", i, i-1)
	}
	g, err := parseTest(src.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, document := range []bool{false, true} {
		if _, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, Document: document}); err != nil {
			t.Fatal(err)
		}
	}
}
