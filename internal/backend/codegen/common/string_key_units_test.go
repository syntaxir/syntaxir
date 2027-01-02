package common_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// stringKeyCases are grammars whose parses compare keys that hold strings: the keys of records of a run site,
// with an element that leaves the variable of the key alone and with one that binds it, and the environments
// of results kept in a context of growths. The strings have characters of one to four bytes.
func stringKeyCases() []codegentest.Case {
	var cases []codegentest.Case
	for _, key := range []string{"k", "ké", "日本", "😀"} {
		cases = append(cases,
			codegentest.Case{Name: "walks keyed by " + key, Src: "var v string\n" +
				`rule main = { v := "` + key + `" } (-r "!" / [ab])* $$` + "\n" + `rule r = ({ v != "" } "ab")*`,
				Inputs: []string{strings.Repeat("ab", 32), strings.Repeat("ab", 33), strings.Repeat("ab", 50)}},
			codegentest.Case{Name: "walks that bind " + key, Src: "var v string\n" +
				`rule main = { v := "` + key + `" } (-r "!" / [ab])* $$` + "\n" + `rule r = ({ v != "" } "ab" { v := "` + key + key + `" })*`,
				Inputs: []string{strings.Repeat("ab", 32), strings.Repeat("ab", 33), strings.Repeat("ab", 50)}},
			codegentest.Case{Name: "growths in an environment with " + key, Src: "var v string\n" +
				`rule main = { v := "` + key + `" } c:C $$` + "\n" +
				`rule C = A "x" / A "y" / A` + "\n" + `rule A = C "+" / A "-" / { v != "" } "n"`,
				Inputs: []string{"n", "n+", "ny", "ny+", "n+y-x", "nx+y-y-+", ""}})
	}
	return cases
}

// TestStringKeyUnitsAgree checks that generated Go and TypeScript parsers count the units of the engine where
// a parse compares keys that hold strings: a key counts its variables and the bytes of its strings where the
// specification says so, and comparing it with the key of a record or an entry counts nothing
// (spec/runtime/parsing.md, Compute Units). The negative control builds the Go parsers against a library
// whose comparison of keys counts the strings as the comparison of an action does.
func TestStringKeyUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := stringKeyCases()
	goBin := "go"
	t.Run("engine", func(t *testing.T) {
		t.Parallel()
		for _, c := range cases {
			engineUnitsAgree(t, c)
		}
	})
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("go counting comparisons of keys", func(t *testing.T) {
		t.Parallel()
		const equal = "return ok && s == t\n"
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != "budget.go" {
				return src
			}
			if strings.Count(src, equal) != 1 {
				t.Fatalf("libgo/budget.go has %q %d times, want once", equal, strings.Count(src, equal))
			}
			return strings.Replace(src, equal, "return ok && p.TextEqual(s, t)\n", 1)
		}, nil)
		ms := strings.Join(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil), "\n")
		for _, kind := range []string{"walks keyed by", "walks that bind", "growths in an environment"} {
			if !strings.Contains(ms, kind) {
				t.Errorf("%s: a library that counts the comparisons of keys agrees with the engine", kind)
			}
		}
	})
	t.Run("typescript", func(t *testing.T) {
		node := tooltest.RequireNode(t)
		t.Parallel()
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
}
