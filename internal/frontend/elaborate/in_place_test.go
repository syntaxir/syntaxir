package elaborate_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDecideInPlace checks that the build marks exactly the rules of the shape of
// core.Module.InPlaceShapes whose site the decision allows, on the calculator with left recursion.
func TestDecideInPlace(t *testing.T) {
	t.Parallel()
	marked := func(decide elaborate.Decide) []string {
		m, err := elaborate.CoreFrom(coreProgram(t, codegentest.CalcLR), false)
		if err != nil {
			t.Fatal(err)
		}
		core.Analyze(m)
		n := elaborate.DecideInPlace(m, decide)
		var names []string
		for _, r := range m.Rules {
			if r != nil && r.Policy.InPlace {
				names = append(names, r.Name)
			}
		}
		if n != len(names) {
			t.Errorf("%d rules marked, %d returned", len(names), n)
		}
		slices.Sort(names)
		return names
	}
	all := marked(nil)
	for _, name := range []string{"add", "group", "mul", "neg", "number", "pow"} {
		if !slices.Contains(all, name) {
			t.Errorf("%s is not marked: %v", name, all)
		}
	}
	for _, name := range []string{"main", "expr", "term", "unary", "primary", "ws"} {
		if slices.Contains(all, name) {
			t.Errorf("%s is marked: %v", name, all)
		}
	}
	but := marked(func(name string, site any) bool {
		return name == elaborate.InPlaceRules && site.(elaborate.RuleSite).Name != "neg"
	})
	if want := slices.DeleteFunc(slices.Clone(all), func(s string) bool { return s == "neg" }); !slices.Equal(but, want) {
		t.Errorf("without neg the marked rules are %v, want %v", but, want)
	}
}
