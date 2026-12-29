package corepass_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestCycleNumbers checks that the left-recursion cycles are numbered from 1 in the order of the
// rules declared first on each, whatever rules on no cycle and left calls between cycles there are.
// A left call that adds no cycle therefore changes no number. In the second grammar stmt has a left
// call of expr only with token insertion, and in the third one in the skip of a recovery, with pad, a
// rule on no cycle, before expr in the order of the left calls. The rule flags of the parses with
// insertion are those of the grammar (InsertionFlags is nil).
func TestCycleNumbers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		cycles    map[string]int
	}{
		{"left call of a later cycle", `@start
rule main = a $$
rule a = a "x" / b "y"
rule b = c "z" / "w"
rule c = b "v" / "u"`, map[string]int{"a": 1, "b": 2, "c": 2}},
		{"left call through an insertion", `@start
rule main = stmt* $$
rule stmt = "let" #missing expr ";"
rule expr = expr "+" "x" / "x"`, map[string]int{"expr": 1}},
		{"left call in a skip", `@start
rule main = pad? stmt* $$
rule pad = " "
rule stmt = ("let" #missing " " "x" ";") #recover(skip="let "? expr ";")
rule expr = expr "+" "x" / "x"`, map[string]int{"expr": 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, f := coreModule(t, c.src)
			for _, r := range m.Rules {
				if r == nil || !slices.Contains([]string{"main", "pad", "stmt", "expr", "a", "b", "c"}, r.Name) {
					continue
				}
				if x := f.Rules[r.ID]; x.Cycle != c.cycles[r.Name] || x.CycleIns != c.cycles[r.Name] {
					t.Errorf("rule %s: cycle %d, with insertion %d; want %d in both", r.Name, x.Cycle, x.CycleIns, c.cycles[r.Name])
				}
			}
			g, err := compiletest.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := compiletest.Compile(g, check.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if prog.InsertionFlags != nil {
				t.Errorf("InsertionFlags = %v, want nil: insertion adds no cycle", prog.InsertionFlags)
			}
		})
	}
}
